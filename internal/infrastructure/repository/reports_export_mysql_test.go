package repository

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEachVisitReportRow(t *testing.T) {
	repo, mock := newAttendanceRepo(t)
	from := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	query := reportSelectColumns + " FROM visit_daily_report r JOIN visitors v ON v.id = r.visitor_id" +
		" WHERE r.day >= ? AND r.day < ? AND v.deleted_at IS NULL AND v.year_group IN (?)" +
		" AND (r.visits_count > 0 AND r.last_status = 'sign_in') ORDER BY v.surname DESC, r.day DESC, r.visitor_id"
	mock.ExpectQuery(query).WithArgs("2026-03-02", "2026-03-04", 9).WillReturnRows(sqlmock.NewRows(reportColumns).
		AddRow(from, 1, "Ada", "Lovelace", nil, nil, true, 9, "9 A", 1, "signed_in", from, nil, nil, 0).
		AddRow(from, 2, "Bob", nil, nil, nil, true, 9, nil, 1, "signed_in", from, nil, nil, 0))

	var names, surnames []string
	err := repo.EachVisitReportRow(from, from.AddDate(0, 0, 2), provider.VisitReportFilter{
		YearGroups: []int{9}, SignStatuses: []string{"signed_in"}, OrderField: "surname", OrderDirection: "desc",
		Page: 2, PageSize: 1,
	}, func(row provider.VisitReportRow) {
		names = append(names, row.Name)
		surnames = append(surnames, row.Surname)
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"Ada", "Bob"}, names)
	assert.Equal(t, []string{"Lovelace", ""}, surnames, "a missing surname is empty")
	assert.NoError(t, mock.ExpectationsWereMet())
}

// The export must list the rows in the same order as the report.
func TestEachVisitReportRow_SignStatusOrder(t *testing.T) {
	repo, mock := newAttendanceRepo(t)
	from := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	filter := provider.VisitReportFilter{OrderField: "sign_status", OrderDirection: "asc"}
	mock.ExpectQuery(reportSelectColumns+reportFromClause+
		" ORDER BY "+signStatusPriority+" ASC, v.surname, v.name, r.day ASC, r.visitor_id").
		WithArgs("2026-03-02", "2026-03-03").WillReturnRows(sqlmock.NewRows(reportColumns))

	require.NoError(t, repo.EachVisitReportRow(from, from.AddDate(0, 0, 1), filter, func(provider.VisitReportRow) {}))
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestEachAttendanceBatch(t *testing.T) {
	const total = attendanceBatchSize + 1
	repo, mock := newAttendanceRepo(t)
	visitors := sqlmock.NewRows(attendanceVisitorColumns)
	for id := 1; id <= total; id++ {
		visitors.AddRow(id, "Ada", "Lovelace", nil, nil, true, nil)
	}
	rowsQuery := func(count int) string {
		return strings.Replace(attendanceRowsSQL, "(?, ?)", "(?"+strings.Repeat(", ?", count-1)+")", 1)
	}
	friday := time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC)
	mock.ExpectQuery(attendanceVisitorsSQL+" WHERE v.deleted_at IS NULL AND v.is_student = ?"+attendanceCreatedSQL+" ORDER BY v.surname ASC, v.id").
		WithArgs(true, attendanceLastDayEnd).WillReturnRows(visitors)
	mock.ExpectQuery(rowsQuery(attendanceBatchSize)).
		WillReturnRows(sqlmock.NewRows(attendanceRowColumns).AddRow(1, friday, 0, false, nil, nil, nil, nil))
	mock.ExpectQuery(rowsQuery(1)).WithArgs("2026-10-23", "2026-10-26", int32(total)).
		WillReturnRows(sqlmock.NewRows(attendanceRowColumns).AddRow(total, friday, 0, false, nil, nil, nil, nil))

	isStudent := true
	var ids []int32
	var rows []int32
	err := repo.EachAttendanceBatch(attendanceTestDays(t), provider.VisitReportFilter{
		IsStudent: &isStudent, OrderField: "surname", OrderDirection: "asc", Page: 3, PageSize: 20,
	}, func(report *provider.AttendanceReport) {
		for _, visitor := range report.Visitors {
			ids = append(ids, visitor.ID)
		}
		for _, row := range report.Rows {
			rows = append(rows, row.VisitorID)
		}
	})
	require.NoError(t, err)
	require.Len(t, ids, total)
	assert.Equal(t, int32(1), ids[0])
	assert.Equal(t, int32(total), ids[total-1])
	assert.Equal(t, []int32{1, total}, rows)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestEachAttendanceBatch_NoSchoolDays(t *testing.T) {
	repo, mock := newReportRepo(t)
	mock.ExpectQuery(q("SELECT v.id")).WillReturnRows(attendanceVisitorRows())

	calls := 0
	err := repo.EachAttendanceBatch(nil, baseFilter(), func(report *provider.AttendanceReport) {
		calls++
		assert.Len(t, report.Visitors, 2)
		assert.Empty(t, report.Rows)
	})
	require.NoError(t, err)
	assert.Equal(t, 1, calls)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestEachAttendanceBatch_Errors(t *testing.T) {
	fail := func(*provider.AttendanceReport) { t.Error("unexpected batch") }

	repo, mock := newReportRepo(t)
	mock.ExpectQuery(q("SELECT v.id")).WillReturnError(errors.New("boom"))
	assert.ErrorContains(t, repo.EachAttendanceBatch(attendanceTestDays(t), baseFilter(), fail), "attendance visitors query failed")

	repo, mock = newReportRepo(t)
	mock.ExpectQuery(q("SELECT v.id")).WillReturnRows(attendanceVisitorRows())
	mock.ExpectQuery(q("SELECT r.visitor_id")).WillReturnError(errors.New("boom"))
	assert.ErrorContains(t, repo.EachAttendanceBatch(attendanceTestDays(t), baseFilter(), fail), "attendance days query failed")
}
