package tracker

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
	"github.com/buzyka/imlate/internal/domain/provider/providertest"
	"github.com/buzyka/imlate/internal/usecase/reportaggregator"
	"github.com/buzyka/imlate/internal/usecase/tracking"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"
)

type failingERPFactory struct{}

func (failingERPFactory) NewClient(context.Context) (erp.Client, error) {
	return nil, errors.New("technical details")
}

// The scan is saved, so the terminal must show the student as usual.
func TestFindAndTrackHandler_ERPFails(t *testing.T) {
	visitors := new(providertest.VisitorRepositoryMock)
	tracks := new(providertest.VisitorTrackRepositoryMock)
	syncErrors := new(providertest.ERPSyncErrorRepositoryMock)
	controller := &TrackerController{
		VisitorRepository: visitors,
		TrackRepository:   tracks,
		Aggregator:        &reportaggregator.Aggregator{},
		ERPSync: &tracking.ERPSync{
			Cfg:       &config.Config{ERPIntegrationEnabled: true, ISAMSBaseURL: "u", ISAMSAPIClientID: "i", ISAMSAPIClientSecret: "s"},
			Tracker:   &tracking.StudentTracker{ERPFactory: failingERPFactory{}},
			ErrorRepo: syncErrors,
			Logger:    zap.NewNop().Sugar(),
		},
	}
	visitor := &entity.Visitor{Id: 7, IsStudent: true, ErpSchoolID: "S1", ErpDivisions: []int32{1}}
	visitors.On("FindByKey", "K1").Return(&entity.VisitDetails{Visitor: visitor, Key: "K1"}, nil)
	tracks.On("Store", mock.Anything).Return(&entity.VisitTrack{Id: 46, VisitorId: 7, Visitor: visitor, CreatedAt: time.Now()}, nil)
	tracks.On("CountEventsByVisitorIdSince", int32(7), mock.Anything).Return(1, nil)
	syncErrors.On("Create", mock.MatchedBy(func(e *entity.ERPSyncError) bool {
		return *e.TrackID == 46 && e.Source == entity.ERPSyncSourceKiosk
	})).Return(int64(123), nil).Once()

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/find-and-track", strings.NewReader(`{"visit_key":"K1"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	controller.FindAndTrackHandler()(c)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"track_type":"sign-in"`)
	assert.Contains(t, w.Body.String(), `"erp_sync":{"status":"failed","error_type":"client_init"`)
	assert.NotContains(t, w.Body.String(), "technical details")
	syncErrors.AssertExpectations(t)
}
