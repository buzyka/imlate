package adminapi

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/google/uuid"
)

const generatedPasswordLength = 32

var ErrTerminalAlreadyExists = errors.New("terminal with this name already exists")
var ErrAuthenticationFailed = errors.New("authentication failed")

type TerminalRegistrationResult struct {
	AuthToken    string `json:"auth_token"`
	TerminalName string `json:"terminal_name"`
	Username     string `json:"username"`
	Role         string `json:"role"`
}

func (a *AdminAPI) RegisterTerminal(adminLogin, adminPassword, terminalName string, forceUpdate bool) (*TerminalRegistrationResult, error) {
	admin, err := a.UserRepo.FindByUsername(adminLogin)
	if err != nil {
		return nil, fmt.Errorf("failed to find admin user: %w", err)
	}
	if admin == nil || admin.ID == uuid.Nil {
		return nil, ErrAuthenticationFailed
	}
	if !admin.PasswordValidate(adminPassword) {
		return nil, ErrAuthenticationFailed
	}
	if admin.Role != entity.UserRoleAdmin {
		return nil, ErrAuthenticationFailed
	}
	if !admin.IsActive {
		return nil, ErrAuthenticationFailed
	}

	rawPassword, err := generateSecurePassword()
	if err != nil {
		return nil, fmt.Errorf("failed to generate password: %w", err)
	}

	existing, err := a.UserRepo.FindByUsername(terminalName)
	if err != nil {
		return nil, fmt.Errorf("failed to check existing terminal: %w", err)
	}

	if existing != nil && existing.ID != uuid.Nil {
		if !forceUpdate {
			return nil, ErrTerminalAlreadyExists
		}

		if existing.Role != entity.UserRoleTerminal {
			return nil, fmt.Errorf("user %q exists but is not a terminal", terminalName)
		}

		if err := existing.SetPassword(rawPassword); err != nil {
			return nil, fmt.Errorf("failed to set password: %w", err)
		}
		if err := a.updateTerminal(existing.ID, existing.Password, admin.ID); err != nil {
			return nil, err
		}
		if err := a.revokeSessions(existing.ID); err != nil {
			return nil, err
		}

		return &TerminalRegistrationResult{
			AuthToken:    rawPassword,
			TerminalName: existing.UserName,
			Username:     existing.UserName,
			Role:         string(existing.Role),
		}, nil
	}

	terminalUser := &entity.User{
		ID:        uuid.New(),
		UserName:  terminalName,
		Name:      terminalName,
		Surname:   "",
		Role:      entity.UserRoleTerminal,
		IsActive:  true,
		CreatedBy: &admin.ID,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	if err := terminalUser.SetPassword(rawPassword); err != nil {
		return nil, fmt.Errorf("failed to set password: %w", err)
	}

	if err := a.UserRepo.Create(terminalUser); err != nil {
		return nil, fmt.Errorf("failed to create terminal: %w", err)
	}

	return &TerminalRegistrationResult{
		AuthToken:    rawPassword,
		TerminalName: terminalUser.UserName,
		Username:     terminalUser.UserName,
		Role:         string(terminalUser.Role),
	}, nil
}

func generateSecurePassword() (string, error) {
	b := make([]byte, generatedPasswordLength)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.URLEncoding.EncodeToString(b), nil
}

// updateTerminal reads the terminal again under the lock, because Update writes
// the whole row and an admin may have changed its role or state in the meantime.
func (a *AdminAPI) updateTerminal(id uuid.UUID, passwordHash string, adminID uuid.UUID) error {
	return a.UserRepo.WithAdminsLocked(func(users provider.UserRepository, _ []uuid.UUID) error {
		user, err := users.FindByID(id)
		if err != nil {
			return fmt.Errorf("failed to read terminal: %w", err)
		}
		if user.Role != entity.UserRoleTerminal {
			return errors.New("the user is not a terminal anymore")
		}

		user.Password = passwordHash
		user.CreatedBy = &adminID
		user.UpdatedAt = time.Now()

		if err := users.Update(user); err != nil {
			return fmt.Errorf("failed to update terminal: %w", err)
		}
		return nil
	})
}
