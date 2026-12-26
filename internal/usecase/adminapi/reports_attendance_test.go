package adminapi

import (
	"encoding/json"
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

func useBerlin(t *testing.T) *time.Location {
	t.Helper()
	berlin, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	util.SetAppLocal(berlin)
	t.Cleanup(func() { util.SetAppLocal(time.Local) })
	return berlin
}

func utcDate(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func dates(days []time.Time) []string {
	result := []string{}
	for _, day := range days {
		result = append(result, day.Format(time.DateOnly))
	}
	return result
}

func floatPtr(v float64) *float64    { return &v }
func timePtr(v time.Time) *time.Time { return &v }

func TestSchoolDays(t *testing.T) {
	berlin := useBerlin(t)
	later := time.Date(2026, 12, 1, 12, 0, 0, 0, berlin)
	cases := []struct {
		name     string
		from, to time.Time
		now      time.Time
		want     []string
	}{
		{
			name: "weekend excluded", from: utcDate(2026, 8, 28), to: utcDate(2026, 9, 1), now: later,
			want: []string{"2026-08-28", "2026-08-31", "2026-09-01"},
		},
		{
			name: "today included, future excluded", from: utcDate(2026, 8, 31), to: utcDate(2026, 9, 4),
			now:  time.Date(2026, 9, 1, 0, 5, 0, 0, berlin), // still 31 August in UTC
			want: []string{"2026-08-31", "2026-09-01"},
		},
		{name: "single day", from: utcDate(2026, 9, 1), to: utcDate(2026, 9, 1), now: later, want: []string{"2026-09-01"}},
		{name: "only a weekend", from: utcDate(2026, 9, 5), to: utcDate(2026, 9, 6), now: later, want: []string{}},
		{name: "only future", from: utcDate(2026, 12, 2), to: utcDate(2026, 12, 4), now: later, want: []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, dates(schoolDays(tc.from, tc.to, tc.now)))
		})
	}
}

// The clocks change on Sundays, so a range can hold days with different offsets.
func TestNewSchoolDay_FollowsDaylightSavingTime(t *testing.T) {
	berlin := useBerlin(t)
	now := time.Date(2026, 10, 26, 10, 0, 0, 0, berlin)
	cases := []struct {
		date              time.Time
		lateAfter, endsAt string
		isToday           bool
	}{
		{date: utcDate(2026, 3, 27), lateAfter: "2026-03-27 08:15", endsAt: "2026-03-27 23:00"},
		{date: utcDate(2026, 3, 30), lateAfter: "2026-03-30 07:15", endsAt: "2026-03-30 22:00"},
		{date: utcDate(2026, 10, 23), lateAfter: "2026-10-23 07:15", endsAt: "2026-10-23 22:00"},
		{date: utcDate(2026, 10, 26), lateAfter: "2026-10-26 08:15", endsAt: "2026-10-26 23:00", isToday: true},
	}
	for _, tc := range cases {
		t.Run(tc.date.Format(time.DateOnly), func(t *testing.T) {
			day := newSchoolDay(tc.date, 9*time.Hour+15*time.Minute, now)
			assert.Equal(t, tc.date, day.Date)
			assert.Equal(t, tc.lateAfter, day.LateAfter.UTC().Format("2006-01-02 15:04"))
			assert.Equal(t, tc.endsAt, day.EndsAt.UTC().Format("2006-01-02 15:04"))
			assert.Equal(t, tc.isToday, day.IsToday)
		})
	}
}

func TestCellState(t *testing.T) {
	berlin := useBerlin(t)
	at := func(hour, minute, second int) *time.Time {
		// As read from the database: UTC.
		return timePtr(time.Date(2026, 9, 1, hour, minute, second, 0, berlin).UTC())
	}
	past := newSchoolDay(utcDate(2026, 9, 1), 9*time.Hour, time.Date(2026, 9, 2, 12, 0, 0, 0, berlin))
	today := newSchoolDay(utcDate(2026, 9, 1), 9*time.Hour, time.Date(2026, 9, 1, 12, 0, 0, 0, berlin))
	const date = "2026-09-01"

	cases := []struct {
		name string
		day  provider.SchoolDay
		row  *provider.AttendanceDailyRow
		want AttendanceDay
	}{
		{name: "no row", day: past, want: AttendanceDay{Date: date, State: "absent"}},
		{name: "no visits", day: past, row: &provider.AttendanceDailyRow{}, want: AttendanceDay{Date: date, State: "absent"}},
		{
			name: "on time, left for lunch", day: past,
			row:  &provider.AttendanceDailyRow{VisitsCount: 4, Login: at(8, 40, 0), Logout: at(16, 0, 0), TotalMinutes: intPtr(440), ClearMinutes: intPtr(320)},
			want: AttendanceDay{Date: date, State: "completed", CheckIn: strPtr("08:40"), CheckOut: strPtr("16:00"), Hours: floatPtr(7.3), ClearHours: floatPtr(5.3)},
		},
		{
			name: "exactly at the threshold", day: past,
			row:  &provider.AttendanceDailyRow{VisitsCount: 2, Login: at(9, 0, 0), Logout: at(15, 3, 0), TotalMinutes: intPtr(363), ClearMinutes: intPtr(363)},
			want: AttendanceDay{Date: date, State: "completed", CheckIn: strPtr("09:00"), CheckOut: strPtr("15:03"), Hours: floatPtr(6.1), ClearHours: floatPtr(6.1)},
		},
		{
			name: "one second late", day: past,
			row:  &provider.AttendanceDailyRow{VisitsCount: 2, Login: at(9, 0, 1), Logout: at(15, 0, 1), TotalMinutes: intPtr(360), ClearMinutes: intPtr(360)},
			want: AttendanceDay{Date: date, State: "late", CheckIn: strPtr("09:00"), CheckOut: strPtr("15:00"), Hours: floatPtr(6), ClearHours: floatPtr(6)},
		},
		{
			name: "today, on time and still inside", day: today,
			row:  &provider.AttendanceDailyRow{VisitsCount: 3, StillInside: true, Login: at(8, 40, 0), Logout: at(11, 0, 0), TotalMinutes: intPtr(140), ClearMinutes: intPtr(60)},
			want: AttendanceDay{Date: date, State: "signed_in", CheckIn: strPtr("08:40")},
		},
		{
			name: "today, late and still inside", day: today,
			row:  &provider.AttendanceDailyRow{VisitsCount: 3, StillInside: true, Login: at(9, 12, 0), Logout: at(11, 0, 0), TotalMinutes: intPtr(108), ClearMinutes: intPtr(60)},
			want: AttendanceDay{Date: date, State: "late", CheckIn: strPtr("09:12")},
		},
		{
			name: "today, already left", day: today,
			row:  &provider.AttendanceDailyRow{VisitsCount: 2, Login: at(8, 40, 0), Logout: at(11, 40, 0), TotalMinutes: intPtr(180), ClearMinutes: intPtr(180)},
			want: AttendanceDay{Date: date, State: "completed", CheckIn: strPtr("08:40"), CheckOut: strPtr("11:40"), Hours: floatPtr(3), ClearHours: floatPtr(3)},
		},
		{
			name: "past day with a single scan", day: past,
			row:  &provider.AttendanceDailyRow{VisitsCount: 1, StillInside: true, Login: at(8, 40, 0), Logout: at(8, 40, 0), ClearMinutes: intPtr(0)},
			want: AttendanceDay{Date: date, State: "completed", CheckIn: strPtr("08:40"), ClearHours: floatPtr(0)},
		},
		{
			name: "past day, late and never signed out", day: past,
			row:  &provider.AttendanceDailyRow{VisitsCount: 3, StillInside: true, Login: at(9, 30, 0), Logout: at(13, 0, 0), TotalMinutes: intPtr(210), ClearMinutes: intPtr(120)},
			want: AttendanceDay{Date: date, State: "late", CheckIn: strPtr("09:30"), Hours: floatPtr(3.5), ClearHours: floatPtr(2)},
		},
		{
			name: "visits without times", day: past, row: &provider.AttendanceDailyRow{VisitsCount: 1},
			want: AttendanceDay{Date: date, State: "completed"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, cellState(tc.day, tc.row))
		})
	}
}

func TestAttendanceDay_MarshalJSON(t *testing.T) {
	absent, err := json.Marshal(AttendanceDay{Date: "2026-09-03", State: "absent"})
	require.NoError(t, err)
	assert.JSONEq(t, `{"date":"2026-09-03","state":"absent"}`, string(absent))

	signedIn, err := json.Marshal([]AttendanceDay{{Date: "2026-09-02", State: "signed_in", CheckIn: strPtr("08:12")}})
	require.NoError(t, err)
	assert.JSONEq(t, `[{"date":"2026-09-02","state":"signed_in","check_in":"08:12","check_out":null,"hours":null,"clear_hours":null}]`, string(signedIn))
}

func attendanceAPI(report *provider.AttendanceReport, err error) (*AdminAPI, *providertest.VisitDailyReportRepositoryMock) {
	settings := new(providertest.SettingsRepositoryMock)
	settings.On("Get", "attendance.late_after").Return("", false, nil)
	repo := new(providertest.VisitDailyReportRepositoryMock)
	var result interface{}
	if report != nil {
		result = report
	}
	repo.On("GetAttendanceReport", mock.Anything, mock.Anything).Return(result, err)
	return &AdminAPI{SettingsRepo: settings, VisitDailyReportRepo: repo}, repo
}

func TestGetPostReportsAttendance_Response(t *testing.T) {
	berlin := useBerlin(t)
	monday, tuesday := utcDate(2026, 8, 31), utcDate(2026, 9, 1)
	login := time.Date(2026, 9, 1, 8, 0, 0, 0, berlin).UTC()
	logout := login.Add(441 * time.Minute)
	row := func(visitorID int32, date time.Time) provider.AttendanceDailyRow {
		return provider.AttendanceDailyRow{
			VisitorID: visitorID, Date: date, VisitsCount: 2, Login: &login, Logout: &logout,
			TotalMinutes: intPtr(441), ClearMinutes: intPtr(321),
		}
	}
	api, repo := attendanceAPI(&provider.AttendanceReport{
		Total: 5,
		Visitors: []provider.AttendanceVisitor{
			{ID: 1, Name: "Ada", Surname: "Lovelace", FormGroup: strPtr("9 A"), YearGroup: intPtr(9), IsStudent: true},
			// Created on Tuesday at 00:30 in Berlin, which is still Monday in UTC.
			{ID: 2, Name: "New", CreatedAt: timePtr(time.Date(2026, 9, 1, 0, 30, 0, 0, berlin).UTC())},
		},
		Rows: []provider.AttendanceDailyRow{row(1, monday), row(1, tuesday), row(2, monday)},
		Days: []provider.AttendanceDayTotals{
			{Date: monday, Visitors: 4, Present: 3, Late: 1, TotalMinutes: 900, TotalMinutesCells: 2, ClearMinutes: 600, ClearMinutesCells: 3},
			{Date: tuesday, Visitors: 5, Present: 1, Late: 1, TotalMinutes: 300, TotalMinutesCells: 1, ClearMinutes: 300, ClearMinutesCells: 1},
		},
	}, nil)

	resp, err := api.GetPostReportsAttendance(&PostReportsAttendanceRequest{From: "2026-09-01", To: "2026-08-29", Page: 1, Limit: 2})
	require.NoError(t, err)

	assert.Equal(t, 5, resp.Total)
	assert.Equal(t, 3, resp.TotalPages)
	assert.Equal(t, 2, resp.DaysCovered)
	assert.Equal(t, []string{"2026-08-31", "2026-09-01"}, resp.SchoolDays)

	require.Len(t, resp.Data, 2)
	ada := resp.Data[0]
	assert.Equal(t, "9 A", *ada.FormGroup)
	assert.Equal(t, 14.7, ada.TotalHours)
	assert.Equal(t, 10.7, ada.TotalClearHours)
	require.Len(t, ada.Days, 2)
	assert.Equal(t, "completed", ada.Days[1].State)

	// The stored row from before the visitor was created is ignored.
	created := resp.Data[1]
	assert.Zero(t, created.TotalHours)
	assert.Equal(t, []AttendanceDay{{Date: "2026-09-01", State: "absent"}}, created.Days)

	assert.Equal(t, []AttendancePerDay{{Date: "2026-08-31", Present: 3}, {Date: "2026-09-01", Present: 1}}, resp.PerDay)
	assert.Equal(t, AttendanceSummary{AvgHoursPerDay: 6.7, AvgClearHoursPerDay: 3.8, LateArrivals: 2, Absences: 5}, resp.Summary)
	repo.AssertExpectations(t)
}

func TestGetPostReportsAttendance_PassesSchoolDaysAndFilter(t *testing.T) {
	useBerlin(t)
	isStudent := true
	api, repo := attendanceAPI(&provider.AttendanceReport{}, nil)
	_, err := api.GetPostReportsAttendance(&PostReportsAttendanceRequest{
		From: "2026-03-27", To: "2026-03-30", Page: 3, Limit: 200,
		Filters: &PostReportsAttendanceFilters{IsStudent: &isStudent, YearGroup: []int{9}, FormGroup: []string{" 9 A ", ""}, Surname: " lov "},
		Order:   &PostReportsAttendanceOrder{Field: "total_hours", Direction: "desc"},
	})
	require.NoError(t, err)

	days := repo.Calls[0].Arguments.Get(0).([]provider.SchoolDay)
	require.Len(t, days, 2)
	assert.Equal(t, "08:00", days[0].LateAfter.UTC().Format("15:04"))
	assert.Equal(t, "07:00", days[1].LateAfter.UTC().Format("15:04"))
	assert.Equal(t, provider.VisitReportFilter{
		IsStudent: &isStudent, YearGroups: []int{9}, FormGroups: []string{"9 A"}, Surname: "lov",
		OrderField: "total_hours", OrderDirection: "desc", Page: 3, PageSize: 200,
	}, repo.Calls[0].Arguments.Get(1))
}

func TestGetPostReportsAttendance_DefaultsAndEmptyResult(t *testing.T) {
	for name, order := range map[string]*PostReportsAttendanceOrder{"no order": nil, "empty order": {}} {
		t.Run(name, func(t *testing.T) {
			api, repo := attendanceAPI(&provider.AttendanceReport{}, nil)
			resp, err := api.GetPostReportsAttendance(&PostReportsAttendanceRequest{From: "2026-09-01", To: "2026-09-01", Order: order})
			require.NoError(t, err)
			assert.Equal(t,
				provider.VisitReportFilter{OrderField: "surname", OrderDirection: "asc", Page: 1, PageSize: 20},
				repo.Calls[0].Arguments.Get(1))

			body, err := json.Marshal(resp)
			require.NoError(t, err)
			assert.JSONEq(t, `{
				"page":1,"limit":20,"total":0,"total_pages":0,"days_covered":1,"school_days":["2026-09-01"],"data":[],
				"per_day":[{"date":"2026-09-01","present":0}],
				"summary":{"avg_hours_per_day":0,"avg_clear_hours_per_day":0,"late_arrivals":0,"absences":0}
			}`, string(body))
		})
	}
}

func TestGetPostReportsAttendance_WeekendOnly(t *testing.T) {
	api, _ := attendanceAPI(&provider.AttendanceReport{Total: 1, Visitors: []provider.AttendanceVisitor{{ID: 1, Name: "Ada"}}}, nil)
	resp, err := api.GetPostReportsAttendance(&PostReportsAttendanceRequest{From: "2026-09-05", To: "2026-09-06"})
	require.NoError(t, err)
	assert.Zero(t, resp.DaysCovered)
	assert.Equal(t, []string{}, resp.SchoolDays)
	assert.Equal(t, []AttendancePerDay{}, resp.PerDay)
	assert.Equal(t, []AttendanceDay{}, resp.Data[0].Days)
	assert.Equal(t, AttendanceSummary{}, resp.Summary)
}

func TestGetPostReportsAttendance_RangeLimit(t *testing.T) {
	api, _ := attendanceAPI(&provider.AttendanceReport{}, nil)
	_, err := api.GetPostReportsAttendance(&PostReportsAttendanceRequest{From: "2026-09-01", To: "2026-10-15"})
	assert.NoError(t, err, "45 days")

	for _, req := range []PostReportsAttendanceRequest{
		{From: "2026-09-01", To: "2026-10-16"},
		{From: "2026-10-16", To: "2026-09-01"},
	} {
		_, err = api.GetPostReportsAttendance(&req)
		assert.ErrorIs(t, err, ErrInvalidRequestFormat)
		assert.ErrorContains(t, err, "must not exceed 45 days")
	}
}

func TestGetPostReportsAttendance_InvalidRequest(t *testing.T) {
	valid := PostReportsAttendanceRequest{From: "2026-09-01", To: "2026-09-02"}
	cases := map[string]func(r *PostReportsAttendanceRequest){
		"from":  func(r *PostReportsAttendanceRequest) { r.From = "01.09.2026" },
		"to":    func(r *PostReportsAttendanceRequest) { r.To = "" },
		"page":  func(r *PostReportsAttendanceRequest) { r.Page = MaxReportsVisitsPage + 1 },
		"limit": func(r *PostReportsAttendanceRequest) { r.Limit = 201 },
		"surname": func(r *PostReportsAttendanceRequest) {
			r.Filters = &PostReportsAttendanceFilters{Surname: strings.Repeat("a", 65)}
		},
		"field":     func(r *PostReportsAttendanceRequest) { r.Order = &PostReportsAttendanceOrder{Field: "visit_date"} },
		"direction": func(r *PostReportsAttendanceRequest) { r.Order = &PostReportsAttendanceOrder{Direction: "up"} },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			req := valid
			change(&req)
			api, repo := attendanceAPI(&provider.AttendanceReport{}, nil)
			resp, err := api.GetPostReportsAttendance(&req)
			assert.ErrorIs(t, err, ErrInvalidRequestFormat)
			assert.Nil(t, resp)
			repo.AssertNotCalled(t, "GetAttendanceReport", mock.Anything, mock.Anything)
		})
	}
}

func TestGetPostReportsAttendance_DependencyErrors(t *testing.T) {
	boom := errors.New("boom")
	req := &PostReportsAttendanceRequest{From: "2026-09-01", To: "2026-09-02"}

	api, _ := attendanceAPI(nil, boom)
	_, err := api.GetPostReportsAttendance(req)
	assert.ErrorIs(t, err, boom)

	settings := new(providertest.SettingsRepositoryMock)
	settings.On("Get", mock.Anything).Return("", false, boom)
	_, err = (&AdminAPI{SettingsRepo: settings}).GetPostReportsAttendance(req)
	assert.ErrorIs(t, err, boom)
	assert.NotErrorIs(t, err, ErrInvalidRequestFormat)
}

func TestBuildAttendanceRows_CreationDay(t *testing.T) {
	berlin := useBerlin(t)
	day := newSchoolDay(utcDate(2026, 9, 1), 9*time.Hour, time.Date(2026, 9, 5, 0, 0, 0, 0, berlin))
	midnight := time.Date(2026, 9, 2, 0, 0, 0, 0, berlin)
	cases := []struct {
		name      string
		createdAt *time.Time
		want      int
	}{
		{name: "unknown", want: 1},
		{name: "one second before the day ends", createdAt: timePtr(midnight.Add(-time.Second).UTC()), want: 1},
		{name: "exactly when the next day starts", createdAt: timePtr(midnight.UTC()), want: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows := buildAttendanceRows([]provider.SchoolDay{day}, &provider.AttendanceReport{
				Visitors: []provider.AttendanceVisitor{{ID: 1, CreatedAt: tc.createdAt}},
			})
			assert.Len(t, rows[0].Days, tc.want)
		})
	}
}
