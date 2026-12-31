package isams

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRegistrationRequests_ReturnAPIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(strings.Repeat("x", maxErrorBodySize+10)))
	}))
	defer server.Close()
	client := &Client{HTTPClient: server.Client(), BaseURL: server.URL}

	_, periodsErr := client.GetCurrentRegistrationPeriodsForDivision(7)
	_, statusErr := client.GetRegistrationStatusForStudent("S1", 100)
	putErr := client.PutRegistration("S1", 100, RegistrationStatusRequest{})

	const registerPath = "/api/registration/register/100/students/S1"
	for _, tc := range []struct {
		err          error
		method, path string
		text         string
	}{
		{periodsErr, http.MethodGet, "/api/registration/periods", "failed to get registration periods: GET /api/registration/periods: 403 Forbidden"},
		{statusErr, http.MethodGet, registerPath, "failed to get registration status: GET " + registerPath + ": 403 Forbidden"},
		{putErr, http.MethodPut, registerPath, "failed to update registration status: PUT " + registerPath + ": 403 Forbidden"},
	} {
		var apiErr *APIError
		require.ErrorAs(t, tc.err, &apiErr)
		assert.Equal(t, tc.method, apiErr.Method)
		assert.Equal(t, tc.path, apiErr.Path)
		assert.Equal(t, http.StatusForbidden, apiErr.StatusCode)
		assert.Len(t, apiErr.Body, maxErrorBodySize)
		assert.EqualError(t, tc.err, tc.text)
	}
}

func TestClientFactory_RequestTimeout(t *testing.T) {
	release := make(chan struct{})
	var slowToken atomic.Bool
	slowToken.Store(true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == TokenEndpoint && !slowToken.Load() {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"t","token_type":"Bearer","expires_in":3600}`))
			return
		}
		<-release
	}))
	defer server.Close()
	defer close(release)
	tokenSource = nil
	t.Cleanup(func() { tokenSource = nil })

	factory := &ClientFactory{BaseURL: server.URL, RequestTimeout: 50 * time.Millisecond}
	_, err := factory.NewClient(context.Background())
	assert.ErrorIs(t, err, context.DeadlineExceeded)

	slowToken.Store(false)
	client, err := factory.NewClient(context.Background())
	require.NoError(t, err)
	_, err = client.GetCurrentRegistrationPeriodsForDivision(1)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	// The bulk sync uses HTTPClient directly and must not be limited.
	assert.Zero(t, client.HTTPClient.Timeout)
}

// Terminals scanning at the same time must not wait for each other's timeouts,
// and the second auth style oauth2 tries must not double the wait.
func TestClientFactory_TokenTimeoutIsShared(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer server.Close()
	defer close(release)
	tokenSource = nil
	t.Cleanup(func() { tokenSource = nil })

	const timeout = 500 * time.Millisecond
	factory := &ClientFactory{BaseURL: server.URL, RequestTimeout: timeout}
	start := time.Now()
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			_, err := factory.NewClient(context.Background())
			assert.ErrorIs(t, err, context.DeadlineExceeded)
		})
	}
	wg.Wait()
	assert.Less(t, time.Since(start), 2*timeout)
}

func TestRegistrationRequests_CutResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte(`{"registrationPeriods":[`))
	}))
	defer server.Close()
	client := &Client{HTTPClient: server.Client(), BaseURL: server.URL}

	_, err := client.GetCurrentRegistrationPeriodsForDivision(7)
	assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
	_, err = client.GetRegistrationStatusForStudent("S1", 100)
	assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
}
