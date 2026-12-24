package gofetch

import (
	"context"
	"time"
)

// Headers maps header names to values. Names are matched case-insensitively.
// A "Host" entry sets the request host instead of a request header.
//
// Each name is sent once. To send several values, join them in one string:
// with ", " for list headers such as Accept, or with "; " for Cookie.
type Headers map[string]string

// Init describes a single request. The zero value is a GET request with no
// body, no extra headers and a background context.
type Init struct {
	// Method is the HTTP method. Empty means GET; any other value is uppercased.
	Method string
	// Headers are added to the request. The map is never modified.
	Headers Headers
	// Body is the request body. Supported types are BodyEncoder, string,
	// []byte, url.Values and io.Reader; nil means no body. A body that
	// implements io.Closer is closed by Fetch, as net/http does.
	Body any
	// Signal is the context that controls the request. Nil means context.Background().
	Signal context.Context
	// Timeout limits the whole request, including redirects and reading the
	// response body. When set, it replaces the Timeout of the http.Client for
	// this request. Zero keeps the http.Client's own Timeout, which is no limit
	// for http.DefaultClient. A negative value is an error.
	Timeout time.Duration
	// MaxBodyBytes limits how many bytes Text, Bytes and JSON read from the
	// response body, counted after gzip decoding. Reading a longer body fails
	// with ErrBodyTooLarge. Zero uses Config.MaxBodyBytes, which is no limit by
	// default. Negative means no limit, even if the Client has one. Reading
	// Response.Body directly is never limited.
	MaxBodyBytes int64
}
