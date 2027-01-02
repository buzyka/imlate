package tracking

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/provider/providertest"
	"github.com/buzyka/imlate/internal/infrastructure/integration/isams"
	"github.com/buzyka/imlate/internal/infrastructure/util"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"
)

func apiError(status int, body string) error {
	return &isams.APIError{Operation: "op", Method: "PUT", Path: "/p", StatusCode: status, Body: body}
}

func tokenError(status int, body string) error {
	return &oauth2.RetrieveError{
		Response: &http.Response{StatusCode: status, Status: http.StatusText(status)}, Body: []byte(body),
	}
}

var errTimeout = &url.Error{Op: "Get", URL: "https://isams/periods", Err: context.DeadlineExceeded}

// at is a time of today, because util.SetCurrentTime changes only the clock.
func at(hour, minute int) time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, time.UTC)
}

// expectDay sets up a main period, two lessons that have started by 9:30 and one that has not.
func expectDay(env *trackingTestEnv) {
	util.SetCurrentTime(9, 30)
	env.mockFactory.On("NewClient", mock.Anything).Return(env.mockClient, nil)
	env.mockClient.On("GetCurrentRegistrationPeriodsForDivision", int32(1)).Return(&isams.RegistrationPeriodsResponse{
		RegistrationPeriods: []isams.RegistrationPeriod{
			makePeriod(100, "AM", "AM", at(7, 37), at(7, 40), at(7, 55)),
			makePeriod(101, "P1", "LESSON", at(8, 0), at(8, 0), at(8, 59)),
			makePeriod(102, "P2", "LESSON", at(9, 0), at(9, 0), at(9, 59)),
			makePeriod(103, "P3", "LESSON", at(10, 0), at(10, 0), at(10, 59)),
		},
	}, nil)
}

func expectStatus(env *trackingTestEnv, periodID int32, err error) {
	if err != nil {
		env.mockClient.On("GetRegistrationStatusForStudent", "S1", periodID).Return(nil, err)
		return
	}
	env.mockClient.On("GetRegistrationStatusForStudent", "S1", periodID).
		Return(&isams.RegistrationStatus{SchoolID: "S1", RegistrationPeriodID: periodID}, nil)
}

func expectPut(env *trackingTestEnv, periodID int32, err error) {
	env.mockClient.On("PutRegistration", "S1", periodID, mock.Anything).Return(err).Once()
}

func ptr[T any](v T) *T { return &v }

func TestTrack_NoDivisions(t *testing.T) {
	env := prepareTrackingTestEnv(t)
	syncErr := env.tracker.Track(context.Background(), &entity.Visitor{ErpSchoolID: "S1", ErpDivisions: []int32{0}})
	assert.Equal(t, &SyncError{Type: entity.ERPSyncStudentScheduleNotFound, Message: "the student has no iSAMS division"}, syncErr)
	env.mockFactory.AssertNotCalled(t, "NewClient", mock.Anything)
}

func TestTrack_ClientErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want *SyncError
	}{
		"credentials": {tokenError(401, `{"error":"invalid_client"}`), &SyncError{
			Type: entity.ERPSyncClientInit, Message: "failed to get an iSAMS access token: Unauthorized",
			StatusCode: ptr(401), Response: ptr(`{"error":"invalid_client"}`)}},
		"server error": {tokenError(503, "down"), &SyncError{
			Type: entity.ERPSyncConnection, Message: "failed to get an iSAMS access token: Service Unavailable",
			StatusCode: ptr(503), Response: ptr("down")}},
		"timeout": {errTimeout, &SyncError{
			Type: entity.ERPSyncConnection, Message: `failed to create ERP client: Get "https://isams/periods": context deadline exceeded`}},
	} {
		t.Run(name, func(t *testing.T) {
			env := prepareTrackingTestEnv(t)
			env.mockFactory.On("NewClient", mock.Anything).Return(nil, tc.err)
			assert.Equal(t, tc.want, env.tracker.Track(context.Background(), makeVisitor()))
		})
	}
}

func TestTrack_AllDivisionsFail(t *testing.T) {
	for name, tc := range map[string]struct {
		err      error
		wantType entity.ERPSyncErrorType
	}{
		"timeout":      {errTimeout, entity.ERPSyncConnection},
		"server error": {apiError(500, "oops"), entity.ERPSyncConnection},
		"forbidden":    {apiError(403, "no"), entity.ERPSyncPeriodsUnavailable},
		// The token can be rejected in the middle, wrapped in a transport error.
		"token": {&url.Error{Op: "Get", URL: "u", Err: tokenError(401, "no")}, entity.ERPSyncPeriodsUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			env := prepareTrackingTestEnv(t)
			env.mockFactory.On("NewClient", mock.Anything).Return(env.mockClient, nil)
			env.mockClient.On("GetCurrentRegistrationPeriodsForDivision", int32(1)).Return(nil, tc.err)
			env.mockClient.On("GetCurrentRegistrationPeriodsForDivision", int32(2)).Return(nil, errors.New("second"))

			syncErr := env.tracker.Track(context.Background(), &entity.Visitor{ErpSchoolID: "S1", ErpDivisions: []int32{1, 2}})
			require.NotNil(t, syncErr)
			assert.Equal(t, tc.wantType, syncErr.Type)
			assert.NotContains(t, syncErr.Message, "second")
			assert.Nil(t, syncErr.PeriodID)
		})
	}
}

func TestTrack_SomeDivisionsFail(t *testing.T) {
	env := prepareTrackingTestEnv(t)
	env.mockFactory.On("NewClient", mock.Anything).Return(env.mockClient, nil)
	env.mockClient.On("GetCurrentRegistrationPeriodsForDivision", int32(1)).Return(nil, apiError(500, "oops"))
	env.mockClient.On("GetCurrentRegistrationPeriodsForDivision", int32(2)).Return(&isams.RegistrationPeriodsResponse{}, nil)

	syncErr := env.tracker.Track(context.Background(), &entity.Visitor{ErpSchoolID: "S1", ErpDivisions: []int32{0, 1, 2}})
	assert.Equal(t, &SyncError{
		Type: entity.ERPSyncConnection,
		Message: "main registration period not found: expected default period AM; some divisions were skipped: " +
			"division 1: op: PUT /p: 500 Internal Server Error",
		StatusCode: ptr(500),
		Response:   ptr("oops"),
	}, syncErr)
}

func TestTrack_DivisionRejectedAndNoMainPeriod(t *testing.T) {
	env := prepareTrackingTestEnv(t)
	env.mockFactory.On("NewClient", mock.Anything).Return(env.mockClient, nil)
	env.mockClient.On("GetCurrentRegistrationPeriodsForDivision", int32(1)).Return(nil, apiError(404, "gone"))
	env.mockClient.On("GetCurrentRegistrationPeriodsForDivision", int32(2)).Return(&isams.RegistrationPeriodsResponse{}, nil)

	syncErr := env.tracker.Track(context.Background(), &entity.Visitor{ErpSchoolID: "S1", ErpDivisions: []int32{1, 2}})
	require.NotNil(t, syncErr)
	assert.Equal(t, entity.ERPSyncNoRegistrationPeriod, syncErr.Type)
}

// Every failure counts, not only the first one.
func TestTrack_MixedDivisionFailuresAndNoMainPeriod(t *testing.T) {
	env := prepareTrackingTestEnv(t)
	env.mockFactory.On("NewClient", mock.Anything).Return(env.mockClient, nil)
	env.mockClient.On("GetCurrentRegistrationPeriodsForDivision", int32(1)).Return(nil, apiError(404, "gone"))
	env.mockClient.On("GetCurrentRegistrationPeriodsForDivision", int32(2)).Return(nil, errTimeout)
	env.mockClient.On("GetCurrentRegistrationPeriodsForDivision", int32(3)).Return(&isams.RegistrationPeriodsResponse{}, nil)

	syncErr := env.tracker.Track(context.Background(), &entity.Visitor{ErpSchoolID: "S1", ErpDivisions: []int32{1, 2, 3}})
	require.NotNil(t, syncErr)
	assert.Equal(t, entity.ERPSyncConnection, syncErr.Type)
	assert.Nil(t, syncErr.StatusCode)
	assert.Contains(t, syncErr.Message, "division 1: ")
	assert.Contains(t, syncErr.Message, "division 2: ")
}

func TestTrack_SkippedDivisionIsPartial(t *testing.T) {
	env := prepareTrackingTestEnv(t)
	expectDay(env)
	env.mockClient.On("GetCurrentRegistrationPeriodsForDivision", int32(2)).Return(nil, apiError(500, "oops"))
	for _, id := range []int32{100, 101, 102} {
		expectStatus(env, id, nil)
		expectPut(env, id, nil)
	}

	syncErr := env.tracker.Track(context.Background(), &entity.Visitor{ErpSchoolID: "S1", ErpDivisions: []int32{1, 2}})
	assert.Equal(t, &SyncError{
		Type:       entity.ERPSyncPartial,
		Message:    "main registration was sent; some divisions were skipped: division 2: op: PUT /p: 500 Internal Server Error",
		StatusCode: ptr(500),
		Response:   ptr("oops"),
		MainSent:   true,
	}, syncErr)
	env.mockClient.AssertExpectations(t)
}

// Nothing had to be sent, so the unread division changes nothing.
func TestTrack_SkippedDivisionAndNothingToSend(t *testing.T) {
	env := prepareTrackingTestEnv(t)
	expectDay(env)
	env.mockClient.On("GetCurrentRegistrationPeriodsForDivision", int32(2)).Return(nil, apiError(500, "oops"))
	env.mockClient.On("GetRegistrationStatusForStudent", "S1", int32(100)).
		Return(&isams.RegistrationStatus{SchoolID: "S1", RegistrationPeriodID: 100, IsRegistered: 1, IsPresent: true}, nil)

	assert.Nil(t, env.tracker.Track(context.Background(), &entity.Visitor{ErpSchoolID: "S1", ErpDivisions: []int32{1, 2}}))
	env.mockClient.AssertNotCalled(t, "PutRegistration", mock.Anything, mock.Anything, mock.Anything)
}

func TestTrack_CutResponseIsConnectionError(t *testing.T) {
	env := prepareTrackingTestEnv(t)
	env.mockFactory.On("NewClient", mock.Anything).Return(env.mockClient, nil)
	env.mockClient.On("GetCurrentRegistrationPeriodsForDivision", int32(1)).Return(nil, io.ErrUnexpectedEOF)

	syncErr := env.tracker.Track(context.Background(), makeVisitor())
	require.NotNil(t, syncErr)
	assert.Equal(t, entity.ERPSyncConnection, syncErr.Type)
}

func TestTrack_SkippedDivisionIsInEveryMessage(t *testing.T) {
	env := prepareTrackingTestEnv(t)
	expectDay(env)
	env.mockClient.On("GetCurrentRegistrationPeriodsForDivision", int32(2)).Return(nil, errTimeout)
	expectStatus(env, 100, nil)
	expectPut(env, 100, apiError(400, "why"))

	syncErr := env.tracker.Track(context.Background(), &entity.Visitor{ErpSchoolID: "S1", ErpDivisions: []int32{1, 2}})
	require.NotNil(t, syncErr)
	assert.Equal(t, entity.ERPSyncRejected, syncErr.Type)
	assert.Equal(t, `op: PUT /p: 400 Bad Request; some divisions were skipped: division 2: Get "https://isams/periods": context deadline exceeded`, syncErr.Message)
}

// With two main periods the status and the update must use the same one,
// otherwise the scan would be reported as sent although nothing was.
func TestTrack_TwoMainPeriods(t *testing.T) {
	for range 50 {
		env := prepareTrackingTestEnv(t)
		util.SetCurrentTime(7, 50)
		env.mockFactory.On("NewClient", mock.Anything).Return(env.mockClient, nil)
		env.mockClient.On("GetCurrentRegistrationPeriodsForDivision", int32(1)).Return(&isams.RegistrationPeriodsResponse{
			RegistrationPeriods: []isams.RegistrationPeriod{
				makePeriod(200, "AM 2", "AM", at(8, 0), at(8, 0), at(8, 10)),
				makePeriod(300, "AM 1", "AM", at(7, 37), at(7, 40), at(7, 55)),
			},
		}, nil)
		expectStatus(env, 300, nil)
		expectPut(env, 300, nil)

		assert.Nil(t, env.tracker.Track(context.Background(), makeVisitor()))
		env.mockClient.AssertExpectations(t)
	}
}

func TestTrack_MainStatusFails_SendsNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want *SyncError
	}{
		"client error": {apiError(404, "none"), &SyncError{Type: entity.ERPSyncStatusUnavailable, PeriodID: ptr(int32(100)),
			Message: "op: PUT /p: 404 Not Found", StatusCode: ptr(404), Response: ptr("none")}},
		"server error": {apiError(502, ""), &SyncError{Type: entity.ERPSyncConnection, PeriodID: ptr(int32(100)),
			Message: "op: PUT /p: 502 Bad Gateway", StatusCode: ptr(502), Response: ptr("")}},
	} {
		t.Run(name, func(t *testing.T) {
			env := prepareTrackingTestEnv(t)
			expectDay(env)
			expectStatus(env, 100, tc.err)
			assert.Equal(t, tc.want, env.tracker.Track(context.Background(), makeVisitor()))
			env.mockClient.AssertNotCalled(t, "PutRegistration", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func TestTrack_MainUpdateFails(t *testing.T) {
	for status, wantType := range map[int]entity.ERPSyncErrorType{
		400: entity.ERPSyncRejected, 500: entity.ERPSyncConnection, 302: entity.ERPSyncInternal,
	} {
		env := prepareTrackingTestEnv(t)
		expectDay(env)
		expectStatus(env, 100, nil)
		expectPut(env, 100, apiError(status, "why"))

		syncErr := env.tracker.Track(context.Background(), makeVisitor())
		require.NotNil(t, syncErr)
		assert.Equal(t, wantType, syncErr.Type)
		assert.Equal(t, ptr(int32(100)), syncErr.PeriodID)
		assert.Equal(t, ptr(status), syncErr.StatusCode)
		assert.Equal(t, ptr("why"), syncErr.Response)
		assert.False(t, syncErr.MainSent)
	}
}

func TestTrack_Lessons(t *testing.T) {
	const prefix = "main registration was sent, sent lesson periods: "
	type results struct{ status, put error }
	notCalled := errors.New("not called")
	for name, tc := range map[string]struct {
		first, second results
		want          *SyncError
	}{
		"all sent": {},
		"one rejected, the other sent": {
			first: results{put: apiError(422, "bad")},
			want: &SyncError{Type: entity.ERPSyncPartial, PeriodID: ptr(int32(101)), StatusCode: ptr(422), Response: ptr("bad"),
				Message: prefix + "[102], failed: period 101: op: PUT /p: 422 Unprocessable Entity"},
		},
		"one unreadable, the other sent": {
			first: results{status: apiError(500, "oops"), put: notCalled},
			want: &SyncError{Type: entity.ERPSyncPartial, PeriodID: ptr(int32(101)), StatusCode: ptr(500), Response: ptr("oops"),
				Message: prefix + "[102], failed: period 101: op: PUT /p: 500 Internal Server Error"},
		},
		"token rejected while reading, the other sent": {
			first: results{status: &url.Error{Op: "Get", URL: "u", Err: tokenError(401, "no")}, put: notCalled},
			want: &SyncError{Type: entity.ERPSyncPartial, PeriodID: ptr(int32(101)), StatusCode: ptr(401), Response: ptr("no"),
				Message: prefix + "[102], failed: period 101: failed to get an iSAMS access token: Unauthorized"},
		},
		"both rejected": {
			first: results{put: errors.New("a")}, second: results{put: errors.New("b")},
			want: &SyncError{Type: entity.ERPSyncPartial, PeriodID: ptr(int32(101)),
				Message: prefix + "[], failed: period 101: a; period 102: b"},
		},
		"no answer while reading stops": {
			first: results{status: errTimeout, put: notCalled}, second: results{status: notCalled, put: notCalled},
			want: &SyncError{Type: entity.ERPSyncPartial, PeriodID: ptr(int32(101)),
				Message: prefix + `[], not tried: [102], failed: period 101: Get "https://isams/periods": context deadline exceeded`},
		},
		"no answer from the second while reading": {
			first: results{put: notCalled}, second: results{status: errTimeout, put: notCalled},
			want: &SyncError{Type: entity.ERPSyncPartial, PeriodID: ptr(int32(102)),
				Message: prefix + `[], not tried: [101], failed: period 102: Get "https://isams/periods": context deadline exceeded`},
		},
		"no answer while sending stops": {
			first: results{put: errTimeout}, second: results{put: notCalled},
			want: &SyncError{Type: entity.ERPSyncPartial, PeriodID: ptr(int32(101)),
				Message: prefix + `[], not tried: [102], failed: period 101: Get "https://isams/periods": context deadline exceeded`},
		},
	} {
		t.Run(name, func(t *testing.T) {
			env := prepareTrackingTestEnv(t)
			expectDay(env)
			expectStatus(env, 100, nil)
			expectPut(env, 100, nil)
			// The mock panics on a call without an expectation, so notCalled and the
			// lesson 103, which has not started, are checked too.
			for id, r := range map[int32]results{101: tc.first, 102: tc.second} {
				if r.status != notCalled {
					expectStatus(env, id, r.status)
				}
				if r.put != notCalled {
					expectPut(env, id, r.put)
				}
			}
			if tc.want != nil {
				tc.want.MainSent = true
			}
			assert.Equal(t, tc.want, env.tracker.Track(context.Background(), makeVisitor()))
			env.mockClient.AssertExpectations(t)
		})
	}
}

func TestAttendanceErrorType(t *testing.T) {
	assert.Equal(t, entity.ERPSyncStudentScheduleNotFound, attendanceErrorType(entity.ErrorStudentSchedulePeriodNotFound))
}

func TestCutText(t *testing.T) {
	assert.Equal(t, "ab", cutText("a\xffb"))
	assert.Equal(t, strings.Repeat("a", maxErrorTextSize-1), cutText(strings.Repeat("a", maxErrorTextSize-1)+"ü"))
}

func newERPSync(t *testing.T) (*ERPSync, *trackingTestEnv, *providertest.ERPSyncErrorRepositoryMock) {
	env := prepareTrackingTestEnv(t)
	cfg := *env.tracker.Cfg
	cfg.ERPIntegrationEnabled, cfg.ISAMSBaseURL, cfg.ISAMSAPIClientID, cfg.ISAMSAPIClientSecret = true, "u", "i", "s"
	repo := new(providertest.ERPSyncErrorRepositoryMock)
	return &ERPSync{Cfg: &cfg, Tracker: env.tracker, ErrorRepo: repo, Logger: env.tracker.Logger}, env, repo
}

func studentTrack() *entity.VisitTrack {
	adminID := uuid.New()
	visitor := makeVisitor()
	visitor.IsStudent = true
	return &entity.VisitTrack{Id: 46, VisitorId: visitor.Id, Visitor: visitor, AdminID: &adminID, SignedIn: true, CreatedAt: at(8, 17)}
}

func TestSyncTrack_Skipped(t *testing.T) {
	for name, change := range map[string]func(s *ERPSync, track *entity.VisitTrack){
		"not a student":   func(_ *ERPSync, track *entity.VisitTrack) { track.Visitor.IsStudent = false },
		"no ERP ID":       func(_ *ERPSync, track *entity.VisitTrack) { track.Visitor.ErpSchoolID = "" },
		"integration off": func(s *ERPSync, _ *entity.VisitTrack) { s.Cfg.ERPIntegrationEnabled = false },
	} {
		t.Run(name, func(t *testing.T) {
			sync, env, repo := newERPSync(t)
			track := studentTrack()
			change(sync, track)
			assert.Equal(t, SyncResult{Status: SyncStatusSkipped}, sync.SyncTrack(context.Background(), track, entity.ERPSyncSourceKiosk))
			assert.Empty(t, env.mockFactory.Calls)
			assert.Empty(t, repo.Calls)
		})
	}
}

func TestSyncTrack_OK(t *testing.T) {
	sync, env, repo := newERPSync(t)
	expectDay(env)
	env.mockClient.On("GetRegistrationStatusForStudent", "S1", int32(100)).
		Return(&isams.RegistrationStatus{IsRegistered: 1, IsPresent: true}, nil)

	assert.Equal(t, SyncResult{Status: SyncStatusOK}, sync.SyncTrack(context.Background(), studentTrack(), entity.ERPSyncSourceKiosk))
	assert.Empty(t, repo.Calls)
}

func TestSyncTrack_FailedIsLogged(t *testing.T) {
	sync, env, repo := newERPSync(t)
	expectDay(env)
	expectStatus(env, 100, nil)
	expectPut(env, 100, apiError(400, "secret details"))
	track := studentTrack()
	repo.On("Create", &entity.ERPSyncError{
		TrackID: ptr(int64(46)), VisitorID: 1, ErpSchoolID: ptr("S1"), Source: entity.ERPSyncSourceManual,
		AdminID: track.AdminID, SignedIn: ptr(true), TrackTime: ptr(at(8, 17)),
		Type: entity.ERPSyncRejected, PeriodID: ptr(int32(100)), Message: "op: PUT /p: 400 Bad Request",
		StatusCode: ptr(400), Response: ptr("secret details"),
	}).Return(int64(123), nil).Once()

	assert.Equal(t, SyncResult{
		Status: SyncStatusFailed, ErrorType: entity.ERPSyncRejected, LogID: 123,
		Message: "Track saved, but it may not have been recorded in iSAMS: iSAMS rejected the update.",
	}, sync.SyncTrack(context.Background(), track, entity.ERPSyncSourceManual))
	repo.AssertExpectations(t)
	assert.Equal(t, 1, env.logs.FilterMessage("Scan was not sent to ERP").Len())
}

func TestSyncTrack_LogFails(t *testing.T) {
	sync, env, repo := newERPSync(t)
	env.mockFactory.On("NewClient", mock.Anything).Return(nil, errTimeout)
	repo.On("Create", mock.Anything).Return(int64(0), errors.New("db is down"))

	result := sync.SyncTrack(context.Background(), studentTrack(), entity.ERPSyncSourceKiosk)
	assert.Equal(t, SyncStatusFailed, result.Status)
	assert.Equal(t, entity.ERPSyncConnection, result.ErrorType)
	assert.Zero(t, result.LogID)
	assert.Equal(t, 1, env.logs.FilterMessage("Scan was not sent to ERP").Len())
	assert.Equal(t, 1, env.logs.FilterMessage("ERP sync error was not saved to the log").Len())
}

func TestUserMessage(t *testing.T) {
	for errorType, want := range map[entity.ERPSyncErrorType]string{
		entity.ERPSyncClientInit:              "connection to iSAMS failed",
		entity.ERPSyncConnection:              "connection to iSAMS failed",
		entity.ERPSyncPeriodsUnavailable:      "iSAMS is unavailable",
		entity.ERPSyncStatusUnavailable:       "iSAMS is unavailable",
		entity.ERPSyncNoRegistrationPeriod:    "no registration period in iSAMS right now",
		entity.ERPSyncStudentScheduleNotFound: "no schedule in iSAMS",
		entity.ERPSyncRejected:                "iSAMS rejected the update",
		entity.ERPSyncInternal:                "an internal error occurred",
	} {
		message := userMessage(&SyncError{Type: errorType, Message: "technical"})
		assert.Contains(t, message, want)
		assert.Contains(t, message, "Track saved, but")
		assert.NotContains(t, message, "technical")
	}
	assert.Contains(t, userMessage(&SyncError{Type: entity.ERPSyncPartial, MainSent: true}), "only a part of it was recorded")
}
