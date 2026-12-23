// Package gofetch provides a small, fetch-like API over net/http.
//
// A request is described by [Init] and executed with [Fetch] or [Client.Fetch].
// Redirects, transparent gzip decoding and connection pooling are handled by
// net/http. HTTP 4xx and 5xx responses are not errors; check [Response.OK].
package gofetch
