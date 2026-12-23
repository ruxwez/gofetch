package gofetch

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

// Response is the result of a request. HTTP error statuses (4xx and 5xx)
// produce a Response with OK false and a nil error.
type Response struct {
	// OK is true when Status is between 200 and 299 inclusive.
	OK bool
	// Status is the HTTP status code, for example 404.
	Status int
	// StatusText is the reason phrase without the code, for example "Not Found".
	StatusText string
	// URL is the final URL after following redirects.
	URL string
	// Redirected is true when at least one redirect was followed.
	Redirected bool
	// Headers holds the response headers.
	Headers http.Header
	// Body is the response body. Text, Bytes and JSON read and close it.
	Body io.ReadCloser
	// Raw is the underlying net/http response.
	Raw *http.Response
}

// newResponse builds a Response from a net/http response.
func newResponse(resp *http.Response) *Response {
	res := &Response{
		OK:         resp.StatusCode >= 200 && resp.StatusCode <= 299,
		Status:     resp.StatusCode,
		StatusText: statusText(resp),
		Headers:    resp.Header,
		Body:       resp.Body,
		Raw:        resp,
	}
	if resp.Request != nil {
		res.Redirected = resp.Request.Response != nil
		if resp.Request.URL != nil {
			res.URL = resp.Request.URL.String()
		}
	}
	return res
}

// statusText returns the reason phrase without the numeric code, falling back
// to net/http's canonical text when the status line has none.
func statusText(resp *http.Response) string {
	if _, after, ok := strings.Cut(resp.Status, " "); ok {
		if text := strings.TrimSpace(after); text != "" {
			return text
		}
	}
	return http.StatusText(resp.StatusCode)
}

// Text reads the whole body as a string and closes it.
func (r *Response) Text() (string, error) {
	data, err := r.Bytes()
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// Bytes reads the whole body and closes it. A close error is ignored because
// the data has already been read in full by then.
func (r *Response) Bytes() ([]byte, error) {
	if r.Body == nil {
		return nil, wrapError(errors.New("response body is nil"))
	}
	defer r.Body.Close()
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, wrapError(err)
	}
	return data, nil
}

// JSON decodes the whole body as JSON into a new T value and closes the body.
// It returns the zero T value on any error.
func (r *Response) JSON[T any]() (T, error) {
	var zero T
	data, err := r.Bytes()
	if err != nil {
		return zero, err
	}
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		return zero, wrapError(err)
	}
	return value, nil
}

// Close closes the response body. It is safe to call after Text, Bytes or
// JSON; closing an already closed body depends on the underlying body.
func (r *Response) Close() error {
	if r == nil || r.Body == nil {
		return nil
	}
	return wrapError(r.Body.Close())
}
