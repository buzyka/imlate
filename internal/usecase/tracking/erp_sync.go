package tracking

import (
	"context"

	"github.com/buzyka/imlate/internal/config"
	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/provider"
	"go.uber.org/zap"
)

const (
	SyncStatusOK      = "ok"
	SyncStatusFailed  = "failed"
	SyncStatusSkipped = "skipped"
)

// SyncResult tells whether a saved scan was sent to iSAMS.
type SyncResult struct {
	// Status is skipped for visitors who are not iSAMS students and when the integration is off.
	Status string `json:"status" enums:"ok,failed,skipped"`
	// ErrorType is present only when the status is failed.
	ErrorType entity.ERPSyncErrorType `json:"error_type,omitempty" swaggertype:"string" enums:"client_init,connection,periods_unavailable,status_unavailable,no_registration_period,student_schedule_not_found,rejected,partial,internal"`
	// Message is a text for the user. It is present only when the status is failed.
	Message string `json:"message,omitempty"`
	// LogID is the entry in the sync error log. It is absent when the entry could not be saved.
	LogID int64 `json:"log_id,omitempty"`
}

// ERPSync sends saved scans to the ERP and logs what could not be sent.
type ERPSync struct {
	Cfg       *config.Config                  `container:"type"`
	Tracker   *StudentTracker                 `container:"type"`
	ErrorRepo provider.ERPSyncErrorRepository `container:"type"`
	Logger    *zap.SugaredLogger              `container:"type"`
}

// SyncTrack sends a saved scan to the ERP. It never fails: the scan is stored,
// so an error here must not make anyone scan again.
func (s *ERPSync) SyncTrack(ctx context.Context, track *entity.VisitTrack, source entity.ERPSyncSource) SyncResult {
	visitor := track.Visitor
	if !visitor.IsStudent || visitor.ErpSchoolID == "" || !s.Cfg.IsERPIntegrated() {
		return SyncResult{Status: SyncStatusSkipped}
	}

	syncErr := s.Tracker.Track(ctx, visitor)
	if syncErr == nil {
		return SyncResult{Status: SyncStatusOK}
	}

	trackID := int64(track.Id)
	s.Logger.Errorw("Scan was not sent to ERP",
		"track_id", trackID, "visitor_id", visitor.Id, "source", source,
		"error_type", syncErr.Type, "period_id", syncErr.PeriodID, "error", syncErr.Message)

	logID, err := s.ErrorRepo.Create(&entity.ERPSyncError{
		TrackID:     &trackID,
		VisitorID:   visitor.Id,
		ErpSchoolID: &visitor.ErpSchoolID,
		Source:      source,
		AdminID:     track.AdminID,
		SignedIn:    &track.SignedIn,
		TrackTime:   &track.CreatedAt,
		Type:        syncErr.Type,
		PeriodID:    syncErr.PeriodID,
		Message:     syncErr.Message,
		StatusCode:  syncErr.StatusCode,
		Response:    syncErr.Response,
	})
	if err != nil {
		s.Logger.Errorw("ERP sync error was not saved to the log", "track_id", trackID, "error", err)
	}

	return SyncResult{
		Status:    SyncStatusFailed,
		ErrorType: syncErr.Type,
		Message:   userMessage(syncErr),
		LogID:     logID,
	}
}

func userMessage(e *SyncError) string {
	if e.MainSent {
		return "Track saved, but only a part of it was recorded in iSAMS: some lessons were not updated."
	}
	const prefix = "Track saved, but it may not have been recorded in iSAMS: "
	switch e.Type {
	case entity.ERPSyncConnection, entity.ERPSyncClientInit:
		return prefix + "connection to iSAMS failed."
	case entity.ERPSyncPeriodsUnavailable, entity.ERPSyncStatusUnavailable:
		return prefix + "iSAMS is unavailable."
	case entity.ERPSyncNoRegistrationPeriod:
		return prefix + "there is no registration period in iSAMS right now."
	case entity.ERPSyncStudentScheduleNotFound:
		return prefix + "the student has no schedule in iSAMS."
	case entity.ERPSyncRejected:
		return prefix + "iSAMS rejected the update."
	default:
		return prefix + "an internal error occurred."
	}
}
