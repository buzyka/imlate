package repository

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/google/uuid"
)

type ERPSyncErrorMySQL struct {
	Connection *sql.DB `container:"type"`
}

func (r *ERPSyncErrorMySQL) Create(e *entity.ERPSyncError) (int64, error) {
	var adminID *string
	if e.AdminID != nil {
		s := e.AdminID.String()
		adminID = &s
	}
	res, err := r.Connection.Exec(
		"INSERT INTO erp_sync_errors (track_id, visitor_id, erp_school_id, source, admin_id, signed_in, track_time,"+
			" error_type, period_id, message, erp_status_code, erp_response, created_at)"+
			" VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NOW())",
		e.TrackID, e.VisitorID, e.ErpSchoolID, string(e.Source), adminID, e.SignedIn, e.TrackTime,
		string(e.Type), e.PeriodID, e.Message, e.StatusCode, e.Response,
	)
	if err != nil {
		return 0, fmt.Errorf("failed to save erp sync error: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("failed to get erp sync error id: %w", err)
	}
	return id, nil
}

// A deleted visitor is left out of the join, a deleted user is not: the name
// of the terminal or the admin must stay in the log.
const erpSyncErrorsFrom = " FROM erp_sync_errors e" +
	" LEFT JOIN visitors v ON v.id = e.visitor_id AND v.deleted_at IS NULL" +
	" LEFT JOIN users u ON u.id = e.admin_id"

func (r *ERPSyncErrorMySQL) GetReport(filter provider.ERPSyncErrorFilter) (*provider.ERPSyncErrorReport, error) {
	where, args := buildERPSyncErrorsWhere(filter)

	counts, err := r.countByType(where, args)
	if err != nil {
		return nil, err
	}
	report := &provider.ERPSyncErrorReport{TypeCounts: counts}
	if len(filter.Types) == 0 {
		for _, count := range counts {
			report.Total += count
		}
	} else {
		seen := make(map[entity.ERPSyncErrorType]bool, len(filter.Types))
		placeholders := make([]string, 0, len(filter.Types))
		for _, errorType := range filter.Types {
			if seen[errorType] {
				continue
			}
			seen[errorType] = true
			report.Total += counts[errorType]
			placeholders = append(placeholders, "?")
			args = append(args, string(errorType))
		}
		where += " AND e.error_type IN (" + strings.Join(placeholders, ", ") + ")"
	}

	report.Rows, err = r.findRows(where, args, filter)
	if err != nil {
		return nil, err
	}
	return report, nil
}

func (r *ERPSyncErrorMySQL) countByType(where string, args []any) (map[entity.ERPSyncErrorType]int, error) {
	rows, err := r.Connection.Query("SELECT e.error_type, COUNT(*)"+erpSyncErrorsFrom+where+" GROUP BY e.error_type", args...)
	if err != nil {
		return nil, fmt.Errorf("erp sync errors count failed: %w", err)
	}
	defer func() { _ = rows.Close() }()

	counts := make(map[entity.ERPSyncErrorType]int)
	for rows.Next() {
		var errorType string
		var count int
		if err := rows.Scan(&errorType, &count); err != nil {
			return nil, fmt.Errorf("erp sync errors count scan failed: %w", err)
		}
		counts[entity.ERPSyncErrorType(errorType)] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("erp sync errors count iteration failed: %w", err)
	}
	return counts, nil
}

func (r *ERPSyncErrorMySQL) findRows(where string, args []any, filter provider.ERPSyncErrorFilter) ([]provider.ERPSyncErrorRow, error) {
	args = append(args[:len(args):len(args)], filter.PageSize, (filter.Page-1)*filter.PageSize)
	rows, err := r.Connection.Query(
		"SELECT e.id, e.created_at, e.track_id, e.visitor_id, e.erp_school_id, e.source, e.admin_id, e.signed_in, e.track_time,"+
			" e.error_type, e.period_id, e.message, e.erp_status_code, e.erp_response, u.username,"+
			" v.id IS NOT NULL, COALESCE(v.name, ''), COALESCE(v.surname, ''), v.year_group, v.form_group, COALESCE(v.is_student, 0)"+
			erpSyncErrorsFrom+where+buildERPSyncErrorsOrder(filter)+" LIMIT ? OFFSET ?",
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("erp sync errors query failed: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var result []provider.ERPSyncErrorRow
	for rows.Next() {
		var row provider.ERPSyncErrorRow
		var visitor provider.ERPSyncErrorVisitor
		var adminID *string
		var hasVisitor bool
		if err := rows.Scan(
			&row.ID, &row.CreatedAt, &row.TrackID, &row.VisitorID, &row.ErpSchoolID, &row.Source, &adminID, &row.SignedIn, &row.TrackTime,
			&row.Type, &row.PeriodID, &row.Message, &row.StatusCode, &row.Response, &row.AdminUsername,
			&hasVisitor, &visitor.Name, &visitor.Surname, &visitor.YearGroup, &visitor.FormGroup, &visitor.IsStudent,
		); err != nil {
			return nil, fmt.Errorf("erp sync errors scan failed: %w", err)
		}
		if adminID != nil {
			id, err := uuid.Parse(*adminID)
			if err != nil {
				return nil, fmt.Errorf("invalid admin_id: %w", err)
			}
			row.AdminID = &id
		}
		if hasVisitor {
			row.Visitor = &visitor
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("erp sync errors iteration failed: %w", err)
	}
	return result, nil
}

// buildERPSyncErrorsWhere covers every filter except the error type.
func buildERPSyncErrorsWhere(filter provider.ERPSyncErrorFilter) (string, []any) {
	where := " WHERE e.created_at >= ? AND e.created_at < ?"
	args := []any{filter.From.UTC().Format(dateTimeLayout), filter.To.UTC().Format(dateTimeLayout)}
	if len(filter.VisitorIDs) > 0 {
		where += " AND e.visitor_id IN (?" + strings.Repeat(", ?", len(filter.VisitorIDs)-1) + ")"
		for _, id := range filter.VisitorIDs {
			args = append(args, id)
		}
	}
	if filter.Surname != "" {
		where += ` AND v.surname LIKE ? ESCAPE '\\'`
		args = append(args, "%"+escapeLike(filter.Surname)+"%")
	}
	if len(filter.Sources) > 0 {
		where += " AND e.source IN (?" + strings.Repeat(", ?", len(filter.Sources)-1) + ")"
		for _, source := range filter.Sources {
			args = append(args, string(source))
		}
	}
	return where, args
}

// buildERPSyncErrorsOrder lists equal rows newest first, so that paging is stable.
func buildERPSyncErrorsOrder(filter provider.ERPSyncErrorFilter) string {
	direction := "DESC"
	if filter.OrderDirection == "asc" {
		direction = "ASC"
	}
	switch filter.OrderField {
	case "surname":
		return " ORDER BY v.surname " + direction + ", v.name " + direction + ", e.created_at DESC, e.id DESC"
	case "error_type":
		return " ORDER BY e.error_type " + direction + ", e.created_at DESC, e.id DESC"
	default:
		return " ORDER BY e.created_at " + direction + ", e.id " + direction
	}
}
