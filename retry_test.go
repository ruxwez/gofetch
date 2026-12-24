package gofetch_test

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ruxwez/gofetch"
)

func reply(r *http.Request, status int, header http.Header) *http.Response {
	return &http.Response{StatusCode: status, Header: header, Body: http.NoBody, Request: r}
}

func transportClient(cfg gofetch.Config, rt roundTripFunc) *gofetch.Client {
	cfg.HTTPClient = &http.Client{Transport: rt}
	return gofetch.New(cfg)
}

func TestRetriesWhich(t *testing.T) {
	netErr := errors.New("connection reset")
	tests := []struct {
		name   string
		config int
		init   gofetch.Init
		status int // zero means err
		err    error
		want   int // attempts
	}{
		{"off by default", 0, gofetch.Init{}, 503, nil, 1},
		{"init", 0, gofetch.Init{Retries: 2}, 503, nil, 3},
		{"config", 2, gofetch.Init{}, 503, nil, 3},
		{"init replaces config", 5, gofetch.Init{Retries: 1}, 503, nil, 2},
		{"negative disables", 5, gofetch.Init{Retries: -1}, 503, nil, 1},
		{"network error", 2, gofetch.Init{}, 0, netErr, 3},
		{"408", 2, gofetch.Init{}, 408, nil, 3},
		{"429", 2, gofetch.Init{}, 429, nil, 3},
		{"500", 2, gofetch.Init{}, 500, nil, 3},
		{"502", 2, gofetch.Init{}, 502, nil, 3},
		{"504", 2, gofetch.Init{}, 504, nil, 3},
		{"404", 2, gofetch.Init{}, 404, nil, 1},
		{"501", 2, gofetch.Init{}, 501, nil, 1},
		{"bad certificate", 2, gofetch.Init{}, 0, &tls.CertificateVerificationError{Err: netErr}, 1},
		{"HEAD", 2, gofetch.Init{Method: "HEAD"}, 503, nil, 3},
		{"OPTIONS", 2, gofetch.Init{Method: "OPTIONS"}, 503, nil, 3},
		{"TRACE", 2, gofetch.Init{Method: "TRACE"}, 503, nil, 3},
		{"DELETE", 2, gofetch.Init{Method: "DELETE"}, 503, nil, 3},
		{"PATCH", 2, gofetch.Init{Method: "PATCH", Body: "x"}, 503, nil, 1},
		{"PUT", 2, gofetch.Init{Method: "PUT", Body: "x"}, 503, nil, 3},
		{"POST", 2, gofetch.Init{Method: "POST", Body: "x"}, 503, nil, 1},
		{"POST with key", 2, gofetch.Init{Method: "POST", Body: "x", Headers: gofetch.Headers{"Idempotency-Key": "1"}}, 503, nil, 3},
		{"POST with x-key", 2, gofetch.Init{Method: "POST", Headers: gofetch.Headers{"X-Idempotency-Key": "1"}}, 503, nil, 3},
		{"stream", 2, gofetch.Init{Method: "PUT", Body: io.MultiReader(strings.NewReader("x"))}, 503, nil, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				attempts := 0
				client := transportClient(gofetch.Config{Retries: tc.config}, func(r *http.Request) (*http.Response, error) {
					attempts++
					if r.Body != nil {
						if data, _ := io.ReadAll(r.Body); string(data) != "x" {
							t.Errorf("attempt %d: body = %q, want x", attempts, data)
						}
					}
					if tc.err != nil {
						return nil, tc.err
					}
					return reply(r, tc.status, nil), nil
				})
				res, err := client.Fetch("http://example.test/", tc.init)
				if attempts != tc.want {
					t.Errorf("attempts = %d, want %d", attempts, tc.want)
				}
				if !errors.Is(err, tc.err) {
					t.Errorf("err = %v, want %v", err, tc.err)
				}
				if err == nil && res.Status != tc.status {
					t.Errorf("Status = %d, want %d", res.Status, tc.status)
				}
			})
		})
	}
}

func TestRetriesNotForURLWithoutScheme(t *testing.T) {
	for _, url := range []string{"example.test/x", "localhost:8080/x"} {
		attempts := 0
		client := transportClient(gofetch.Config{Retries: 1}, func(*http.Request) (*http.Response, error) {
			attempts++
			return nil, errors.New("unsupported protocol scheme")
		})
		if _, err := client.Fetch(url); err == nil || attempts > 1 {
			t.Errorf("%s: err = %v after %d attempts", url, err, attempts)
		}
	}
}

func TestRetriesNotForInvalidRequests(t *testing.T) {
	tests := []struct {
		name, url string
		headers   gofetch.Headers
		want      int // round trips
	}{
		{"scheme", "ftp://example.test/", nil, 1},
		{"header name", "http://example.test/", gofetch.Headers{"bad name": "x"}, 1},
		{"header value", "http://example.test/", gofetch.Headers{"X-Bad": "a\nb"}, 1},
		{"redirect to a bad scheme", "http://example.test/redirect", nil, 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				attempts := 0
				// The real transport, because the errors must be those of net/http.
				transport := &http.Transport{}
				client := transportClient(gofetch.Config{Retries: 2}, func(r *http.Request) (*http.Response, error) {
					attempts++
					if r.URL.Path == "/redirect" {
						return reply(r, 302, http.Header{"Location": {"ftp://example.test/"}}), nil
					}
					return transport.RoundTrip(r)
				})
				_, err := client.Fetch(tc.url, gofetch.Init{Headers: tc.headers})
				checkWrapped(t, err)
				if attempts != tc.want {
					t.Errorf("round trips = %d, want %d (err = %v)", attempts, tc.want, err)
				}
			})
		})
	}
}

func TestRetriesDelay(t *testing.T) {
	tests := []struct {
		name       string
		retryAfter func() string
		min, max   time.Duration
		attempts   int
	}{
		{"backoff", func() string { return "" }, 125 * time.Millisecond, 250 * time.Millisecond, 2},
		{"invalid", func() string { return "-5" }, 125 * time.Millisecond, 250 * time.Millisecond, 2},
		{"seconds", func() string { return "7" }, 7 * time.Second, 7 * time.Second, 2},
		{"date", func() string { return time.Now().Add(9 * time.Second).UTC().Format(http.TimeFormat) }, 8 * time.Second, 9 * time.Second, 2},
		{"past date", func() string { return time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat) }, 0, 0, 2},
		{"too long", func() string { return "31" }, 0, 0, 1},
		{"overflow", func() string { return "18446744073709551615" }, 0, 0, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				attempts := 0
				client := transportClient(gofetch.Config{Retries: 1}, func(r *http.Request) (*http.Response, error) {
					attempts++
					return reply(r, 503, http.Header{"Retry-After": {tc.retryAfter()}}), nil
				})
				start := time.Now()
				if _, err := client.Fetch("http://example.test/"); err != nil {
					t.Fatal(err)
				}
				if d := time.Since(start); d < tc.min || d > tc.max {
					t.Errorf("waited %v, want %v to %v", d, tc.min, tc.max)
				}
				if attempts != tc.attempts {
					t.Errorf("attempts = %d, want %d", attempts, tc.attempts)
				}
			})
		})
	}
}

func TestRetriesBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var last time.Time
		attempt, random := 0, false
		client := transportClient(gofetch.Config{Retries: 80}, func(r *http.Request) (*http.Response, error) {
			if attempt > 0 {
				limit := min(250*time.Millisecond<<min(attempt-1, 10), 30*time.Second)
				d := time.Since(last)
				if d < limit/2 || d > limit {
					t.Errorf("wait %d = %v, want %v to %v", attempt, d, limit/2, limit)
				}
				random = random || d != limit/2 && d != limit
			}
			attempt++
			last = time.Now()
			return reply(r, 503, nil), nil
		})
		if _, err := client.Fetch("http://example.test/"); err != nil {
			t.Fatal(err)
		}
		if !random {
			t.Error("the wait has no jitter")
		}
	})
}

func TestRetriesCloseDiscardedResponses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var bodies []*trackingBody
		client := transportClient(gofetch.Config{Retries: 2}, func(r *http.Request) (*http.Response, error) {
			res := reply(r, 503, nil)
			bodies = append(bodies, &trackingBody{reader: strings.NewReader("busy")})
			res.Body = bodies[len(bodies)-1]
			return res, nil
		})
		res, err := client.Fetch("http://example.test/")
		if err != nil {
			t.Fatal(err)
		}
		if bodies[0].closes != 1 || bodies[1].closes != 1 || bodies[2].closes != 0 {
			t.Errorf("closes = %d, %d, %d, want 1, 1, 0", bodies[0].closes, bodies[1].closes, bodies[2].closes)
		}
		if text, err := res.Text(); text != "busy" || err != nil {
			t.Errorf("Text() = %q, %v, want the last response", text, err)
		}
	})
}

func TestRetriesAndContext(t *testing.T) {
	t.Run("canceled while waiting", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			time.AfterFunc(time.Second, cancel)
			client := transportClient(gofetch.Config{Retries: 3}, func(r *http.Request) (*http.Response, error) {
				return reply(r, 503, http.Header{"Retry-After": {"20"}}), nil
			})
			start := time.Now()
			_, err := client.Fetch("http://example.test/", gofetch.Init{Signal: ctx})
			checkWrapped(t, err)
			if !errors.Is(err, context.Canceled) || time.Since(start) != time.Second {
				t.Errorf("err = %v after %v", err, time.Since(start))
			}
		})
	})
	t.Run("deadline before the next attempt", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			client := transportClient(gofetch.Config{Retries: 3}, func(r *http.Request) (*http.Response, error) {
				return reply(r, 503, http.Header{"Retry-After": {"20"}}), nil
			})
			start := time.Now()
			res, err := client.Fetch("http://example.test/", gofetch.Init{Signal: ctx})
			if err != nil || res.Status != 503 || time.Since(start) != 0 {
				t.Errorf("res = %v, err = %v after %v, want the 503 at once", res, err, time.Since(start))
			}
		})
	})
	t.Run("canceled during an attempt", func(t *testing.T) {
		attempts := 0
		ctx, cancel := context.WithCancel(t.Context())
		client := transportClient(gofetch.Config{Retries: 3}, func(r *http.Request) (*http.Response, error) {
			attempts++
			cancel()
			return nil, r.Context().Err()
		})
		_, err := client.Fetch("http://example.test/", gofetch.Init{Signal: ctx})
		if !errors.Is(err, context.Canceled) || attempts != 1 {
			t.Errorf("err = %v after %d attempts", err, attempts)
		}
		var urlErr *url.Error
		if !errors.As(err, &urlErr) {
			t.Errorf("err = %v, want the error of the attempt", err)
		}
	})
	t.Run("timeout is per attempt", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			attempts := 0
			client := transportClient(gofetch.Config{Retries: 1}, func(r *http.Request) (*http.Response, error) {
				if attempts++; attempts == 1 {
					<-r.Context().Done()
					return nil, r.Context().Err()
				}
				return reply(r, 200, nil), nil
			})
			res, err := client.Fetch("http://example.test/", gofetch.Init{Timeout: time.Second})
			if err != nil {
				t.Fatal(err)
			}
			res.Close()
		})
	})
}

func TestRetriesDoNotRepeatJarCookies(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		jar.SetCookies(&url.URL{Scheme: "http", Host: "example.test"}, []*http.Cookie{{Name: "a", Value: "1"}})
		client := gofetch.New(gofetch.Config{Retries: 2, HTTPClient: &http.Client{
			Jar: jar,
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if got := r.Header.Get("Cookie"); got != "a=1" {
					t.Errorf("Cookie = %q, want a=1", got)
				}
				return reply(r, 503, nil), nil
			}),
		}})
		if _, err := client.Fetch("http://example.test/"); err != nil {
			t.Fatal(err)
		}
	})
}
