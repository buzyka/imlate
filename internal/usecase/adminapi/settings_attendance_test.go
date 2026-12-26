package adminapi

import (
	"errors"
	"testing"
	"time"

	"github.com/buzyka/imlate/internal/domain/provider/providertest"
	"github.com/buzyka/imlate/internal/infrastructure/util"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const testLateAfterKey = "attendance.late_after"

func newSettingsAPI(value string, found bool, err error) (*AdminAPI, *providertest.SettingsRepositoryMock) {
	repo := new(providertest.SettingsRepositoryMock)
	repo.On("Get", testLateAfterKey).Return(value, found, err)
	return &AdminAPI{SettingsRepo: repo}, repo
}

func TestGetAttendanceSettings(t *testing.T) {
	t.Run("default when nothing is saved", func(t *testing.T) {
		api, repo := newSettingsAPI("", false, nil)
		settings, err := api.GetAttendanceSettings()
		require.NoError(t, err)
		assert.Equal(t, &AttendanceSettings{LateAfter: "09:00"}, settings)
		repo.AssertExpectations(t)
	})

	t.Run("saved value", func(t *testing.T) {
		api, _ := newSettingsAPI("08:30", true, nil)
		settings, err := api.GetAttendanceSettings()
		require.NoError(t, err)
		assert.Equal(t, "08:30", settings.LateAfter)
	})

	t.Run("repository error", func(t *testing.T) {
		repoErr := errors.New("boom")
		api, _ := newSettingsAPI("", false, repoErr)
		settings, err := api.GetAttendanceSettings()
		assert.ErrorIs(t, err, repoErr)
		assert.Nil(t, settings)
	})
}

func TestUpdateAttendanceSettings_Valid(t *testing.T) {
	for _, value := range []string{"09:00", "00:00", "23:59", "09:15"} {
		t.Run(value, func(t *testing.T) {
			repo := new(providertest.SettingsRepositoryMock)
			repo.On("Set", testLateAfterKey, value).Return(nil).Once()

			settings, err := (&AdminAPI{SettingsRepo: repo}).UpdateAttendanceSettings(&AttendanceSettings{LateAfter: value})
			require.NoError(t, err)
			assert.Equal(t, value, settings.LateAfter)
			repo.AssertExpectations(t)
		})
	}
}

func TestUpdateAttendanceSettings_Invalid(t *testing.T) {
	for _, value := range []string{
		"", "abc", "24:00", "9:00", "09:60", "09:5", "9:015", "09:00:00", " 9:00", "09:00 ", "09-00", "-9:00", "0900", "٠٩:٠٠",
	} {
		t.Run(value, func(t *testing.T) {
			repo := new(providertest.SettingsRepositoryMock)

			settings, err := (&AdminAPI{SettingsRepo: repo}).UpdateAttendanceSettings(&AttendanceSettings{LateAfter: value})
			assert.ErrorIs(t, err, ErrInvalidRequestFormat)
			assert.Nil(t, settings)
			repo.AssertNotCalled(t, "Set", mock.Anything, mock.Anything)
		})
	}
}

func TestUpdateAttendanceSettings_RepositoryError(t *testing.T) {
	repoErr := errors.New("boom")
	repo := new(providertest.SettingsRepositoryMock)
	repo.On("Set", testLateAfterKey, "09:15").Return(repoErr)

	settings, err := (&AdminAPI{SettingsRepo: repo}).UpdateAttendanceSettings(&AttendanceSettings{LateAfter: "09:15"})
	assert.ErrorIs(t, err, repoErr)
	assert.NotErrorIs(t, err, ErrInvalidRequestFormat)
	assert.Nil(t, settings)
}

func TestLateAfter(t *testing.T) {
	t.Run("default", func(t *testing.T) {
		api, _ := newSettingsAPI("", false, nil)
		lateAfter, err := api.LateAfter()
		require.NoError(t, err)
		assert.Equal(t, 9*time.Hour, lateAfter)
	})

	t.Run("saved value", func(t *testing.T) {
		api, _ := newSettingsAPI("08:45", true, nil)
		lateAfter, err := api.LateAfter()
		require.NoError(t, err)
		assert.Equal(t, 8*time.Hour+45*time.Minute, lateAfter)
	})

	t.Run("repository error", func(t *testing.T) {
		repoErr := errors.New("boom")
		api, _ := newSettingsAPI("", false, repoErr)
		_, err := api.LateAfter()
		assert.ErrorIs(t, err, repoErr)
	})

	// Only possible after a manual edit of the table.
	t.Run("broken stored value", func(t *testing.T) {
		api, _ := newSettingsAPI("nine", true, nil)
		_, err := api.LateAfter()
		assert.ErrorContains(t, err, `invalid late_after value "nine"`)
	})
}

func TestIsLate(t *testing.T) {
	const lateAfter = 9 * time.Hour
	berlin, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	util.SetAppLocal(berlin)
	t.Cleanup(func() { util.SetAppLocal(time.Local) })

	cases := []struct {
		name  string
		login time.Time
		want  bool
	}{
		{name: "winter, one second before", login: time.Date(2026, 12, 1, 7, 59, 59, 0, time.UTC), want: false},
		{name: "winter, exactly at the threshold", login: time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC), want: false},
		{name: "winter, one second after", login: time.Date(2026, 12, 1, 8, 0, 1, 0, time.UTC), want: true},
		{name: "summer, exactly at the threshold", login: time.Date(2026, 7, 1, 7, 0, 0, 0, time.UTC), want: false},
		{name: "summer, one second after", login: time.Date(2026, 7, 1, 7, 0, 1, 0, time.UTC), want: true},
		{name: "already in the application timezone", login: time.Date(2026, 12, 1, 9, 0, 0, 0, berlin), want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, IsLate(tc.login, lateAfter))
		})
	}
}
