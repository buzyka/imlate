package adminapi

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/provider"
)

const maxSurnameFilterLength = 64

// computedFields are always included in the response regardless of the fields parameter.
var computedFields = map[string]bool{
	"visit_date":           true,
	"sign_status":          true,
	"visits_count":         true,
	"signed_in":            true,
	"signed_out":           true,
	"last_scan_at":         true,
	"duration_minutes":     true,
	"clear_minutes_inside": true,
}

// AllowedVisitReportFields is the set of all fields valid in the fields parameter.
// Computed fields (in computedFields) are always returned; passing them here is allowed but redundant.
var AllowedVisitReportFields = map[string]bool{
	// optional — controlled by the fields parameter
	"visitor_id": true,
	"name":       true,
	"surname":    true,
	"is_student": true,
	"year_group": true,
	"form_group": true,
	"email":      true,
	"image":      true,
	// computed — always returned; listed here so they don't trigger unknown-field errors
	"visit_date":           true,
	"sign_status":          true,
	"visits_count":         true,
	"signed_in":            true,
	"signed_out":           true,
	"last_scan_at":         true,
	"duration_minutes":     true,
	"clear_minutes_inside": true,
}

var allowedSortFields = map[string]bool{
	"sign_status":  true,
	"year_group":   true,
	"form_group":   true,
	"name":         true,
	"surname":      true,
	"visit_date":   true,
	"visits_count": true,
}

var allowedSortDirections = map[string]bool{
	"asc":  true,
	"desc": true,
}

type PostReportsVisitsRequest struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Page is the 1-based page number. Values of 0 or less fall back to 1; must not exceed 1000000.
	Page int `json:"page" maximum:"1000000"`
	// Limit is the page size. Defaults to 100 when omitted or 0 or less; must not exceed 1000.
	Limit int `json:"limit" maximum:"1000"`
	// Fields selects which optional fields to include in each row.
	// Computed fields (visit_date, sign_status, visits_count, signed_in, signed_out, last_scan_at,
	// duration_minutes, clear_minutes_inside) are always present regardless of this list.
	// Allowed values: visitor_id, visit_date, name, surname, is_student, year_group, form_group,
	// visits_count, sign_status, signed_in, signed_out, last_scan_at, duration_minutes,
	// clear_minutes_inside, email, image.
	// Omit or leave empty to return all optional fields.
	Fields  []string                  `json:"fields"`
	Filters *PostReportsVisitsFilters `json:"filters"`
	Order   *PostReportsVisitsOrder   `json:"order"`
}

type PostReportsVisitsFilters struct {
	IsStudent *bool `json:"is_student"`
	// SignStatus filters rows by sign status. Allowed values: signed_in, signed_out, not_signed.
	SignStatus []string `json:"sign_status"`
	YearGroup  []int    `json:"year_group"`
	// FormGroup filters by class (e.g. "2 B"). Values are trimmed; blank values are ignored.
	FormGroup []string `json:"form_group"`
	// Surname filters by a case-insensitive part of the surname: "jones" finds "Smith-Jones".
	// The value is trimmed; a blank value is ignored. Must not exceed 64 characters.
	Surname string `json:"surname" maxLength:"64"`
}

type PostReportsVisitsOrder struct {
	// Field is the sort field. sign_status asc lists signed_in, then signed_out, then not_signed; desc is the
	// reverse. Within a status the rows are always sorted by surname and name, A to Z.
	Field     string `json:"field" enums:"sign_status,year_group,form_group,name,surname,visit_date,visits_count"`
	Direction string `json:"direction" enums:"asc,desc"`
}

type PostReportsVisitsResponse struct {
	Page  int `json:"page"`
	Limit int `json:"limit"`
	// Total is the number of rows matching all filters, including sign_status.
	Total      int `json:"total"`
	TotalPages int `json:"total_pages"`
	// StatusCounts covers all rows matching the other filters. It does not depend on sign_status.
	StatusCounts provider.VisitReportStatusCounts `json:"status_counts"`
	// Data has one row per visitor and day. signed_in is the first scan of the day and last_scan_at the last
	// one, both in UTC and null without scans. signed_out always equals last_scan_at, even while the visitor is
	// still inside, so use sign_status to tell whether the visitor has left.
	Data []map[string]interface{} `json:"data"`
}

func (a *AdminAPI) GetPostReportsVisits(req *PostReportsVisitsRequest) (*PostReportsVisitsResponse, error) {
	fromTime, err := time.Parse("2006-01-02", req.From)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid 'from' date", ErrInvalidRequestFormat)
	}
	toTime, err := time.Parse("2006-01-02", req.To)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid 'to' date", ErrInvalidRequestFormat)
	}

	optionalFields, err := resolveFields(req.Fields)
	if err != nil {
		return nil, err
	}

	page := req.Page
	if page <= 0 {
		page = 1
	}
	if page > MaxReportsVisitsPage {
		return nil, fmt.Errorf("%w: 'page' must not exceed %d", ErrInvalidRequestFormat, MaxReportsVisitsPage)
	}
	pageSize := req.Limit
	if pageSize <= 0 {
		pageSize = DefaultReportsVisitsPageSize
	}
	if pageSize > MaxReportsVisitsPageSize {
		return nil, fmt.Errorf("%w: 'limit' must not exceed %d", ErrInvalidRequestFormat, MaxReportsVisitsPageSize)
	}

	filter, err := buildVisitsFilter(req.Filters, req.Order)
	if err != nil {
		return nil, err
	}
	filter.Page = page
	filter.PageSize = pageSize

	if toTime.Before(fromTime) {
		toTime, fromTime = fromTime, toTime
	}
	toExclusive := toTime.AddDate(0, 0, 1)

	a.ensureTodayRows(fromTime, toTime)

	report, err := a.VisitDailyReportRepo.GetVisitReport(fromTime, toExclusive, filter)
	if err != nil {
		return nil, fmt.Errorf("failed to get visit report: %w", err)
	}

	data := make([]map[string]interface{}, 0, len(report.Rows))
	for _, row := range report.Rows {
		data = append(data, buildPostRowMap(row, optionalFields))
	}

	totalPages := 0
	if pageSize > 0 {
		totalPages = int(math.Ceil(float64(report.Total) / float64(pageSize)))
	}

	return &PostReportsVisitsResponse{
		Page:         page,
		Limit:        pageSize,
		Total:        report.Total,
		TotalPages:   totalPages,
		StatusCounts: report.StatusCounts,
		Data:         data,
	}, nil
}

// buildVisitsFilter validates the filters and the order of the visits report.
func buildVisitsFilter(filters *PostReportsVisitsFilters, order *PostReportsVisitsOrder) (provider.VisitReportFilter, error) {
	var filter provider.VisitReportFilter
	if filters != nil {
		for _, s := range filters.SignStatus {
			if !validSignStatuses[s] {
				return filter, fmt.Errorf("%w: invalid 'sign_status' value '%s', must be one of 'signed_in', 'signed_out', 'not_signed'", ErrInvalidRequestFormat, s)
			}
		}
		surname, err := normalizeSurnameFilter(filters.Surname)
		if err != nil {
			return filter, err
		}
		filter.Surname = surname
		filter.IsStudent = filters.IsStudent
		filter.SignStatuses = filters.SignStatus
		filter.YearGroups = filters.YearGroup
		filter.FormGroups = normalizeFormGroupFilter(filters.FormGroup)
	}

	if order != nil {
		if !allowedSortFields[order.Field] {
			return filter, fmt.Errorf("%w: unsupported sort field '%s'", ErrInvalidRequestFormat, order.Field)
		}
		if !allowedSortDirections[order.Direction] {
			return filter, fmt.Errorf("%w: unsupported sort direction '%s', must be 'asc' or 'desc'", ErrInvalidRequestFormat, order.Direction)
		}
		filter.OrderField = order.Field
		filter.OrderDirection = order.Direction
	}
	return filter, nil
}

// normalizeSurnameFilter trims the requested surname and checks its length in
// characters, not bytes. An empty result means no filter.
func normalizeSurnameFilter(surname string) (string, error) {
	surname = strings.TrimSpace(surname)
	if utf8.RuneCountInString(surname) > maxSurnameFilterLength {
		return "", fmt.Errorf("%w: 'surname' must not exceed %d characters", ErrInvalidRequestFormat, maxSurnameFilterLength)
	}
	return surname, nil
}

// normalizeFormGroupFilter applies the stored-value rules to each requested form
// group, silently dropping blank values and duplicates. nil means no filter.
func normalizeFormGroupFilter(formGroups []string) []string {
	var result []string
	seen := make(map[string]bool, len(formGroups))
	for i := range formGroups {
		formGroup := entity.NormalizeFormGroup(&formGroups[i])
		if formGroup == nil || seen[*formGroup] {
			continue
		}
		seen[*formGroup] = true
		result = append(result, *formGroup)
	}
	return result
}

// resolveFields returns the optional fields to include. When requested is empty, all optional
// fields are returned. Computed fields are always present and are filtered out of the result
// (they don't need to be requested explicitly).
func resolveFields(requested []string) ([]string, error) {
	if len(requested) == 0 {
		all := make([]string, 0, len(AllowedVisitReportFields)-len(computedFields))
		for f := range AllowedVisitReportFields {
			if !computedFields[f] {
				all = append(all, f)
			}
		}
		return all, nil
	}
	for _, f := range requested {
		if !AllowedVisitReportFields[f] {
			return nil, fmt.Errorf("%w: unknown field '%s'", ErrInvalidRequestFormat, f)
		}
	}
	return requested, nil
}

// buildPostRowMap builds a response row. Computed fields are always included; optional fields
// are added only when present in the fields slice and not already covered by computedFields.
func buildPostRowMap(row provider.VisitReportRow, fields []string) map[string]interface{} {
	result := map[string]interface{}{
		"visit_date":           row.VisitDate.Format("2006-01-02"),
		"sign_status":          row.SignStatus,
		"visits_count":         row.VisitsCount,
		"signed_in":            row.SignedIn,
		"signed_out":           row.SignedOut,
		"last_scan_at":         row.SignedOut,
		"duration_minutes":     row.DurationMinutes,
		"clear_minutes_inside": row.ClearMinutesInside,
	}
	optional := map[string]interface{}{
		"visitor_id": int(row.VisitorID),
		"name":       row.Name,
		"surname":    row.Surname,
		"is_student": row.IsStudent,
		"year_group": row.YearGroup,
		"form_group": row.FormGroup,
		"email":      row.Email,
		"image":      row.Image,
	}
	for _, f := range fields {
		if !computedFields[f] {
			result[f] = optional[f]
		}
	}
	return result
}
