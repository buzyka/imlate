package adminapi

import (
	"fmt"
	"time"

	"github.com/buzyka/imlate/internal/config"
	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

type AdminAPI struct {
	UserRepo             provider.UserRepository             `container:"type"`
	VisitorRepo          provider.VisitorRepository          `container:"type"`
	VisitorTrackRepo     provider.VisitorTrackRepository     `container:"type"`
	VisitDailyReportRepo provider.VisitDailyReportRepository `container:"type"`
	RefreshTokenRepo     provider.RefreshTokenRepository     `container:"type"`
	SettingsRepo         provider.SettingsRepository         `container:"type"`
	ERPSyncErrorRepo     provider.ERPSyncErrorRepository     `container:"type"`
	Config               *config.Config                      `container:"type"`
	Logger               *zap.SugaredLogger                  `container:"type"`
}

func (a *AdminAPI) GetCurrentUser(userID uuid.UUID) (*entity.User, error) {
	return a.UserRepo.FindByID(userID)
}

func (a *AdminAPI) GetAllUsers() ([]*entity.User, error) {
	return a.UserRepo.FindAll()
}

func (a *AdminAPI) GetUser(id uuid.UUID) (*entity.User, error) {
	return a.UserRepo.FindByID(id)
}

func (a *AdminAPI) CreateUser(username, password, name, surname string, role entity.UserRole) (*entity.User, error) {
	existing, err := a.UserRepo.FindByUsername(username)
	if err != nil {
		return nil, fmt.Errorf("failed to check existing username: %w", err)
	}

	if existing != nil && existing.ID != uuid.Nil {
		return nil, fmt.Errorf("user with username %q already exists", username)
	}

	user := &entity.User{
		ID:        uuid.New(),
		UserName:  username,
		Name:      name,
		Surname:   surname,
		Role:      role,
		IsActive:  true,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	if err := user.SetPassword(password); err != nil {
		return nil, fmt.Errorf("failed to set password: %w", err)
	}

	if err := a.UserRepo.Create(user); err != nil {
		return nil, fmt.Errorf("failed to create user: %w", err)
	}

	return user, nil
}

// UpdateUser changes the user on behalf of the actor, the admin who is logged in.
func (a *AdminAPI) UpdateUser(actorID, id uuid.UUID, name, surname string, role entity.UserRole, isActive bool) (*entity.User, error) {
	var user *entity.User
	var accessChanged bool
	err := a.UserRepo.WithAdminsLocked(func(users provider.UserRepository, activeAdmins []uuid.UUID) error {
		var err error
		user, err = users.FindByID(id)
		if err != nil {
			return fmt.Errorf("user not found: %w", err)
		}
		if err := checkUserUpdate(actorID, user, role, isActive, activeAdmins); err != nil {
			return err
		}

		// A session must not outlive the access it was issued for.
		accessChanged = user.Role != role || (user.IsActive && !isActive)

		user.Name = name
		user.Surname = surname
		user.Role = role
		user.IsActive = isActive
		user.UpdatedAt = time.Now()

		if err := users.Update(user); err != nil {
			return fmt.Errorf("failed to update user: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if accessChanged {
		if err := a.revokeSessions(user.ID); err != nil {
			return nil, err
		}
	}

	return user, nil
}

func (a *AdminAPI) UpdatePassword(id uuid.UUID, password string) error {
	// Hashing is slow on purpose, so it is done before the rows are locked.
	var hashed entity.User
	if err := hashed.SetPassword(password); err != nil {
		return fmt.Errorf("failed to set password: %w", err)
	}

	// Update writes the whole row. Under the lock it cannot bring back a role or
	// state that another admin is changing right now.
	err := a.UserRepo.WithAdminsLocked(func(users provider.UserRepository, _ []uuid.UUID) error {
		user, err := users.FindByID(id)
		if err != nil {
			return fmt.Errorf("user not found: %w", err)
		}

		user.Password = hashed.Password
		user.UpdatedAt = time.Now()

		if err := users.Update(user); err != nil {
			return fmt.Errorf("failed to update password: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}

	return a.revokeSessions(id)
}

// DeleteUser deletes the user on behalf of the actor, the admin who is logged in.
func (a *AdminAPI) DeleteUser(actorID, id uuid.UUID) error {
	err := a.UserRepo.WithAdminsLocked(func(users provider.UserRepository, activeAdmins []uuid.UUID) error {
		if err := checkUserDelete(actorID, id, activeAdmins); err != nil {
			return err
		}
		if err := users.Delete(id); err != nil {
			return fmt.Errorf("failed to delete user: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	// Users are soft-deleted, so the FK cascade on refresh tokens does not fire.
	return a.revokeSessions(id)
}

// revokeSessions invalidates all refresh tokens of the user, forcing a new login.
func (a *AdminAPI) revokeSessions(userID uuid.UUID) error {
	if err := a.RefreshTokenRepo.DeleteByUserID(userID); err != nil {
		return fmt.Errorf("failed to revoke sessions: %w", err)
	}
	return nil
}
