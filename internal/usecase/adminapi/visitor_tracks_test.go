package adminapi

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/buzyka/imlate/internal/domain/provider/providertest"
	"github.com/buzyka/imlate/internal/infrastructure/util"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func tracksAPI() (*AdminAPI, *providertest.VisitorRepositoryMock, *providertest.VisitorTrackRepositoryMock) {
	visitors := new(providertest.VisitorRepositoryMock)
	tracks := new(providertest.VisitorTrackRepositoryMock)
	return &AdminAPI{VisitorRepo: visitors, VisitorTrackRepo: tracks}, visitors, tracks
}

func TestGetVisitorTracks_Success(t *testing.T) {
	api, visitors, tracks := tracksAPI()
	at := time.Date(2026, 12, 28, 8, 2, 11, 0, time.FixedZone("CET", 3600))
	visitors.On("VisitorExists", int32(42)).Return(true, nil).Once()
	tracks.On("FindVisitorDayTracks", int32(42), utcDate(2026, 12, 28)).Return([]provider.VisitorDayTrack{
		{ID: 1001, CreatedAt: at, HasKey: true, HasAuthorID: true, Author: &provider.TrackAuthor{Role: entity.UserRoleTerminal, Name: "Main gate"}},
		{ID: 1002, CreatedAt: at.Add(time.Hour), HasAuthorID: true, Description: "Forgot the card",
			Author: &provider.TrackAuthor{Role: entity.UserRoleAdmin, Name: "Admin", Surname: "User"}},
		{ID: 1003, CreatedAt: at.Add(2 * time.Hour), HasKey: true},
		{ID: 1004, CreatedAt: at.Add(3 * time.Hour)},
	}, nil).Once()

	resp, err := api.GetVisitorTracks(42, "2026-12-28")
	require.NoError(t, err)
	body, err := json.Marshal(resp)
	require.NoError(t, err)
	assert.JSONEq(t, `{"visitor_id":42,"date":"2026-12-28","tracks":[
		{"id":1001,"created_at":"2026-12-28T07:02:11Z","source":{"type":"terminal","name":"Main gate"}},
		{"id":1002,"created_at":"2026-12-28T08:02:11Z","source":{"type":"manual","name":"Admin User","reason":"Forgot the card"}},
		{"id":1003,"created_at":"2026-12-28T09:02:11Z","source":{"type":"terminal","name":null}},
		{"id":1004,"created_at":"2026-12-28T10:02:11Z","source":{"type":"manual","name":null,"reason":null}}]}`, string(body))
	visitors.AssertExpectations(t)
	tracks.AssertExpectations(t)
}

// Without a date the day is today in the application timezone, like in the reports.
func TestGetVisitorTracks_TodayByDefault(t *testing.T) {
	// Far enough from UTC for the date to differ during a part of the day.
	util.SetAppLocal(time.FixedZone("UTC+14", 14*3600))
	t.Cleanup(func() { util.SetAppLocal(time.Local) })
	api, visitors, tracks := tracksAPI()
	visitors.On("VisitorExists", int32(42)).Return(true, nil)
	var day time.Time
	tracks.On("FindVisitorDayTracks", int32(42), mock.Anything).
		Run(func(args mock.Arguments) { day = args.Get(1).(time.Time) }).Return(nil, nil)

	before := util.Now()
	resp, err := api.GetVisitorTracks(42, "")
	require.NoError(t, err)
	assert.WithinRange(t, day, before, util.Now())
	assert.Equal(t, before.Location(), day.Location())
	assert.Equal(t, day.Format(time.DateOnly), resp.Date)
	assert.NotNil(t, resp.Tracks, "no tracks must be [] and not null")
	assert.Empty(t, resp.Tracks)
}

func TestGetVisitorTracks_InvalidDate(t *testing.T) {
	for _, date := range []string{"28.12.2026", "2026-02-30", "2026-1-2", "today", " "} {
		api, visitors, _ := tracksAPI()
		_, err := api.GetVisitorTracks(42, date)
		assert.ErrorIs(t, err, ErrInvalidRequestFormat, date)
		assert.ErrorContains(t, err, "'date'", date)
		assert.Empty(t, visitors.Calls)
	}
}

func TestGetVisitorTracks_VisitorNotFound(t *testing.T) {
	api, visitors, tracks := tracksAPI()
	visitors.On("VisitorExists", int32(42)).Return(false, nil)
	_, err := api.GetVisitorTracks(42, "2026-12-28")
	assert.ErrorIs(t, err, ErrVisitorNotFound)
	assert.Empty(t, tracks.Calls)
}

func TestGetVisitorTracks_RepositoryErrors(t *testing.T) {
	boom := errors.New("boom")
	api, visitors, _ := tracksAPI()
	visitors.On("VisitorExists", int32(42)).Return(false, boom)
	_, err := api.GetVisitorTracks(42, "")
	assert.ErrorIs(t, err, boom)
	assert.NotErrorIs(t, err, ErrVisitorNotFound)

	api, visitors, tracks := tracksAPI()
	visitors.On("VisitorExists", int32(42)).Return(true, nil)
	tracks.On("FindVisitorDayTracks", mock.Anything, mock.Anything).Return(nil, boom)
	_, err = api.GetVisitorTracks(42, "")
	assert.ErrorIs(t, err, boom)
}

func TestNewTrackSource(t *testing.T) {
	terminal := &provider.TrackAuthor{Role: entity.UserRoleTerminal, Name: " Main ", Surname: "gate", Username: "gate-1"}
	admin := &provider.TrackAuthor{Role: entity.UserRoleAdmin, Name: " ", Username: "admin"}
	for name, tc := range map[string]struct {
		row  provider.VisitorDayTrack
		want TrackSource
	}{
		"terminal": {provider.VisitorDayTrack{HasKey: true, HasAuthorID: true, Author: terminal},
			TrackSource{Type: "terminal", Name: strPtr("Main gate")}},
		"terminal without a key": {provider.VisitorDayTrack{HasAuthorID: true, Author: terminal},
			TrackSource{Type: "terminal", Name: strPtr("Main gate")}},
		"old scan without an author": {provider.VisitorDayTrack{HasKey: true},
			TrackSource{Type: "terminal"}},
		"manual, no name and a blank reason": {provider.VisitorDayTrack{HasAuthorID: true, Author: admin, Description: "  "},
			TrackSource{Type: "manual", Name: strPtr("admin")}},
		"admin with a key": {provider.VisitorDayTrack{HasKey: true, HasAuthorID: true, Author: admin, Description: " Lost card "},
			TrackSource{Type: "manual", Name: strPtr("admin"), Reason: strPtr("Lost card")}},
		"author no longer exists": {provider.VisitorDayTrack{HasKey: true, HasAuthorID: true},
			TrackSource{Type: "manual"}},
		"no author and no key": {provider.VisitorDayTrack{},
			TrackSource{Type: "manual"}},
	} {
		t.Run(name, func(t *testing.T) { assert.Equal(t, tc.want, newTrackSource(tc.row)) })
	}
}
