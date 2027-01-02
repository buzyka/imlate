package adminapi

import (
	"fmt"
	"time"

	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/buzyka/imlate/internal/infrastructure/util"
	"github.com/google/uuid"
)

const (
	defaultERPSyncErrorsPageSize = 50
	maxERPSyncErrorsPageSize     = 500
	maxERPSyncErrorsDays         = 92
)

var allowedERPSyncErrorsSortFields = map[string]bool{
	"created_at": true,
	"surname":    true,
	"error_type": true,
}

type PostReportsERPSyncErrorsRequest struct {
	// From and To are days in the application timezone, both inclusive. The range must not exceed 92 days.
	From    string                          `json:"from" example:"2026-12-01"`
	To      string                          `json:"to" example:"2026-12-31"`
	Filters *PostReportsERPSyncErrorsFilter `json:"filters"`
	Order   *PostReportsERPSyncErrorsOrder  `json:"order"`
	// Page is the 1-based page number. Defaults to 1.
	Page *int `json:"page" minimum:"1" maximum:"1000000" default:"1"`
	// Limit is the page size. Defaults to 50.
	Limit *int `json:"limit" minimum:"1" maximum:"500" default:"50"`
}

type PostReportsERPSyncErrorsFilter struct {
	VisitorID []int32 `json:"visitor_id"`
	// Surname filters by a case-insensitive part of the surname. Deleted visitors are not found by surname.
	Surname   string                    `json:"surname" maxLength:"64"`
	ErrorType []entity.ERPSyncErrorType `json:"error_type" swaggertype:"array,string" enums:"client_init,connection,periods_unavailable,status_unavailable,no_registration_period,student_schedule_not_found,rejected,partial,internal"`
	Source    []entity.ERPSyncSource    `json:"source" swaggertype:"array,string" enums:"kiosk,manual"`
}

type PostReportsERPSyncErrorsOrder struct {
	// Field defaults to created_at.
	Field string `json:"field" enums:"created_at,surname,error_type"`
	// Direction defaults to desc.
	Direction string `json:"direction" enums:"asc,desc"`
}

type PostReportsERPSyncErrorsResponse struct {
	Data []ERPSyncErrorItem `json:"data"`
	// Total is the number of entries matching all filters, including error_type.
	Total int `json:"total"`
	Page  int `json:"page"`
	Limit int `json:"limit"`
	// ErrorTypeCounts covers the entries matching the other filters. It does not depend on the error_type
	// filter. Types without entries are left out.
	ErrorTypeCounts map[string]int `json:"error_type_counts"`
}

// ERPSyncErrorItem is a scan that was saved but not (fully) sent to iSAMS. Times
// are in the application timezone.
type ERPSyncErrorItem struct {
	ID        int64      `json:"id"`
	CreatedAt time.Time  `json:"created_at"`
	TrackID   *int64     `json:"track_id"`
	TrackTime *time.Time `json:"track_time"`
	SignedIn  *bool      `json:"signed_in"`
	Source    string     `json:"source" enums:"kiosk,manual"`
	// Admin is the admin or the terminal that recorded the scan, null when unknown.
	Admin *ERPSyncErrorAdmin `json:"admin"`
	// VisitorID is present also when the visitor was deleted.
	VisitorID int32 `json:"visitor_id"`
	// Visitor is null when the visitor was deleted.
	Visitor     *ERPSyncErrorVisitor `json:"visitor"`
	ErpSchoolID *string              `json:"erp_school_id"`
	ErrorType   string               `json:"error_type" enums:"client_init,connection,periods_unavailable,status_unavailable,no_registration_period,student_schedule_not_found,rejected,partial,internal"`
	// PeriodID is the iSAMS registration period that failed, null when no period was involved.
	PeriodID *int32 `json:"period_id"`
	Message  string `json:"message"`
	// ErpStatusCode and ErpResponse are the HTTP answer of iSAMS (max 16 KB), null when there was none.
	ErpStatusCode *int    `json:"erp_status_code"`
	ErpResponse   *string `json:"erp_response"`
}

type ERPSyncErrorAdmin struct {
	ID       uuid.UUID `json:"id" swaggertype:"string" format:"uuid"`
	Username *string   `json:"username"`
}

type ERPSyncErrorVisitor struct {
	ID        int32   `json:"id"`
	Name      string  `json:"name"`
	Surname   string  `json:"surname"`
	YearGroup *int    `json:"year_group"`
	FormGroup *string `json:"form_group"`
	IsStudent bool    `json:"is_student"`
}

// GetPostReportsERPSyncErrors returns one page of the ERP sync error log.
func (a *AdminAPI) GetPostReportsERPSyncErrors(req *PostReportsERPSyncErrorsRequest) (*PostReportsERPSyncErrorsResponse, error) {
	filter, err := buildERPSyncErrorsFilter(req)
	if err != nil {
		return nil, err
	}

	report, err := a.ERPSyncErrorRepo.GetReport(filter)
	if err != nil {
		return nil, fmt.Errorf("failed to get erp sync errors: %w", err)
	}

	resp := &PostReportsERPSyncErrorsResponse{
		Data:            make([]ERPSyncErrorItem, 0, len(report.Rows)),
		Total:           report.Total,
		Page:            filter.Page,
		Limit:           filter.PageSize,
		ErrorTypeCounts: make(map[string]int, len(report.TypeCounts)),
	}
	for errorType, count := range report.TypeCounts {
		resp.ErrorTypeCounts[string(errorType)] = count
	}
	for i := range report.Rows {
		resp.Data = append(resp.Data, newERPSyncErrorItem(&report.Rows[i]))
	}
	return resp, nil
}

func buildERPSyncErrorsFilter(req *PostReportsERPSyncErrorsRequest) (provider.ERPSyncErrorFilter, error) {
	filter := provider.ERPSyncErrorFilter{
		OrderField:     "created_at",
		OrderDirection: "desc",
		Page:           1,
		PageSize:       defaultERPSyncErrorsPageSize,
	}

	from, to, err := parseLimitedRange(req.From, req.To, maxERPSyncErrorsDays)
	if err != nil {
		return filter, err
	}
	filter.From = startOfAppDay(from)
	filter.To = startOfAppDay(to.AddDate(0, 0, 1))

	if req.Page != nil {
		filter.Page = *req.Page
	}
	if filter.Page < 1 || filter.Page > MaxReportsVisitsPage {
		return filter, fmt.Errorf("%w: 'page' must be between 1 and %d", ErrInvalidRequestFormat, MaxReportsVisitsPage)
	}
	if req.Limit != nil {
		filter.PageSize = *req.Limit
	}
	if filter.PageSize < 1 || filter.PageSize > maxERPSyncErrorsPageSize {
		return filter, fmt.Errorf("%w: 'limit' must be between 1 and %d", ErrInvalidRequestFormat, maxERPSyncErrorsPageSize)
	}

	if req.Filters != nil {
		for _, errorType := range req.Filters.ErrorType {
			if !entity.ERPSyncErrorTypes[errorType] {
				return filter, fmt.Errorf("%w: unknown 'error_type' value '%s'", ErrInvalidRequestFormat, errorType)
			}
		}
		for _, source := range req.Filters.Source {
			if !entity.ERPSyncSources[source] {
				return filter, fmt.Errorf("%w: unknown 'source' value '%s'", ErrInvalidRequestFormat, source)
			}
		}
		surname, err := normalizeSurnameFilter(req.Filters.Surname)
		if err != nil {
			return filter, err
		}
		filter.VisitorIDs = req.Filters.VisitorID
		filter.Surname = surname
		filter.Types = req.Filters.ErrorType
		filter.Sources = req.Filters.Source
	}

	if req.Order != nil {
		if req.Order.Field != "" {
			filter.OrderField = req.Order.Field
		}
		if req.Order.Direction != "" {
			filter.OrderDirection = req.Order.Direction
		}
	}
	if !allowedERPSyncErrorsSortFields[filter.OrderField] {
		return filter, fmt.Errorf("%w: unsupported sort field '%s'", ErrInvalidRequestFormat, filter.OrderField)
	}
	if !allowedSortDirections[filter.OrderDirection] {
		return filter, fmt.Errorf("%w: unsupported sort direction '%s', must be 'asc' or 'desc'", ErrInvalidRequestFormat, filter.OrderDirection)
	}
	return filter, nil
}

// startOfAppDay is the moment the calendar day begins in the application timezone.
func startOfAppDay(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, util.InAppLocal(day).Location())
}

func newERPSyncErrorItem(row *provider.ERPSyncErrorRow) ERPSyncErrorItem {
	item := ERPSyncErrorItem{
		ID:            row.ID,
		CreatedAt:     util.InAppLocal(row.CreatedAt),
		TrackID:       row.TrackID,
		SignedIn:      row.SignedIn,
		Source:        string(row.Source),
		VisitorID:     row.VisitorID,
		ErpSchoolID:   row.ErpSchoolID,
		ErrorType:     string(row.Type),
		PeriodID:      row.PeriodID,
		Message:       row.Message,
		ErpStatusCode: row.StatusCode,
		ErpResponse:   row.Response,
	}
	if row.TrackTime != nil {
		trackTime := util.InAppLocal(*row.TrackTime)
		item.TrackTime = &trackTime
	}
	if row.AdminID != nil {
		item.Admin = &ERPSyncErrorAdmin{ID: *row.AdminID, Username: row.AdminUsername}
	}
	if row.Visitor != nil {
		item.Visitor = &ERPSyncErrorVisitor{
			ID:        row.VisitorID,
			Name:      row.Visitor.Name,
			Surname:   row.Visitor.Surname,
			YearGroup: row.Visitor.YearGroup,
			FormGroup: row.Visitor.FormGroup,
			IsStudent: row.Visitor.IsStudent,
		}
	}
	return item
}
