package gofetch_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ruxwez/gofetch"
)

func TestHTTP2(t *testing.T) {
	attempts := 0
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 {
			t.Errorf("Proto = %s, want HTTP/2", r.Proto)
		}
		if got := r.Header.Get("X-Api-Key"); got != "secret" {
			t.Errorf("X-Api-Key = %q, want secret", got)
		}
		if r.Method == "PUT" {
			if attempts++; attempts == 1 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_, _ = io.Copy(w, r.Body)
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = io.Copy(w, file)
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	client := gofetch.New(gofetch.Config{
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
		Headers:    gofetch.Headers{"X-Api-Key": "secret"},
		Retries:    1,
	})
	var known, unknown gofetch.FormData
	known.AppendFile("file", strings.NewReader("payload"), "f")
	unknown.AppendFile("file", io.MultiReader(strings.NewReader("payload")), "f")
	for name, init := range map[string]gofetch.Init{
		"retry":               {Method: "PUT", Body: "payload"},
		"form":                {Method: "POST", Body: known},
		"form without length": {Method: "POST", Body: unknown},
	} {
		res, err := client.Fetch("/", init)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if text, err := res.Text(); text != "payload" || err != nil || res.Status != 200 {
			t.Errorf("%s: %d %q, %v", name, res.Status, text, err)
		}
	}
	if attempts != 2 {
		t.Errorf("attempts = %d, want 2", attempts)
	}
}
