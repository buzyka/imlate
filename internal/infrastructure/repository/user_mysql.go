package repository

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/google/uuid"
)

type UserMySQL struct {
	Connection *sql.DB `container:"type"`
}

func (r *UserMySQL) FindByID(id uuid.UUID) (*entity.User, error) {
	row := r.Connection.QueryRow(
		"SELECT id, username, password, name, surname, role, is_active, created_by, created_at, updated_at, deleted_at FROM users WHERE id = ? AND deleted_at IS NULL",
		id.String(),
	)
	return r.scanUser(row)
}

func (r *UserMySQL) FindByUsername(username string) (*entity.User, error) {
	row := r.Connection.QueryRow(
		"SELECT id, username, password, name, surname, role, is_active, created_by, created_at, updated_at, deleted_at FROM users WHERE username = ? AND deleted_at IS NULL",
		username,
	)
	return r.scanUser(row)
}

func (r *UserMySQL) FindAll() ([]*entity.User, error) {
	rows, err := r.Connection.Query(
		"SELECT id, username, password, name, surname, role, is_active, created_by, created_at, updated_at, deleted_at FROM users WHERE deleted_at IS NULL ORDER BY created_at ASC",
	)
	if err != nil {
		return nil, fmt.Errorf("failed to query users: %w", err)
	}
	defer func() { _ = rows.Close() }()

	users := []*entity.User{}
	for rows.Next() {
		user, err := r.scanFromRows(rows)
		if err != nil {
			return nil, fmt.Errorf("failed to scan user row: %w", err)
		}
		users = append(users, user)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows iteration error: %w", err)
	}
	return users, nil
}

func (r *UserMySQL) Create(user *entity.User) error {
	var createdByStr *string
	if user.CreatedBy != nil {
		s := user.CreatedBy.String()
		createdByStr = &s
	}
	_, err := r.Connection.Exec(
		"INSERT INTO users (id, username, password, name, surname, role, is_active, created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		user.ID.String(),
		user.UserName,
		user.Password,
		user.Name,
		user.Surname,
		string(user.Role),
		user.IsActive,
		createdByStr,
		user.CreatedAt,
		user.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to create user: %w", err)
	}
	return nil
}

func (r *UserMySQL) checkLastActiveAdmin(tx *sql.Tx, targetID uuid.UUID, removingAdminAccess bool) error {
	rows, err := tx.Query(
		"SELECT id, role, is_active FROM users WHERE (id = ? OR (role = ? AND is_active = 1)) AND deleted_at IS NULL ORDER BY id FOR UPDATE",
		targetID.String(),
		string(entity.UserRoleAdmin),
	)
	if err != nil {
		return fmt.Errorf("failed to lock users: %w", err)
	}
	defer func() { _ = rows.Close() }()

	foundTarget := false
	targetWasActiveAdmin := false
	otherActiveAdmins := 0

	for rows.Next() {
		var idStr, role string
		var isActive bool
		if err := rows.Scan(&idStr, &role, &isActive); err != nil {
			return fmt.Errorf("failed to scan locked user: %w", err)
		}
		if idStr == targetID.String() {
			foundTarget = true
			if entity.UserRole(role) == entity.UserRoleAdmin && isActive {
				targetWasActiveAdmin = true
			}
			continue
		}
		if entity.UserRole(role) == entity.UserRoleAdmin && isActive {
			otherActiveAdmins++
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("rows iteration error: %w", err)
	}
	if !foundTarget {
		return fmt.Errorf("user not found or already deleted")
	}
	if removingAdminAccess && targetWasActiveAdmin && otherActiveAdmins == 0 {
		return provider.ErrLastAdmin
	}
	return nil
}

func (r *UserMySQL) Update(user *entity.User) error {
	var createdByStr *string
	if user.CreatedBy != nil {
		s := user.CreatedBy.String()
		createdByStr = &s
	}

	tx, err := r.Connection.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	removingAdminAccess := user.Role != entity.UserRoleAdmin || !user.IsActive
	if err := r.checkLastActiveAdmin(tx, user.ID, removingAdminAccess); err != nil {
		return err
	}

	result, err := tx.Exec(
		"UPDATE users SET username = ?, password = ?, name = ?, surname = ?, role = ?, is_active = ?, created_by = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL",
		user.UserName,
		user.Password,
		user.Name,
		user.Surname,
		string(user.Role),
		user.IsActive,
		createdByStr,
		user.UpdatedAt,
		user.ID.String(),
	)
	if err != nil {
		return fmt.Errorf("failed to update user: %w", err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("user not found or already deleted")
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	return nil
}

func (r *UserMySQL) Delete(id uuid.UUID) error {
	tx, err := r.Connection.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := r.checkLastActiveAdmin(tx, id, true); err != nil {
		return err
	}

	result, err := tx.Exec(
		"UPDATE users SET deleted_at = ? WHERE id = ? AND deleted_at IS NULL",
		time.Now(),
		id.String(),
	)
	if err != nil {
		return fmt.Errorf("failed to delete user: %w", err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("user not found or already deleted")
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	return nil
}

func (r *UserMySQL) scanUser(row *sql.Row) (*entity.User, error) {
	var idStr string
	var role string
	var createdByRaw sql.NullString
	var deletedAt sql.NullTime
	var updatedAt sql.NullTime
	var createdAt sql.NullTime

	user := &entity.User{}
	err := row.Scan(
		&idStr,
		&user.UserName,
		&user.Password,
		&user.Name,
		&user.Surname,
		&role,
		&user.IsActive,
		&createdByRaw,
		&createdAt,
		&updatedAt,
		&deletedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return &entity.User{}, nil
		}
		return nil, fmt.Errorf("failed to scan user: %w", err)
	}

	parsedID, err := uuid.Parse(idStr)
	if err != nil {
		return nil, fmt.Errorf("failed to parse user id: %w", err)
	}
	user.ID = parsedID
	user.Role = entity.UserRole(role)
	if createdByRaw.Valid {
		parsed, err := uuid.Parse(createdByRaw.String)
		if err != nil {
			return nil, fmt.Errorf("failed to parse created_by: %w", err)
		}
		user.CreatedBy = &parsed
	}
	if createdAt.Valid {
		user.CreatedAt = createdAt.Time
	}
	if updatedAt.Valid {
		user.UpdatedAt = updatedAt.Time
	}
	if deletedAt.Valid {
		user.DeletedAt = &deletedAt.Time
	}
	return user, nil
}

func (r *UserMySQL) scanFromRows(rows *sql.Rows) (*entity.User, error) {
	var idStr string
	var role string
	var createdByRaw sql.NullString
	var deletedAt sql.NullTime
	var updatedAt sql.NullTime
	var createdAt sql.NullTime

	user := &entity.User{}
	err := rows.Scan(
		&idStr,
		&user.UserName,
		&user.Password,
		&user.Name,
		&user.Surname,
		&role,
		&user.IsActive,
		&createdByRaw,
		&createdAt,
		&updatedAt,
		&deletedAt,
	)
	if err != nil {
		return nil, err
	}

	parsedID, err := uuid.Parse(idStr)
	if err != nil {
		return nil, fmt.Errorf("failed to parse user id: %w", err)
	}
	user.ID = parsedID
	user.Role = entity.UserRole(role)
	if createdByRaw.Valid {
		parsed, err := uuid.Parse(createdByRaw.String)
		if err != nil {
			return nil, fmt.Errorf("failed to parse created_by: %w", err)
		}
		user.CreatedBy = &parsed
	}
	if createdAt.Valid {
		user.CreatedAt = createdAt.Time
	}
	if updatedAt.Valid {
		user.UpdatedAt = updatedAt.Time
	}
	if deletedAt.Valid {
		user.DeletedAt = &deletedAt.Time
	}
	return user, nil
}
