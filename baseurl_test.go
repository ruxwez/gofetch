package gofetch_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/ruxwez/gofetch"
)

// urlClient returns a Client that stores the URL of each request in got.
func urlClient(baseURL string, got *string) *gofetch.Client {
	return gofetch.New(gofetch.Config{
		BaseURL: baseURL,
		HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			*got = r.URL.String()
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Request: r}, nil
		})},
	})
}

func TestBaseURL(t *testing.T) {
	const base = "https://api.test/v1"
	tests := []struct {
		name string
		base string
		url  string
		want string
	}{
		{"path keeps the base path", base, "/users/1", "https://api.test/v1/users/1"},
		{"path without slash", base, "users/1", "https://api.test/v1/users/1"},
		{"base with trailing slash", base + "/", "/users", "https://api.test/v1/users"},
		{"base without path", "http://localhost:8080", "/users", "http://localhost:8080/users"},
		{"trailing slash of the path is kept", base, "/users/", "https://api.test/v1/users/"},
		{"query", base, "/users?page=2", "https://api.test/v1/users?page=2"},
		{"only query", base, "?page=2", "https://api.test/v1?page=2"},
		{"empty", base, "", base},
		{"URL inside the query", base, "/go?to=https://other.test/x", "https://api.test/v1/go?to=https://other.test/x"},
		{"colon in the path", base, "users:search", "https://api.test/v1/users:search"},
		{"escaped path", base, "/files/a%2Fb", "https://api.test/v1/files/a%2Fb"},
		{"double slash does not change the host", base, "//other.test/x", "https://api.test/v1/other.test/x"},
		{"absolute URL ignores the base", base, "https://other.test/x", "https://other.test/x"},
		{"no base", "", "https://other.test/x", "https://other.test/x"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			res, err := urlClient(tc.base, &got).Fetch(tc.url)
			if err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			defer res.Close()
			if got != tc.want {
				t.Errorf("requested %q, want %q", got, tc.want)
			}
			if res.URL != tc.want {
				t.Errorf("res.URL = %q, want %q", res.URL, tc.want)
			}
		})
	}
}

func TestInvalidBaseURL(t *testing.T) {
	for _, base := range []string{
		"api.test/v1",
		"/v1",
		"https://",
		"https://api.test/?key=1",
		"https://api.test/#top",
		"http://[::1]:namedport",
	} {
		t.Run(base, func(t *testing.T) {
			var got string
			tb := &trackingBody{reader: strings.NewReader("payload")}
			res, err := urlClient(base, &got).Fetch("/users", gofetch.Init{Method: "POST", Body: tb})
			checkWrapped(t, err)
			if res != nil {
				t.Errorf("response = %v, want nil", res)
			}
			if !strings.Contains(err.Error(), "BaseURL") {
				t.Errorf("error %q does not mention BaseURL", err)
			}
			if got != "" {
				t.Errorf("request was sent to %q", got)
			}
			if tb.closes != 1 {
				t.Errorf("body closed %d times, want 1", tb.closes)
			}
		})
	}
}
