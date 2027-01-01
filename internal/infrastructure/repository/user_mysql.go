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
	// tx is set only for the repository given to the callback of WithAdminsLocked.
	tx *sql.Tx
}

type userQuerier interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

func (r *UserMySQL) db() userQuerier {
	if r.tx != nil {
		return r.tx
	}
	return r.Connection
}

func (r *UserMySQL) WithAdminsLocked(fn func(users provider.UserRepository, activeAdmins []uuid.UUID) error) error {
	tx, err := r.Connection.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	// Does nothing after a successful commit.
	defer func() { _ = tx.Rollback() }()

	activeAdmins, err := lockActiveAdmins(tx)
	if err != nil {
		return err
	}
	if err := fn(&UserMySQL{Connection: r.Connection, tx: tx}, activeAdmins); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	return nil
}

func lockActiveAdmins(tx *sql.Tx) ([]uuid.UUID, error) {
	// The fixed order keeps concurrent transactions from deadlocking.
	rows, err := tx.Query(
		"SELECT id FROM users WHERE role = ? AND is_active = 1 AND deleted_at IS NULL ORDER BY id FOR UPDATE",
		string(entity.UserRoleAdmin),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to lock active admins: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("failed to scan admin id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read active admins: %w", err)
	}
	return ids, nil
}

func (r *UserMySQL) FindByID(id uuid.UUID) (*entity.User, error) {
	row := r.db().QueryRow(
		"SELECT id, username, password, name, surname, role, is_active, created_by, created_at, updated_at, deleted_at FROM users WHERE id = ? AND deleted_at IS NULL",
		id.String(),
	)
	return r.scanUser(row)
}

func (r *UserMySQL) FindByUsername(username string) (*entity.User, error) {
	row := r.db().QueryRow(
		"SELECT id, username, password, name, surname, role, is_active, created_by, created_at, updated_at, deleted_at FROM users WHERE username = ? AND deleted_at IS NULL",
		username,
	)
	return r.scanUser(row)
}

func (r *UserMySQL) FindAll() ([]*entity.User, error) {
	rows, err := r.db().Query(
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
	_, err := r.db().Exec(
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

func (r *UserMySQL) Update(user *entity.User) error {
	var createdByStr *string
	if user.CreatedBy != nil {
		s := user.CreatedBy.String()
		createdByStr = &s
	}
	result, err := r.db().Exec(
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
	return nil
}

func (r *UserMySQL) Delete(id uuid.UUID) error {
	result, err := r.db().Exec(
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
