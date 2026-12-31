package adminapi

import (
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/buzyka/imlate/internal/infrastructure/util"
)

const (
	defaultAttendancePageSize = 20
	maxAttendancePageSize     = 200
	maxReportRangeDays        = 45
)

const (
	attendanceCompleted = "completed"
	attendanceLate      = "late"
	attendanceSignedIn  = "signed_in"
	attendanceAbsent    = "absent"
)

var allowedAttendanceSortFields = map[string]bool{
	"surname":           true,
	"name":              true,
	"form_group":        true,
	"year_group":        true,
	"total_hours":       true,
	"total_clear_hours": true,
}

type PostReportsAttendanceRequest struct {
	// From and To are inclusive dates (YYYY-MM-DD). The range must not exceed 45 days.
	From string `json:"from" example:"2026-08-31"`
	To   string `json:"to" example:"2026-09-06"`
	// Page is the 1-based page number. Values of 0 or less fall back to 1; must not exceed 1000000.
	Page int `json:"page" maximum:"1000000"`
	// Limit is the number of visitors per page. Defaults to 20 when omitted or 0 or less; must not exceed 200.
	Limit   int                           `json:"limit" maximum:"200"`
	Filters *PostReportsAttendanceFilters `json:"filters"`
	Order   *PostReportsAttendanceOrder   `json:"order"`
}

type PostReportsAttendanceFilters struct {
	IsStudent *bool `json:"is_student"`
	YearGroup []int `json:"year_group"`
	// FormGroup filters by class (e.g. "2 B"). Values are trimmed; blank values are ignored.
	FormGroup []string `json:"form_group"`
	// Surname filters by a case-insensitive part of the surname. Must not exceed 64 characters.
	Surname string `json:"surname" maxLength:"64"`
}

type PostReportsAttendanceOrder struct {
	// Field defaults to surname.
	Field string `json:"field" enums:"surname,name,form_group,year_group,total_hours,total_clear_hours"`
	// Direction defaults to asc.
	Direction string `json:"direction" enums:"asc,desc"`
}

type PostReportsAttendanceResponse struct {
	Page  int `json:"page"`
	Limit int `json:"limit"`
	// Total is the number of visitors matching the filters, without those created after the last school day.
	Total       int `json:"total"`
	TotalPages  int `json:"total_pages"`
	DaysCovered int `json:"days_covered"`
	// SchoolDays lists the weekdays of the range up to and including today.
	SchoolDays []string        `json:"school_days"`
	Data       []AttendanceRow `json:"data"`
	// PerDay and Summary cover all visitors matching the filters, not only this page.
	PerDay  []AttendancePerDay `json:"per_day"`
	Summary AttendanceSummary  `json:"summary"`
}

type AttendanceRow struct {
	VisitorID int     `json:"visitor_id"`
	Name      string  `json:"name"`
	Surname   string  `json:"surname"`
	FormGroup *string `json:"form_group"`
	YearGroup *int    `json:"year_group"`
	IsStudent bool    `json:"is_student"`
	// TotalHours and TotalClearHours are summed in minutes and rounded once, so they can differ
	// slightly from the sum of the rounded daily values.
	TotalHours      float64 `json:"total_hours"`
	TotalClearHours float64 `json:"total_clear_hours"`
	// Days has one entry per school day, without the days before the visitor was created.
	Days []AttendanceDay `json:"days"`
}

// AttendanceDay is one cell of the attendance matrix.
type AttendanceDay struct {
	Date string `json:"date" example:"2026-08-31"`
	// State is signed_in only for today: on time and still inside. An absent day has only date and state;
	// the other fields are left out.
	State string `json:"state" enums:"completed,late,signed_in,absent"`
	// CheckIn is the first sign-in as HH:MM in the application timezone.
	CheckIn *string `json:"check_in" example:"08:41"`
	// CheckOut is the last sign-out as HH:MM in the application timezone. Null when the last scan was a sign-in.
	CheckOut *string `json:"check_out" example:"16:07"`
	// Hours is the time from the first to the last scan. Null after a single scan and while still inside today.
	Hours *float64 `json:"hours" example:"7.4"`
	// ClearHours is the time inside without the breaks. Null while still inside today.
	ClearHours *float64 `json:"clear_hours" example:"5.4"`
}

// MarshalJSON leaves the empty details out of an absent day.
func (d AttendanceDay) MarshalJSON() ([]byte, error) {
	if d.State == attendanceAbsent {
		return json.Marshal(struct {
			Date  string `json:"date"`
			State string `json:"state"`
		}{d.Date, d.State})
	}
	type plain AttendanceDay
	return json.Marshal(plain(d))
}

type AttendancePerDay struct {
	Date    string `json:"date" example:"2026-08-31"`
	Present int    `json:"present"`
}

type AttendanceSummary struct {
	AvgHoursPerDay      float64 `json:"avg_hours_per_day"`
	AvgClearHoursPerDay float64 `json:"avg_clear_hours_per_day"`
	LateArrivals        int     `json:"late_arrivals"`
	Absences            int     `json:"absences"`
}

func (a *AdminAPI) GetPostReportsAttendance(req *PostReportsAttendanceRequest) (*PostReportsAttendanceResponse, error) {
	from, to, err := parseReportRange(req.From, req.To)
	if err != nil {
		return nil, err
	}
	filter, err := buildAttendanceFilter(req)
	if err != nil {
		return nil, err
	}
	days, err := a.attendanceDays(from, to)
	if err != nil {
		return nil, err
	}

	report, err := a.VisitDailyReportRepo.GetAttendanceReport(days, filter)
	if err != nil {
		return nil, fmt.Errorf("failed to get attendance report: %w", err)
	}

	resp := &PostReportsAttendanceResponse{
		Page:        filter.Page,
		Limit:       filter.PageSize,
		Total:       report.Total,
		TotalPages:  int(math.Ceil(float64(report.Total) / float64(filter.PageSize))),
		DaysCovered: len(days),
		SchoolDays:  make([]string, len(days)),
		Data:        buildAttendanceRows(days, report),
	}
	for i, day := range days {
		resp.SchoolDays[i] = day.Date.Format(time.DateOnly)
	}
	resp.PerDay, resp.Summary = summarizeAttendance(days, report.Days)
	return resp, nil
}

// attendanceDays returns the school days of the range with the current late threshold.
func (a *AdminAPI) attendanceDays(from, to time.Time) ([]provider.SchoolDay, error) {
	lateAfter, err := a.LateAfter()
	if err != nil {
		return nil, err
	}
	now := util.Now()
	dates := schoolDays(from, to, now)
	days := make([]provider.SchoolDay, len(dates))
	for i, date := range dates {
		days[i] = newSchoolDay(date, lateAfter, now)
	}
	return days, nil
}

// parseReportRange parses an inclusive date range, puts it in order and limits its length.
func parseReportRange(fromStr, toStr string) (from, to time.Time, err error) {
	return parseLimitedRange(fromStr, toStr, maxReportRangeDays)
}

// parseLimitedRange parses two inclusive days in any order, at most maxDays in total.
func parseLimitedRange(fromStr, toStr string, maxDays int) (from, to time.Time, err error) {
	if from, err = time.Parse(time.DateOnly, fromStr); err != nil {
		return from, to, fmt.Errorf("%w: invalid 'from' date", ErrInvalidRequestFormat)
	}
	if to, err = time.Parse(time.DateOnly, toStr); err != nil {
		return from, to, fmt.Errorf("%w: invalid 'to' date", ErrInvalidRequestFormat)
	}
	if to.Before(from) {
		from, to = to, from
	}
	if !to.Before(from.AddDate(0, 0, maxDays)) {
		return from, to, fmt.Errorf("%w: the date range must not exceed %d days", ErrInvalidRequestFormat, maxDays)
	}
	return from, to, nil
}

func buildAttendanceFilter(req *PostReportsAttendanceRequest) (provider.VisitReportFilter, error) {
	filter := provider.VisitReportFilter{
		Page:           req.Page,
		PageSize:       req.Limit,
		OrderField:     "surname",
		OrderDirection: "asc",
	}
	if filter.Page <= 0 {
		filter.Page = 1
	}
	if filter.Page > MaxReportsVisitsPage {
		return filter, fmt.Errorf("%w: 'page' must not exceed %d", ErrInvalidRequestFormat, MaxReportsVisitsPage)
	}
	if filter.PageSize <= 0 {
		filter.PageSize = defaultAttendancePageSize
	}
	if filter.PageSize > maxAttendancePageSize {
		return filter, fmt.Errorf("%w: 'limit' must not exceed %d", ErrInvalidRequestFormat, maxAttendancePageSize)
	}

	if req.Filters != nil {
		surname, err := normalizeSurnameFilter(req.Filters.Surname)
		if err != nil {
			return filter, err
		}
		filter.Surname = surname
		filter.IsStudent = req.Filters.IsStudent
		filter.YearGroups = req.Filters.YearGroup
		filter.FormGroups = normalizeFormGroupFilter(req.Filters.FormGroup)
	}

	if req.Order != nil {
		if req.Order.Field != "" {
			filter.OrderField = req.Order.Field
		}
		if req.Order.Direction != "" {
			filter.OrderDirection = req.Order.Direction
		}
	}
	if !allowedAttendanceSortFields[filter.OrderField] {
		return filter, fmt.Errorf("%w: unsupported sort field '%s'", ErrInvalidRequestFormat, filter.OrderField)
	}
	if !allowedSortDirections[filter.OrderDirection] {
		return filter, fmt.Errorf("%w: unsupported sort direction '%s', must be 'asc' or 'desc'", ErrInvalidRequestFormat, filter.OrderDirection)
	}
	return filter, nil
}

// schoolDays returns the weekdays of the inclusive range that have already come;
// today counts. There is no holiday calendar, so holidays are school days too.
func schoolDays(from, to, now time.Time) []time.Time {
	today := now.Format(time.DateOnly)
	var days []time.Time
	for day := from; !day.After(to) && day.Format(time.DateOnly) <= today; day = day.AddDate(0, 0, 1) {
		if day.Weekday() != time.Saturday && day.Weekday() != time.Sunday {
			days = append(days, day)
		}
	}
	return days
}

// newSchoolDay computes the boundaries of the day in the timezone of now. They
// are computed per day because the UTC offset changes with daylight saving time.
func newSchoolDay(date time.Time, lateAfter time.Duration, now time.Time) provider.SchoolDay {
	year, month, day := date.Date()
	hour, minute := int(lateAfter/time.Hour), int(lateAfter%time.Hour/time.Minute)
	return provider.SchoolDay{
		Date:      date,
		LateAfter: time.Date(year, month, day, hour, minute, 0, 0, now.Location()),
		EndsAt:    time.Date(year, month, day+1, 0, 0, 0, 0, now.Location()),
		IsToday:   date.Format(time.DateOnly) == now.Format(time.DateOnly),
	}
}

type attendanceKey struct {
	visitorID int32
	date      string
}

func buildAttendanceRows(days []provider.SchoolDay, report *provider.AttendanceReport) []AttendanceRow {
	stored := make(map[attendanceKey]*provider.AttendanceDailyRow, len(report.Rows))
	for i := range report.Rows {
		row := &report.Rows[i]
		stored[attendanceKey{row.VisitorID, row.Date.Format(time.DateOnly)}] = row
	}

	result := make([]AttendanceRow, 0, len(report.Visitors))
	for _, visitor := range report.Visitors {
		cells := make([]AttendanceDay, 0, len(days))
		totalMinutes, clearMinutes := 0, 0
		for _, day := range days {
			if visitor.CreatedAt != nil && !visitor.CreatedAt.Before(day.EndsAt) {
				continue
			}
			row := stored[attendanceKey{visitor.ID, day.Date.Format(time.DateOnly)}]
			cell := cellState(day, row)
			cells = append(cells, cell)
			if cell.Hours != nil {
				totalMinutes += *row.TotalMinutes
			}
			if cell.ClearHours != nil {
				clearMinutes += *row.ClearMinutes
			}
		}
		result = append(result, AttendanceRow{
			VisitorID:       int(visitor.ID),
			Name:            visitor.Name,
			Surname:         visitor.Surname,
			FormGroup:       visitor.FormGroup,
			YearGroup:       visitor.YearGroup,
			IsStudent:       visitor.IsStudent,
			TotalHours:      roundHours(float64(totalMinutes)),
			TotalClearHours: roundHours(float64(clearMinutes)),
			Days:            cells,
		})
	}
	return result
}

// cellState turns a stored row (nil when there is none) into a matrix cell.
func cellState(day provider.SchoolDay, row *provider.AttendanceDailyRow) AttendanceDay {
	cell := AttendanceDay{Date: day.Date.Format(time.DateOnly), State: attendanceAbsent}
	if row == nil || row.VisitsCount == 0 {
		return cell
	}

	stillInside := day.IsToday && row.StillInside
	switch {
	case row.Login != nil && row.Login.After(day.LateAfter):
		cell.State = attendanceLate
	case stillInside:
		cell.State = attendanceSignedIn
	default:
		cell.State = attendanceCompleted
	}

	cell.CheckIn = clockTime(row.Login)
	if !row.StillInside {
		cell.CheckOut = clockTime(row.Logout)
	}
	if !stillInside {
		cell.Hours = minutesToHours(row.TotalMinutes)
		cell.ClearHours = minutesToHours(row.ClearMinutes)
	}
	return cell
}

func summarizeAttendance(days []provider.SchoolDay, totals []provider.AttendanceDayTotals) ([]AttendancePerDay, AttendanceSummary) {
	present := make(map[string]int, len(totals))
	summary := AttendanceSummary{}
	var totalMinutes, totalCells, clearMinutes, clearCells int
	for _, day := range totals {
		present[day.Date.Format(time.DateOnly)] = day.Present
		summary.LateArrivals += day.Late
		summary.Absences += day.Visitors - day.Present
		totalMinutes += day.TotalMinutes
		totalCells += day.TotalMinutesCells
		clearMinutes += day.ClearMinutes
		clearCells += day.ClearMinutesCells
	}
	if totalCells > 0 {
		summary.AvgHoursPerDay = roundHours(float64(totalMinutes) / float64(totalCells))
	}
	if clearCells > 0 {
		summary.AvgClearHoursPerDay = roundHours(float64(clearMinutes) / float64(clearCells))
	}

	perDay := make([]AttendancePerDay, len(days))
	for i, day := range days {
		date := day.Date.Format(time.DateOnly)
		perDay[i] = AttendancePerDay{Date: date, Present: present[date]}
	}
	return perDay, summary
}

func clockTime(t *time.Time) *string {
	if t == nil {
		return nil
	}
	clock := util.InAppLocal(*t).Format("15:04")
	return &clock
}

func minutesToHours(minutes *int) *float64 {
	if minutes == nil {
		return nil
	}
	hours := roundHours(float64(*minutes))
	return &hours
}

// roundHours converts minutes to hours with one decimal.
func roundHours(minutes float64) float64 {
	return math.Round(minutes/6) / 10
}
