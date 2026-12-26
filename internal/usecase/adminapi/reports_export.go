package adminapi

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/buzyka/imlate/internal/infrastructure/util"
)

// utf8BOM makes Excel read the file as UTF-8.
const utf8BOM = "\xEF\xBB\xBF"

// The columns are the same as in the tables of the admin UI, in the same order.
// The attendance export has one more column per school day before the total.
var (
	visitsCSVHeader          = []string{"#", "Name", "Surname", "Form group", "Last activity", "Student", "Status"}
	attendanceCSVFixedHeader = []string{"#", "Surname & First Name"}
)

const attendanceCSVTotalHeader = "Total hours"

var signStatusLabels = map[string]string{
	"signed_in":  "Signed in",
	"signed_out": "Signed out",
	"not_signed": "Not signed",
}

var yesNoLabels = map[bool]string{true: "Yes", false: "No"}

var attendanceStateLabels = map[string]string{
	attendanceCompleted: "Completed",
	attendanceLate:      "Late",
	attendanceSignedIn:  "Signed in",
	attendanceAbsent:    "Absent",
}

type PostReportsVisitsExportRequest struct {
	// From and To are inclusive dates (YYYY-MM-DD). The range must not exceed 45 days.
	From    string                    `json:"from" example:"2026-12-23"`
	To      string                    `json:"to" example:"2026-12-23"`
	Filters *PostReportsVisitsFilters `json:"filters"`
	Order   *PostReportsVisitsOrder   `json:"order"`
}

type PostReportsAttendanceExportRequest struct {
	// From and To are inclusive dates (YYYY-MM-DD). The range must not exceed 45 days.
	From    string                        `json:"from" example:"2026-08-31"`
	To      string                        `json:"to" example:"2026-09-06"`
	Filters *PostReportsAttendanceFilters `json:"filters"`
	Order   *PostReportsAttendanceOrder   `json:"order"`
}

// ReportExport is a complete CSV file.
type ReportExport struct {
	Filename string
	Content  []byte
	// Rows is the number of data rows, without the header.
	Rows int
}

// ExportReportsVisits returns all rows of the visits report as CSV.
func (a *AdminAPI) ExportReportsVisits(req *PostReportsVisitsExportRequest) (*ReportExport, error) {
	from, to, err := parseReportRange(req.From, req.To)
	if err != nil {
		return nil, err
	}
	filter, err := buildVisitsFilter(req.Filters, req.Order)
	if err != nil {
		return nil, err
	}

	a.ensureTodayRows(from, to)

	file := newCSVFile(visitsCSVHeader)
	err = a.VisitDailyReportRepo.EachVisitReportRow(from, to.AddDate(0, 0, 1), filter, func(row provider.VisitReportRow) {
		formGroup := ""
		if row.FormGroup != nil {
			formGroup = *row.FormGroup
		}
		file.addRow(
			csvText(row.Name),
			csvText(row.Surname),
			csvText(formGroup),
			lastActivity(row),
			yesNoLabels[row.IsStudent],
			signStatusLabels[row.SignStatus],
		)
	})
	if err != nil {
		return nil, fmt.Errorf("failed to export visit report: %w", err)
	}
	return file.export("fire-report", from), nil
}

// lastActivity is the last scan in the application timezone, or only the day
// when there were no scans.
func lastActivity(row provider.VisitReportRow) string {
	if row.SignedOut == nil {
		return row.VisitDate.Format(time.DateOnly)
	}
	return util.InAppLocal(*row.SignedOut).Format("2006-01-02 15:04")
}

// ExportReportsAttendance returns the attendance matrix of all matching
// visitors as CSV. A day cell holds the hours, or the state when there are no
// hours; it is empty for the days before the visitor was created.
func (a *AdminAPI) ExportReportsAttendance(req *PostReportsAttendanceExportRequest) (*ReportExport, error) {
	from, to, err := parseReportRange(req.From, req.To)
	if err != nil {
		return nil, err
	}
	filter, err := buildAttendanceFilter(&PostReportsAttendanceRequest{Filters: req.Filters, Order: req.Order})
	if err != nil {
		return nil, err
	}
	days, err := a.attendanceDays(from, to)
	if err != nil {
		return nil, err
	}

	header := append([]string{}, attendanceCSVFixedHeader...)
	for _, day := range days {
		header = append(header, day.Date.Format(time.DateOnly))
	}
	file := newCSVFile(append(header, attendanceCSVTotalHeader))

	err = a.VisitDailyReportRepo.EachAttendanceBatch(days, filter, func(batch *provider.AttendanceReport) {
		for _, row := range buildAttendanceRows(days, batch) {
			cells := make(map[string]AttendanceDay, len(row.Days))
			for _, cell := range row.Days {
				cells[cell.Date] = cell
			}
			values := []string{csvText(strings.TrimSpace(row.Surname + " " + row.Name))}
			for _, day := range days {
				values = append(values, attendanceCSVCell(cells[day.Date.Format(time.DateOnly)]))
			}
			file.addRow(append(values, csvHours(row.TotalHours))...)
		}
	})
	if err != nil {
		return nil, fmt.Errorf("failed to export attendance report: %w", err)
	}
	return file.export("attendance-report", from), nil
}

func attendanceCSVCell(cell AttendanceDay) string {
	if cell.Hours != nil {
		return csvHours(*cell.Hours)
	}
	return attendanceStateLabels[cell.State]
}

func csvHours(hours float64) string {
	return strconv.FormatFloat(hours, 'f', 1, 64)
}

// csvText stops spreadsheets from running a value typed in by a user as a formula.
func csvText(value string) string {
	if value != "" && strings.ContainsRune("=+-@\t\r\n", rune(value[0])) {
		return "'" + value
	}
	return value
}

// csvFile builds the file in memory, so that a database error can still be
// reported with a status code instead of a truncated download. Writing to a
// bytes.Buffer cannot fail, which is why the writer errors are ignored.
type csvFile struct {
	buffer bytes.Buffer
	writer *csv.Writer
	rows   int
}

func newCSVFile(header []string) *csvFile {
	file := &csvFile{}
	file.buffer.WriteString(utf8BOM)
	file.writer = csv.NewWriter(&file.buffer)
	_ = file.writer.Write(header)
	return file
}

// addRow writes the values after the row number.
func (f *csvFile) addRow(values ...string) {
	f.rows++
	_ = f.writer.Write(append([]string{strconv.Itoa(f.rows)}, values...))
}

func (f *csvFile) export(name string, from time.Time) *ReportExport {
	f.writer.Flush()
	return &ReportExport{
		Filename: name + "-" + from.Format(time.DateOnly) + ".csv",
		Content:  f.buffer.Bytes(),
		Rows:     f.rows,
	}
}
