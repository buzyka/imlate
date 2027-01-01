package provider

import (
	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/google/uuid"
)

type UserRepository interface {
	FindByID(id uuid.UUID) (*entity.User, error)
	FindByUsername(username string) (*entity.User, error)
	FindAll() ([]*entity.User, error)
	Create(user *entity.User) error
	Update(user *entity.User) error
	Delete(id uuid.UUID) error
	// WithAdminsLocked runs fn in a transaction that holds the rows of all active
	// admins, so the changes made this way happen one after another. fn gets a
	// repository bound to the transaction and the IDs of those admins. An error
	// of fn undoes the changes and is returned as it is.
	WithAdminsLocked(fn func(users UserRepository, activeAdmins []uuid.UUID) error) error
}
