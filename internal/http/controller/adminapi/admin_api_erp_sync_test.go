package adminapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/buzyka/imlate/internal/config"
	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/erp"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/buzyka/imlate/internal/domain/provider/providertest"
	usecase "github.com/buzyka/imlate/internal/usecase/adminapi"
	"github.com/buzyka/imlate/internal/usecase/tracking"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"
)

type failingERPFactory struct{}

func (failingERPFactory) NewClient(context.Context) (erp.Client, error) {
	return nil, errors.New("technical details")
}

// The scan is saved, so a failed ERP must not turn the answer into an error.
func TestManualTrackHandler_ERPFails(t *testing.T) {
	visitors, tracks, controller := setupTrackTest()
	syncErrors := new(providertest.ERPSyncErrorRepositoryMock)
	controller.ERPSync = &tracking.ERPSync{
		Cfg:       &config.Config{ERPIntegrationEnabled: true, ISAMSBaseURL: "u", ISAMSAPIClientID: "i", ISAMSAPIClientSecret: "s"},
		Tracker:   &tracking.StudentTracker{ERPFactory: failingERPFactory{}},
		ErrorRepo: syncErrors,
		Logger:    zap.NewNop().Sugar(),
	}
	visitor := &entity.Visitor{Id: 7, IsStudent: true, ErpSchoolID: "S1", ErpDivisions: []int32{1}}
	visitors.On("FindById", int32(7)).Return(visitor, nil)
	tracks.On("Store", mock.Anything).Return(&entity.VisitTrack{Id: 46, VisitorId: 7, Visitor: visitor, CreatedAt: time.Now()}, nil)
	tracks.On("CountEventsByVisitorIdSince", int32(7), mock.Anything).Return(1, nil)
	syncErrors.On("Create", mock.MatchedBy(func(e *entity.ERPSyncError) bool {
		return *e.TrackID == 46 && e.Source == entity.ERPSyncSourceManual
	})).Return(int64(123), nil).Once()

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set("id", &entity.User{ID: uuid.New()})
	c.Request = httptest.NewRequest(http.MethodPost, "/admin-api/track/visit", strings.NewReader(`{"visitor_id":7}`))
	controller.ManualTrackHandler()(c)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"track_type":"sign-in"`)
	assert.Contains(t, w.Body.String(), `"erp_sync":{"status":"failed","error_type":"client_init",`+
		`"message":"Track saved, but it may not have been recorded in iSAMS: connection to iSAMS failed.","log_id":123}`)
	assert.NotContains(t, w.Body.String(), "technical details")
	syncErrors.AssertExpectations(t)
}

func TestERPSyncErrorsReportHandler(t *testing.T) {
	const body = `{"from":"2026-12-31","to":"2026-12-31"}`
	for name, tc := range map[string]struct {
		body   string
		err    error
		status int
		want   string
	}{
		"success":       {body, nil, http.StatusOK, `"error_type_counts":{}`},
		"not JSON":      {"{", nil, http.StatusBadRequest, "invalid request body"},
		"invalid range": {"{}", nil, http.StatusBadRequest, "invalid 'from' date"},
		"repository":    {body, errors.New("db"), http.StatusInternalServerError, "failed to get erp sync errors"},
	} {
		t.Run(name, func(t *testing.T) {
			repo := new(providertest.ERPSyncErrorRepositoryMock)
			repo.On("GetReport", mock.Anything).Return(&provider.ERPSyncErrorReport{}, tc.err)
			controller := &AdminAPIController{AdminAPI: &usecase.AdminAPI{ERPSyncErrorRepo: repo}}
			gin.SetMode(gin.TestMode)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
			controller.ERPSyncErrorsReportHandler()(c)
			assert.Equal(t, tc.status, w.Code)
			assert.Contains(t, w.Body.String(), tc.want)
		})
	}
}
