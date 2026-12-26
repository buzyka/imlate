package repository

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/buzyka/imlate/internal/domain/provider"
)

// Conditions shared by the page order and the totals. d is the school days
// table built by schoolDaysTable. The usecase applies the same rules to the
// cells it shows, so the numbers must stay in step.
const (
	existedOnDayCondition = "(v.created_at IS NULL OR v.created_at < d.ends_at)"
	stillInsideCondition  = "(d.is_today = 1 AND r.last_status <=> 'sign_in')"
	presentCondition      = "r.visits_count > 0"
	lateCondition         = "(r.visits_count > 0 AND r.login_time > d.late_after)"
	countedTotalMinutes   = "IF(" + stillInsideCondition + ", NULL, r.total_minutes_inside)"
	countedClearMinutes   = "IF(" + stillInsideCondition + ", NULL, r.clear_minutes_inside)"
)

const attendanceTotalsSelect = "SELECT d.day, COUNT(*)," +
	" COALESCE(SUM(" + presentCondition + "), 0)," +
	" COALESCE(SUM(" + lateCondition + "), 0)," +
	" COALESCE(SUM(" + countedTotalMinutes + "), 0), COUNT(" + countedTotalMinutes + ")," +
	" COALESCE(SUM(" + countedClearMinutes + "), 0), COUNT(" + countedClearMinutes + ")"

var attendanceSortSQL = map[string]string{
	"surname":    "v.surname",
	"name":       "v.name",
	"form_group": "v.form_group",
	"year_group": "v.year_group",
}

// attendanceHoursSortSQL needs the visitor's minutes over the school days.
var attendanceHoursSortSQL = map[string]string{
	"total_hours":       countedTotalMinutes,
	"total_clear_hours": countedClearMinutes,
}

// GetAttendanceReport implements provider.VisitDailyReportRepository.
func (r *VisitDailyReport) GetAttendanceReport(days []provider.SchoolDay, filter provider.VisitReportFilter) (*provider.AttendanceReport, error) {
	where, visitorArgs := attendanceVisitorWhere(days, filter)

	report := &provider.AttendanceReport{}
	if err := r.Connection.QueryRow("SELECT COUNT(*) FROM visitors v"+where, visitorArgs...).Scan(&report.Total); err != nil {
		return nil, fmt.Errorf("attendance count query failed: %w", err)
	}
	if report.Total == 0 {
		return report, nil
	}

	var err error
	if report.Visitors, err = r.attendanceVisitors(days, filter, where, visitorArgs); err != nil {
		return nil, err
	}
	if len(days) == 0 {
		return report, nil
	}
	if report.Rows, err = r.attendanceRows(days, report.Visitors); err != nil {
		return nil, err
	}
	if report.Days, err = r.attendanceTotals(days, where, visitorArgs); err != nil {
		return nil, err
	}
	return report, nil
}

// attendanceBatchSize bounds the placeholders of one query and the rows held in memory.
const attendanceBatchSize = 500

// EachAttendanceBatch implements provider.VisitDailyReportRepository.
func (r *VisitDailyReport) EachAttendanceBatch(days []provider.SchoolDay, filter provider.VisitReportFilter, fn func(*provider.AttendanceReport)) error {
	filter.Page, filter.PageSize = 0, 0
	where, visitorArgs := attendanceVisitorWhere(days, filter)
	visitors, err := r.attendanceVisitors(days, filter, where, visitorArgs)
	if err != nil {
		return err
	}
	for batch := range slices.Chunk(visitors, attendanceBatchSize) {
		report := &provider.AttendanceReport{Visitors: batch}
		if len(days) > 0 {
			if report.Rows, err = r.attendanceRows(days, batch); err != nil {
				return err
			}
		}
		fn(report)
	}
	return nil
}

// attendanceVisitorWhere leaves out visitors created after the last school day:
// they would only get an empty row. Without school days nobody is left out.
func attendanceVisitorWhere(days []provider.SchoolDay, filter provider.VisitReportFilter) (string, []interface{}) {
	visitorWhere, args := buildVisitorFilters(filter)
	where := " WHERE v.deleted_at IS NULL" + visitorWhere
	if len(days) > 0 {
		where += " AND (v.created_at IS NULL OR v.created_at < ?)"
		args = append(args, days[len(days)-1].EndsAt.UTC().Format(dateTimeLayout))
	}
	return where, args
}

// attendanceVisitors reads one page of visitors, or all of them when PageSize is 0.
func (r *VisitDailyReport) attendanceVisitors(days []provider.SchoolDay, filter provider.VisitReportFilter, where string, whereArgs []interface{}) ([]provider.AttendanceVisitor, error) {
	join, order, args := buildAttendanceOrder(days, filter)
	args = append(args, whereArgs...)
	limit := ""
	if filter.PageSize > 0 {
		limit = " LIMIT ? OFFSET ?"
		args = append(args, filter.PageSize, (filter.Page-1)*filter.PageSize)
	}

	rows, err := r.Connection.Query(
		"SELECT v.id, v.name, v.surname, v.form_group, v.year_group, v.is_student, v.created_at FROM visitors v"+
			join+where+order+limit,
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("attendance visitors query failed: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var visitors []provider.AttendanceVisitor
	for rows.Next() {
		var visitor provider.AttendanceVisitor
		var surname, formGroup sql.NullString
		var yearGroup sql.NullInt64
		var createdAt sql.NullTime
		if err := rows.Scan(&visitor.ID, &visitor.Name, &surname, &formGroup, &yearGroup, &visitor.IsStudent, &createdAt); err != nil {
			return nil, fmt.Errorf("attendance visitors scan failed: %w", err)
		}
		visitor.Surname = surname.String
		if formGroup.Valid {
			visitor.FormGroup = &formGroup.String
		}
		if createdAt.Valid {
			visitor.CreatedAt = &createdAt.Time
		}
		visitor.YearGroup = nullIntPtr(yearGroup)
		visitors = append(visitors, visitor)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("attendance visitors iteration failed: %w", err)
	}
	return visitors, nil
}

// buildAttendanceOrder always ends with the unique v.id, otherwise pages could
// repeat and skip visitors.
func buildAttendanceOrder(days []provider.SchoolDay, filter provider.VisitReportFilter) (join, order string, args []interface{}) {
	dir := " ASC"
	if strings.EqualFold(filter.OrderDirection, "desc") {
		dir = " DESC"
	}
	minutes, byHours := attendanceHoursSortSQL[filter.OrderField]
	if byHours && len(days) > 0 {
		table, tableArgs := schoolDaysTable(days)
		join = " LEFT JOIN (SELECT r.visitor_id, SUM(" + minutes + ") AS minutes FROM " + table +
			" JOIN visit_daily_report r ON r.day = d.day JOIN visitors v ON v.id = r.visitor_id" +
			" WHERE " + existedOnDayCondition + " GROUP BY r.visitor_id) h ON h.visitor_id = v.id"
		return join, " ORDER BY COALESCE(h.minutes, 0)" + dir + ", v.id", tableArgs
	}
	column, ok := attendanceSortSQL[filter.OrderField]
	if !ok {
		column = "v.surname"
	}
	return "", " ORDER BY " + column + dir + ", v.id", nil
}

func (r *VisitDailyReport) attendanceRows(days []provider.SchoolDay, visitors []provider.AttendanceVisitor) ([]provider.AttendanceDailyRow, error) {
	if len(visitors) == 0 {
		return nil, nil
	}
	args := []interface{}{days[0].Date.Format(dayLayout), days[len(days)-1].Date.Format(dayLayout)}
	for _, visitor := range visitors {
		args = append(args, visitor.ID)
	}
	rows, err := r.Connection.Query(
		"SELECT r.visitor_id, r.day, r.visits_count, r.last_status <=> 'sign_in', r.login_time, r.logout_time, r.total_minutes_inside, r.clear_minutes_inside"+
			" FROM visit_daily_report r WHERE r.day >= ? AND r.day <= ? AND r.visitor_id IN (?"+strings.Repeat(", ?", len(visitors)-1)+")",
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("attendance days query failed: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var result []provider.AttendanceDailyRow
	for rows.Next() {
		var row provider.AttendanceDailyRow
		var login, logout sql.NullTime
		var total, clear sql.NullInt64
		if err := rows.Scan(&row.VisitorID, &row.Date, &row.VisitsCount, &row.StillInside, &login, &logout, &total, &clear); err != nil {
			return nil, fmt.Errorf("attendance days scan failed: %w", err)
		}
		if login.Valid {
			row.Login = &login.Time
		}
		if logout.Valid {
			row.Logout = &logout.Time
		}
		row.TotalMinutes = nullIntPtr(total)
		row.ClearMinutes = nullIntPtr(clear)
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("attendance days iteration failed: %w", err)
	}
	return result, nil
}

// attendanceTotals pairs every school day with every matching visitor, so days
// without a stored row are counted as well.
func (r *VisitDailyReport) attendanceTotals(days []provider.SchoolDay, where string, whereArgs []interface{}) ([]provider.AttendanceDayTotals, error) {
	table, args := schoolDaysTable(days)
	args = append(args, whereArgs...)
	rows, err := r.Connection.Query(
		attendanceTotalsSelect+" FROM "+table+" CROSS JOIN visitors v"+
			" LEFT JOIN visit_daily_report r ON r.day = d.day AND r.visitor_id = v.id"+
			where+" AND "+existedOnDayCondition+" GROUP BY d.day ORDER BY d.day",
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("attendance totals query failed: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var result []provider.AttendanceDayTotals
	for rows.Next() {
		var day provider.AttendanceDayTotals
		if err := rows.Scan(
			&day.Date, &day.Visitors, &day.Present, &day.Late,
			&day.TotalMinutes, &day.TotalMinutesCells, &day.ClearMinutes, &day.ClearMinutesCells,
		); err != nil {
			return nil, fmt.Errorf("attendance totals scan failed: %w", err)
		}
		result = append(result, day)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("attendance totals iteration failed: %w", err)
	}
	return result, nil
}

// schoolDaysTable builds a derived table d with one row per school day.
func schoolDaysTable(days []provider.SchoolDay) (string, []interface{}) {
	selects := make([]string, len(days))
	args := make([]interface{}, 0, len(days)*3)
	for i, day := range days {
		isToday := "0"
		if day.IsToday {
			isToday = "1"
		}
		selects[i] = "SELECT CAST(? AS DATE) AS day, CAST(? AS DATETIME) AS late_after, CAST(? AS DATETIME) AS ends_at, " + isToday + " AS is_today"
		args = append(args,
			day.Date.Format(dayLayout),
			day.LateAfter.UTC().Format(dateTimeLayout),
			day.EndsAt.UTC().Format(dateTimeLayout),
		)
	}
	return "(" + strings.Join(selects, " UNION ALL ") + ") d", args
}

func nullIntPtr(value sql.NullInt64) *int {
	if !value.Valid {
		return nil
	}
	result := int(value.Int64)
	return &result
}
