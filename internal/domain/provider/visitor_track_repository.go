package provider

import (
	"time"

	"github.com/buzyka/imlate/internal/domain/entity"
)

type VisitReportFilter struct {
	IsStudent  *bool
	YearGroups []int
	FormGroups []string
	// Surname matches visitors whose surname contains this text.
	Surname        string
	SignStatuses   []string
	OrderField     string
	OrderDirection string
	Page           int
	PageSize       int
}

type VisitReportRow struct {
	VisitDate   time.Time
	VisitorID   int32
	Name        string
	Surname     string
	Email       string
	Image       string
	IsStudent   bool
	YearGroup   *int
	FormGroup   *string
	VisitsCount int
	SignStatus  string
	SignedIn    *time.Time
	// SignedOut is the last scan of the day, even while the visitor is still inside.
	SignedOut       *time.Time
	DurationMinutes *int
	// ClearMinutesInside is the net time spent inside for the day, excluding
	// intervals when the visitor was signed out. NULL when there were no events.
	ClearMinutesInside *int
}

// VisitReportStatusCounts holds the number of report rows per sign status.
type VisitReportStatusCounts struct {
	SignedIn  int `json:"signed_in"`
	SignedOut int `json:"signed_out"`
	NotSigned int `json:"not_signed"`
}

type VisitReportResult struct {
	Total int
	Rows  []VisitReportRow
	// StatusCounts covers the whole date range and every visitor filter, but
	// ignores VisitReportFilter.SignStatuses, unlike Total and Rows.
	StatusCounts VisitReportStatusCounts
}

// VisitorDayTrack is one track with what is needed to tell where it came from.
type VisitorDayTrack struct {
	ID        int64
	CreatedAt time.Time
	HasKey    bool
	// HasAuthorID is true when the track refers to a user, even if that user no longer exists.
	HasAuthorID bool
	Description string
	// Author is nil when the track has no author or the user no longer exists. Soft-deleted users are included.
	Author *TrackAuthor
}

// TrackAuthor is the user who recorded a track: a terminal or an admin.
type TrackAuthor struct {
	Role     entity.UserRole
	Name     string
	Surname  string
	Username string
}

type VisitorTrackRepository interface {
	Store(vt *entity.VisitTrack) (*entity.VisitTrack, error)
	GetById(id int64) (*entity.VisitTrack, error)
	CountEventsByVisitorIdSince(visitorId int32, date time.Time) (int, error)
	// FindVisitorDayTracks lists the tracks of the visitor on the day, oldest
	// first. The day has the same limits as in visit_daily_report.
	FindVisitorDayTracks(visitorID int32, day time.Time) ([]VisitorDayTrack, error)
}
