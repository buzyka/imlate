package provider

import "time"

// SchoolDay is one day of the attendance report. Sign-in times and visitor
// creation times are stored in UTC, so the boundaries of the day are exact
// moments computed separately for each day: their UTC time of day changes with
// daylight saving time.
type SchoolDay struct {
	// Date is the calendar date; only year, month and day matter.
	Date time.Time
	// LateAfter is the moment after which the first sign-in is late.
	LateAfter time.Time
	// EndsAt is the start of the next day. A visitor created at or after it
	// did not exist on this day.
	EndsAt  time.Time
	IsToday bool
}

type AttendanceVisitor struct {
	ID        int32
	Name      string
	Surname   string
	FormGroup *string
	YearGroup *int
	IsStudent bool
	// CreatedAt is nil when the creation date is unknown.
	CreatedAt *time.Time
}

// AttendanceDailyRow is a stored visitor/day row.
type AttendanceDailyRow struct {
	VisitorID    int32
	Date         time.Time
	VisitsCount  int
	StillInside  bool
	Login        *time.Time
	Logout       *time.Time
	TotalMinutes *int
	ClearMinutes *int
}

// AttendanceDayTotals aggregates one school day over all matching visitors.
// Minutes of visitors who are still inside today are not included.
type AttendanceDayTotals struct {
	Date time.Time
	// Visitors is the number of visitors who already existed on this day.
	Visitors          int
	Present           int
	Late              int
	TotalMinutes      int
	TotalMinutesCells int
	ClearMinutes      int
	ClearMinutesCells int
}

type AttendanceReport struct {
	Total    int
	Visitors []AttendanceVisitor
	Rows     []AttendanceDailyRow
	Days     []AttendanceDayTotals
}
