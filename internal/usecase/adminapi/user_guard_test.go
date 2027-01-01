package adminapi

import (
	"errors"
	"testing"

	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/provider/providertest"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

const (
	admin    = entity.UserRoleAdmin
	terminal = entity.UserRoleTerminal
)

func TestUpdateUser_Rules(t *testing.T) {
	self, other, third := uuid.New(), uuid.New(), uuid.New()
	for name, tc := range map[string]struct {
		target        uuid.UUID
		current       entity.User
		role          entity.UserRole
		isActive      bool
		activeAdmins  []uuid.UUID
		want          error
		revokeSession bool
	}{
		"rename yourself": {target: self, current: entity.User{Role: admin, IsActive: true},
			role: admin, isActive: true, activeAdmins: []uuid.UUID{self}},
		"deactivate yourself": {target: self, current: entity.User{Role: admin, IsActive: true},
			role: admin, activeAdmins: []uuid.UUID{self, other}, want: errDeactivateSelf},
		"change your own role": {target: self, current: entity.User{Role: admin, IsActive: true},
			role: terminal, isActive: true, activeAdmins: []uuid.UUID{self, other}, want: errChangeOwnRole},
		"demote one of two admins": {target: other, current: entity.User{Role: admin, IsActive: true},
			role: terminal, isActive: true, activeAdmins: []uuid.UUID{self, other}, revokeSession: true},
		"deactivate one of two admins": {target: other, current: entity.User{Role: admin, IsActive: true},
			role: admin, activeAdmins: []uuid.UUID{self, other}, revokeSession: true},
		"demote the last admin": {target: other, current: entity.User{Role: admin, IsActive: true},
			role: terminal, isActive: true, activeAdmins: []uuid.UUID{other}, want: errLastAdmin},
		"deactivate the last admin": {target: other, current: entity.User{Role: admin, IsActive: true},
			role: admin, activeAdmins: []uuid.UUID{other}, want: errLastAdmin},
		"rename the last admin": {target: other, current: entity.User{Role: admin, IsActive: true},
			role: admin, isActive: true, activeAdmins: []uuid.UUID{other}},
		"demote an inactive admin": {target: third, current: entity.User{Role: admin},
			role: terminal, activeAdmins: []uuid.UUID{self}, revokeSession: true},
		"deactivate a terminal": {target: third, current: entity.User{Role: terminal, IsActive: true},
			role: terminal, activeAdmins: []uuid.UUID{self}, revokeSession: true},
	} {
		t.Run(name, func(t *testing.T) {
			tx := new(providertest.UserRepositoryMock)
			users := &providertest.UserRepositoryMock{Tx: tx}
			sessions := new(providertest.RefreshTokenRepositoryMock)
			api := &AdminAPI{UserRepo: users, RefreshTokenRepo: sessions}
			tc.current.ID = tc.target
			users.On("WithAdminsLocked").Return(tc.activeAdmins, nil)
			tx.On("FindByID", tc.target).Return(&tc.current, nil)
			if tc.want == nil {
				tx.On("Update", mock.Anything).Return(nil).Once()
			}
			if tc.revokeSession {
				sessions.On("DeleteByUserID", tc.target).Return(nil).Once()
			}

			user, err := api.UpdateUser(self, tc.target, "New", "Name", tc.role, tc.isActive)

			assert.Equal(t, tc.want, err)
			if tc.want == nil {
				assert.Equal(t, "New", user.Name)
			} else {
				assert.Nil(t, user)
				assert.ErrorIs(t, err, ErrUserConflict)
			}
			users.AssertExpectations(t)
			tx.AssertExpectations(t)
			sessions.AssertExpectations(t)
		})
	}
}

func TestDeleteUser_Rules(t *testing.T) {
	self, other, third := uuid.New(), uuid.New(), uuid.New()
	for name, tc := range map[string]struct {
		target       uuid.UUID
		activeAdmins []uuid.UUID
		want         error
	}{
		"yourself":                     {target: self, activeAdmins: []uuid.UUID{self, other}, want: errDeleteSelf},
		"yourself as the last admin":   {target: self, activeAdmins: []uuid.UUID{self}, want: errDeleteSelf},
		"one of two admins":            {target: other, activeAdmins: []uuid.UUID{self, other}},
		"the last admin":               {target: other, activeAdmins: []uuid.UUID{other}, want: errLastAdmin},
		"a terminal or inactive admin": {target: third, activeAdmins: []uuid.UUID{self}},
	} {
		t.Run(name, func(t *testing.T) {
			tx := new(providertest.UserRepositoryMock)
			users := &providertest.UserRepositoryMock{Tx: tx}
			sessions := new(providertest.RefreshTokenRepositoryMock)
			api := &AdminAPI{UserRepo: users, RefreshTokenRepo: sessions}
			users.On("WithAdminsLocked").Return(tc.activeAdmins, nil)
			if tc.want == nil {
				tx.On("Delete", tc.target).Return(nil).Once()
				sessions.On("DeleteByUserID", tc.target).Return(nil).Once()
			}

			err := api.DeleteUser(self, tc.target)

			assert.Equal(t, tc.want, err)
			if tc.want != nil {
				assert.ErrorIs(t, err, ErrUserConflict)
			}
			users.AssertExpectations(t)
			tx.AssertExpectations(t)
			sessions.AssertExpectations(t)
		})
	}
}

func TestUserChanges_LockError(t *testing.T) {
	lockErr := errors.New("lock failed")
	users := new(providertest.UserRepositoryMock)
	users.On("WithAdminsLocked").Return(nil, lockErr)
	api := &AdminAPI{UserRepo: users}

	_, err := api.UpdateUser(uuid.New(), uuid.New(), "A", "B", admin, true)
	assert.Equal(t, lockErr, err)
	assert.Equal(t, lockErr, api.DeleteUser(uuid.New(), uuid.New()))
	assert.Equal(t, lockErr, api.UpdatePassword(uuid.New(), "password123"))
	assert.NotErrorIs(t, err, ErrUserConflict)
}

// The admin UI shows these texts.
func TestUserConflict_Texts(t *testing.T) {
	assert.EqualError(t, errDeleteSelf, "you cannot delete your own account")
	assert.EqualError(t, errDeactivateSelf, "you cannot deactivate your own account")
	assert.EqualError(t, errChangeOwnRole, "you cannot change your own role")
	assert.EqualError(t, errLastAdmin, "at least one active admin must remain")
}

func TestUpdatePassword_UpdateError(t *testing.T) {
	userID := uuid.New()
	tx := new(providertest.UserRepositoryMock)
	users := &providertest.UserRepositoryMock{Tx: tx}
	users.On("WithAdminsLocked").Return([]uuid.UUID{userID}, nil)
	tx.On("FindByID", userID).Return(&entity.User{ID: userID}, nil)
	tx.On("Update", mock.Anything).Return(errors.New("db error"))

	err := (&AdminAPI{UserRepo: users}).UpdatePassword(userID, "password123")

	assert.EqualError(t, err, "failed to update password: db error")
}

func TestUpdatePassword_TooLong(t *testing.T) {
	users := new(providertest.UserRepositoryMock)
	api := &AdminAPI{UserRepo: users}

	err := api.UpdatePassword(uuid.New(), string(make([]byte, 73)))

	assert.ErrorContains(t, err, "failed to set password")
	assert.Empty(t, users.Calls)
}
