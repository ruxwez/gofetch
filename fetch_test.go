package gofetch_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ruxwez/gofetch"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

// checkWrapped asserts that err carries the gofetch prefix exactly once.
func checkWrapped(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	const prefix = "gofetch: "
	msg := err.Error()
	if !strings.HasPrefix(msg, prefix) {
		t.Fatalf("error %q does not start with %q", msg, prefix)
	}
	if strings.HasPrefix(strings.TrimPrefix(msg, prefix), prefix) {
		t.Fatalf("error %q has a duplicated prefix", msg)
	}
}

type echoRequest struct {
	Method        string      `json:"method"`
	Body          string      `json:"body"`
	ContentType   string      `json:"contentType"`
	ContentLength int64       `json:"contentLength"`
	Host          string      `json:"host"`
	Header        http.Header `json:"header"`
}

func newEchoServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		echo := echoRequest{
			Method:        r.Method,
			Body:          string(body),
			ContentType:   r.Header.Get("Content-Type"),
			ContentLength: r.ContentLength,
			Host:          r.Host,
			Header:        r.Header.Clone(),
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(echo)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func readEcho(t *testing.T, res *gofetch.Response) echoRequest {
	t.Helper()
	echo, err := res.JSON[echoRequest]()
	if err != nil {
		t.Fatalf("decoding echo response: %v", err)
	}
	return echo
}

type customEncoder struct{}

func (customEncoder) EncodeBody() (io.Reader, string, error) {
	return bytes.NewReader([]byte("custom-body")), "application/x-custom", nil
}

type failingEncoder struct{ err error }

func (e failingEncoder) EncodeBody() (io.Reader, string, error) {
	return nil, "", e.err
}

func TestFetchDefaultGet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Method", r.Method)
		w.Header().Set("X-Query", r.URL.RawQuery)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "hello")
	}))
	t.Cleanup(srv.Close)

	wantURL := srv.URL + "/hello?x=1"
	res, err := gofetch.Fetch(wantURL)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if res == nil {
		t.Fatal("Fetch returned a nil response")
	}
	if !res.OK {
		t.Errorf("OK = false, want true")
	}
	if res.Status != http.StatusOK {
		t.Errorf("Status = %d, want 200", res.Status)
	}
	if res.StatusText != "OK" {
		t.Errorf("StatusText = %q, want %q", res.StatusText, "OK")
	}
	if res.URL != wantURL {
		t.Errorf("URL = %q, want %q", res.URL, wantURL)
	}
	if res.Redirected {
		t.Errorf("Redirected = true, want false")
	}
	if res.Raw == nil {
		t.Error("Raw = nil, want the underlying *http.Response")
	}
	if got := res.Headers.Get("X-Method"); got != "GET" {
		t.Errorf("X-Method = %q, want GET", got)
	}
	if got := res.Headers.Get("X-Query"); got != "x=1" {
		t.Errorf("X-Query = %q, want x=1", got)
	}
	if got := res.Headers.Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q, want text/plain; charset=utf-8", got)
	}
	body, err := res.Text()
	if err != nil {
		t.Fatalf("Text: %v", err)
	}
	if body != "hello" {
		t.Errorf("body = %q, want %q", body, "hello")
	}
}

func TestFetchMethods(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Method", r.Method)
		_, _ = io.WriteString(w, r.Method)
	}))
	t.Cleanup(srv.Close)

	tests := []struct {
		name       string
		method     string
		wantMethod string
	}{
		{"empty defaults to GET", "", "GET"},
		{"lowercase is uppercased", "get", "GET"},
		{"lowercase post", "post", "POST"},
		{"mixed case put", "Put", "PUT"},
		{"delete", "delete", "DELETE"},
		{"patch", "patch", "PATCH"},
		{"head", "head", "HEAD"},
		{"options", "options", "OPTIONS"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, err := gofetch.Fetch(srv.URL, gofetch.Init{Method: tc.method})
			if err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			if got := res.Headers.Get("X-Method"); got != tc.wantMethod {
				t.Errorf("server saw method %q, want %q", got, tc.wantMethod)
			}
			body, err := res.Text()
			if err != nil {
				t.Fatalf("Text: %v", err)
			}
			wantBody := tc.wantMethod
			if tc.wantMethod == http.MethodHead {
				wantBody = ""
			}
			if body != wantBody {
				t.Errorf("body = %q, want %q", body, wantBody)
			}
		})
	}
}

func TestFetchHeadersAndHost(t *testing.T) {
	srv := newEchoServer(t)

	headers := gofetch.Headers{
		"X-Test":  "value",
		"host":    "example.test",
		"x-lower": "kept",
	}
	echo, err := func() (echoRequest, error) {
		res, err := gofetch.Fetch(srv.URL, gofetch.Init{Headers: headers})
		if err != nil {
			return echoRequest{}, err
		}
		e, err := res.JSON[echoRequest]()
		if err != nil {
			return echoRequest{}, err
		}
		return e, nil
	}()
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if got := echo.Header.Get("X-Test"); got != "value" {
		t.Errorf("X-Test = %q, want value", got)
	}
	if got := echo.Header.Get("X-Lower"); got != "kept" {
		t.Errorf("X-Lower = %q, want kept", got)
	}
	if echo.Host != "example.test" {
		t.Errorf("Host = %q, want example.test", echo.Host)
	}
	if got := echo.Header.Get("Host"); got != "" {
		t.Errorf("Host leaked into request headers: %q", got)
	}
	if len(headers) != 3 {
		t.Fatalf("caller's Headers map was mutated: %v", headers)
	}
	if headers["host"] != "example.test" || headers["X-Test"] != "value" || headers["x-lower"] != "kept" {
		t.Errorf("caller's Headers map was mutated: %v", headers)
	}
}

func TestFetchBodyTypes(t *testing.T) {
	srv := newEchoServer(t)

	tests := []struct {
		name       string
		body       any
		wantBody   string
		wantCT     string
		wantLength int64
	}{
		{
			name:       "nil",
			body:       nil,
			wantBody:   "",
			wantCT:     "",
			wantLength: 0,
		},
		{
			name:       "string",
			body:       "hello",
			wantBody:   "hello",
			wantCT:     "text/plain;charset=UTF-8",
			wantLength: 5,
		},
		{
			name:       "bytes",
			body:       []byte("bytes"),
			wantBody:   "bytes",
			wantCT:     "",
			wantLength: 5,
		},
		{
			name:       "url values",
			body:       url.Values{"a": {"1"}, "b": {"two"}},
			wantBody:   "a=1&b=two",
			wantCT:     "application/x-www-form-urlencoded;charset=UTF-8",
			wantLength: 9,
		},
		{
			name:       "io reader",
			body:       strings.NewReader("from-reader"),
			wantBody:   "from-reader",
			wantCT:     "",
			wantLength: 11,
		},
		{
			name:       "json",
			body:       gofetch.JSON(map[string]string{"name": "ada"}),
			wantBody:   `{"name":"ada"}`,
			wantCT:     "application/json",
			wantLength: 14,
		},
		{
			name:       "body encoder",
			body:       customEncoder{},
			wantBody:   "custom-body",
			wantCT:     "application/x-custom",
			wantLength: 11,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, err := gofetch.Fetch(srv.URL, gofetch.Init{Method: "POST", Body: tc.body})
			if err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			echo := readEcho(t, res)
			if echo.Method != http.MethodPost {
				t.Errorf("method = %q, want POST", echo.Method)
			}
			if echo.Body != tc.wantBody {
				t.Errorf("body = %q, want %q", echo.Body, tc.wantBody)
			}
			if echo.ContentType != tc.wantCT {
				t.Errorf("Content-Type = %q, want %q", echo.ContentType, tc.wantCT)
			}
			if echo.ContentLength != tc.wantLength {
				t.Errorf("Content-Length = %d, want %d", echo.ContentLength, tc.wantLength)
			}
		})
	}
}

func TestFetchContentTypeOverride(t *testing.T) {
	srv := newEchoServer(t)

	tests := []struct {
		name     string
		body     any
		headers  gofetch.Headers
		wantCT   string
		wantBody string
	}{
		{
			name:     "json body with lowercase header",
			body:     gofetch.JSON(map[string]string{"a": "b"}),
			headers:  gofetch.Headers{"content-type": "application/vnd.test+json"},
			wantCT:   "application/vnd.test+json",
			wantBody: `{"a":"b"}`,
		},
		{
			name:     "string body with uppercase header",
			body:     "hi",
			headers:  gofetch.Headers{"CONTENT-TYPE": "text/custom"},
			wantCT:   "text/custom",
			wantBody: "hi",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, err := gofetch.Fetch(srv.URL, gofetch.Init{
				Method:  "POST",
				Headers: tc.headers,
				Body:    tc.body,
			})
			if err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			echo := readEcho(t, res)
			if echo.ContentType != tc.wantCT {
				t.Errorf("Content-Type = %q, want %q", echo.ContentType, tc.wantCT)
			}
			if values := echo.Header.Values("Content-Type"); len(values) != 1 {
				t.Errorf("Content-Type values = %v, want exactly one", values)
			}
			if echo.Body != tc.wantBody {
				t.Errorf("body = %q, want %q", echo.Body, tc.wantBody)
			}
		})
	}
}

func TestFetchUnsupportedBody(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
	}))
	t.Cleanup(srv.Close)

	for _, body := range []any{42, true, struct{}{}} {
		t.Run(fmt.Sprintf("%T", body), func(t *testing.T) {
			res, err := gofetch.Fetch(srv.URL, gofetch.Init{Method: "POST", Body: body})
			checkWrapped(t, err)
			if res != nil {
				t.Errorf("response = %v, want nil", res)
			}
			msg := err.Error()
			if !strings.Contains(msg, fmt.Sprintf("%T", body)) {
				t.Errorf("error %q does not name type %T", msg, body)
			}
			if !strings.Contains(msg, "gofetch.JSON") {
				t.Errorf("error %q does not suggest gofetch.JSON", msg)
			}
		})
	}
	if got := calls.Load(); got != 0 {
		t.Errorf("server received %d requests, want 0", got)
	}
}

func TestJSONMarshalError(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
	}))
	t.Cleanup(srv.Close)

	res, err := gofetch.Fetch(srv.URL, gofetch.Init{
		Method: "POST",
		Body:   gofetch.JSON(make(chan int)),
	})
	checkWrapped(t, err)
	if res != nil {
		t.Errorf("response = %v, want nil", res)
	}
	var typeErr *json.UnsupportedTypeError
	if !errors.As(err, &typeErr) {
		t.Errorf("errors.As(*json.UnsupportedTypeError) = false for %v", err)
	}
	if got := calls.Load(); got != 0 {
		t.Errorf("server received %d requests, want 0", got)
	}
}

func TestBodyEncoderError(t *testing.T) {
	sentinel := errors.New("encode failed")
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
	}))
	t.Cleanup(srv.Close)

	res, err := gofetch.Fetch(srv.URL, gofetch.Init{
		Method: "POST",
		Body:   failingEncoder{err: sentinel},
	})
	checkWrapped(t, err)
	if res != nil {
		t.Errorf("response = %v, want nil", res)
	}
	if !errors.Is(err, sentinel) {
		t.Errorf("errors.Is(err, sentinel) = false for %v", err)
	}
	if got := calls.Load(); got != 0 {
		t.Errorf("server received %d requests, want 0", got)
	}

	t.Run("existing prefix is not duplicated", func(t *testing.T) {
		sentinel := errors.New("gofetch: already prefixed")
		res, err := gofetch.Fetch(srv.URL, gofetch.Init{Body: failingEncoder{err: sentinel}})
		checkWrapped(t, err)
		if res != nil {
			t.Errorf("response = %v, want nil", res)
		}
		if !errors.Is(err, sentinel) {
			t.Errorf("errors.Is(err, sentinel) = false for %v", err)
		}
	})
}

func TestFetchMultipleInit(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
	}))
	t.Cleanup(srv.Close)

	res, err := gofetch.Fetch(srv.URL, gofetch.Init{}, gofetch.Init{Method: "POST"})
	checkWrapped(t, err)
	if res != nil {
		t.Errorf("response = %v, want nil", res)
	}
	if !strings.Contains(err.Error(), "Init") {
		t.Errorf("error %q does not mention Init", err)
	}
	if got := calls.Load(); got != 0 {
		t.Errorf("server received %d requests, want 0", got)
	}

	if _, err := gofetch.Fetch(srv.URL, gofetch.Init{}, gofetch.Init{}, gofetch.Init{}); err == nil {
		t.Error("expected an error for three Init values")
	}
}

func TestFetchStatuses(t *testing.T) {
	tests := []struct {
		code     int
		wantOK   bool
		wantText string
	}{
		{http.StatusOK, true, "OK"},
		{http.StatusCreated, true, "Created"},
		{http.StatusNoContent, true, "No Content"},
		{http.StatusNotFound, false, "Not Found"},
		{http.StatusInternalServerError, false, "Internal Server Error"},
		{http.StatusServiceUnavailable, false, "Service Unavailable"},
	}
	for _, tc := range tests {
		t.Run(fmt.Sprintf("%d", tc.code), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.code)
			}))
			t.Cleanup(srv.Close)

			res, err := gofetch.Fetch(srv.URL)
			if err != nil {
				t.Fatalf("Fetch returned error for status %d: %v", tc.code, err)
			}
			if res.OK != tc.wantOK {
				t.Errorf("OK = %v, want %v", res.OK, tc.wantOK)
			}
			if res.Status != tc.code {
				t.Errorf("Status = %d, want %d", res.Status, tc.code)
			}
			if res.StatusText != tc.wantText {
				t.Errorf("StatusText = %q, want %q", res.StatusText, tc.wantText)
			}
			body, err := res.Text()
			if err != nil {
				t.Fatalf("Text: %v", err)
			}
			if tc.code == http.StatusNoContent && body != "" {
				t.Errorf("body = %q, want empty", body)
			}
		})
	}
}

func TestFetchRedirect(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/middle", http.StatusFound)
	})
	mux.HandleFunc("/middle", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/final", http.StatusMovedPermanently)
	})
	mux.HandleFunc("/final", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "done")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	res, err := gofetch.Fetch(srv.URL + "/start")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if !res.Redirected {
		t.Error("Redirected = false, want true")
	}
	if res.URL != srv.URL+"/final" {
		t.Errorf("URL = %q, want %q", res.URL, srv.URL+"/final")
	}
	if res.Status != http.StatusOK {
		t.Errorf("Status = %d, want 200", res.Status)
	}
	body, err := res.Text()
	if err != nil {
		t.Fatalf("Text: %v", err)
	}
	if body != "done" {
		t.Errorf("body = %q, want done", body)
	}

	direct, err := gofetch.Fetch(srv.URL + "/final")
	if err != nil {
		t.Fatalf("Fetch direct: %v", err)
	}
	defer direct.Close()
	if direct.Redirected {
		t.Error("Redirected = true for a direct request, want false")
	}
	if direct.URL != srv.URL+"/final" {
		t.Errorf("URL = %q, want %q", direct.URL, srv.URL+"/final")
	}
}

func TestFetchRedirectStopsWithCustomClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/other", http.StatusFound)
	}))
	t.Cleanup(srv.Close)

	hc := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	client := gofetch.New(gofetch.Config{HTTPClient: hc})
	res, err := client.Fetch(srv.URL)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	defer res.Close()
	if res.Status != http.StatusFound {
		t.Errorf("Status = %d, want 302", res.Status)
	}
	if res.Redirected {
		t.Error("Redirected = true, want false when redirects are not followed")
	}
	if res.URL != srv.URL {
		t.Errorf("URL = %q, want %q", res.URL, srv.URL)
	}
}

func TestFetch307ResendsBody(t *testing.T) {
	tests := []struct {
		name string
		body any
		want string
	}{
		{"string", "payload=1", "payload=1"},
		{"bytes", []byte("raw-bytes"), "raw-bytes"},
		{"url values", url.Values{"a": {"1"}, "b": {"two"}}, "a=1&b=two"},
		{"io reader", strings.NewReader("reader-body"), "reader-body"},
		{"json", gofetch.JSON(map[string]string{"name": "ada"}), `{"name":"ada"}`},
		{"body encoder", customEncoder{}, "custom-body"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			bodies := make(chan string, 4)
			mux := http.NewServeMux()
			mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
				b, err := io.ReadAll(r.Body)
				if err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				bodies <- string(b)
				http.Redirect(w, r, "/final", http.StatusTemporaryRedirect)
			})
			mux.HandleFunc("/final", func(w http.ResponseWriter, r *http.Request) {
				b, err := io.ReadAll(r.Body)
				if err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				bodies <- string(b)
				_, _ = fmt.Fprintf(w, "%s:%s", r.Method, b)
			})
			srv := httptest.NewServer(mux)
			t.Cleanup(srv.Close)

			res, err := gofetch.Fetch(srv.URL+"/start", gofetch.Init{Method: "POST", Body: tc.body})
			if err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			if !res.Redirected {
				t.Error("Redirected = false, want true")
			}
			if res.URL != srv.URL+"/final" {
				t.Errorf("URL = %q, want %q", res.URL, srv.URL+"/final")
			}
			if res.Status != http.StatusOK {
				t.Errorf("Status = %d, want 200", res.Status)
			}
			body, err := res.Text()
			if err != nil {
				t.Fatalf("Text: %v", err)
			}
			if want := "POST:" + tc.want; body != want {
				t.Errorf("final body = %q, want %q", body, want)
			}
			first := <-bodies
			second := <-bodies
			if first != tc.want || second != tc.want {
				t.Errorf("handler bodies = [%q, %q], want both %q", first, second, tc.want)
			}
		})
	}
}

func TestFetchTransparentGzip(t *testing.T) {
	const payload = "compressed payload that should arrive decompressed"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			http.Error(w, "client did not advertise gzip", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		zw := gzip.NewWriter(w)
		_, _ = io.WriteString(zw, payload)
		_ = zw.Close()
	}))
	t.Cleanup(srv.Close)

	res, err := gofetch.Fetch(srv.URL)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if res.Raw.Uncompressed != true {
		t.Error("Raw.Uncompressed = false, want true")
	}
	body, err := res.Text()
	if err != nil {
		t.Fatalf("Text: %v", err)
	}
	if body != payload {
		t.Errorf("body = %q, want %q", body, payload)
	}
}

func TestFetchSignalCanceledBeforeRequest(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
	}))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	res, err := gofetch.Fetch(srv.URL, gofetch.Init{Signal: ctx})
	checkWrapped(t, err)
	if res != nil {
		t.Errorf("response = %v, want nil", res)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("errors.Is(err, context.Canceled) = false for %v", err)
	}
	if got := calls.Load(); got != 0 {
		t.Errorf("server received %d requests, want 0", got)
	}
}

func TestFetchSignalCancelInFlight(t *testing.T) {
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() {
		select {
		case <-started:
			cancel()
		case <-ctx.Done():
		}
	}()

	res, err := gofetch.Fetch(srv.URL, gofetch.Init{Signal: ctx})
	checkWrapped(t, err)
	if res != nil {
		t.Errorf("response = %v, want nil", res)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("errors.Is(err, context.Canceled) = false for %v", err)
	}
}

func TestFetchSignalTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	res, err := gofetch.Fetch(srv.URL, gofetch.Init{Signal: ctx})
	checkWrapped(t, err)
	if res != nil {
		t.Errorf("response = %v, want nil", res)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("errors.Is(err, context.DeadlineExceeded) = false for %v", err)
	}
}

func TestFetchNetworkError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	target := srv.URL
	srv.Close()

	res, err := gofetch.Fetch(target)
	checkWrapped(t, err)
	if res != nil {
		t.Errorf("response = %v, want nil", res)
	}
	var urlErr *url.Error
	if !errors.As(err, &urlErr) {
		t.Fatalf("errors.As(*url.Error) = false for %v", err)
	}
	if urlErr.Op != "Get" {
		t.Errorf("url.Error.Op = %q, want Get", urlErr.Op)
	}
	if urlErr.URL != target {
		t.Errorf("url.Error.URL = %q, want %q", urlErr.URL, target)
	}
}

func TestFetchInvalidURL(t *testing.T) {
	res, err := gofetch.Fetch("http://[::1]:namedport")
	checkWrapped(t, err)
	if res != nil {
		t.Errorf("response = %v, want nil", res)
	}
	var urlErr *url.Error
	if !errors.As(err, &urlErr) {
		t.Errorf("errors.As(*url.Error) = false for %v", err)
	}
}

func TestCustomHTTPClient(t *testing.T) {
	var gotMethod, gotURL, gotHeader string
	hc := &http.Client{
		Timeout: 5 * time.Second,
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			gotMethod = r.Method
			gotURL = r.URL.String()
			gotHeader = r.Header.Get("X-Custom")
			return &http.Response{
				StatusCode: http.StatusOK,
				Status:     "200 OK",
				Header:     http.Header{"X-From": {"custom"}},
				Body:       io.NopCloser(strings.NewReader("from custom")),
				Request:    r,
			}, nil
		}),
	}

	client := gofetch.New(gofetch.Config{HTTPClient: hc})
	res, err := client.Fetch("http://example.invalid/path", gofetch.Init{
		Headers: gofetch.Headers{"X-Custom": "yes"},
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if gotMethod != http.MethodGet {
		t.Errorf("custom transport saw method %q, want GET", gotMethod)
	}
	if gotURL != "http://example.invalid/path" {
		t.Errorf("custom transport saw URL %q", gotURL)
	}
	if gotHeader != "yes" {
		t.Errorf("custom transport saw X-Custom %q, want yes", gotHeader)
	}
	if res.URL != "http://example.invalid/path" {
		t.Errorf("URL = %q, want http://example.invalid/path", res.URL)
	}
	if res.Redirected {
		t.Error("Redirected = true, want false")
	}
	if got := res.Headers.Get("X-From"); got != "custom" {
		t.Errorf("X-From = %q, want custom", got)
	}
	body, err := res.Text()
	if err != nil {
		t.Fatalf("Text: %v", err)
	}
	if body != "from custom" {
		t.Errorf("body = %q, want %q", body, "from custom")
	}
	if hc.Timeout != 5*time.Second || hc.CheckRedirect != nil || hc.Jar != nil || hc.Transport == nil {
		t.Error("caller's http.Client was mutated")
	}
}

func TestConfigNilHTTPClientUsesDefault(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(srv.Close)

	client := gofetch.New(gofetch.Config{})
	res, err := client.Fetch(srv.URL)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	body, err := res.Text()
	if err != nil {
		t.Fatalf("Text: %v", err)
	}
	if body != "ok" {
		t.Errorf("body = %q, want ok", body)
	}
}

func TestZeroValueClient(t *testing.T) {
	srv := newEchoServer(t)

	var zero gofetch.Client
	res, err := zero.Fetch(srv.URL, gofetch.Init{Method: "POST", Body: []byte("zero")})
	if err != nil {
		t.Fatalf("Fetch on zero-value Client: %v", err)
	}
	echo := readEcho(t, res)
	if echo.Method != http.MethodPost || echo.Body != "zero" {
		t.Errorf("echo = %+v, want POST with body zero", echo)
	}

	var ptr *gofetch.Client = new(gofetch.Client)
	res, err = ptr.Fetch(srv.URL, gofetch.Init{Method: "post", Body: "ptr"})
	if err != nil {
		t.Fatalf("Fetch on new(Client): %v", err)
	}
	echo = readEcho(t, res)
	if echo.Method != http.MethodPost || echo.Body != "ptr" {
		t.Errorf("echo = %+v, want POST with body ptr", echo)
	}
}

func TestFetchDoesNotMutateInitOrHeaders(t *testing.T) {
	srv := newEchoServer(t)

	headers := gofetch.Headers{
		"x-one":        "1",
		"Content-Type": "text/x-custom",
	}
	init := gofetch.Init{
		Method:  "post",
		Headers: headers,
		Body:    gofetch.JSON(map[string]int{"n": 1}),
	}

	for i := 0; i < 2; i++ {
		res, err := gofetch.Fetch(srv.URL, init)
		if err != nil {
			t.Fatalf("Fetch call %d: %v", i+1, err)
		}
		echo := readEcho(t, res)
		if echo.Method != http.MethodPost {
			t.Errorf("call %d: method = %q, want POST", i+1, echo.Method)
		}
		if echo.Body != `{"n":1}` {
			t.Errorf("call %d: body = %q, want %q", i+1, echo.Body, `{"n":1}`)
		}
		if echo.ContentType != "text/x-custom" {
			t.Errorf("call %d: Content-Type = %q, want text/x-custom", i+1, echo.ContentType)
		}
		if echo.Header.Get("X-One") != "1" {
			t.Errorf("call %d: X-One = %q, want 1", i+1, echo.Header.Get("X-One"))
		}
	}

	wantHeaders := gofetch.Headers{
		"x-one":        "1",
		"Content-Type": "text/x-custom",
	}
	if !reflect.DeepEqual(headers, wantHeaders) {
		t.Errorf("caller's Headers map changed: got %v, want %v", headers, wantHeaders)
	}
	if init.Method != "post" {
		t.Errorf("Init.Method changed to %q", init.Method)
	}
	if init.Headers == nil || !reflect.DeepEqual(init.Headers, wantHeaders) {
		t.Errorf("Init.Headers changed: %v", init.Headers)
	}
	if init.Body == nil {
		t.Error("Init.Body was cleared")
	}
}

func TestClientConcurrentUse(t *testing.T) {
	type reply struct {
		Method string `json:"method"`
		Body   string `json:"body"`
		Worker string `json:"worker"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(reply{
			Method: r.Method,
			Body:   string(body),
			Worker: r.Header.Get("X-Worker"),
		})
	}))
	t.Cleanup(srv.Close)

	const (
		workers    = 16
		iterations = 5
	)
	var client gofetch.Client
	headers := gofetch.Headers{"X-Worker": "shared"}
	errs := make(chan error, workers*iterations)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				wantBody := fmt.Sprintf(`{"iter":%d,"worker":%d}`, i, w)
				res, err := client.Fetch(srv.URL, gofetch.Init{
					Method:  "POST",
					Headers: headers,
					Body:    gofetch.JSON(map[string]int{"worker": w, "iter": i}),
				})
				if err != nil {
					errs <- fmt.Errorf("worker %d iter %d: %w", w, i, err)
					continue
				}
				got, err := res.JSON[reply]()
				if err != nil {
					errs <- fmt.Errorf("worker %d iter %d decode: %w", w, i, err)
					continue
				}
				if got.Method != http.MethodPost || got.Body != wantBody || got.Worker != "shared" {
					errs <- fmt.Errorf("worker %d iter %d: unexpected reply %+v", w, i, got)
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if len(headers) != 1 || headers["X-Worker"] != "shared" {
		t.Errorf("shared Headers map was mutated: %v", headers)
	}
}
