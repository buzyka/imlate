package adminapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/buzyka/imlate/internal/domain/provider/providertest"
	usecase "github.com/buzyka/imlate/internal/usecase/adminapi"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func callSettingsHandler(repo *providertest.SettingsRepositoryMock, method, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	controller := &AdminAPIController{AdminAPI: &usecase.AdminAPI{SettingsRepo: repo}}
	handler := controller.GetAttendanceSettingsHandler()
	if method == http.MethodPut {
		handler = controller.UpdateAttendanceSettingsHandler()
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, "/admin-api/settings/attendance", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	handler(c)
	return w
}

func TestGetAttendanceSettingsHandler(t *testing.T) {
	cases := []struct {
		name     string
		value    string
		found    bool
		err      error
		wantCode int
		wantBody string
	}{
		{name: "default", wantCode: http.StatusOK, wantBody: `{"late_after":"09:00"}`},
		{name: "saved", value: "08:30", found: true, wantCode: http.StatusOK, wantBody: `{"late_after":"08:30"}`},
		{
			name: "repository error", err: errors.New("boom"), wantCode: http.StatusInternalServerError,
			wantBody: `{"error":"failed to get attendance settings: boom"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := new(providertest.SettingsRepositoryMock)
			repo.On("Get", "attendance.late_after").Return(tc.value, tc.found, tc.err)

			w := callSettingsHandler(repo, http.MethodGet, "")
			assert.Equal(t, tc.wantCode, w.Code)
			assert.JSONEq(t, tc.wantBody, w.Body.String())
			repo.AssertExpectations(t)
		})
	}
}

func TestUpdateAttendanceSettingsHandler_Success(t *testing.T) {
	repo := new(providertest.SettingsRepositoryMock)
	repo.On("Set", "attendance.late_after", "09:15").Return(nil)

	w := callSettingsHandler(repo, http.MethodPut, `{"late_after":"09:15"}`)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"late_after":"09:15"}`, w.Body.String())
	repo.AssertExpectations(t)
}

func TestUpdateAttendanceSettingsHandler_BadRequest(t *testing.T) {
	for _, body := range []string{
		`{"late_after":"24:00"}`, `{"late_after":"9:00"}`, `{"late_after":""}`, `{"late_after":null}`, `{}`,
		`{"late_after":900}`, `"09:15"`, `{`, ``,
	} {
		t.Run(body, func(t *testing.T) {
			repo := new(providertest.SettingsRepositoryMock) // any call would panic

			w := callSettingsHandler(repo, http.MethodPut, body)
			assert.Equal(t, http.StatusBadRequest, w.Code)
			assert.Contains(t, w.Body.String(), `"error"`)
		})
	}
}

func TestUpdateAttendanceSettingsHandler_RepositoryError(t *testing.T) {
	repo := new(providertest.SettingsRepositoryMock)
	repo.On("Set", "attendance.late_after", "09:15").Return(errors.New("boom"))

	w := callSettingsHandler(repo, http.MethodPut, `{"late_after":"09:15"}`)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}
