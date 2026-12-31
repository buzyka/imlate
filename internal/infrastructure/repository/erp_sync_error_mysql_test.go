package repository

import (
	"database/sql/driver"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	erpSyncInsertSQL = "INSERT INTO erp_sync_errors (track_id, visitor_id, erp_school_id, source, admin_id, signed_in, track_time," +
		" error_type, period_id, message, erp_status_code, erp_response, created_at)" +
		" VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NOW())"
	erpSyncJoins = " FROM erp_sync_errors e LEFT JOIN visitors v ON v.id = e.visitor_id AND v.deleted_at IS NULL" +
		" LEFT JOIN users u ON u.id = e.admin_id WHERE e.created_at >= ? AND e.created_at < ?"
	erpSyncColumns = "SELECT e.id, e.created_at, e.track_id, e.visitor_id, e.erp_school_id, e.source, e.admin_id, e.signed_in, e.track_time," +
		" e.error_type, e.period_id, e.message, e.erp_status_code, e.erp_response, u.username," +
		" v.id IS NOT NULL, COALESCE(v.name, ''), COALESCE(v.surname, ''), v.year_group, v.form_group, COALESCE(v.is_student, 0)"
)

var (
	erpSyncRowColumns = []string{"id", "created_at", "track_id", "visitor_id", "erp_school_id", "source", "admin_id", "signed_in",
		"track_time", "error_type", "period_id", "message", "erp_status_code", "erp_response", "username", "has_visitor", "name",
		"surname", "year_group", "form_group", "is_student"}
	erpSyncFrom = time.Date(2026, 12, 1, 0, 0, 0, 0, time.FixedZone("CET", 3600))
	erpSyncTo   = time.Date(2027, 1, 1, 0, 0, 0, 0, time.FixedZone("CET", 3600))
)

func newERPSyncErrorRepo(t *testing.T) (*ERPSyncErrorMySQL, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return &ERPSyncErrorMySQL{Connection: db}, mock
}

func ref[T any](v T) *T { return &v }

func TestERPSyncErrorCreate(t *testing.T) {
	repo, mock := newERPSyncErrorRepo(t)
	adminID := uuid.New()
	trackTime := time.Date(2026, 12, 31, 7, 17, 2, 0, time.UTC)
	mock.ExpectExec(erpSyncInsertSQL).
		WithArgs(int64(46), int32(7), "S1", "manual", adminID.String(), true, trackTime, "rejected", int32(100), "msg", 400, "body").
		WillReturnResult(sqlmock.NewResult(123, 1))

	id, err := repo.Create(&entity.ERPSyncError{
		TrackID: ref(int64(46)), VisitorID: 7, ErpSchoolID: ref("S1"), Source: entity.ERPSyncSourceManual, AdminID: &adminID,
		SignedIn: ref(true), TrackTime: &trackTime, Type: entity.ERPSyncRejected, PeriodID: ref(int32(100)), Message: "msg",
		StatusCode: ref(400), Response: ref("body"),
	})
	require.NoError(t, err)
	assert.Equal(t, int64(123), id)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestERPSyncErrorCreate_Errors(t *testing.T) {
	nullArgs := []driver.Value{nil, int32(7), nil, "kiosk", nil, nil, nil, "connection", nil, "msg", nil, nil}
	entry := &entity.ERPSyncError{VisitorID: 7, Source: entity.ERPSyncSourceKiosk, Type: entity.ERPSyncConnection, Message: "msg"}

	repo, mock := newERPSyncErrorRepo(t)
	mock.ExpectExec(erpSyncInsertSQL).WithArgs(nullArgs...).WillReturnError(errors.New("db"))
	_, err := repo.Create(entry)
	assert.EqualError(t, err, "failed to save erp sync error: db")

	mock.ExpectExec(erpSyncInsertSQL).WithArgs(nullArgs...).WillReturnResult(sqlmock.NewErrorResult(errors.New("no id")))
	_, err = repo.Create(entry)
	assert.EqualError(t, err, "failed to get erp sync error id: no id")
}

func TestERPSyncErrorReport_AllFilters(t *testing.T) {
	repo, mock := newERPSyncErrorRepo(t)
	adminID := uuid.New()
	created := time.Date(2026, 12, 31, 7, 17, 3, 0, time.UTC)
	const where = " AND e.visitor_id IN (?, ?) AND v.surname LIKE ? ESCAPE '\\\\' AND e.source IN (?, ?)"
	args := []driver.Value{"2026-11-30 23:00:00", "2026-12-31 23:00:00", int32(7), int32(8), `%ba\%g%`, "kiosk", "manual"}

	mock.ExpectQuery("SELECT e.error_type, COUNT(*)" + erpSyncJoins + where + " GROUP BY e.error_type").WithArgs(args...).
		WillReturnRows(sqlmock.NewRows([]string{"error_type", "count"}).AddRow("connection", 2).AddRow("rejected", 3).AddRow("partial", 4))
	mock.ExpectQuery(erpSyncColumns + erpSyncJoins + where + " AND e.error_type IN (?, ?)" +
		" ORDER BY v.surname ASC, v.name ASC, e.created_at DESC, e.id DESC LIMIT ? OFFSET ?").
		WithArgs(append(args, "connection", "rejected", 50, 100)...).
		WillReturnRows(sqlmock.NewRows(erpSyncRowColumns).
			AddRow(123, created, 46, 7, "S1", "manual", adminID.String(), true, created, "rejected", 100, "msg", 400, "body",
				"admin", true, "Ann", "Bag", 7, "7 A", true).
			AddRow(124, created, nil, 8, nil, "kiosk", nil, nil, nil, "connection", nil, "msg2", nil, nil,
				nil, false, "", "", nil, nil, false))

	report, err := repo.GetReport(provider.ERPSyncErrorFilter{
		From: erpSyncFrom, To: erpSyncTo, VisitorIDs: []int32{7, 8}, Surname: "ba%g",
		Types:      []entity.ERPSyncErrorType{entity.ERPSyncConnection, entity.ERPSyncRejected, entity.ERPSyncConnection},
		Sources:    []entity.ERPSyncSource{entity.ERPSyncSourceKiosk, entity.ERPSyncSourceManual},
		OrderField: "surname", OrderDirection: "asc", Page: 3, PageSize: 50,
	})
	require.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
	assert.Equal(t, 5, report.Total)
	assert.Equal(t, map[entity.ERPSyncErrorType]int{"connection": 2, "rejected": 3, "partial": 4}, report.TypeCounts)
	assert.Equal(t, []provider.ERPSyncErrorRow{
		{
			ERPSyncError: entity.ERPSyncError{
				ID: 123, CreatedAt: created, TrackID: ref(int64(46)), VisitorID: 7, ErpSchoolID: ref("S1"), Source: "manual",
				AdminID: &adminID, SignedIn: ref(true), TrackTime: &created, Type: "rejected", PeriodID: ref(int32(100)),
				Message: "msg", StatusCode: ref(400), Response: ref("body"),
			},
			AdminUsername: ref("admin"),
			Visitor:       &provider.ERPSyncErrorVisitor{Name: "Ann", Surname: "Bag", YearGroup: ref(7), FormGroup: ref("7 A"), IsStudent: true},
		},
		{ERPSyncError: entity.ERPSyncError{ID: 124, CreatedAt: created, VisitorID: 8, Source: "kiosk", Type: "connection", Message: "msg2"}},
	}, report.Rows)
}

func TestERPSyncErrorReport_NoFilters(t *testing.T) {
	repo, mock := newERPSyncErrorRepo(t)
	mock.ExpectQuery("SELECT e.error_type, COUNT(*)" + erpSyncJoins + " GROUP BY e.error_type").
		WillReturnRows(sqlmock.NewRows([]string{"error_type", "count"}).AddRow("connection", 2).AddRow("rejected", 3))
	mock.ExpectQuery(erpSyncColumns+erpSyncJoins+" ORDER BY e.created_at DESC, e.id DESC LIMIT ? OFFSET ?").
		WithArgs("2026-11-30 23:00:00", "2026-12-31 23:00:00", 50, 0).
		WillReturnRows(sqlmock.NewRows(erpSyncRowColumns))

	report, err := repo.GetReport(provider.ERPSyncErrorFilter{From: erpSyncFrom, To: erpSyncTo, OrderField: "created_at", OrderDirection: "desc", Page: 1, PageSize: 50})
	require.NoError(t, err)
	assert.Equal(t, 5, report.Total)
	assert.Empty(t, report.Rows)
}

func TestBuildERPSyncErrorsOrder_ErrorType(t *testing.T) {
	assert.Equal(t, " ORDER BY e.error_type ASC, e.created_at DESC, e.id DESC",
		buildERPSyncErrorsOrder(provider.ERPSyncErrorFilter{OrderField: "error_type", OrderDirection: "asc"}))
}

func TestERPSyncErrorReport_Errors(t *testing.T) {
	countSQL := "SELECT e.error_type, COUNT(*)" + erpSyncJoins + " GROUP BY e.error_type"
	rowsSQL := erpSyncColumns + erpSyncJoins + " ORDER BY e.created_at DESC, e.id DESC LIMIT ? OFFSET ?"
	countRows := func() *sqlmock.Rows { return sqlmock.NewRows([]string{"error_type", "count"}).AddRow("connection", 1) }
	row := func(id any, adminID any) *sqlmock.Rows {
		now := time.Now()
		return sqlmock.NewRows(erpSyncRowColumns).AddRow(id, now, nil, 8, nil, "kiosk", adminID, nil, nil, "connection", nil, "m", nil, nil,
			nil, false, "", "", nil, nil, false)
	}
	for want, expect := range map[string]func(m sqlmock.Sqlmock){
		"erp sync errors count failed: db": func(m sqlmock.Sqlmock) { m.ExpectQuery(countSQL).WillReturnError(errors.New("db")) },
		"erp sync errors count scan failed": func(m sqlmock.Sqlmock) {
			m.ExpectQuery(countSQL).WillReturnRows(sqlmock.NewRows([]string{"error_type", "count"}).AddRow("connection", "x"))
		},
		"erp sync errors count iteration failed: db": func(m sqlmock.Sqlmock) {
			m.ExpectQuery(countSQL).WillReturnRows(countRows().RowError(0, errors.New("db")))
		},
		"erp sync errors query failed: db": func(m sqlmock.Sqlmock) {
			m.ExpectQuery(countSQL).WillReturnRows(countRows())
			m.ExpectQuery(rowsSQL).WillReturnError(errors.New("db"))
		},
		"erp sync errors scan failed": func(m sqlmock.Sqlmock) {
			m.ExpectQuery(countSQL).WillReturnRows(countRows())
			m.ExpectQuery(rowsSQL).WillReturnRows(row("x", nil))
		},
		"invalid admin_id": func(m sqlmock.Sqlmock) {
			m.ExpectQuery(countSQL).WillReturnRows(countRows())
			m.ExpectQuery(rowsSQL).WillReturnRows(row(1, "not-a-uuid"))
		},
		"erp sync errors iteration failed: db": func(m sqlmock.Sqlmock) {
			m.ExpectQuery(countSQL).WillReturnRows(countRows())
			m.ExpectQuery(rowsSQL).WillReturnRows(row(1, nil).RowError(0, errors.New("db")))
		},
	} {
		t.Run(want, func(t *testing.T) {
			repo, mock := newERPSyncErrorRepo(t)
			expect(mock)
			_, err := repo.GetReport(provider.ERPSyncErrorFilter{From: erpSyncFrom, To: erpSyncTo, Page: 1, PageSize: 50})
			assert.ErrorContains(t, err, want)
		})
	}
}
