package adminapi

import (
	"errors"
	"net/http"

	usecase "github.com/buzyka/imlate/internal/usecase/adminapi"
	"github.com/gin-gonic/gin"
)

// VisitsReportsExportHandler godoc
// @Summary      Export visitor attendance report as CSV
// @Description  Returns all rows of the report as a CSV file (UTF-8 with BOM) named fire-report-<from>.csv. Takes the same filters and order as POST /admin-api/reports/visits, without pagination and field selection.
// @Description  The date range must not exceed 45 days.
// @Tags         admin-reports
// @Accept       json
// @Produce      text/csv
// @Produce      json
// @Param        body  body      PostReportsVisitsExportRequest  true  "Search criteria"
// @Success      200   {file}    file  "CSV file"
// @Failure      400   {object}  ErrorResponse
// @Failure      401   {object}  AuthErrorResponse
// @Failure      403   {object}  AuthErrorResponse
// @Failure      500   {object}  ErrorResponse
// @Security     ApiKeyAuth
// @Router       /admin-api/reports/visits/export [post]
func (ac *AdminAPIController) VisitsReportsExportHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		var req usecase.PostReportsVisitsExportRequest
		if !bindReportRequest(c, &req) {
			return
		}
		export, err := ac.AdminAPI.ExportReportsVisits(&req)
		ac.sendReportExport(c, "visits", req, export, err)
	}
}

// AttendanceReportsExportHandler godoc
// @Summary      Export attendance matrix as CSV
// @Description  Returns one row per visitor and one column per school day as a CSV file (UTF-8 with BOM) named attendance-report-<from>.csv. Takes the same filters and order as POST /admin-api/reports/attendance, without pagination.
// @Description  A day holds the hours, or the state (Completed, Late, Signed in, Absent) when there are no hours. It is empty before the visitor was created.
// @Tags         admin-reports
// @Accept       json
// @Produce      text/csv
// @Produce      json
// @Param        body  body      PostReportsAttendanceExportRequest  true  "Search criteria"
// @Success      200   {file}    file  "CSV file"
// @Failure      400   {object}  ErrorResponse
// @Failure      401   {object}  AuthErrorResponse
// @Failure      403   {object}  AuthErrorResponse
// @Failure      500   {object}  ErrorResponse
// @Security     ApiKeyAuth
// @Router       /admin-api/reports/attendance/export [post]
func (ac *AdminAPIController) AttendanceReportsExportHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		var req usecase.PostReportsAttendanceExportRequest
		if !bindReportRequest(c, &req) {
			return
		}
		export, err := ac.AdminAPI.ExportReportsAttendance(&req)
		ac.sendReportExport(c, "attendance", req, export, err)
	}
}

func bindReportRequest(c *gin.Context, req any) bool {
	if err := c.ShouldBindJSON(req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body: " + err.Error()})
		return false
	}
	return true
}

func (ac *AdminAPIController) sendReportExport(c *gin.Context, report string, req any, export *usecase.ReportExport, err error) {
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, usecase.ErrInvalidRequestFormat) {
			status = http.StatusBadRequest
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	ac.logReportExport(c, report, req, export.Rows)
	c.Header("Content-Disposition", `attachment; filename="`+export.Filename+`"`)
	c.Data(http.StatusOK, "text/csv; charset=utf-8", export.Content)
}

// logReportExport records who exported personal data and with which filters.
func (ac *AdminAPIController) logReportExport(c *gin.Context, report string, req any, rows int) {
	if ac.Logger == nil {
		return
	}
	ac.Logger.Infow("report exported",
		"admin", adminUsernameForLog(c),
		"report", report,
		"request", req,
		"rows", rows,
	)
}
