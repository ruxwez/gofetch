package gofetch_test

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ruxwez/gofetch"
)

// newStallingServer never answers on "/". On "/body" it sends the headers and
// part of the body, then stalls.
func newStallingServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/body" {
			_, _ = io.WriteString(w, "partial")
			w.(http.Flusher).Flush()
		}
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetchTimeout(t *testing.T) {
	srv := newStallingServer(t)

	t.Run("waiting for headers", func(t *testing.T) {
		res, err := gofetch.Fetch(srv.URL, gofetch.Init{Timeout: 50 * time.Millisecond})
		checkWrapped(t, err)
		if res != nil {
			t.Errorf("response = %v, want nil", res)
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("errors.Is(err, context.DeadlineExceeded) = false for %v", err)
		}
	})

	t.Run("reading the body", func(t *testing.T) {
		res, err := gofetch.Fetch(srv.URL+"/body", gofetch.Init{Timeout: 300 * time.Millisecond})
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		_, err = res.Text()
		checkWrapped(t, err)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("errors.Is(err, context.DeadlineExceeded) = false for %v", err)
		}
	})
}

func TestFetchTimeoutAndHTTPClient(t *testing.T) {
	tests := []struct {
		name          string
		clientTimeout time.Duration
		initTimeout   time.Duration
		want          time.Duration // zero means no deadline
	}{
		{"neither set", 0, 0, 0},
		{"zero keeps the client timeout", time.Hour, 0, time.Hour},
		{"shorter replaces the client timeout", time.Hour, time.Minute, time.Minute},
		{"longer replaces the client timeout", time.Minute, time.Hour, time.Hour},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var remaining time.Duration
			hc := &http.Client{
				Timeout: tc.clientTimeout,
				Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					if deadline, ok := r.Context().Deadline(); ok {
						remaining = time.Until(deadline)
					}
					return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Request: r}, nil
				}),
			}
			res, err := gofetch.New(gofetch.Config{HTTPClient: hc}).
				Fetch("http://example.test/", gofetch.Init{Timeout: tc.initTimeout})
			if err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			defer res.Close()
			if remaining > tc.want || remaining < tc.want-30*time.Second {
				t.Errorf("time to deadline = %v, want about %v", remaining, tc.want)
			}
			if hc.Timeout != tc.clientTimeout {
				t.Errorf("caller's http.Client.Timeout changed to %v", hc.Timeout)
			}
		})
	}
}

func TestFetchClosesBodyWhenNotSent(t *testing.T) {
	tests := []struct {
		name string
		url  string
		init gofetch.Init
	}{
		{"invalid URL", "http://[::1]:namedport", gofetch.Init{}},
		{"negative timeout", "http://example.test/", gofetch.Init{Timeout: -time.Second}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := gofetch.New(gofetch.Config{HTTPClient: &http.Client{
				Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					t.Error("request was sent")
					return nil, errors.New("unexpected request")
				}),
			}})
			tb := &trackingBody{reader: strings.NewReader("payload")}
			tc.init.Body = tb
			res, err := client.Fetch(tc.url, tc.init)
			checkWrapped(t, err)
			if res != nil {
				t.Errorf("response = %v, want nil", res)
			}
			if tb.closes != 1 {
				t.Errorf("body closed %d times, want 1", tb.closes)
			}
		})
	}
}

func TestMaxBodyBytes(t *testing.T) {
	const payload = `"12345678"` // 10 bytes
	tests := []struct {
		name    string
		limit   int64
		wantErr bool
	}{
		{"zero means no limit", 0, false},
		{"negative means no limit", -1, false},
		{"largest limit", math.MaxInt64, false},
		{"above the body size", 11, false},
		{"exactly the body size", 10, false},
		{"below the body size", 9, true},
	}
	reads := map[string]func(*gofetch.Response) (string, error){
		"Text":  func(r *gofetch.Response) (string, error) { return r.Text() },
		"Bytes": func(r *gofetch.Response) (string, error) { b, err := r.Bytes(); return string(b), err },
		"JSON": func(r *gofetch.Response) (string, error) {
			s, err := r.JSON[string]()
			if err != nil {
				return s, err
			}
			return `"` + s + `"`, nil
		},
	}
	for _, tc := range tests {
		for name, read := range reads {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				tb := &trackingBody{reader: strings.NewReader(payload)}
				client := gofetch.New(gofetch.Config{
					MaxBodyBytes: tc.limit,
					HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
						return &http.Response{StatusCode: http.StatusOK, Body: tb, Request: r}, nil
					})},
				})
				res, err := client.Fetch("http://example.test/")
				if err != nil {
					t.Fatalf("Fetch: %v", err)
				}
				got, err := read(res)
				if tc.wantErr {
					checkWrapped(t, err)
					if !errors.Is(err, gofetch.ErrBodyTooLarge) {
						t.Errorf("errors.Is(err, ErrBodyTooLarge) = false for %v", err)
					}
					if got != "" {
						t.Errorf("got %q with an error, want no data", got)
					}
				} else if err != nil || got != payload {
					t.Errorf("got (%q, %v), want %q", got, err, payload)
				}
				if tb.closes != 1 {
					t.Errorf("body closed %d times, want 1", tb.closes)
				}
			})
		}
	}
}

func TestMaxBodyBytesCountsDecompressedBytes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		zw := gzip.NewWriter(w)
		_, _ = io.WriteString(zw, strings.Repeat("x", 1<<20)) // about 1 KiB compressed
		_ = zw.Close()
	}))
	t.Cleanup(srv.Close)

	res, err := gofetch.New(gofetch.Config{MaxBodyBytes: 64 << 10}).Fetch(srv.URL)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if _, err := res.Text(); !errors.Is(err, gofetch.ErrBodyTooLarge) {
		t.Errorf("errors.Is(err, ErrBodyTooLarge) = false for %v", err)
	}
}

func TestInitMaxBodyBytes(t *testing.T) {
	const payload = "1234567890"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, payload)
	}))
	t.Cleanup(srv.Close)

	tests := []struct {
		name    string
		config  int64
		init    int64
		wantErr bool
	}{
		{"neither set", 0, 0, false},
		{"only init", 0, 9, true},
		{"zero keeps the client limit", 9, 0, true},
		{"lower replaces the client limit", 100, 9, true},
		{"higher replaces the client limit", 9, 10, false},
		{"negative removes the client limit", 9, -1, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := gofetch.New(gofetch.Config{MaxBodyBytes: tc.config})
			res, err := client.Fetch(srv.URL, gofetch.Init{MaxBodyBytes: tc.init})
			if err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			got, err := res.Text()
			if tc.wantErr {
				if !errors.Is(err, gofetch.ErrBodyTooLarge) {
					t.Errorf("errors.Is(err, ErrBodyTooLarge) = false for %v", err)
				}
			} else if err != nil || got != payload {
				t.Errorf("Text = (%q, %v), want %q", got, err, payload)
			}
		})
	}

	t.Run("package-level Fetch", func(t *testing.T) {
		res, err := gofetch.Fetch(srv.URL, gofetch.Init{MaxBodyBytes: 9})
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		if _, err := res.Text(); !errors.Is(err, gofetch.ErrBodyTooLarge) {
			t.Errorf("errors.Is(err, ErrBodyTooLarge) = false for %v", err)
		}
	})
}
