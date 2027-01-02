package adminapi

import (
	"errors"
	"slices"

	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/google/uuid"
)

// ErrUserConflict marks a change of a user that could lock the admins out.
var ErrUserConflict = errors.New("user conflict")

// userConflict is an ErrUserConflict with a text for the user.
type userConflict string

const (
	errDeleteSelf     userConflict = "you cannot delete your own account"
	errDeactivateSelf userConflict = "you cannot deactivate your own account"
	errChangeOwnRole  userConflict = "you cannot change your own role"
	errLastAdmin      userConflict = "at least one active admin must remain"
)

func (e userConflict) Error() string { return string(e) }

func (e userConflict) Is(target error) bool { return target == ErrUserConflict }

// checkUserUpdate tells whether the actor may give the user this role and state.
func checkUserUpdate(actorID uuid.UUID, user *entity.User, role entity.UserRole, isActive bool, activeAdmins []uuid.UUID) error {
	if user.ID == actorID {
		if !isActive {
			return errDeactivateSelf
		}
		if role != user.Role {
			return errChangeOwnRole
		}
	}
	if role == entity.UserRoleAdmin && isActive {
		return nil
	}
	return checkAdminRemains(user.ID, activeAdmins)
}

func checkUserDelete(actorID, userID uuid.UUID, activeAdmins []uuid.UUID) error {
	if userID == actorID {
		return errDeleteSelf
	}
	return checkAdminRemains(userID, activeAdmins)
}

// checkAdminRemains fails when the user is the only active admin. The actor is
// an active admin too, so this happens only when the actor has lost that access
// since the request was authorized, for example when two admins delete each other.
func checkAdminRemains(userID uuid.UUID, activeAdmins []uuid.UUID) error {
	if len(activeAdmins) == 1 && slices.Contains(activeAdmins, userID) {
		return errLastAdmin
	}
	return nil
}
