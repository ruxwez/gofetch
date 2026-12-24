package gofetch_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ruxwez/gofetch"
)

type testUser struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type trackingBody struct {
	reader   io.Reader
	readErr  error
	closeErr error
	closes   int
}

func (b *trackingBody) Read(p []byte) (int, error) {
	if b.readErr != nil {
		return 0, b.readErr
	}
	return b.reader.Read(p)
}

func (b *trackingBody) Close() error {
	b.closes++
	return b.closeErr
}

func trackingClient(tb *trackingBody) *gofetch.Client {
	return gofetch.New(gofetch.Config{HTTPClient: &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Status:     "200 OK",
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body:       tb,
				Request:    req,
			}, nil
		}),
	}})
}

func TestResponseTextBytesJSON(t *testing.T) {
	const payload = `{"id":7,"name":"ada"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, payload)
	}))
	t.Cleanup(srv.Close)

	t.Run("Text", func(t *testing.T) {
		res, err := gofetch.Fetch(srv.URL)
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		got, err := res.Text()
		if err != nil {
			t.Fatalf("Text: %v", err)
		}
		if got != payload {
			t.Errorf("Text = %q, want %q", got, payload)
		}
	})

	t.Run("Bytes", func(t *testing.T) {
		res, err := gofetch.Fetch(srv.URL)
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		got, err := res.Bytes()
		if err != nil {
			t.Fatalf("Bytes: %v", err)
		}
		if !bytes.Equal(got, []byte(payload)) {
			t.Errorf("Bytes = %q, want %q", got, payload)
		}
	})

	t.Run("JSON", func(t *testing.T) {
		res, err := gofetch.Fetch(srv.URL)
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		got, err := res.JSON[testUser]()
		if err != nil {
			t.Fatalf("JSON: %v", err)
		}
		want := testUser{ID: 7, Name: "ada"}
		if got != want {
			t.Errorf("JSON = %+v, want %+v", got, want)
		}
	})

	t.Run("JSON scalar and slice", func(t *testing.T) {
		srvJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `[1,2,3]`)
		}))
		t.Cleanup(srvJSON.Close)

		res, err := gofetch.Fetch(srvJSON.URL)
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		got, err := res.JSON[[]int]()
		if err != nil {
			t.Fatalf("JSON: %v", err)
		}
		want := []int{1, 2, 3}
		if len(got) != len(want) || got[0] != 1 || got[1] != 2 || got[2] != 3 {
			t.Errorf("JSON = %v, want %v", got, want)
		}
	})
}

func TestResponseInvalidJSON(t *testing.T) {
	t.Run("syntax error", func(t *testing.T) {
		tb := &trackingBody{reader: strings.NewReader("not json")}
		res, err := trackingClient(tb).Fetch("http://example.test/")
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		got, err := res.JSON[testUser]()
		checkWrapped(t, err)
		if got != (testUser{}) {
			t.Errorf("JSON returned %+v, want zero value", got)
		}
		var syntaxErr *json.SyntaxError
		if !errors.As(err, &syntaxErr) {
			t.Errorf("errors.As(*json.SyntaxError) = false for %v", err)
		}
		if tb.closes != 1 {
			t.Errorf("body closed %d times, want 1", tb.closes)
		}
	})

	t.Run("type error resets partially decoded value", func(t *testing.T) {
		tb := &trackingBody{reader: strings.NewReader(`{"id":1,"name":42}`)}
		res, err := trackingClient(tb).Fetch("http://example.test/")
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		got, err := res.JSON[testUser]()
		checkWrapped(t, err)
		if got != (testUser{}) {
			t.Errorf("JSON returned %+v, want zero value", got)
		}
		var typeErr *json.UnmarshalTypeError
		if !errors.As(err, &typeErr) {
			t.Errorf("errors.As(*json.UnmarshalTypeError) = false for %v", err)
		}
		if tb.closes != 1 {
			t.Errorf("body closed %d times, want 1", tb.closes)
		}
	})
}

func TestResponseMethodsCloseBody(t *testing.T) {
	errRead := errors.New("read failed")
	tests := []struct {
		name    string
		content string
		readErr error
		call    func(*gofetch.Response) error
		wantErr error
	}{
		{
			name:    "Text success",
			content: "hello",
			call: func(r *gofetch.Response) error {
				got, err := r.Text()
				if err == nil && got != "hello" {
					return errors.New("unexpected text")
				}
				return err
			},
		},
		{
			name:    "Bytes success",
			content: "hello",
			call: func(r *gofetch.Response) error {
				got, err := r.Bytes()
				if err == nil && string(got) != "hello" {
					return errors.New("unexpected bytes")
				}
				return err
			},
		},
		{
			name:    "JSON success",
			content: `{"id":1}`,
			call: func(r *gofetch.Response) error {
				_, err := r.JSON[testUser]()
				return err
			},
		},
		{
			name:    "JSON invalid",
			content: "not json",
			wantErr: errors.New("any error"),
			call: func(r *gofetch.Response) error {
				_, err := r.JSON[testUser]()
				return err
			},
		},
		{
			name:    "Text read error",
			readErr: errRead,
			wantErr: errRead,
			call: func(r *gofetch.Response) error {
				_, err := r.Text()
				return err
			},
		},
		{
			name:    "Bytes read error",
			readErr: errRead,
			wantErr: errRead,
			call: func(r *gofetch.Response) error {
				_, err := r.Bytes()
				return err
			},
		},
		{
			name:    "JSON read error",
			readErr: errRead,
			wantErr: errRead,
			call: func(r *gofetch.Response) error {
				_, err := r.JSON[testUser]()
				return err
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tb := &trackingBody{reader: strings.NewReader(tc.content), readErr: tc.readErr}
			res, err := trackingClient(tb).Fetch("http://example.test/")
			if err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			callErr := tc.call(res)
			if tc.wantErr == nil {
				if callErr != nil {
					t.Fatalf("unexpected error: %v", callErr)
				}
			} else {
				checkWrapped(t, callErr)
				if tc.readErr != nil && !errors.Is(callErr, tc.readErr) {
					t.Errorf("errors.Is(err, read error) = false for %v", callErr)
				}
			}
			if tb.closes != 1 {
				t.Errorf("body closed %d times, want 1", tb.closes)
			}
		})
	}
}

func TestResponseBytesIgnoresCloseError(t *testing.T) {
	tb := &trackingBody{reader: strings.NewReader("hello"), closeErr: errors.New("close failed")}
	res, err := trackingClient(tb).Fetch("http://example.test/")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	data, err := res.Bytes()
	if err != nil {
		t.Fatalf("Bytes: %v", err)
	}
	if string(data) != "hello" {
		t.Errorf("Bytes = %q, want %q", data, "hello")
	}
	if tb.closes != 1 {
		t.Errorf("body closed %d times, want 1", tb.closes)
	}
}

func TestResponseNilBody(t *testing.T) {
	res := &gofetch.Response{}

	if got, err := res.Text(); err == nil || got != "" {
		t.Errorf("Text = (%q, %v), want empty string and error", got, err)
	} else {
		checkWrapped(t, err)
	}
	if got, err := res.Bytes(); err == nil || got != nil {
		t.Errorf("Bytes = (%q, %v), want nil and error", got, err)
	} else {
		checkWrapped(t, err)
	}
	if got, err := res.JSON[testUser](); err == nil || got != (testUser{}) {
		t.Errorf("JSON = (%+v, %v), want zero value and error", got, err)
	} else {
		checkWrapped(t, err)
	}
	if err := res.Close(); err != nil {
		t.Errorf("Close = %v, want nil", err)
	}
}

func TestResponseStatusText(t *testing.T) {
	tests := []struct {
		name   string
		code   int
		status string
		want   string
	}{
		{"reason phrase from status line", 299, "299 Custom Reason", "Custom Reason"},
		{"empty status falls back to StatusText", 200, "", "OK"},
		{"code without reason falls back to StatusText", 418, "418", "I'm a teapot"},
		{"unknown code without reason", 599, "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := gofetch.New(gofetch.Config{HTTPClient: &http.Client{
				Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: tc.code,
						Status:     tc.status,
						Header:     http.Header{},
						Body:       io.NopCloser(strings.NewReader("")),
					}, nil
				}),
			}})
			res, err := client.Fetch("http://example.test/")
			if err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			if res.StatusText != tc.want {
				t.Errorf("StatusText = %q, want %q", res.StatusText, tc.want)
			}
			if res.Status != tc.code {
				t.Errorf("Status = %d, want %d", res.Status, tc.code)
			}
			if err := res.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
		})
	}
}

func TestResponseClose(t *testing.T) {
	t.Run("closes body", func(t *testing.T) {
		tb := &trackingBody{reader: strings.NewReader("hello")}
		res, err := trackingClient(tb).Fetch("http://example.test/")
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		if err := res.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		if tb.closes != 1 {
			t.Errorf("body closed %d times, want 1", tb.closes)
		}
	})

	t.Run("wraps close error", func(t *testing.T) {
		errClose := errors.New("close failed")
		tb := &trackingBody{reader: strings.NewReader("hello"), closeErr: errClose}
		res, err := trackingClient(tb).Fetch("http://example.test/")
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		err = res.Close()
		checkWrapped(t, err)
		if !errors.Is(err, errClose) {
			t.Errorf("errors.Is(err, close error) = false for %v", err)
		}
		if tb.closes != 1 {
			t.Errorf("body closed %d times, want 1", tb.closes)
		}
	})

	t.Run("nil response", func(t *testing.T) {
		var res *gofetch.Response
		if err := res.Close(); err != nil {
			t.Errorf("Close on nil response returned %v, want nil", err)
		}
	})

	t.Run("nil body", func(t *testing.T) {
		if err := (&gofetch.Response{}).Close(); err != nil {
			t.Errorf("Close on nil body returned %v, want nil", err)
		}
	})

	t.Run("real server body", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "hello")
		}))
		t.Cleanup(srv.Close)
		res, err := gofetch.Fetch(srv.URL)
		if err != nil {
			t.Fatalf("Fetch: %v", err)
		}
		if err := res.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	})
}
