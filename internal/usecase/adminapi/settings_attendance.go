package adminapi

import (
	"fmt"
	"time"
)

const (
	lateAfterSettingKey = "attendance.late_after"
	defaultLateAfter    = "09:00"
	lateAfterLayout     = "15:04"
)

type AttendanceSettings struct {
	// LateAfter is the time of day (HH:MM, 00:00-23:59) after which the first sign-in of the day counts
	// as late. Signing in exactly at this time is not late. The time is in the application timezone.
	LateAfter string `json:"late_after" example:"09:00"`
}

// GetAttendanceSettings returns the saved settings, or the defaults when nothing
// has been saved yet.
func (a *AdminAPI) GetAttendanceSettings() (*AttendanceSettings, error) {
	value, found, err := a.SettingsRepo.Get(lateAfterSettingKey)
	if err != nil {
		return nil, fmt.Errorf("failed to get attendance settings: %w", err)
	}
	if !found {
		value = defaultLateAfter
	}
	return &AttendanceSettings{LateAfter: value}, nil
}

// UpdateAttendanceSettings validates and saves the settings.
func (a *AdminAPI) UpdateAttendanceSettings(req *AttendanceSettings) (*AttendanceSettings, error) {
	if _, err := parseLateAfter(req.LateAfter); err != nil {
		return nil, fmt.Errorf("%w: 'late_after' must be a time in HH:MM format between 00:00 and 23:59", ErrInvalidRequestFormat)
	}
	if err := a.SettingsRepo.Set(lateAfterSettingKey, req.LateAfter); err != nil {
		return nil, fmt.Errorf("failed to save attendance settings: %w", err)
	}
	return &AttendanceSettings{LateAfter: req.LateAfter}, nil
}

// LateAfter returns the lateness threshold as the time elapsed since 00:00 on
// the clock of the application timezone. newSchoolDay turns it into an exact
// moment, which is what sign-in times stored in UTC must be compared with.
func (a *AdminAPI) LateAfter() (time.Duration, error) {
	settings, err := a.GetAttendanceSettings()
	if err != nil {
		return 0, err
	}
	return parseLateAfter(settings.LateAfter)
}

// parseLateAfter accepts strictly HH:MM. time.Parse alone would also accept "9:15".
func parseLateAfter(value string) (time.Duration, error) {
	t, err := time.Parse(lateAfterLayout, value)
	if err != nil || len(value) != len(lateAfterLayout) {
		return 0, fmt.Errorf("invalid late_after value %q", value)
	}
	return time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute, nil
}
