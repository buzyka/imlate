package tracking

import (
	"errors"
	"io"
	"net"
	"net/http"
	"strings"

	"github.com/buzyka/imlate/internal/domain/entity"
	"github.com/buzyka/imlate/internal/infrastructure/integration/isams"
	"golang.org/x/oauth2"
)

// maxErrorTextSize keeps a long message or response within a TEXT column.
const maxErrorTextSize = 16 * 1024

// SyncError tells why a scan was not (fully) sent to the ERP.
type SyncError struct {
	Type    entity.ERPSyncErrorType
	Message string
	// PeriodID is the registration period that failed, nil when no period was involved.
	PeriodID *int32
	// StatusCode and Response are what the ERP answered, nil when there was no answer.
	StatusCode *int
	Response   *string
	// MainSent is true when the main registration was sent before the failure.
	MainSent bool
}

// newSyncError describes err. A connection problem is reported as such on every
// step, whatever errorType the step has.
func newSyncError(errorType entity.ERPSyncErrorType, err error, periodID *int32) *SyncError {
	if isConnectionError(err) {
		errorType = entity.ERPSyncConnection
	}
	syncErr := &SyncError{Type: errorType, Message: cutText(err.Error()), PeriodID: periodID}

	var apiErr *isams.APIError
	var tokenErr *oauth2.RetrieveError
	switch {
	case errors.As(err, &apiErr):
		syncErr.setResponse(apiErr.StatusCode, apiErr.Body)
	case errors.As(err, &tokenErr):
		// The text of this error contains the whole response, which has its own field.
		syncErr.Message = "failed to get an iSAMS access token: " + tokenErr.Response.Status
		syncErr.setResponse(tokenErr.Response.StatusCode, string(tokenErr.Body))
	}
	return syncErr
}

func (e *SyncError) setResponse(statusCode int, body string) {
	body = cutText(body)
	e.StatusCode = &statusCode
	e.Response = &body
}

// isNetworkError is true when the ERP did not answer or the answer broke off, so further
// requests would most likely only wait for their timeouts.
func isNetworkError(err error) bool {
	var tokenErr *oauth2.RetrieveError
	if errors.As(err, &tokenErr) {
		return false
	}
	var netErr net.Error
	return errors.As(err, &netErr) || errors.Is(err, io.ErrUnexpectedEOF)
}

// isConnectionError is true when the ERP did not answer or answered with 5xx.
func isConnectionError(err error) bool {
	var apiErr *isams.APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode >= http.StatusInternalServerError
	}
	var tokenErr *oauth2.RetrieveError
	if errors.As(err, &tokenErr) {
		return tokenErr.Response.StatusCode >= http.StatusInternalServerError
	}
	return isNetworkError(err)
}

// updateErrorType is the type of a failed registration update.
func updateErrorType(err error) entity.ERPSyncErrorType {
	var apiErr *isams.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode >= http.StatusBadRequest {
		return entity.ERPSyncRejected
	}
	return entity.ERPSyncInternal
}

// attendanceErrorType is the type of an error of entity.StudentAttendance.
func attendanceErrorType(err error) entity.ERPSyncErrorType {
	switch {
	case errors.Is(err, entity.ErrorMainPeriodNotFound):
		return entity.ERPSyncNoRegistrationPeriod
	case errors.Is(err, entity.ErrorStudentSchedulePeriodNotFound):
		return entity.ERPSyncStudentScheduleNotFound
	default:
		return entity.ERPSyncInternal
	}
}

// cutText makes the text safe to store: valid UTF-8 of a limited size.
func cutText(text string) string {
	if len(text) > maxErrorTextSize {
		text = text[:maxErrorTextSize]
	}
	return strings.ToValidUTF8(text, "")
}
