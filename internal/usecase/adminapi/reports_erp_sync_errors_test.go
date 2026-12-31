package adminapi

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/buzyka/imlate/internal/domain/provider/providertest"
	"github.com/buzyka/imlate/internal/infrastructure/util"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func value[T any](v T) *T { return &v }

func TestGetPostReportsERPSyncErrors_Response(t *testing.T) {
	useBerlin(t)
	adminID := uuid.MustParse("a570ea85-aa2b-4d9f-b371-d8d2bb25d3fc")
	created := time.Date(2026, 12, 31, 7, 17, 3, 0, time.UTC)
	repo := new(providertest.ERPSyncErrorRepositoryMock)
	repo.On("GetReport", mock.Anything).Return(&provider.ERPSyncErrorReport{
		Total:      1,
		TypeCounts: map[entity.ERPSyncErrorType]int{entity.ERPSyncRejected: 1, entity.ERPSyncConnection: 4},
		Rows: []provider.ERPSyncErrorRow{
			{
				ERPSyncError: entity.ERPSyncError{
					ID: 123, CreatedAt: created, TrackID: value(int64(46)), VisitorID: 7, ErpSchoolID: value("S1"), Source: "manual",
					AdminID: &adminID, SignedIn: value(true), TrackTime: value(created.Add(-time.Second)), Type: "rejected",
					PeriodID: value(int32(100)), Message: "msg", StatusCode: value(400), Response: value("body"),
				},
				AdminUsername: value("admin"),
				Visitor:       &provider.ERPSyncErrorVisitor{Name: "Ann", Surname: "Bag", YearGroup: value(7), FormGroup: value("7 A"), IsStudent: true},
			},
			{ERPSyncError: entity.ERPSyncError{ID: 124, CreatedAt: created, VisitorID: 8, Source: "kiosk", Type: "connection", Message: "m"}},
		},
	}, nil)

	resp, err := (&AdminAPI{ERPSyncErrorRepo: repo}).GetPostReportsERPSyncErrors(
		&PostReportsERPSyncErrorsRequest{From: "2026-12-31", To: "2026-12-31"})
	require.NoError(t, err)
	body, err := json.Marshal(resp)
	require.NoError(t, err)
	assert.JSONEq(t, `{
		"data": [
			{"id":123,"created_at":"2026-12-31T08:17:03+01:00","track_id":46,"track_time":"2026-12-31T08:17:02+01:00","signed_in":true,
			 "source":"manual","admin":{"id":"a570ea85-aa2b-4d9f-b371-d8d2bb25d3fc","username":"admin"},"visitor_id":7,
			 "visitor":{"id":7,"name":"Ann","surname":"Bag","year_group":7,"form_group":"7 A","is_student":true},
			 "erp_school_id":"S1","error_type":"rejected","period_id":100,"message":"msg","erp_status_code":400,"erp_response":"body"},
			{"id":124,"created_at":"2026-12-31T08:17:03+01:00","track_id":null,"track_time":null,"signed_in":null,"source":"kiosk",
			 "admin":null,"visitor_id":8,"visitor":null,"erp_school_id":null,"error_type":"connection","period_id":null,"message":"m",
			 "erp_status_code":null,"erp_response":null}
		],
		"total":1,"page":1,"limit":50,"error_type_counts":{"rejected":1,"connection":4}}`, string(body))
}

func TestGetPostReportsERPSyncErrors_Filter(t *testing.T) {
	useBerlin(t)
	berlin := util.InAppLocal(time.Now()).Location()
	for name, tc := range map[string]struct {
		req  PostReportsERPSyncErrorsRequest
		want provider.ERPSyncErrorFilter
	}{
		"defaults": {
			PostReportsERPSyncErrorsRequest{From: "2026-10-01", To: "2026-12-31"},
			provider.ERPSyncErrorFilter{
				From: time.Date(2026, 10, 1, 0, 0, 0, 0, berlin), To: time.Date(2027, 1, 1, 0, 0, 0, 0, berlin),
				OrderField: "created_at", OrderDirection: "desc", Page: 1, PageSize: 50,
			},
		},
		"everything, days swapped": {
			PostReportsERPSyncErrorsRequest{
				From: "2026-12-02", To: "2026-12-01", Page: value(2), Limit: value(500),
				Filters: &PostReportsERPSyncErrorsFilter{
					VisitorID: []int32{7}, Surname: " bag ", ErrorType: []entity.ERPSyncErrorType{"partial"}, Source: []entity.ERPSyncSource{"kiosk"},
				},
				Order: &PostReportsERPSyncErrorsOrder{Field: "surname", Direction: "asc"},
			},
			provider.ERPSyncErrorFilter{
				From: time.Date(2026, 12, 1, 0, 0, 0, 0, berlin), To: time.Date(2026, 12, 3, 0, 0, 0, 0, berlin),
				VisitorIDs: []int32{7}, Surname: "bag", Types: []entity.ERPSyncErrorType{"partial"}, Sources: []entity.ERPSyncSource{"kiosk"},
				OrderField: "surname", OrderDirection: "asc", Page: 2, PageSize: 500,
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			repo := new(providertest.ERPSyncErrorRepositoryMock)
			repo.On("GetReport", tc.want).Return(&provider.ERPSyncErrorReport{}, nil).Once()
			_, err := (&AdminAPI{ERPSyncErrorRepo: repo}).GetPostReportsERPSyncErrors(&tc.req)
			require.NoError(t, err)
			repo.AssertExpectations(t)
		})
	}
}

func TestGetPostReportsERPSyncErrors_Invalid(t *testing.T) {
	for name, change := range map[string]func(r *PostReportsERPSyncErrorsRequest){
		"from":        func(r *PostReportsERPSyncErrorsRequest) { r.From = "" },
		"to":          func(r *PostReportsERPSyncErrorsRequest) { r.To = "31.12.2026" },
		"range":       func(r *PostReportsERPSyncErrorsRequest) { r.From = "2026-09-30" },
		"page zero":   func(r *PostReportsERPSyncErrorsRequest) { r.Page = value(0) },
		"page large":  func(r *PostReportsERPSyncErrorsRequest) { r.Page = value(MaxReportsVisitsPage + 1) },
		"limit zero":  func(r *PostReportsERPSyncErrorsRequest) { r.Limit = value(0) },
		"limit large": func(r *PostReportsERPSyncErrorsRequest) { r.Limit = value(501) },
		"error type":  func(r *PostReportsERPSyncErrorsRequest) { r.Filters.ErrorType = []entity.ERPSyncErrorType{"nope"} },
		"source":      func(r *PostReportsERPSyncErrorsRequest) { r.Filters.Source = []entity.ERPSyncSource{"cron"} },
		"surname":     func(r *PostReportsERPSyncErrorsRequest) { r.Filters.Surname = strings.Repeat("a", 65) },
		"field":       func(r *PostReportsERPSyncErrorsRequest) { r.Order.Field = "message" },
		"direction":   func(r *PostReportsERPSyncErrorsRequest) { r.Order.Direction = "up" },
	} {
		t.Run(name, func(t *testing.T) {
			req := &PostReportsERPSyncErrorsRequest{From: "2026-10-01", To: "2026-12-31",
				Filters: &PostReportsERPSyncErrorsFilter{}, Order: &PostReportsERPSyncErrorsOrder{}}
			change(req)
			_, err := (&AdminAPI{}).GetPostReportsERPSyncErrors(req)
			assert.ErrorIs(t, err, ErrInvalidRequestFormat)
		})
	}
}

func TestGetPostReportsERPSyncErrors_RepoError(t *testing.T) {
	repo := new(providertest.ERPSyncErrorRepositoryMock)
	repo.On("GetReport", mock.Anything).Return(nil, errors.New("db"))
	_, err := (&AdminAPI{ERPSyncErrorRepo: repo}).GetPostReportsERPSyncErrors(&PostReportsERPSyncErrorsRequest{From: "2026-12-31", To: "2026-12-31"})
	assert.EqualError(t, err, "failed to get erp sync errors: db")
}
