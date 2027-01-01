package providertest

import (
	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
)

type UserRepositoryMock struct {
	mock.Mock
	// Tx is given to the callback of WithAdminsLocked. Set it to check that the
	// changes go through the transaction. The mock itself is used when it is nil.
	Tx *UserRepositoryMock
}

func (m *UserRepositoryMock) FindByID(id uuid.UUID) (*entity.User, error) {
	args := m.Called(id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*entity.User), args.Error(1)
}

func (m *UserRepositoryMock) FindByUsername(username string) (*entity.User, error) {
	args := m.Called(username)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*entity.User), args.Error(1)
}

func (m *UserRepositoryMock) FindAll() ([]*entity.User, error) {
	args := m.Called()
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]*entity.User), args.Error(1)
}

func (m *UserRepositoryMock) Create(user *entity.User) error {
	args := m.Called(user)
	return args.Error(0)
}

func (m *UserRepositoryMock) Update(user *entity.User) error {
	args := m.Called(user)
	return args.Error(0)
}

func (m *UserRepositoryMock) Delete(id uuid.UUID) error {
	args := m.Called(id)
	return args.Error(0)
}

// WithAdminsLocked returns the configured error or runs fn with the configured
// active admins.
func (m *UserRepositoryMock) WithAdminsLocked(fn func(users provider.UserRepository, activeAdmins []uuid.UUID) error) error {
	args := m.Called()
	if err := args.Error(1); err != nil {
		return err
	}
	tx := m
	if m.Tx != nil {
		tx = m.Tx
	}
	return fn(tx, args.Get(0).([]uuid.UUID))
}
