package adminapi

import (
	"errors"
	"net/http"

	usecase "github.com/buzyka/imlate/internal/usecase/adminapi"
	"github.com/gin-gonic/gin"
)

// GetAttendanceSettingsHandler godoc
// @Summary      Get attendance settings
// @Description  Returns the school-wide lateness threshold. Defaults to 09:00 when it has never been saved.
// @Tags         admin-settings
// @Produce      json
// @Success      200  {object}  AttendanceSettings
// @Failure      401  {object}  AuthErrorResponse
// @Failure      403  {object}  AuthErrorResponse
// @Failure      500  {object}  ErrorResponse
// @Security     ApiKeyAuth
// @Router       /admin-api/settings/attendance [get]
func (ac *AdminAPIController) GetAttendanceSettingsHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		settings, err := ac.AdminAPI.GetAttendanceSettings()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, settings)
	}
}

// UpdateAttendanceSettingsHandler godoc
// @Summary      Update attendance settings
// @Description  Saves the school-wide lateness threshold and returns the saved settings.
// @Tags         admin-settings
// @Accept       json
// @Produce      json
// @Param        body  body      AttendanceSettings  true  "Attendance settings"
// @Success      200   {object}  AttendanceSettings
// @Failure      400   {object}  ErrorResponse
// @Failure      401   {object}  AuthErrorResponse
// @Failure      403   {object}  AuthErrorResponse
// @Failure      500   {object}  ErrorResponse
// @Security     ApiKeyAuth
// @Router       /admin-api/settings/attendance [put]
func (ac *AdminAPIController) UpdateAttendanceSettingsHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		var req usecase.AttendanceSettings
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body: " + err.Error()})
			return
		}

		settings, err := ac.AdminAPI.UpdateAttendanceSettings(&req)
		if err != nil {
			if errors.Is(err, usecase.ErrInvalidRequestFormat) {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, settings)
	}
}
