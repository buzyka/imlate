package provider

import (
	"time"

	"github.com/buzyka/imlate/internal/domain/entity"
)

type ERPSyncErrorFilter struct {
	// From is inclusive, To is exclusive.
	From       time.Time
	To         time.Time
	VisitorIDs []int32
	// Surname matches visitors whose surname contains this text.
	Surname        string
	Types          []entity.ERPSyncErrorType
	Sources        []entity.ERPSyncSource
	OrderField     string
	OrderDirection string
	Page           int
	PageSize       int
}

type ERPSyncErrorRow struct {
	entity.ERPSyncError
	// AdminUsername is nil when the entry has no author or the user no longer
	// exists. Soft-deleted users are included.
	AdminUsername *string
	// Visitor is nil when the visitor was deleted.
	Visitor *ERPSyncErrorVisitor
}

type ERPSyncErrorVisitor struct {
	Name      string
	Surname   string
	YearGroup *int
	FormGroup *string
	IsStudent bool
}

type ERPSyncErrorReport struct {
	Total int
	Rows  []ERPSyncErrorRow
	// TypeCounts ignores ERPSyncErrorFilter.Types, unlike Total and Rows.
	TypeCounts map[entity.ERPSyncErrorType]int
}

type ERPSyncErrorRepository interface {
	// Create saves the entry and returns its ID. The database sets the creation time.
	Create(e *entity.ERPSyncError) (int64, error)
	GetReport(filter ERPSyncErrorFilter) (*ERPSyncErrorReport, error)
}
