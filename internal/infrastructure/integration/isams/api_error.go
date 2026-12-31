package isams

import (
	"fmt"
	"io"
	"net/http"
)

// maxErrorBodySize limits how much of an error response is kept.
const maxErrorBodySize = 16 * 1024

// APIError is an iSAMS response with an unexpected HTTP status.
type APIError struct {
	// Operation says what failed, for example "failed to get registration periods".
	Operation  string
	Method     string
	Path       string
	StatusCode int
	// Body is the response body, cut to 16 KB. It is not part of the error text.
	Body string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s: %s %s: %d %s", e.Operation, e.Method, e.Path, e.StatusCode, http.StatusText(e.StatusCode))
}

func newAPIError(operation string, req *http.Request, resp *http.Response) *APIError {
	// A body that cannot be read must not hide the status.
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodySize))
	return &APIError{
		Operation:  operation,
		Method:     req.Method,
		Path:       req.URL.Path,
		StatusCode: resp.StatusCode,
		Body:       string(body),
	}
}
