package gofetch

import (
	"context"
	"crypto/tls"
	"errors"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	retryBaseDelay = 250 * time.Millisecond
	retryMaxDelay  = 30 * time.Second
)

// doWithRetries sends req, retrying transient failures up to retries times. If
// it gives up, it returns the outcome of the last attempt.
func doWithRetries(client *http.Client, req *http.Request, retries int) (*http.Response, error) {
	if !isRepeatable(req) {
		retries = 0
	}
	ctx := req.Context()
	for attempt := 0; ; attempt++ {
		// Send a copy: a cookie jar or a transport may change its headers.
		sent := req.Clone(ctx)
		if attempt > 0 && req.GetBody != nil {
			body, err := req.GetBody()
			if err != nil {
				return nil, err
			}
			sent.Body = body
		}
		resp, err := client.Do(sent)
		if attempt >= retries || !isTransient(ctx, resp, err) {
			return resp, err
		}
		delay := retryDelay(attempt, resp)
		deadline, ok := ctx.Deadline()
		if delay > retryMaxDelay || ok && time.Until(deadline) <= delay {
			return resp, err
		}
		if resp != nil {
			_ = resp.Body.Close()
		}
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// isRepeatable reports whether sending req twice is safe, possible and useful.
func isRepeatable(req *http.Request) bool {
	if req.Body != nil && req.GetBody == nil {
		return false
	}
	if req.URL.Host == "" {
		return false // the scheme is missing, as in "example.com/x"
	}
	switch req.Method {
	case "GET", "HEAD", "OPTIONS", "TRACE", "PUT", "DELETE":
		return true
	}
	// The same convention net/http uses.
	return req.Header.Get("Idempotency-Key") != "" || req.Header.Get("X-Idempotency-Key") != ""
}

// isTransient reports whether another attempt may succeed.
func isTransient(ctx context.Context, resp *http.Response, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	if err != nil {
		// A response with an error means that CheckRedirect failed.
		var certErr *tls.CertificateVerificationError
		return resp == nil && !errors.As(err, &certErr) && !isInvalidRequest(err)
	}
	switch resp.StatusCode {
	case http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusInternalServerError,
		http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// isInvalidRequest reports whether net/http refused to send the request, which
// would happen again. These errors have no type, only a message.
func isInvalidRequest(err error) bool {
	var urlErr *url.Error
	return errors.As(err, &urlErr) &&
		(strings.HasPrefix(urlErr.Err.Error(), "unsupported protocol scheme") ||
			strings.HasPrefix(urlErr.Err.Error(), "net/http: invalid header"))
}

// retryDelay returns the wait the server asks for in Retry-After or, without
// one, an exponential backoff with jitter.
func retryDelay(attempt int, resp *http.Response) time.Duration {
	if resp != nil {
		after := resp.Header.Get("Retry-After")
		if seconds, err := strconv.ParseUint(after, 10, 64); err == nil {
			return time.Duration(min(seconds, 3600)) * time.Second // avoids overflow
		}
		if date, err := http.ParseTime(after); err == nil {
			return max(time.Until(date), 0)
		}
	}
	delay := min(retryBaseDelay<<min(attempt, 10), retryMaxDelay)
	return delay/2 + rand.N(delay/2)
}
