package repository

import (
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	getSettingSQL = "SELECT `value` FROM settings WHERE `key` = ?"
	setSettingSQL = "INSERT INTO settings (`key`, `value`) VALUES (?, ?) ON DUPLICATE KEY UPDATE `value` = VALUES(`value`)"
)

func newSettingsRepo(t *testing.T) (*SettingsMySQL, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return &SettingsMySQL{Connection: db}, mock
}

func TestSettingsGet_Found(t *testing.T) {
	repo, mock := newSettingsRepo(t)
	mock.ExpectQuery(getSettingSQL).WithArgs("some.key").
		WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow("09:15"))

	value, found, err := repo.Get("some.key")
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, "09:15", value)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestSettingsGet_NotFound(t *testing.T) {
	repo, mock := newSettingsRepo(t)
	mock.ExpectQuery(getSettingSQL).WithArgs("some.key").
		WillReturnRows(sqlmock.NewRows([]string{"value"}))

	value, found, err := repo.Get("some.key")
	require.NoError(t, err)
	assert.False(t, found)
	assert.Empty(t, value)
}

func TestSettingsGet_Error(t *testing.T) {
	repo, mock := newSettingsRepo(t)
	dbErr := errors.New("boom")
	mock.ExpectQuery(getSettingSQL).WillReturnError(dbErr)

	_, found, err := repo.Get("some.key")
	assert.ErrorIs(t, err, dbErr)
	assert.False(t, found)
}

func TestSettingsSet_Success(t *testing.T) {
	repo, mock := newSettingsRepo(t)
	mock.ExpectExec(setSettingSQL).WithArgs("some.key", "09:15").
		WillReturnResult(sqlmock.NewResult(0, 1))

	require.NoError(t, repo.Set("some.key", "09:15"))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestSettingsSet_Error(t *testing.T) {
	repo, mock := newSettingsRepo(t)
	dbErr := errors.New("boom")
	mock.ExpectExec(setSettingSQL).WillReturnError(dbErr)

	assert.ErrorIs(t, repo.Set("some.key", "09:15"), dbErr)
}
