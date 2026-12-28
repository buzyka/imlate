package adminapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/buzyka/imlate/internal/domain/provider/providertest"
	usecase "github.com/buzyka/imlate/internal/usecase/adminapi"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func TestVisitorTracksHandler(t *testing.T) {
	day := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, id, query string
		exists          bool
		repoErr         error
		code            int
		body            string
	}{
		{"success", "42", "?date=2026-12-28", true, nil, http.StatusOK,
			`{"visitor_id":42,"date":"2026-12-28","tracks":[{"id":7,"created_at":"2026-12-28T00:00:00Z","source":{"type":"terminal","name":null}}]}`},
		{"invalid date", "42", "?date=28.12.2026", true, nil, http.StatusBadRequest,
			`{"error":"invalid request format: invalid 'date', must be YYYY-MM-DD"}`},
		{"invalid id", "abc", "", true, nil, http.StatusBadRequest, `{"error":"invalid visitor ID"}`},
		{"unknown visitor", "42", "?date=2026-12-28", false, nil, http.StatusNotFound, `{"error":"visitor not found"}`},
		{"database error", "42", "?date=2026-12-28", true, errors.New("boom"), http.StatusInternalServerError,
			`{"error":"failed to get visitor tracks: boom"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			visitors := new(providertest.VisitorRepositoryMock)
			visitors.On("VisitorExists", int32(42)).Return(tc.exists, nil)
			tracks := new(providertest.VisitorTrackRepositoryMock)
			tracks.On("FindVisitorDayTracks", int32(42), mock.Anything).
				Return([]provider.VisitorDayTrack{{ID: 7, CreatedAt: day, HasKey: true}}, tc.repoErr)
			controller := &AdminAPIController{AdminAPI: &usecase.AdminAPI{VisitorRepo: visitors, VisitorTrackRepo: tracks}}

			gin.SetMode(gin.TestMode)
			router := gin.New()
			router.GET("/visitors/:id/tracks", controller.VisitorTracksHandler())
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/visitors/"+tc.id+"/tracks"+tc.query, nil))

			assert.Equal(t, tc.code, w.Code)
			assert.JSONEq(t, tc.body, w.Body.String())
		})
	}
}
