package isams

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/buzyka/imlate/internal/infrastructure/logging"
	"go.uber.org/zap"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
	"golang.org/x/sync/singleflight"
)

const (
	TokenEndpoint = "/auth/connect/token"
)

const (
	StudentsEndpoint                 = "/api/students"
	StudentByIDEndpoint              = "/api/students/{schoolId}"
	RegisterEndpoint                 = "/api/registration/register/{registrationPeriodId}/students/{schoolId}"
	RegistrationPeriodsEndpoint      = "/api/registration/periods"
	RegistrationStatusEndpoint       = "/api/registration/register/{registrationPeriodId}/students/{schoolId}"
	AbsenceCodesEndpoint             = "/api/registration/absencecodes"
	RegistrationPresentCodesEndpoint = "/api/registration/presentcodes"
	YearGroupsDivisionsEndpoint      = "/api/school/yeargroups/{yearGroupId}/divisions"
	StudentCurrentPhotoEndpoint      = "/api/students/{schoolId}/photos/current"
)

const (
	defaultRegistrationPeriodID = "22947"
)

// defaultRequestTimeout limits the requests a terminal or an admin waits for.
const defaultRequestTimeout = 10 * time.Second

var (
	tokenSourceMu sync.Mutex
	tokenSource   oauth2.TokenSource
)

type ClientFactory struct {
	BaseURL      string
	ClientID     string
	ClientSecret string
	Logger       *zap.SugaredLogger
	// RequestTimeout limits getting a token and each registration request. Zero means 10 seconds.
	RequestTimeout time.Duration
}

func (f *ClientFactory) NewClient(ctx context.Context) (*Client, error) {
	baseURL := strings.TrimRight(f.BaseURL, "/")
	tokenURL := baseURL + TokenEndpoint
	cfg := clientcredentials.Config{
		ClientID:     f.ClientID,
		ClientSecret: f.ClientSecret,
		TokenURL:     tokenURL,
	}

	timeout := f.RequestTimeout
	if timeout == 0 {
		timeout = defaultRequestTimeout
	}

	ts := getTokenSource(&cfg, timeout)
	// Validate token source by fetching a token
	if _, err := ts.Token(); err != nil {
		return nil, err
	}

	oAuthClient := oauth2.NewClient(ctx, ts)

	return &Client{
		HTTPClient:     oAuthClient,
		BaseURL:        baseURL,
		Logger:         f.Logger,
		RequestTimeout: timeout,
	}, nil
}

func getTokenSource(cfg *clientcredentials.Config, timeout time.Duration) oauth2.TokenSource {
	tokenSourceMu.Lock()
	defer tokenSourceMu.Unlock()
	if tokenSource == nil {
		tokenSource = &sharedTokenSource{
			source: oauth2.ReuseTokenSource(nil, &limitedTokenSource{cfg: cfg, timeout: timeout}),
		}
	}
	return tokenSource
}

// limitedTokenSource gets a token within the timeout. The limit covers the whole
// call, because oauth2 may send a second request with another auth style. It
// does not depend on the context of the scan that happened to need the token.
type limitedTokenSource struct {
	cfg     *clientcredentials.Config
	timeout time.Duration
}

func (s *limitedTokenSource) Token() (*oauth2.Token, error) {
	ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
	defer cancel()
	return s.cfg.Token(ctx)
}

// sharedTokenSource gives concurrent callers the result of one request. With
// ReuseTokenSource alone each would wait for the timeouts of those before it.
type sharedTokenSource struct {
	source oauth2.TokenSource
	group  singleflight.Group
}

func (s *sharedTokenSource) Token() (*oauth2.Token, error) {
	token, err, _ := s.group.Do("", func() (any, error) { return s.source.Token() })
	if err != nil {
		return nil, err
	}
	return token.(*oauth2.Token), nil
}

type Client struct {
	BaseURL    string
	HTTPClient *http.Client
	Logger     *zap.SugaredLogger
	// RequestTimeout limits the requests sent with Do, including reading the
	// response. The bulk sync requests (students, photos) do not use Do and
	// have no limit. Zero means no limit.
	RequestTimeout time.Duration
}

func (c *Client) Do(req *http.Request) (*http.Response, error) {
	start := time.Now()
	httpClient := *c.HTTPClient
	if c.RequestTimeout > 0 {
		httpClient.Timeout = c.RequestTimeout
	}
	resp, err := httpClient.Do(req)
	c.logRequestResult(req, resp, err, time.Since(start))
	return resp, err
}

// logRequestResult logs how an iSAMS request ended. Only fields that are safe
// by construction are logged: headers are never dumped, so credentials added
// now or later (including the OAuth token the transport sets) cannot reach the
// logs; the query string and body are left out for the same reason.
func (c *Client) logRequestResult(req *http.Request, resp *http.Response, err error, duration time.Duration) {
	logger := c.Logger
	if logger == nil {
		logger = logging.Fallback()
	}

	fields := []any{
		"method", req.Method,
		"host", req.URL.Host,
		"path", req.URL.Path,
		"duration_ms", duration.Milliseconds(),
	}
	if err != nil {
		logger.Debugw("isams request failed", append(fields, "error", requestErrorMessage(err))...)
		return
	}
	logger.Debugw("isams request",
		append(fields, "status", resp.StatusCode, "content_length", resp.ContentLength)...)
}

// requestErrorMessage drops the request URL that *url.Error puts into its
// message, since it carries the query string.
func requestErrorMessage(err error) string {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Op + ": " + urlErr.Err.Error()
	}
	return err.Error()
}
