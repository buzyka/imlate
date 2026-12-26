package provider

import "time"

// VisitDailyReportRepository manages the pre-aggregated per-visitor/per-day
// visit report table. Rows are created lazily on the day's first tracking event
// or the first read of today's report, whichever comes first, kept up to date
// by a background worker, and finalized once per day by a cron job.
// GetVisitReport reads the report directly from this table.
type VisitDailyReportRepository interface {
	// EnsureDayRows creates empty rows for all active visitors for the given
	// day if the day has no rows yet (lazy initialization).
	EnsureDayRows(day time.Time) error
	// EnsureVisitorDayRow creates an empty row for a visitor added after the
	// day was initialized. It does nothing when the day has no rows yet, so
	// that EnsureDayRows still sees an uninitialized day and fills it in full.
	EnsureVisitorDayRow(visitorID int32, day time.Time) error
	// RecalculateVisitorDay recomputes a single visitor/day row from track
	// events and upserts it.
	RecalculateVisitorDay(visitorID int32, day time.Time) error
	// FinalizeDay recomputes all rows for the day and marks them finalized.
	FinalizeDay(day time.Time) error
	// PendingDaysBefore returns days in [since, before) that have track events
	// but no finalized report rows yet, ordered ascending.
	PendingDaysBefore(since, before time.Time) ([]time.Time, error)
	// GetVisitReport reads the paginated report from the aggregated table.
	GetVisitReport(from, to time.Time, filter VisitReportFilter) (*VisitReportResult, error)
	// GetAttendanceReport reads one page of visitors with their rows for the
	// given school days, plus totals per day over all visitors matching the
	// filter. days must be ordered ascending. Visitors created after the last
	// day are left out. SignStatuses is ignored.
	GetAttendanceReport(days []SchoolDay, filter VisitReportFilter) (*AttendanceReport, error)
	// EachVisitReportRow calls fn for every row of the visit report, in order
	// and without pagination. All rows come from one query, so they are a
	// consistent snapshot. Page and PageSize are ignored.
	EachVisitReportRow(from, to time.Time, filter VisitReportFilter, fn func(VisitReportRow)) error
	// EachAttendanceBatch calls fn for consecutive groups of all visitors
	// matching the filter, in order. The visitors are chosen like in
	// GetAttendanceReport and read once, so nobody is repeated or skipped.
	// Only Visitors and Rows of the report are set. Page, PageSize and
	// SignStatuses are ignored.
	EachAttendanceBatch(days []SchoolDay, filter VisitReportFilter, fn func(*AttendanceReport)) error
}
