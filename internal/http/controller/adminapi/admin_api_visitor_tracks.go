package adminapi

import (
	"errors"
	"net/http"

	usecase "github.com/buzyka/imlate/internal/usecase/adminapi"
	"github.com/gin-gonic/gin"
)

// VisitorTracksHandler godoc
// @Summary      List tracks of a visitor for one day
// @Description  Returns every track of the visitor on the day, oldest first, with its source: a terminal, or manual with the reason.
// @Description  The day runs from 00:00 to 24:00 UTC, like in the visits report, so the number of tracks equals its visits_count
// @Description  (the report can be a few seconds behind).
// @Tags         admin-visitors
// @Produce      json
// @Param        id    path      int     true   "Visitor ID"
// @Param        date  query     string  false  "Day (YYYY-MM-DD). By default today in the application timezone"
// @Success      200   {object}  VisitorTracksResponse
// @Failure      400   {object}  ErrorResponse
// @Failure      401   {object}  AuthErrorResponse
// @Failure      403   {object}  AuthErrorResponse
// @Failure      404   {object}  ErrorResponse
// @Failure      500   {object}  ErrorResponse
// @Security     ApiKeyAuth
// @Router       /admin-api/visitors/{id}/tracks [get]
func (ac *AdminAPIController) VisitorTracksHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := parseVisitorID(c)
		if !ok {
			return
		}

		resp, err := ac.AdminAPI.GetVisitorTracks(id, c.Query("date"))
		switch {
		case errors.Is(err, usecase.ErrInvalidRequestFormat):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		case errors.Is(err, usecase.ErrVisitorNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		case err != nil:
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusOK, resp)
		}
	}
}
