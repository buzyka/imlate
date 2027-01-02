package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/buzyka/imlate/internal/config"
	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/buzyka/imlate/internal/domain/provider/providertest"
	"github.com/buzyka/imlate/internal/usecase/adminapi"
	"github.com/buzyka/imlate/internal/usecase/reportaggregator"
	themeview "github.com/buzyka/imlate/internal/usecase/theme"
	"github.com/buzyka/imlate/internal/usecase/tracking"
	"github.com/gin-gonic/gin"
	"github.com/golobby/container/v3"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// The attendance routes must sit behind the same authentication and admin role
// check as the rest of /admin-api, so the real middleware is used here.
func TestAttendanceRoutes_AdminOnly(t *testing.T) {
	const password = "password123"
	users := new(providertest.UserRepositoryMock)
	for name, role := range map[string]entity.UserRole{"admin": entity.UserRoleAdmin, "terminal": entity.UserRoleTerminal} {
		user := &entity.User{ID: uuid.New(), UserName: name, Role: role, IsActive: true}
		require.NoError(t, user.SetPassword(password))
		users.On("FindByUsername", name).Return(user, nil)
		users.On("FindByID", user.ID).Return(user, nil)
	}
	refreshTokens := new(providertest.RefreshTokenRepositoryMock)
	refreshTokens.On("Save", mock.Anything, mock.Anything, mock.Anything).Return(nil)
	settings := new(providertest.SettingsRepositoryMock)
	settings.On("Get", "attendance.late_after").Return("", false, nil).Times(3)
	settings.On("Set", "attendance.late_after", "09:15").Return(nil).Once()

	reports := new(providertest.VisitDailyReportRepositoryMock)
	reports.On("GetAttendanceReport", mock.Anything, mock.Anything).Return(&provider.AttendanceReport{}, nil).Once()
	reports.On("EachVisitReportRow", mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Once()
	reports.On("EachAttendanceBatch", mock.Anything, mock.Anything).Return(nil, nil).Once()

	visitors := new(providertest.VisitorRepositoryMock)
	visitors.On("VisitorExists", int32(42)).Return(true, nil).Once()
	tracks := new(providertest.VisitorTrackRepositoryMock)
	tracks.On("FindVisitorDayTracks", int32(42), mock.Anything).Return(nil, nil).Once()

	syncErrors := new(providertest.ERPSyncErrorRepositoryMock)
	syncErrors.On("GetReport", mock.Anything).Return(&provider.ERPSyncErrorReport{}, nil).Once()

	router := adminRouter(t, users, refreshTokens, &adminapi.AdminAPI{
		SettingsRepo: settings, VisitDailyReportRepo: reports, VisitorRepo: visitors, VisitorTrackRepo: tracks,
		ERPSyncErrorRepo: syncErrors,
	})
	call := func(method, path, token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	login := func(username string) string {
		w := call(http.MethodPost, "/login", "", `{"username":"`+username+`","password":"`+password+`"}`)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var resp struct {
			AccessToken string `json:"access_token"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		return resp.AccessToken
	}

	const path = "/admin-api/settings/attendance"
	const body = `{"late_after":"09:15"}`
	terminal, admin := login("terminal"), login("admin")
	const reportPath = "/admin-api/reports/attendance"
	const visitsExportPath = "/admin-api/reports/visits/export"
	const tracksPath = "/admin-api/visitors/42/tracks"
	const syncErrorsPath = "/admin-api/reports/erp-sync-errors"
	const reportBody = `{"from":"2026-09-01","to":"2026-09-01"}`
	for _, route := range []struct{ method, path, body string }{
		{http.MethodGet, path, ""},
		{http.MethodPut, path, body},
		{http.MethodPost, reportPath, reportBody},
		{http.MethodPost, reportPath + "/export", reportBody},
		{http.MethodPost, visitsExportPath, reportBody},
		{http.MethodGet, tracksPath, ""},
		{http.MethodPost, syncErrorsPath, reportBody},
	} {
		assert.Equal(t, http.StatusUnauthorized, call(route.method, route.path, "", route.body).Code, route)
		assert.Equal(t, http.StatusForbidden, call(route.method, route.path, terminal, route.body).Code, route)
	}
	assert.Empty(t, reports.Calls)
	assert.Empty(t, visitors.Calls)
	assert.Empty(t, tracks.Calls)
	assert.Empty(t, syncErrors.Calls)
	settings.AssertNotCalled(t, "Get", mock.Anything)
	settings.AssertNotCalled(t, "Set", mock.Anything, mock.Anything)

	w := call(http.MethodGet, path, admin, "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"late_after":"09:00"}`, w.Body.String())
	w = call(http.MethodPut, path, admin, body)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, body, w.Body.String())
	w = call(http.MethodPost, reportPath, admin, reportBody)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"school_days":["2026-09-01"]`)
	for _, exportPath := range []string{reportPath + "/export", visitsExportPath} {
		w = call(http.MethodPost, exportPath, admin, reportBody)
		assert.Equal(t, http.StatusOK, w.Code, exportPath)
		assert.Equal(t, "text/csv; charset=utf-8", w.Header().Get("Content-Type"), exportPath)
	}
	w = call(http.MethodGet, tracksPath, admin, "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"tracks":[]`)
	w = call(http.MethodPost, syncErrorsPath, admin, reportBody)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"data":[],"total":0,"page":1,"limit":50,"error_type_counts":{}}`, w.Body.String())
	settings.AssertExpectations(t)
	syncErrors.AssertExpectations(t)
	reports.AssertExpectations(t)
	visitors.AssertExpectations(t)
	tracks.AssertExpectations(t)
}

func adminRouter(t *testing.T, users provider.UserRepository, refreshTokens provider.RefreshTokenRepository, api *adminapi.AdminAPI) *gin.Engine {
	t.Helper()
	oldGlobal := container.Global
	container.Global = container.New()
	t.Cleanup(func() { container.Global = oldGlobal })

	for _, resolver := range []any{
		func() *config.Config {
			return &config.Config{
				AuthTokenSecret:     strings.Repeat("s", 32),
				AuthAccessTokenTTL:  time.Minute,
				AuthRefreshTokenTTL: time.Hour,
			}
		},
		func() provider.UserRepository { return users },
		func() provider.RefreshTokenRepository { return refreshTokens },
		func() provider.VisitorTrackRepository { return new(providertest.VisitorTrackRepositoryMock) },
		func() *adminapi.AdminAPI { return api },
		func() *tracking.ERPSync { return &tracking.ERPSync{} },
		func() *themeview.Service { return &themeview.Service{} },
		func() *reportaggregator.Aggregator { return &reportaggregator.Aggregator{} },
		func() *entity.FireAlarmState { return &entity.FireAlarmState{} },
		func() *zap.SugaredLogger { return zap.NewNop().Sugar() },
	} {
		container.MustSingleton(container.Global, resolver)
	}

	gin.SetMode(gin.TestMode)
	router := gin.New()
	registerAdminRoutes(router)
	return router
}
