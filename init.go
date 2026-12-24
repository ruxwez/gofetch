package gofetch

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"time"
)

// Headers maps header names to values. Names are matched case-insensitively.
// A "Host" entry sets the request host instead of a request header.
//
// Each name is sent once. To send several values, join them in one string:
// with ", " for list headers such as Accept, or with "; " for Cookie. To send
// them on separate lines, use Init.HeaderValues.
type Headers map[string]string

// toHTTP converts h to an http.Header. Keys are sorted so names repeated in
// different casings resolve deterministically.
func (h Headers) toHTTP() http.Header {
	header := make(http.Header, len(h))
	for _, k := range slices.Sorted(maps.Keys(h)) {
		header.Set(k, h[k])
	}
	return header
}

// Init describes a single request. The zero value is a GET request with no
// body, no extra headers and a background context.
type Init struct {
	// Method is the HTTP method. Empty means GET; any other value is uppercased.
	Method string
	// Headers are added to the request. The map is never modified.
	Headers Headers
	// HeaderValues are headers sent once per value, for servers that need the
	// same header on separate lines. They replace those in Headers with the same
	// name. An empty list omits the header, even if the Client sets it.
	HeaderValues http.Header
	// Body is the request body. Supported types are BodyEncoder, string,
	// []byte, url.Values and io.Reader; nil means no body. A body that
	// implements io.Closer is closed by Fetch, as net/http does.
	Body any
	// Signal is the context that controls the request. Nil means context.Background().
	Signal context.Context
	// Timeout limits the whole request, including redirects and reading the
	// response body. When set, it replaces the Timeout of the http.Client for
	// this request. Zero keeps the http.Client's own Timeout, which is no limit
	// for http.DefaultClient. Negative means no limit, even if the http.Client
	// has one. With Retries, it applies to each attempt; use Signal to limit
	// them all.
	Timeout time.Duration
	// Retries is how many times a failed request is sent again. Zero uses
	// Config.Retries, which is none by default. Negative means none.
	//
	// Network errors, timeouts and statuses 408, 429, 500, 502, 503 and 504 are
	// retried, with exponential backoff or after the time in Retry-After, up to
	// 30 seconds. If they all fail, Fetch returns the last response or error.
	//
	// Only requests that are safe to repeat are retried: GET, HEAD, OPTIONS,
	// TRACE, PUT and DELETE, or any with an Idempotency-Key header. The body
	// can't be a stream, such as a file.
	Retries int
	// MaxBodyBytes limits how many bytes Text, Bytes and JSON read from the
	// response body, counted after gzip decoding. Reading a longer body fails
	// with ErrBodyTooLarge. Zero uses Config.MaxBodyBytes, which is no limit by
	// default. Negative means no limit, even if the Client has one. Reading
	// Response.Body directly is never limited.
	MaxBodyBytes int64
}
