package adminapi

import usecase "github.com/buzyka/imlate/internal/usecase/adminapi"

// ErrorResponse is a shared error payload for admin handlers.
type ErrorResponse struct {
	Error string `json:"error"`
}

// MessageResponse is a shared success payload for simple message responses.
type MessageResponse struct {
	Message string `json:"message"`
}

// DashboardResponse is the success payload for admin dashboard endpoint.
type DashboardResponse struct {
	Message string `json:"message"`
}

// AuthErrorResponse matches auth middleware unauthorized response payload.
type AuthErrorResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// AuthTokenResponse matches gin-jwt login/refresh token response payload.
type AuthTokenResponse struct {
	AccessToken  string `json:"access_token"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
}

// LoginRequest defines credentials payload for /login.
type LoginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

// RefreshRequest defines refresh token payload for /refresh.
type RefreshRequest struct {
	RefreshToken string `json:"refresh_token" binding:"required"`
}

// LogoutRequest defines the refresh token to revoke on /logout.
type LogoutRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// LogoutResponse matches the /logout response payload.
type LogoutResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// VersionResponse is the success payload for the version endpoint.
type VersionResponse struct {
	Version string `json:"version"`
}

// VisitorResponse documents admin visitor payloads.
type VisitorResponse = usecase.VisitorResponse

// VisitorListResponse documents visitor list payloads.
type VisitorListResponse = []usecase.VisitorResponse

// FormGroupResponse documents one form group in use.
type FormGroupResponse = usecase.FormGroupResponse

// PostReportsVisitsRequest is a Swagger-visible alias for the POST reports request body.
type PostReportsVisitsRequest = usecase.PostReportsVisitsRequest

// PostReportsVisitsResponse is a Swagger-visible alias for the POST reports response.
type PostReportsVisitsResponse = usecase.PostReportsVisitsResponse

// AttendanceSettings is a Swagger-visible alias for the attendance settings payload.
type AttendanceSettings = usecase.AttendanceSettings

// PostReportsAttendanceRequest is a Swagger-visible alias for the attendance report request body.
type PostReportsAttendanceRequest = usecase.PostReportsAttendanceRequest

// PostReportsVisitsExportRequest is a Swagger-visible alias for the visits export request body.
type PostReportsVisitsExportRequest = usecase.PostReportsVisitsExportRequest

// PostReportsAttendanceExportRequest is a Swagger-visible alias for the attendance export request body.
type PostReportsAttendanceExportRequest = usecase.PostReportsAttendanceExportRequest

// PostReportsAttendanceResponse is a Swagger-visible alias for the attendance report response.
type PostReportsAttendanceResponse = usecase.PostReportsAttendanceResponse

// PostReportsERPSyncErrorsRequest is a Swagger-visible alias for the iSAMS sync error report request body.
type PostReportsERPSyncErrorsRequest = usecase.PostReportsERPSyncErrorsRequest

// PostReportsERPSyncErrorsResponse is a Swagger-visible alias for the iSAMS sync error report response.
type PostReportsERPSyncErrorsResponse = usecase.PostReportsERPSyncErrorsResponse

// VisitorTracksResponse is a Swagger-visible alias for the tracks of a visitor on one day.
type VisitorTracksResponse = usecase.VisitorTracksResponse
