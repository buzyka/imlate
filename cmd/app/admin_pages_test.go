package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRegisterAdminPages(t *testing.T) {
	const indexHTML, script = "<html>admin app</html>", "console.log('app')"
	adminDir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(adminDir, "assets"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(adminDir, "index.html"), []byte(indexHTML), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(adminDir, "assets", "app.js"), []byte(script), 0o600))

	gin.SetMode(gin.TestMode)
	router := gin.New()
	registerAdminPages(router, adminDir)
	router.GET("/admin-api/version", func(ctx *gin.Context) { ctx.String(http.StatusOK, "api") })

	const notFound = "404 page not found"
	for _, tc := range []struct {
		method, path string
		status       int
		body         string
	}{
		{http.MethodGet, "/admin", http.StatusOK, indexHTML},
		{http.MethodGet, "/admin/login", http.StatusOK, indexHTML},
		{http.MethodGet, "/admin/login?redirect=%2Freports", http.StatusOK, indexHTML},
		{http.MethodGet, "/admin/users", http.StatusOK, indexHTML},
		{http.MethodGet, "/admin/admin-users", http.StatusOK, indexHTML},
		{http.MethodGet, "/admin/settings", http.StatusOK, indexHTML},
		{http.MethodGet, "/admin/settings/", http.StatusOK, indexHTML},
		{http.MethodGet, "/admin/profile", http.StatusOK, indexHTML},
		{http.MethodGet, "/admin/reports", http.StatusOK, indexHTML},
		{http.MethodGet, "/admin/added-later/42", http.StatusOK, indexHTML},
		{http.MethodHead, "/admin/reports", http.StatusOK, ""},

		{http.MethodGet, "/admin/assets/app.js", http.StatusOK, script},
		{http.MethodGet, "/admin/assets/missing.js", http.StatusNotFound, ""},

		{http.MethodPost, "/admin/reports", http.StatusNotFound, notFound},
		{http.MethodGet, "/admin-api/version", http.StatusOK, "api"},
		{http.MethodGet, "/admin-api/missing", http.StatusNotFound, notFound},
		{http.MethodGet, "/administrator", http.StatusNotFound, notFound},
		{http.MethodGet, "/missing", http.StatusNotFound, notFound},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
			assert.Equal(t, tc.status, w.Code)
			assert.Equal(t, tc.body, w.Body.String())
			if tc.body == indexHTML {
				assert.Equal(t, "text/html; charset=utf-8", w.Header().Get("Content-Type"))
			}
		})
	}
}
