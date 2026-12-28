package repository

import (
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const visitorDayTracksSQL = "SELECT t.id, t.created_at, t.key_id IS NOT NULL, t.admin_id IS NOT NULL, t.description, u.role, u.name, u.surname, u.username" +
	" FROM track t LEFT JOIN users u ON u.id = t.admin_id" +
	" WHERE t.visitor_id = ? AND t.created_at >= ? AND t.created_at < ? ORDER BY t.created_at, t.id"

var visitorDayTrackColumns = []string{"id", "created_at", "has_key", "has_author", "description", "role", "name", "surname", "username"}

func newVisitorTrackRepo(t *testing.T) (*VisitorTrack, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return &VisitorTrack{Connection: db}, mock
}

func TestFindVisitorDayTracks_Success(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	repo, mock := newVisitorTrackRepo(t)
	at := time.Date(2026, 12, 28, 7, 2, 11, 0, time.UTC)
	// The limits are those of visit_daily_report: the calendar day as it is, not converted to UTC.
	mock.ExpectQuery(visitorDayTracksSQL).WithArgs(int32(42), "2026-12-28 00:00:00", "2026-12-29 00:00:00").
		WillReturnRows(sqlmock.NewRows(visitorDayTrackColumns).
			AddRow(1, at, 1, 1, nil, "terminal", "Main", "gate", "gate-1").
			AddRow(2, at, 0, 1, "Forgot the card", "admin", "Admin", "User", "admin").
			AddRow(3, at, 1, 0, nil, nil, nil, nil, nil).
			AddRow(4, at, 1, 1, nil, nil, nil, nil, nil))

	tracks, err := repo.FindVisitorDayTracks(42, time.Date(2026, 12, 28, 0, 30, 0, 0, berlin))
	require.NoError(t, err)
	assert.Equal(t, []provider.VisitorDayTrack{
		{ID: 1, CreatedAt: at, HasKey: true, HasAuthorID: true,
			Author: &provider.TrackAuthor{Role: entity.UserRoleTerminal, Name: "Main", Surname: "gate", Username: "gate-1"}},
		{ID: 2, CreatedAt: at, HasAuthorID: true, Description: "Forgot the card",
			Author: &provider.TrackAuthor{Role: entity.UserRoleAdmin, Name: "Admin", Surname: "User", Username: "admin"}},
		{ID: 3, CreatedAt: at, HasKey: true},
		{ID: 4, CreatedAt: at, HasKey: true, HasAuthorID: true},
	}, tracks)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestFindVisitorDayTracks_Errors(t *testing.T) {
	boom := errors.New("boom")
	row := func(id any) *sqlmock.Rows {
		return sqlmock.NewRows(visitorDayTrackColumns).AddRow(id, time.Now(), 1, 0, nil, nil, nil, nil, nil)
	}
	for want, expect := range map[string]func(*sqlmock.ExpectedQuery){
		"visitor tracks query failed":     func(e *sqlmock.ExpectedQuery) { e.WillReturnError(boom) },
		"visitor tracks scan failed":      func(e *sqlmock.ExpectedQuery) { e.WillReturnRows(row("x")) },
		"visitor tracks iteration failed": func(e *sqlmock.ExpectedQuery) { e.WillReturnRows(row(1).RowError(0, boom)) },
	} {
		t.Run(want, func(t *testing.T) {
			repo, mock := newVisitorTrackRepo(t)
			expect(mock.ExpectQuery(visitorDayTracksSQL))
			tracks, err := repo.FindVisitorDayTracks(42, time.Now())
			assert.ErrorContains(t, err, want)
			assert.Nil(t, tracks)
		})
	}
}

func TestVisitorExists(t *testing.T) {
	const query = "SELECT EXISTS(SELECT 1 FROM visitors WHERE id = ? AND deleted_at IS NULL)"
	trackRepo, mock := newVisitorTrackRepo(t)
	repo := &Visitor{Connection: trackRepo.Connection}
	for _, want := range []bool{true, false} {
		mock.ExpectQuery(query).WithArgs(int32(42)).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(want))
		exists, err := repo.VisitorExists(42)
		require.NoError(t, err)
		assert.Equal(t, want, exists)
	}
	mock.ExpectQuery(query).WillReturnError(errors.New("boom"))
	_, err := repo.VisitorExists(42)
	assert.ErrorContains(t, err, "visitor exists query failed")
	assert.NoError(t, mock.ExpectationsWereMet())
}
