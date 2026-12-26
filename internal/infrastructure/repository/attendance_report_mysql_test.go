package repository

import (
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	attendanceDaySQL      = "SELECT CAST(? AS DATE) AS day, CAST(? AS DATETIME) AS late_after, CAST(? AS DATETIME) AS ends_at, "
	attendanceDaysSQL     = "(" + attendanceDaySQL + "0 AS is_today UNION ALL " + attendanceDaySQL + "1 AS is_today) d"
	attendanceVisitorsSQL = "SELECT v.id, v.name, v.surname, v.form_group, v.year_group, v.is_student, v.created_at FROM visitors v"
	attendanceRowsSQL     = "SELECT r.visitor_id, r.day, r.visits_count, r.last_status <=> 'sign_in', r.login_time, r.logout_time, r.total_minutes_inside, r.clear_minutes_inside" +
		" FROM visit_daily_report r WHERE r.day >= ? AND r.day <= ? AND r.visitor_id IN (?, ?)"
	attendanceTotalsTailSQL = " CROSS JOIN visitors v LEFT JOIN visit_daily_report r ON r.day = d.day AND r.visitor_id = v.id"
	attendanceExistedSQL    = "(v.created_at IS NULL OR v.created_at < d.ends_at)"
	attendanceCreatedSQL    = " AND (v.created_at IS NULL OR v.created_at < ?)"
	attendanceLastDayEnd    = "2026-10-26 23:00:00"
)

var (
	attendanceVisitorColumns = []string{"id", "name", "surname", "form_group", "year_group", "is_student", "created_at"}
	attendanceRowColumns     = []string{"visitor_id", "day", "visits_count", "inside", "login", "logout", "total", "clear"}
	attendanceTotalColumns   = []string{"day", "visitors", "present", "late", "total", "total_cells", "clear", "clear_cells"}
	// Friday and Monday around the end of daylight saving time in Berlin.
	attendanceDayArgs = []driver.Value{
		"2026-10-23", "2026-10-23 07:00:00", "2026-10-23 22:00:00",
		"2026-10-26", "2026-10-26 08:00:00", "2026-10-26 23:00:00",
	}
)

func attendanceTestDays(t *testing.T) []provider.SchoolDay {
	t.Helper()
	berlin, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	day := func(date int, isToday bool) provider.SchoolDay {
		return provider.SchoolDay{
			Date:      time.Date(2026, 10, date, 0, 0, 0, 0, time.UTC),
			LateAfter: time.Date(2026, 10, date, 9, 0, 0, 0, berlin),
			EndsAt:    time.Date(2026, 10, date+1, 0, 0, 0, 0, berlin),
			IsToday:   isToday,
		}
	}
	return []provider.SchoolDay{day(23, false), day(26, true)}
}

func newAttendanceRepo(t *testing.T) (*VisitDailyReport, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return &VisitDailyReport{Connection: db}, mock
}

func attendanceVisitorRows() *sqlmock.Rows {
	return sqlmock.NewRows(attendanceVisitorColumns).
		AddRow(1, "Ada", "Lovelace", "9 A", 9, true, time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)).
		AddRow(2, "Bob", nil, nil, nil, false, nil)
}

func TestGetAttendanceReport_Success(t *testing.T) {
	repo, mock := newAttendanceRepo(t)
	isStudent := true
	where := " WHERE v.deleted_at IS NULL AND v.is_student = ? AND v.surname LIKE ? ESCAPE '\\\\'" + attendanceCreatedSQL
	login := time.Date(2026, 10, 23, 6, 40, 0, 0, time.UTC)
	logout := login.Add(7 * time.Hour)
	friday := time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC)

	mock.ExpectQuery("SELECT COUNT(*) FROM visitors v"+where).WithArgs(true, "%lov%", attendanceLastDayEnd).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(12))
	mock.ExpectQuery(attendanceVisitorsSQL+where+" ORDER BY v.surname ASC, v.id LIMIT ? OFFSET ?").
		WithArgs(true, "%lov%", attendanceLastDayEnd, 5, 10).WillReturnRows(attendanceVisitorRows())
	mock.ExpectQuery(attendanceRowsSQL).WithArgs("2026-10-23", "2026-10-26", int32(1), int32(2)).
		WillReturnRows(sqlmock.NewRows(attendanceRowColumns).
			AddRow(1, friday, 2, false, login, logout, 420, 400).
			AddRow(2, friday, 0, false, nil, nil, nil, nil))
	mock.ExpectQuery(attendanceTotalsSelect + " FROM " + attendanceDaysSQL + attendanceTotalsTailSQL + where +
		" AND " + attendanceExistedSQL + " GROUP BY d.day ORDER BY d.day").
		WithArgs(append(append([]driver.Value{}, attendanceDayArgs...), true, "%lov%", attendanceLastDayEnd)...).
		// SUM returns DECIMAL, which the driver delivers as bytes.
		WillReturnRows(sqlmock.NewRows(attendanceTotalColumns).
			AddRow(friday, 12, []byte("9"), []byte("2"), []byte("3000"), 8, []byte("2800"), 9))

	report, err := repo.GetAttendanceReport(attendanceTestDays(t), provider.VisitReportFilter{
		IsStudent: &isStudent, Surname: "lov", OrderField: "surname", OrderDirection: "asc", Page: 3, PageSize: 5,
	})
	require.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())

	formGroup, yearGroup, total, clear := "9 A", 9, 420, 400
	createdAt := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	assert.Equal(t, &provider.AttendanceReport{
		Total: 12,
		Visitors: []provider.AttendanceVisitor{
			{ID: 1, Name: "Ada", Surname: "Lovelace", FormGroup: &formGroup, YearGroup: &yearGroup, IsStudent: true, CreatedAt: &createdAt},
			{ID: 2, Name: "Bob"},
		},
		Rows: []provider.AttendanceDailyRow{
			{VisitorID: 1, Date: friday, VisitsCount: 2, Login: &login, Logout: &logout, TotalMinutes: &total, ClearMinutes: &clear},
			{VisitorID: 2, Date: friday},
		},
		Days: []provider.AttendanceDayTotals{{
			Date: friday, Visitors: 12, Present: 9, Late: 2, TotalMinutes: 3000, TotalMinutesCells: 8, ClearMinutes: 2800, ClearMinutesCells: 9,
		}},
	}, report)
}

// Spelled out in full: the totals are scanned by position and the late rule
// must stay strict and use the threshold of the day.
func TestAttendanceTotalsSelect(t *testing.T) {
	inside := "(d.is_today = 1 AND r.last_status <=> 'sign_in')"
	total := "IF(" + inside + ", NULL, r.total_minutes_inside)"
	clear := "IF(" + inside + ", NULL, r.clear_minutes_inside)"
	assert.Equal(t, "SELECT d.day, COUNT(*),"+
		" COALESCE(SUM(r.visits_count > 0), 0),"+
		" COALESCE(SUM((r.visits_count > 0 AND r.login_time > d.late_after)), 0),"+
		" COALESCE(SUM("+total+"), 0), COUNT("+total+"),"+
		" COALESCE(SUM("+clear+"), 0), COUNT("+clear+")", attendanceTotalsSelect)
}

func TestGetAttendanceReport_NoVisitors(t *testing.T) {
	repo, mock := newReportRepo(t)
	mock.ExpectQuery(q("SELECT COUNT(*)")).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

	report, err := repo.GetAttendanceReport(attendanceTestDays(t), baseFilter())
	require.NoError(t, err)
	assert.Equal(t, &provider.AttendanceReport{}, report)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestGetAttendanceReport_NoSchoolDays(t *testing.T) {
	repo, mock := newReportRepo(t)
	mock.ExpectQuery(q("SELECT COUNT(*)")).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	mock.ExpectQuery(q("SELECT v.id")).WillReturnRows(attendanceVisitorRows())

	report, err := repo.GetAttendanceReport(nil, baseFilter())
	require.NoError(t, err)
	assert.Len(t, report.Visitors, 2)
	assert.NoError(t, mock.ExpectationsWereMet())
}

// Totals do not depend on the page, so they are read past the last page too.
func TestGetAttendanceReport_PagePastTheEnd(t *testing.T) {
	repo, mock := newReportRepo(t)
	mock.ExpectQuery(q("SELECT COUNT(*)")).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	mock.ExpectQuery(q("SELECT v.id")).WillReturnRows(sqlmock.NewRows(attendanceVisitorColumns))
	mock.ExpectQuery(q("SELECT d.day")).WillReturnRows(sqlmock.NewRows(attendanceTotalColumns).
		AddRow(time.Now(), 2, 1, 0, 0, 0, 0, 1))

	report, err := repo.GetAttendanceReport(attendanceTestDays(t), baseFilter())
	require.NoError(t, err)
	assert.Empty(t, report.Visitors)
	assert.Len(t, report.Days, 1)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestAttendanceVisitorWhere(t *testing.T) {
	filter := provider.VisitReportFilter{YearGroups: []int{9}}

	where, args := attendanceVisitorWhere(attendanceTestDays(t), filter)
	assert.Equal(t, " WHERE v.deleted_at IS NULL AND v.year_group IN (?)"+attendanceCreatedSQL, where)
	assert.Equal(t, []interface{}{9, attendanceLastDayEnd}, args)

	where, args = attendanceVisitorWhere(nil, filter)
	assert.Equal(t, " WHERE v.deleted_at IS NULL AND v.year_group IN (?)", where)
	assert.Equal(t, []interface{}{9}, args)
}

func TestBuildAttendanceOrder(t *testing.T) {
	days := attendanceTestDays(t)
	order := func(field, direction string, days []provider.SchoolDay) (string, string, []interface{}) {
		return buildAttendanceOrder(days, provider.VisitReportFilter{OrderField: field, OrderDirection: direction})
	}

	for field, want := range map[string]string{
		"surname": "v.surname", "name": "v.name", "form_group": "v.form_group", "year_group": "v.year_group", "": "v.surname", "bogus": "v.surname",
	} {
		join, clause, args := order(field, "desc", days)
		assert.Equal(t, " ORDER BY "+want+" DESC, v.id", clause)
		assert.Empty(t, join)
		assert.Empty(t, args)
	}

	for field, column := range map[string]string{"total_hours": "r.total_minutes_inside", "total_clear_hours": "r.clear_minutes_inside"} {
		join, clause, args := order(field, "asc", days)
		assert.Equal(t, " LEFT JOIN (SELECT r.visitor_id, SUM(IF((d.is_today = 1 AND r.last_status <=> 'sign_in'), NULL, "+column+")) AS minutes FROM "+
			attendanceDaysSQL+" JOIN visit_daily_report r ON r.day = d.day JOIN visitors v ON v.id = r.visitor_id WHERE "+
			attendanceExistedSQL+" GROUP BY r.visitor_id) h ON h.visitor_id = v.id", join)
		assert.Equal(t, " ORDER BY COALESCE(h.minutes, 0) ASC, v.id", clause)
		assert.Len(t, args, len(attendanceDayArgs))
		assert.Equal(t, strings.Count(join, "?"), len(args))
	}

	join, clause, _ := order("total_hours", "desc", nil)
	assert.Empty(t, join)
	assert.Equal(t, " ORDER BY v.surname DESC, v.id", clause)
}

func TestGetAttendanceReport_HoursOrderArguments(t *testing.T) {
	repo, mock := newReportRepo(t)
	filter := provider.VisitReportFilter{YearGroups: []int{9}, OrderField: "total_hours", OrderDirection: "desc", Page: 1, PageSize: 20}
	mock.ExpectQuery(q("SELECT COUNT(*)")).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(q("ORDER BY COALESCE(h.minutes, 0) DESC, v.id LIMIT ? OFFSET ?")).
		WithArgs(append(append([]driver.Value{}, attendanceDayArgs...), 9, attendanceLastDayEnd, 20, 0)...).
		WillReturnRows(sqlmock.NewRows(attendanceVisitorColumns))
	mock.ExpectQuery(q("SELECT d.day")).WillReturnRows(sqlmock.NewRows(attendanceTotalColumns))

	_, err := repo.GetAttendanceReport(attendanceTestDays(t), filter)
	require.NoError(t, err)
	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestGetAttendanceReport_Errors(t *testing.T) {
	boom := errors.New("boom")
	count := func(mock sqlmock.Sqlmock) {
		mock.ExpectQuery(q("SELECT COUNT(*)")).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	}
	visitors := func(mock sqlmock.Sqlmock) {
		count(mock)
		mock.ExpectQuery(q("SELECT v.id")).WillReturnRows(attendanceVisitorRows())
	}
	rows := func(mock sqlmock.Sqlmock) {
		visitors(mock)
		mock.ExpectQuery(q("SELECT r.visitor_id")).WillReturnRows(sqlmock.NewRows(attendanceRowColumns))
	}
	now := time.Now()
	visitorRow := func() *sqlmock.Rows {
		return sqlmock.NewRows(attendanceVisitorColumns).AddRow(1, "Ada", "L", nil, nil, true, nil)
	}
	dayRow := func() *sqlmock.Rows {
		return sqlmock.NewRows(attendanceRowColumns).AddRow(1, now, 0, false, nil, nil, nil, nil)
	}
	totalRow := func() *sqlmock.Rows {
		return sqlmock.NewRows(attendanceTotalColumns).AddRow(now, 1, 1, 1, 1, 1, 1, 1)
	}

	cases := []struct {
		want   string
		expect func(mock sqlmock.Sqlmock)
	}{
		{"attendance count query failed", func(m sqlmock.Sqlmock) { m.ExpectQuery(q("SELECT COUNT(*)")).WillReturnError(boom) }},
		{"attendance visitors query failed", func(m sqlmock.Sqlmock) { count(m); m.ExpectQuery(q("SELECT v.id")).WillReturnError(boom) }},
		{"attendance visitors scan failed", func(m sqlmock.Sqlmock) {
			count(m)
			m.ExpectQuery(q("SELECT v.id")).WillReturnRows(sqlmock.NewRows(attendanceVisitorColumns).AddRow("x", "Ada", "L", nil, nil, true, nil))
		}},
		{"attendance visitors iteration failed", func(m sqlmock.Sqlmock) {
			count(m)
			m.ExpectQuery(q("SELECT v.id")).WillReturnRows(visitorRow().RowError(0, boom))
		}},
		{"attendance days query failed", func(m sqlmock.Sqlmock) { visitors(m); m.ExpectQuery(q("SELECT r.visitor_id")).WillReturnError(boom) }},
		{"attendance days scan failed", func(m sqlmock.Sqlmock) {
			visitors(m)
			m.ExpectQuery(q("SELECT r.visitor_id")).WillReturnRows(sqlmock.NewRows(attendanceRowColumns).AddRow("x", now, 0, false, nil, nil, nil, nil))
		}},
		{"attendance days iteration failed", func(m sqlmock.Sqlmock) {
			visitors(m)
			m.ExpectQuery(q("SELECT r.visitor_id")).WillReturnRows(dayRow().RowError(0, boom))
		}},
		{"attendance totals query failed", func(m sqlmock.Sqlmock) { rows(m); m.ExpectQuery(q("SELECT d.day")).WillReturnError(boom) }},
		{"attendance totals scan failed", func(m sqlmock.Sqlmock) {
			rows(m)
			m.ExpectQuery(q("SELECT d.day")).WillReturnRows(sqlmock.NewRows(attendanceTotalColumns).AddRow("x", 1, 1, 1, 1, 1, 1, 1))
		}},
		{"attendance totals iteration failed", func(m sqlmock.Sqlmock) {
			rows(m)
			m.ExpectQuery(q("SELECT d.day")).WillReturnRows(totalRow().RowError(0, boom))
		}},
	}
	for _, tc := range cases {
		t.Run(tc.want, func(t *testing.T) {
			repo, mock := newReportRepo(t)
			tc.expect(mock)
			report, err := repo.GetAttendanceReport(attendanceTestDays(t), baseFilter())
			assert.ErrorContains(t, err, tc.want)
			assert.Nil(t, report)
		})
	}
}
