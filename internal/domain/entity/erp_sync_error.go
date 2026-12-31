package entity

import (
	"time"

	"github.com/google/uuid"
)

// ERPSyncErrorType tells why a scan was not (fully) sent to the ERP.
type ERPSyncErrorType string

const (
	// ERPSyncClientInit: no access token, for example because of wrong credentials.
	ERPSyncClientInit ERPSyncErrorType = "client_init"
	// ERPSyncConnection: network error, timeout or 5xx on any step.
	ERPSyncConnection ERPSyncErrorType = "connection"
	// ERPSyncPeriodsUnavailable: no division of the student returned its periods.
	ERPSyncPeriodsUnavailable ERPSyncErrorType = "periods_unavailable"
	// ERPSyncStatusUnavailable: the current registration could not be read, so nothing was sent.
	ERPSyncStatusUnavailable ERPSyncErrorType = "status_unavailable"
	// ERPSyncNoRegistrationPeriod: there is no main registration period today, for example on holidays.
	ERPSyncNoRegistrationPeriod ERPSyncErrorType = "no_registration_period"
	// ERPSyncStudentScheduleNotFound: the student has no division or no main period in the schedule.
	ERPSyncStudentScheduleNotFound ERPSyncErrorType = "student_schedule_not_found"
	// ERPSyncRejected: the ERP answered the update with 4xx.
	ERPSyncRejected ERPSyncErrorType = "rejected"
	// ERPSyncPartial: the main registration was sent, but some lessons were not.
	ERPSyncPartial ERPSyncErrorType = "partial"
	// ERPSyncInternal: everything else.
	ERPSyncInternal ERPSyncErrorType = "internal"
)

// ERPSyncErrorTypes is the set of all known types.
var ERPSyncErrorTypes = map[ERPSyncErrorType]bool{
	ERPSyncClientInit:              true,
	ERPSyncConnection:              true,
	ERPSyncPeriodsUnavailable:      true,
	ERPSyncStatusUnavailable:       true,
	ERPSyncNoRegistrationPeriod:    true,
	ERPSyncStudentScheduleNotFound: true,
	ERPSyncRejected:                true,
	ERPSyncPartial:                 true,
	ERPSyncInternal:                true,
}

// ERPSyncSource tells how the scan was made.
type ERPSyncSource string

const (
	ERPSyncSourceKiosk  ERPSyncSource = "kiosk"
	ERPSyncSourceManual ERPSyncSource = "manual"
)

// ERPSyncSources is the set of all known sources.
var ERPSyncSources = map[ERPSyncSource]bool{
	ERPSyncSourceKiosk:  true,
	ERPSyncSourceManual: true,
}

// ERPSyncError is one entry of the ERP sync error log.
type ERPSyncError struct {
	ID          int64
	CreatedAt   time.Time
	TrackID     *int64
	VisitorID   int32
	ErpSchoolID *string
	Source      ERPSyncSource
	AdminID     *uuid.UUID
	SignedIn    *bool
	TrackTime   *time.Time
	Type        ERPSyncErrorType
	PeriodID    *int32
	Message     string
	// StatusCode and Response are what the ERP answered, nil when there was no answer.
	StatusCode *int
	Response   *string
}
