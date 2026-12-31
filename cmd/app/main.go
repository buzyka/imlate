package main

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	gjwt "github.com/appleboy/gin-jwt/v3"
	_ "github.com/buzyka/imlate/docs"
	"github.com/buzyka/imlate/internal/config"
	"github.com/buzyka/imlate/internal/http/controller/adminapi"
	"github.com/buzyka/imlate/internal/http/controller/firelist"
	"github.com/buzyka/imlate/internal/http/controller/reader"
	"github.com/buzyka/imlate/internal/infrastructure/cron"
	"github.com/buzyka/imlate/internal/infrastructure/gocontainer"
	httpauth "github.com/buzyka/imlate/internal/infrastructure/http/auth"
	"github.com/buzyka/imlate/internal/infrastructure/util"
	"github.com/buzyka/imlate/internal/isb/search"
	"github.com/buzyka/imlate/internal/isb/tracker"
	"github.com/buzyka/imlate/internal/usecase/reportaggregator"
	"github.com/buzyka/imlate/internal/version"
	"github.com/gin-gonic/gin"
	"github.com/golobby/container/v3"
	"github.com/subosito/gotenv"

	swaggerfiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

// @title           ImLate Admin API
// @version         2.0
// @description     This is the administration API for the ImLate tracking system.
// @termsOfService  http://swagger.io/terms/

// @contact.name   API Support
// @contact.url    http://www.swagger.io/support
// @contact.email  support@swagger.io

// @BasePath  /

// @securityDefinitions.apikey ApiKeyAuth
// @in header
// @name Authorization
// @description JWT token in format: "Bearer <JWT>".
// @description Token lookup order: Authorization header, query parameter `token`, cookie `jwt`.
// @description Protected admin routes require admin role.
func main() {
	envFiles := []string{".env"}
	rootPath := "."
	if rp, err := util.GetRootPath(); err == nil {
		rootPath = rp
		if util.FileExists(rootPath + "/.env") {
			envFiles = append(envFiles, rootPath+"/.env")
		}
	}
	_ = gotenv.Load(envFiles...)

	cfg, err := config.NewFromEnv()
	if err != nil {
		panic(fmt.Sprintf("Error loading config from env: %v\n", err))
	}

	if err := cfg.Validate(); err != nil {
		panic(fmt.Sprintf("Error validating config: %v", err))
	}

	gocontainer.Build(&cfg)

	// Start the background visit report aggregation worker. Shutdown is handled
	// explicitly at the end of main (see waitForShutdown) rather than with defer,
	// because the worker must be drained only after the HTTP server has stopped
	// accepting requests that enqueue new work.
	var aggregator *reportaggregator.Aggregator
	container.MustResolve(container.Global, &aggregator)
	aggregator.Start()

	// Start cron jobs
	stopCron, err := cron.RunCron(&cfg)
	if err != nil {
		panic(fmt.Sprintf("Error starting cron jobs: %v\n", err))
	}

	// Start Gin server
	r := gin.Default()
	r.SetHTMLTemplate(template.Must(template.ParseFiles(
		filepath.Join(rootPath, "website", "reader.html"),
		filepath.Join(rootPath, "website", "firelist.html"),
	)))

	r.Static("/assets", filepath.Join(rootPath, "website", "assets"))
	r.Static("/storage", filepath.Join(rootPath, "storage"))

	// Define gita simple GET route
	r.GET("/ping", func(ctx *gin.Context) {
		ctx.JSON(http.StatusOK, gin.H{
			"message": "pong",
		})
	})

	readerController := &reader.ReaderController{}
	container.MustFill(container.Global, readerController)
	r.GET("/", readerController.ReaderPageHandler())
	// Polled by the tracking page so theme changes reach terminals that stay open
	// for weeks without anyone reloading them.
	r.GET("/theme-state", readerController.ThemeStateHandler())

	// Add Routes for swagger documentation
	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerfiles.Handler))

	registerAdminPages(r, filepath.Join(rootPath, "website", "admin"))

	searchController := &search.SearchController{}
	container.MustFill(container.Global, searchController)
	r.GET("/search/:id", searchController.SearchHandler())

	fireListController := &firelist.FireListController{}
	container.MustFill(container.Global, fireListController)
	// Public by necessity: requiring a login during an evacuation is not an option.
	r.GET("/firelist/:grade", fireListController.FireListPageHandler())
	r.GET("/firelist/:grade/:formGroup", fireListController.FireListPageHandler())

	var terminalAuth httpauth.TerminalAuthMiddleware
	container.MustFill(container.Global, &terminalAuth)

	trackerController := &tracker.TrackerController{}
	container.MustFill(container.Global, trackerController)
	r.POST("/change-time", trackerController.ChangeTimeHandler())
	r.POST("/track", terminalAuth.MiddlewareFunc(), trackerController.TrackHandler())
	r.POST("/find-and-track", terminalAuth.MiddlewareFunc(), trackerController.FindAndTrackHandler())

	adminController := &adminapi.AdminAPIController{}
	container.MustFill(container.Global, adminController)
	r.POST("/register-terminal", adminController.RegisterTerminalHandler())

	registerAdminRoutes(r)

	port := cfg.AppPort
	if port == "" {
		port = "8080"
	}
	// Start the server on the configured port
	srv := &http.Server{Addr: "0.0.0.0:" + port, Handler: r}
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			panic(err)
		}
	}()

	waitForShutdown(srv, stopCron, aggregator)
}

// shutdownTimeout bounds how long in-flight HTTP requests get to finish.
const shutdownTimeout = 10 * time.Second

// waitForShutdown blocks until the process is asked to terminate, then stops
// everything in dependency order. The order matters: the aggregator is drained
// last, once the HTTP handlers and the cron jobs that feed it are gone, so no
// queued recalculation is lost on deploy or restart.
func waitForShutdown(srv *http.Server, stopCron cron.StopCronFunc, aggregator *reportaggregator.Aggregator) {
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		fmt.Printf("Error shutting down HTTP server: %v\n", err)
	}
	stopCron()
	aggregator.Stop()
}

// registerAdminPages serves the admin single-page app from adminDir. Its pages
// exist only in the browser's router, so every unknown path under /admin/ gets
// index.html: a reload or a bookmark of any page works, also of pages added
// later. A missing asset stays 404, because HTML in place of a script or a
// stylesheet would only hide the problem.
func registerAdminPages(r *gin.Engine, adminDir string) {
	index := filepath.Join(adminDir, "index.html")
	r.GET("/admin", func(ctx *gin.Context) { ctx.File(index) })
	r.Static("/admin/assets", filepath.Join(adminDir, "assets"))

	r.NoRoute(func(ctx *gin.Context) {
		method, path := ctx.Request.Method, ctx.Request.URL.Path
		if method != http.MethodGet && method != http.MethodHead {
			return
		}
		if strings.HasPrefix(path, "/admin/") && !strings.HasPrefix(path, "/admin/assets/") {
			ctx.File(index)
		}
	})
}

func registerAdminRoutes(r *gin.Engine) {
	var authManager httpauth.AuthManager
	container.MustFill(container.Global, &authManager)
	authMiddleware, err := authManager.Init()
	if err != nil {
		panic(fmt.Sprintf("Error initializing auth middleware: %v\n", err))
	}

	// Public routes
	r.POST("/login", adminLoginHandler(authMiddleware))
	r.POST("/refresh", adminRefreshHandler(authMiddleware)) // RFC 6749 compliant refresh endpoint
	r.POST("/logout", adminLogoutHandler(authMiddleware))

	adminGroup := r.Group("/admin-api", authMiddleware.MiddlewareFunc())
	adminGroup.GET("/dashboard", adminDashboardHandler)
	adminGroup.GET("/version", adminVersionHandler)

	adminController := &adminapi.AdminAPIController{}
	container.MustFill(container.Global, adminController)
	adminGroup.GET("/theme", adminController.GetThemeHandler())
	adminGroup.POST("/theme/assets/:slot", adminController.UploadThemeAssetHandler())
	adminGroup.DELETE("/theme/assets/:slot", adminController.ResetThemeAssetHandler())
	adminGroup.PUT("/theme/settings", adminController.UpdateThemeSettingsHandler())
	adminGroup.GET("/settings/attendance", adminController.GetAttendanceSettingsHandler())
	adminGroup.PUT("/settings/attendance", adminController.UpdateAttendanceSettingsHandler())
	adminGroup.GET("/current-user", adminController.CurrentUserHandler())
	adminGroup.GET("/users", adminController.ListUsersHandler())
	adminGroup.GET("/users/:id", adminController.GetUserHandler())
	adminGroup.POST("/users", adminController.CreateUserHandler())
	adminGroup.PUT("/users/:id", adminController.UpdateUserHandler())
	adminGroup.PUT("/users/:id/password", adminController.UpdatePasswordHandler())
	adminGroup.DELETE("/users/:id", adminController.DeleteUserHandler())

	adminGroup.GET("/visitors", adminController.ListVisitorsHandler())
	adminGroup.GET("/visitors/form-groups", adminController.ListFormGroupsHandler())
	adminGroup.GET("/visitors/:id", adminController.GetVisitorHandler())
	adminGroup.GET("/visitors/:id/tracks", adminController.VisitorTracksHandler())
	adminGroup.POST("/visitors", adminController.CreateVisitorHandler())
	adminGroup.PUT("/visitors/:id", adminController.UpdateVisitorHandler())
	adminGroup.POST("/visitors/:id/image", adminController.UploadVisitorImageHandler())
	adminGroup.POST("/visitors/:id/key", adminController.AddVisitorKeyHandler())
	adminGroup.DELETE("/visitors/:id/key/:key", adminController.RemoveVisitorKeyHandler())
	adminGroup.DELETE("/visitors/:id", adminController.DeleteVisitorHandler())

	adminGroup.GET("/reports/visits", adminController.VisitsReportsHandler())
	adminGroup.POST("/reports/visits", adminController.VisitsReportsPostHandler())
	adminGroup.POST("/reports/visits/export", adminController.VisitsReportsExportHandler())
	adminGroup.POST("/reports/attendance", adminController.AttendanceReportsPostHandler())
	adminGroup.POST("/reports/erp-sync-errors", adminController.ERPSyncErrorsReportHandler())
	adminGroup.POST("/reports/attendance/export", adminController.AttendanceReportsExportHandler())
	adminGroup.POST("/track/visit", adminController.ManualTrackHandler())

	// The switch that opens and closes the public /firelist pages.
	adminGroup.GET("/fire-alarm", adminController.GetFireAlarmHandler())
	adminGroup.POST("/fire-alarm", adminController.SetFireAlarmHandler())
}

// adminLoginHandler godoc
// @Summary      Login for admin API
// @Description  Authenticates a user with username/password and returns a JWT token.
// @Description  Credentials can be sent as JSON or form fields (`username`, `password`).
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        request  body      adminapi.LoginRequest      true  "Login credentials"
// @Success      200      {object}  adminapi.AuthTokenResponse
// @Failure      400      {object}  adminapi.AuthErrorResponse
// @Failure      401      {object}  adminapi.AuthErrorResponse
// @Router       /login [post]
func adminLoginHandler(authMiddleware *gjwt.GinJWTMiddleware) gin.HandlerFunc {
	return func(c *gin.Context) {
		authMiddleware.LoginHandler(c)
	}
}

// adminRefreshHandler godoc
// @Summary      Refresh admin JWT token
// @Description  Refreshes a valid JWT token and returns a new token pair.
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        request  body      adminapi.RefreshRequest  true  "Refresh token payload"
// @Success      200  {object}  adminapi.AuthTokenResponse
// @Failure      400  {object}  adminapi.AuthErrorResponse
// @Failure      401  {object}  adminapi.AuthErrorResponse
// @Router       /refresh [post]
func adminRefreshHandler(authMiddleware *gjwt.GinJWTMiddleware) gin.HandlerFunc {
	return func(c *gin.Context) {
		authMiddleware.RefreshHandler(c)
	}
}

// adminLogoutHandler godoc
// @Summary      Logout from admin API
// @Description  Revokes the given refresh token, ending the session on the server.
// @Description  The refresh token can be sent as JSON or form field (`refresh_token`). The access token
// @Description  stays valid until it expires, so clients must discard it.
// @Tags         auth
// @Accept       json
// @Produce      json
// @Param        request  body      adminapi.LogoutRequest  true  "Refresh token to revoke"
// @Success      200  {object}  adminapi.LogoutResponse
// @Router       /logout [post]
func adminLogoutHandler(authMiddleware *gjwt.GinJWTMiddleware) gin.HandlerFunc {
	return func(c *gin.Context) {
		authMiddleware.LogoutHandler(c)
	}
}

// adminDashboardHandler godoc
// @Summary      Get admin dashboard greeting
// @Description  Returns a simple dashboard welcome message for authenticated admin users.
// @Tags         admin-dashboard
// @Produce      json
// @Success      200  {object}  adminapi.DashboardResponse
// @Failure      401  {object}  adminapi.AuthErrorResponse
// @Failure      403  {object}  adminapi.AuthErrorResponse
// @Security     ApiKeyAuth
// @Router       /admin-api/dashboard [get]
func adminDashboardHandler(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"message": "Welcome to the admin dashboard!",
	})
}

// adminVersionHandler godoc
// @Summary      Get application version
// @Description  Returns the current application version. In development returns "2.0.x-dev", in production the actual release version.
// @Tags         admin-system
// @Produce      json
// @Success      200  {object}  adminapi.VersionResponse
// @Failure      401  {object}  adminapi.AuthErrorResponse
// @Failure      403  {object}  adminapi.AuthErrorResponse
// @Security     ApiKeyAuth
// @Router       /admin-api/version [get]
func adminVersionHandler(c *gin.Context) {
	resp := adminapi.VersionResponse{
		Version: version.Version,
	}
	c.JSON(http.StatusOK, resp)
}
