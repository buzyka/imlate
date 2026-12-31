package tracking

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/buzyka/imlate/internal/config"
	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/domain/erp"
	"github.com/buzyka/imlate/internal/domain/provider"
	"github.com/buzyka/imlate/internal/infrastructure/integration/isams"
	"github.com/buzyka/imlate/internal/infrastructure/util"
	"go.uber.org/zap"
)

var errNoDivisions = errors.New("the student has no iSAMS division")

type StudentTracker struct {
	Cfg         *config.Config             `container:"type"`
	ERPFactory  erp.Factory                `container:"type"`
	VisitorRepo provider.VisitorRepository `container:"type"`
	Logger      *zap.SugaredLogger         `container:"type"`
}

// Track sends the scan of the student to the ERP. It returns nil when everything
// was sent or there was nothing to send. The caller logs the error.
func (s *StudentTracker) Track(ctx context.Context, visitor *entity.Visitor) *SyncError {
	if !slices.ContainsFunc(visitor.ErpDivisions, isDivision) {
		return newSyncError(entity.ERPSyncStudentScheduleNotFound, errNoDivisions, nil)
	}

	erpClient, err := s.ERPFactory.NewClient(ctx)
	if err != nil {
		return newSyncError(entity.ERPSyncClientInit, fmt.Errorf("failed to create ERP client: %w", err), nil)
	}

	// Get periods for visitor for today
	schedule, skipped, err := s.getPeriods(erpClient, visitor.ErpDivisions)
	if err != nil {
		return newSyncError(entity.ERPSyncPeriodsUnavailable, err, nil)
	}

	sent, syncErr := s.trackSchedule(erpClient, visitor, schedule)
	return addSkippedDivisions(syncErr, sent, skipped)
}

// addSkippedDivisions completes the result with the divisions that could not be
// read. Their lessons were not updated, so a sent scan is only partly recorded.
func addSkippedDivisions(syncErr *SyncError, sent bool, skipped []error) *SyncError {
	if len(skipped) == 0 || (syncErr == nil && !sent) {
		return syncErr
	}
	switch {
	case syncErr == nil:
		syncErr = newSyncError(entity.ERPSyncPartial, skipped[0], nil)
		syncErr.Type = entity.ERPSyncPartial
		syncErr.MainSent = true
		syncErr.Message = "main registration was sent"
	case syncErr.Type == entity.ERPSyncNoRegistrationPeriod:
		// The main period may belong to a division that could not be read.
		if i := slices.IndexFunc(skipped, isConnectionError); i >= 0 {
			message := syncErr.Message
			syncErr = newSyncError(entity.ERPSyncConnection, skipped[i], nil)
			syncErr.Message = message
		}
	}
	syncErr.Message = cutText(fmt.Sprintf("%s; some divisions were skipped: %v", syncErr.Message, errors.Join(skipped...)))
	return syncErr
}

// trackSchedule updates the main registration and then the lessons. sent tells
// whether the main registration was sent.
func (s *StudentTracker) trackSchedule(erpClient erp.Client, visitor *entity.Visitor, schedule *entity.Schedule) (sent bool, syncErr *SyncError) {
	studentAttendance := entity.NewStudentAttendance(visitor, schedule)
	if mainPeriod, ok := schedule.GetPeriodByType(config.ERPMainRegistrationPeriodType()); ok {
		// Without the current status the update could overwrite what a teacher entered.
		if err := s.readAttendanceStatus(erpClient, studentAttendance, mainPeriod.ID); err != nil {
			return false, newSyncError(entity.ERPSyncStatusUnavailable, err, &mainPeriod.ID)
		}
	}

	n := util.Now()
	na, shouldUpdate, err := studentAttendance.TrackInMainRegistration(n)
	if err != nil {
		return false, newSyncError(attendanceErrorType(err), err, nil)
	}
	if !shouldUpdate {
		return false, nil
	}

	if err := s.sendRegistration(erpClient, visitor, na); err != nil {
		return false, newSyncError(updateErrorType(err), err, &na.Period.ID)
	}
	return true, s.trackLessons(erpClient, studentAttendance, na.Period.ID, n)
}

// trackLessons updates the lessons that have started. The main registration has
// been sent already, so a failed lesson does not stop the others, unless the
// ERP no longer answers.
func (s *StudentTracker) trackLessons(erpClient erp.Client, sa *entity.StudentAttendance, mainPeriodID int32, n time.Time) *SyncError {
	report := &lessonReport{}

	var started []int32
	for _, id := range slices.Sorted(maps.Keys(sa.Schedule().Periods)) {
		period := sa.Schedule().Periods[id]
		notStarted := !n.After(period.Time) && n.Before(period.Finish)
		if id != mainPeriodID && !notStarted {
			started = append(started, id)
		}
	}
	for _, id := range started {
		if err := s.readAttendanceStatus(erpClient, sa, id); err != nil {
			report.fail(id, err)
			if isNetworkError(err) {
				report.notTried = slices.DeleteFunc(started, func(other int32) bool { return report.failed(other) })
				return report.syncError()
			}
		}
	}

	items, _, err := sa.TrackForbyPeriodsForPresent(n)
	if err != nil {
		syncErr := newSyncError(attendanceErrorType(err), fmt.Errorf("main registration was sent, lessons were not: %w", err), nil)
		syncErr.MainSent = true
		return syncErr
	}
	slices.SortFunc(items, func(a, b *entity.StudentAttendanceItem) int { return cmp.Compare(a.Period.ID, b.Period.ID) })
	for i, item := range items {
		if err := s.sendRegistration(erpClient, sa.Student(), item); err != nil {
			report.fail(item.Period.ID, err)
			if isNetworkError(err) {
				for _, rest := range items[i+1:] {
					report.notTried = append(report.notTried, rest.Period.ID)
				}
				break
			}
			continue
		}
		report.sent = append(report.sent, item.Period.ID)
	}
	return report.syncError()
}

// lessonReport collects what happened to the lessons of one scan.
type lessonReport struct {
	sent      []int32
	failedIDs []int32
	// notTried are the lessons left out because the ERP stopped answering.
	notTried []int32
	failures []string
	firstErr *SyncError
}

func (r *lessonReport) failed(periodID int32) bool { return slices.Contains(r.failedIDs, periodID) }

func (r *lessonReport) fail(periodID int32, err error) {
	failure := newSyncError(entity.ERPSyncPartial, err, &periodID)
	r.failedIDs = append(r.failedIDs, periodID)
	r.failures = append(r.failures, fmt.Sprintf("period %d: %s", periodID, failure.Message))
	if r.firstErr == nil {
		r.firstErr = failure
	}
}

// syncError is nil when nothing failed. The period and the response are those
// of the first failure, the message lists all of them.
func (r *lessonReport) syncError() *SyncError {
	if r.firstErr == nil {
		return nil
	}
	r.firstErr.Type = entity.ERPSyncPartial
	r.firstErr.MainSent = true
	message := fmt.Sprintf("main registration was sent, sent lesson periods: %v, ", r.sent)
	if len(r.notTried) > 0 {
		message += fmt.Sprintf("not tried: %v, ", r.notTried)
	}
	r.firstErr.Message = cutText(message + "failed: " + strings.Join(r.failures, "; "))
	return r.firstErr
}

func (s *StudentTracker) sendRegistration(erpClient erp.Client, student *entity.Visitor, item *entity.StudentAttendanceItem) error {
	return erpClient.PutRegistration(
		student.ErpSchoolID,
		item.Period.ID,
		s.PrepareRegistrationStatusRequest(item.Attendance),
	)
}

func (s *StudentTracker) PrepareRegistrationStatusRequest(item *entity.AttendanceItem) isams.RegistrationStatusRequest {
	var leavingDateTime *string
	if item.LeavingOrLeftDateTime != nil {
		leavingDateTimeStr := util.FromLocalTimeToTimeStr(*item.LeavingOrLeftDateTime, s.Cfg.ERPTimeLocation())
		leavingDateTime = &leavingDateTimeStr
	}
	req := isams.RegistrationStatusRequest{
		IsPresent:             item.IsPresent,
		IsLate:                item.IsLate,
		PresentCodeID:         item.PresentCodeID,
		AbsenceCodeID:         item.AbsenceCodeID,
		LeavingOrLeftDateTime: leavingDateTime,
		NumberOfMinutesLate:   item.NumberOfMinutesLate,
		RegistrationComment:   item.RegistrationComment,
	}
	return req
}

func isDivision(id int32) bool { return id > 0 }

// getPeriods merges the periods of the divisions. It fails with the first error
// when no division could be read. When only some failed, skipped tells which.
func (s *StudentTracker) getPeriods(erpClient erp.Client, divisions []int32) (schedule *entity.Schedule, skipped []error, err error) {
	if erpClient == nil {
		return nil, nil, fmt.Errorf("erp client is nil")
	}
	schedule = &entity.Schedule{}
	loaded := false
	for _, division := range divisions {
		if !isDivision(division) {
			continue
		}
		resp, err := erpClient.GetCurrentRegistrationPeriodsForDivision(division)
		if err != nil {
			s.Logger.Errorf("StudentTracker: Error getting registration periods for division %d: %v", division, err)
			skipped = append(skipped, fmt.Errorf("division %d: %w", division, err))
			continue
		}
		loaded = true
		s.addPeriodsFromResponse(schedule, resp)
	}
	if len(skipped) > 0 && !loaded {
		return nil, nil, skipped[0]
	}

	return schedule, skipped, nil
}

func (s *StudentTracker) addPeriodsFromResponse(schedule *entity.Schedule, resp *isams.RegistrationPeriodsResponse) {
	for _, period := range resp.RegistrationPeriods {
		startDate, err := util.ParseTimeStrToLocal(period.Start)
		if err != nil {
			continue
		}
		finishDate, err := util.ParseTimeStrToLocal(period.Finish)
		if err != nil {
			continue
		}
		timeDate, err := util.ParseTimeStrToLocal(period.Time)
		if err != nil {
			continue
		}
		period := &entity.RegistrationPeriod{
			ID:     period.ID,
			Name:   period.FriendlyName,
			Type:   period.RegistrationType,
			Time:   timeDate,
			Start:  startDate,
			Finish: finishDate,
		}
		schedule.AddPeriod(period)
	}
}

// fillAttendanceInfo reads the status of every period. It is used by the
// automatic absences only: a period without a status is left alone there.
func (s *StudentTracker) fillAttendanceInfo(erpClient erp.Client, studentAttendance *entity.StudentAttendance) {
	for id := range studentAttendance.Schedule().Periods {
		_ = s.readAttendanceStatus(erpClient, studentAttendance, id)
	}
}

func (s *StudentTracker) readAttendanceStatus(erpClient erp.Client, studentAttendance *entity.StudentAttendance, periodID int32) error {
	status, err := erpClient.GetRegistrationStatusForStudent(studentAttendance.Student().ErpSchoolID, periodID)
	if err != nil {
		return err
	}

	var leaveTime *time.Time
	if status.LeavingOrLeftDateTime != nil && *status.LeavingOrLeftDateTime != "" {
		parsedTime, err := util.ParseTimeStrToLocal(*status.LeavingOrLeftDateTime)
		if err == nil {
			leaveTime = &parsedTime
		}
	}

	studentAttendance.SetAttendanceStatus(&entity.AttendanceItem{
		AbsenceCodeID:          status.AbsenceCodeID,
		AlertSent:              status.AlertSent,
		IsFutureAbsence:        status.IsFutureAbsence,
		IsLate:                 status.IsLate,
		IsOutOfSchool:          status.IsOutOfSchool,
		IsPresent:              status.IsPresent,
		IsRegistered:           status.IsRegistered,
		LeavingOrLeftDateTime:  leaveTime,
		NumberOfMinutesLate:    status.NumberOfMinutesLate,
		ParentNotificationSent: status.ParentNotificationSent,
		PresentCodeID:          status.PresentCodeID,
		RegistrationComment:    status.RegistrationComment,
		RegistrationPeriodID:   entity.RegistrationPeriodID(periodID),
		SchoolID:               status.SchoolID,
	})
	return nil
}
