package adminapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/buzyka/imlate/internal/domain/provider/providertest"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestReportsExportHandlers(t *testing.T) {
	const day = `{"from":"2026-09-01","to":"2026-09-01","filters":{"surname":"love"},"order":{"field":"surname","direction":"desc"}}`
	cases := []struct {
		name     string
		body     string
		repoErr  error
		wantCode int
		wantBody string
	}{
		{name: "success", body: day, wantCode: http.StatusOK},
		{name: "broken JSON", body: `{`, wantCode: http.StatusBadRequest, wantBody: "invalid request body"},
		{name: "range too long", body: `{"from":"2026-01-01","to":"2026-09-01"}`, wantCode: http.StatusBadRequest, wantBody: "must not exceed 45 days"},
		{name: "repository error", body: day, repoErr: errors.New("boom"), wantCode: http.StatusInternalServerError, wantBody: "boom"},
	}
	reports := []struct {
		name, filename, content string
		handler                 func(*AdminAPIController) gin.HandlerFunc
	}{
		{
			name: "visits", filename: "fire-report-2026-09-01.csv", handler: (*AdminAPIController).VisitsReportsExportHandler,
			content: "\xEF\xBB\xBF#,Name,Surname,Form group,Last activity,Student,Status\n1,Ada,Lovelace,,2026-09-01,true,Signed in\n",
		},
		{
			name: "attendance", filename: "attendance-report-2026-09-01.csv", handler: (*AdminAPIController).AttendanceReportsExportHandler,
			content: "\xEF\xBB\xBF#,Surname & First Name,2026-09-01,Total hours\n1,Lovelace Ada,Absent,0.0\n",
		},
	}
	for _, report := range reports {
		for _, tc := range cases {
			t.Run(report.name+" "+tc.name, func(t *testing.T) {
				mockRepo, controller := setupReportsTest()
				settings := new(providertest.SettingsRepositoryMock)
				settings.On("Get", mock.Anything).Return("", false, nil)
				controller.AdminAPI.SettingsRepo = settings
				core, logs := observer.New(zap.InfoLevel)
				controller.Logger = zap.New(core).Sugar()
				mockRepo.On("EachVisitReportRow", mock.Anything, mock.Anything, mock.Anything).Return(
					[]provider.VisitReportRow{{VisitDate: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), Name: "Ada", Surname: "Lovelace", IsStudent: true, SignStatus: "signed_in"}}, tc.repoErr)
				mockRepo.On("EachAttendanceBatch", mock.Anything, mock.Anything).Return(
					[]*provider.AttendanceReport{{Visitors: []provider.AttendanceVisitor{{ID: 1, Name: "Ada", Surname: "Lovelace"}}}}, tc.repoErr)

				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Set("id", &entity.User{UserName: "head"})
				c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
				report.handler(controller)(c)

				assert.Equal(t, tc.wantCode, w.Code)
				if tc.wantCode != http.StatusOK {
					assert.Contains(t, w.Body.String(), tc.wantBody)
					assert.Equal(t, "application/json; charset=utf-8", w.Header().Get("Content-Type"))
					assert.Empty(t, w.Header().Get("Content-Disposition"))
					assert.Zero(t, logs.Len())
					return
				}
				assert.Equal(t, report.content, w.Body.String())
				assert.Equal(t, "text/csv; charset=utf-8", w.Header().Get("Content-Type"))
				assert.Equal(t, `attachment; filename="`+report.filename+`"`, w.Header().Get("Content-Disposition"))
				require.Equal(t, 1, logs.Len())
				entry := logs.All()[0]
				assert.Equal(t, "report exported", entry.Message)
				fields := entry.ContextMap()
				assert.Equal(t, "head", fields["admin"])
				assert.Equal(t, report.name, fields["report"])
				assert.EqualValues(t, 1, fields["rows"])
				logged, err := json.Marshal(fields["request"])
				require.NoError(t, err)
				assert.Contains(t, string(logged), `"from":"2026-09-01","to":"2026-09-01"`)
				assert.Contains(t, string(logged), `"surname":"love"`)
				assert.Contains(t, string(logged), `"order":{"field":"surname","direction":"desc"}`)
			})
		}
	}
}

func TestLogReportExport_WithoutLogger(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	assert.NotPanics(t, func() { (&AdminAPIController{}).logReportExport(c, "visits", nil, 0) })
}
