package adminapi

import (
	"encoding/csv"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/buzyka/imlate/internal/domain/provider/providertest"
	"github.com/buzyka/imlate/internal/infrastructure/util"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func exportAPI() (*AdminAPI, *providertest.VisitDailyReportRepositoryMock) {
	reports := new(providertest.VisitDailyReportRepositoryMock)
	settings := new(providertest.SettingsRepositoryMock)
	settings.On("Get", "attendance.late_after").Return("", false, nil)
	return &AdminAPI{VisitDailyReportRepo: reports, SettingsRepo: settings}, reports
}

// readCSV checks the BOM and parses the file back.
func readCSV(t *testing.T, export *ReportExport) [][]string {
	t.Helper()
	content, hasBOM := strings.CutPrefix(string(export.Content), "\xEF\xBB\xBF")
	require.True(t, hasBOM)
	records, err := csv.NewReader(strings.NewReader(content)).ReadAll()
	require.NoError(t, err)
	assert.Len(t, records, export.Rows+1)
	return records
}

func TestExportReportsVisits_Content(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	util.SetAppLocal(berlin)
	t.Cleanup(func() { util.SetAppLocal(time.Local) })

	api, reports := exportAPI()
	day := utcDate(2026, 3, 2)
	firstScan, lastScan := day.Add(7*time.Hour), day.Add(12*time.Hour+5*time.Minute+59*time.Second)
	// After the change to summer time.
	summerDay := utcDate(2026, 3, 30)
	summerScan := summerDay.Add(12 * time.Hour)
	reports.On("EachVisitReportRow", day, utcDate(2026, 3, 31), provider.VisitReportFilter{}).Return([]provider.VisitReportRow{
		{VisitDate: day, Name: "Ada, \"Countess\"", Surname: "Love\nlace", FormGroup: strPtr("9 A"), IsStudent: true, SignStatus: "signed_in", SignedIn: &firstScan, SignedOut: &lastScan},
		{VisitDate: summerDay, Name: "=1+1", Surname: "@Hopper", FormGroup: strPtr("+2 B"), SignStatus: "signed_out", SignedOut: &summerScan},
		{VisitDate: day, Name: "Jürgen", Surname: "Smith-Jones", SignStatus: "not_signed"},
	}, nil).Once()

	// The dates are swapped, as in the report itself.
	export, err := api.ExportReportsVisits(&PostReportsVisitsExportRequest{From: "2026-03-30", To: "2026-03-02"})
	require.NoError(t, err)
	assert.Equal(t, "fire-report-2026-03-02.csv", export.Filename)
	assert.Equal(t, [][]string{
		{"#", "Name", "Surname", "Form group", "Last activity", "Student", "Status"},
		{"1", "Ada, \"Countess\"", "Love\nlace", "9 A", "2026-03-02 13:05", "Yes", "Signed in"},
		{"2", "'=1+1", "'@Hopper", "'+2 B", "2026-03-30 14:00", "No", "Signed out"},
		{"3", "Jürgen", "Smith-Jones", "", "2026-03-02", "No", "Not signed"},
	}, readCSV(t, export))
	reports.AssertExpectations(t)
}

func TestExportReportsVisits_PassesFiltersAndOrder(t *testing.T) {
	api, reports := exportAPI()
	reports.On("EachVisitReportRow", mock.Anything, mock.Anything, provider.VisitReportFilter{
		IsStudent: boolPtr(true), YearGroups: []int{9}, FormGroups: []string{"9 A"}, Surname: "love",
		SignStatuses: []string{"signed_in"}, OrderField: "surname", OrderDirection: "desc",
	}).Return(nil, nil).Once()

	export, err := api.ExportReportsVisits(&PostReportsVisitsExportRequest{
		From: "2026-03-02", To: "2026-03-02",
		Filters: &PostReportsVisitsFilters{
			IsStudent: boolPtr(true), YearGroup: []int{9}, FormGroup: []string{" 9 A "}, Surname: " love ", SignStatus: []string{"signed_in"},
		},
		Order: &PostReportsVisitsOrder{Field: "surname", Direction: "desc"},
	})
	require.NoError(t, err)
	assert.Equal(t, [][]string{visitsCSVHeader}, readCSV(t, export))
	reports.AssertExpectations(t)
}

func TestExportReportsVisits_CreatesTodayRows(t *testing.T) {
	useBerlin(t)
	api, reports := exportAPI()
	mock.InOrder(
		reports.On("EnsureDayRows", mock.Anything).Return(nil).Once(),
		reports.On("EachVisitReportRow", mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Once(),
	)

	today := util.Now().Format(time.DateOnly)
	_, err := api.ExportReportsVisits(&PostReportsVisitsExportRequest{From: today, To: today})
	require.NoError(t, err)
	reports.AssertExpectations(t)
}

func TestExportReportsVisits_Errors(t *testing.T) {
	cases := map[string]struct {
		req  PostReportsVisitsExportRequest
		want string
	}{
		"bad date":       {PostReportsVisitsExportRequest{From: "x", To: "2026-03-02"}, "invalid 'from' date"},
		"range too long": {PostReportsVisitsExportRequest{From: "2026-01-01", To: "2026-02-15"}, "must not exceed 45 days"},
		"bad status": {PostReportsVisitsExportRequest{
			From: "2026-03-02", To: "2026-03-02", Filters: &PostReportsVisitsFilters{SignStatus: []string{"x"}},
		}, "invalid 'sign_status' value"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			api, reports := exportAPI()
			_, err := api.ExportReportsVisits(&tc.req)
			assert.ErrorIs(t, err, ErrInvalidRequestFormat)
			assert.ErrorContains(t, err, tc.want)
			assert.Empty(t, reports.Calls)
		})
	}

	t.Run("longest range and repository error", func(t *testing.T) {
		api, reports := exportAPI()
		dbErr := errors.New("boom")
		reports.On("EachVisitReportRow", utcDate(2026, 1, 1), utcDate(2026, 2, 15), mock.Anything).
			Return([]provider.VisitReportRow{{Name: "Ada"}}, dbErr).Once()
		export, err := api.ExportReportsVisits(&PostReportsVisitsExportRequest{From: "2026-01-01", To: "2026-02-14"})
		assert.Nil(t, export)
		assert.ErrorIs(t, err, dbErr)
		assert.NotErrorIs(t, err, ErrInvalidRequestFormat)
	})
}

func TestExportReportsAttendance_Content(t *testing.T) {
	useBerlin(t)
	api, reports := exportAPI()
	friday, monday := utcDate(2026, 3, 6), utcDate(2026, 3, 9)
	at := func(day time.Time, hour int) *time.Time { return timePtr(day.Add(time.Duration(hour) * time.Hour)) }

	reports.On("EachAttendanceBatch", mock.MatchedBy(func(days []provider.SchoolDay) bool {
		return len(days) == 2 && days[0].Date.Equal(friday) && days[1].Date.Equal(monday)
	}), provider.VisitReportFilter{
		IsStudent: boolPtr(true), YearGroups: []int{9}, FormGroups: []string{"9 A"}, Surname: "a",
		OrderField: "total_hours", OrderDirection: "desc",
		Page: 1, PageSize: defaultAttendancePageSize, // ignored by EachAttendanceBatch
	}).Return([]*provider.AttendanceReport{
		{
			Visitors: []provider.AttendanceVisitor{
				{ID: 1, Name: "Ada", Surname: "Lovelace"},
				{ID: 2, Name: "=Bob"},
			},
			Rows: []provider.AttendanceDailyRow{
				{VisitorID: 1, Date: friday, VisitsCount: 2, Login: at(friday, 7), Logout: at(friday, 14), TotalMinutes: intPtr(420), ClearMinutes: intPtr(400)},
				{VisitorID: 1, Date: monday, VisitsCount: 2, Login: at(monday, 10), Logout: at(monday, 12), TotalMinutes: intPtr(145), ClearMinutes: intPtr(145)},
				{VisitorID: 2, Date: friday, VisitsCount: 1, StillInside: true, Login: at(friday, 7)},
			},
		},
		{
			Visitors: []provider.AttendanceVisitor{{ID: 3, Name: "Late", Surname: "Comer", CreatedAt: at(monday, 6)}},
			Rows: []provider.AttendanceDailyRow{
				{VisitorID: 3, Date: monday, VisitsCount: 1, StillInside: true, Login: at(monday, 10)},
			},
		},
	}, nil).Once()

	export, err := api.ExportReportsAttendance(&PostReportsAttendanceExportRequest{
		From: "2026-03-06", To: "2026-03-09",
		Filters: &PostReportsAttendanceFilters{IsStudent: boolPtr(true), YearGroup: []int{9}, FormGroup: []string{" 9 A "}, Surname: "a"},
		Order:   &PostReportsAttendanceOrder{Field: "total_hours", Direction: "desc"},
	})
	require.NoError(t, err)
	assert.Equal(t, "attendance-report-2026-03-06.csv", export.Filename)
	assert.Equal(t, [][]string{
		{"#", "Surname & First Name", "2026-03-06", "2026-03-09", "Total hours"},
		{"1", "Lovelace Ada", "7.0", "2.4", "9.4"},
		{"2", "'=Bob", "Completed", "Absent", "0.0"},
		{"3", "Comer Late", "", "Late", "0.0"},
	}, readCSV(t, export))
	reports.AssertExpectations(t)
}

func TestAttendanceCSVCell_SignedInToday(t *testing.T) {
	assert.Equal(t, "Signed in", attendanceCSVCell(AttendanceDay{State: attendanceSignedIn}))
}

func TestExportReportsAttendance_WeekendOnly(t *testing.T) {
	api, reports := exportAPI()
	reports.On("EachAttendanceBatch", []provider.SchoolDay{}, mock.Anything).Return(nil, nil).Once()

	export, err := api.ExportReportsAttendance(&PostReportsAttendanceExportRequest{From: "2026-03-07", To: "2026-03-08"})
	require.NoError(t, err)
	assert.Equal(t, [][]string{{"#", "Surname & First Name", "Total hours"}}, readCSV(t, export))
	reports.AssertExpectations(t)
}

func TestExportReportsAttendance_Errors(t *testing.T) {
	cases := map[string]struct {
		req  PostReportsAttendanceExportRequest
		want string
	}{
		"range too long": {PostReportsAttendanceExportRequest{From: "2026-01-01", To: "2026-02-15"}, "must not exceed 45 days"},
		"bad order": {PostReportsAttendanceExportRequest{
			From: "2026-03-02", To: "2026-03-02", Order: &PostReportsAttendanceOrder{Field: "x"},
		}, "unsupported sort field"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			api, reports := exportAPI()
			_, err := api.ExportReportsAttendance(&tc.req)
			assert.ErrorIs(t, err, ErrInvalidRequestFormat)
			assert.ErrorContains(t, err, tc.want)
			assert.Empty(t, reports.Calls)
		})
	}

	dbErr := errors.New("boom")
	valid := &PostReportsAttendanceExportRequest{From: "2026-03-02", To: "2026-03-02"}
	t.Run("settings error", func(t *testing.T) {
		settings := new(providertest.SettingsRepositoryMock)
		settings.On("Get", mock.Anything).Return("", false, dbErr)
		_, err := (&AdminAPI{SettingsRepo: settings}).ExportReportsAttendance(valid)
		assert.ErrorIs(t, err, dbErr)
	})
	t.Run("repository error", func(t *testing.T) {
		api, reports := exportAPI()
		reports.On("EachAttendanceBatch", mock.Anything, mock.Anything).Return(nil, dbErr)
		export, err := api.ExportReportsAttendance(valid)
		assert.Nil(t, export)
		assert.ErrorIs(t, err, dbErr)
	})
}

func TestCSVText(t *testing.T) {
	for value, want := range map[string]string{
		"": "", "Ada": "Ada", "O'Neil": "O'Neil", "Smith-Jones": "Smith-Jones", "Ömer": "Ömer",
		"=1": "'=1", "+1": "'+1", "-1": "'-1", "@SUM(A1)": "'@SUM(A1)", "\t=1": "'\t=1", "\r=1": "'\r=1", "\n=1": "'\n=1",
	} {
		assert.Equal(t, want, csvText(value), "%q", value)
	}
}
