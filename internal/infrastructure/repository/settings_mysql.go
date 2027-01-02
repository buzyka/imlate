package repository

import (
	"database/sql"
	"errors"
	"fmt"
)

type SettingsMySQL struct {
	Connection *sql.DB `container:"type"`
}

func (r *SettingsMySQL) Get(key string) (string, bool, error) {
	var value string
	err := r.Connection.QueryRow("SELECT `value` FROM settings WHERE `key` = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("failed to get setting %q: %w", key, err)
	}
	return value, true, nil
}

func (r *SettingsMySQL) Set(key, value string) error {
	_, err := r.Connection.Exec(
		"INSERT INTO settings (`key`, `value`) VALUES (?, ?) ON DUPLICATE KEY UPDATE `value` = VALUES(`value`)",
		key,
		value,
	)
	if err != nil {
		return fmt.Errorf("failed to save setting %q: %w", key, err)
	}
	return nil
}
