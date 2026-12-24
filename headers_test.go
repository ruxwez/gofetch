package gofetch_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/ruxwez/gofetch"
)

func TestConfigHeaders(t *testing.T) {
	configured := gofetch.Headers{
		"x-api-key":    "secret",
		"Accept":       "application/json",
		"Content-Type": "application/xml",
		"Host":         "api.internal",
	}
	tests := []struct {
		name    string
		baseURL string
		url     string
		init    gofetch.Init
		want    http.Header
		host    string
	}{
		{"path", "https://api.test/v1", "/x", gofetch.Init{},
			http.Header{"X-Api-Key": {"secret"}, "Accept": {"application/json"}, "Content-Type": {"application/xml"}}, "api.internal"},
		{"no base", "", "https://any.test/x", gofetch.Init{},
			http.Header{"X-Api-Key": {"secret"}, "Accept": {"application/json"}, "Content-Type": {"application/xml"}}, "api.internal"},
		{"full URL to the same origin", "https://api.test", "https://API.test:443/x", gofetch.Init{},
			http.Header{"X-Api-Key": {"secret"}, "Accept": {"application/json"}, "Content-Type": {"application/xml"}}, "api.internal"},
		{"other host", "https://api.test", "https://other.test/x", gofetch.Init{}, http.Header{}, "other.test"},
		{"other scheme", "https://api.test", "http://api.test/x", gofetch.Init{}, http.Header{}, "api.test"},
		{"other scheme, same port", "https://api.test:8443", "http://api.test:8443/x", gofetch.Init{}, http.Header{}, "api.test:8443"},
		{"other port", "https://api.test", "https://api.test:8443/x", gofetch.Init{}, http.Header{}, "api.test:8443"},
		{"invalid base", "http://[::1", "https://api.test/x", gofetch.Init{}, http.Header{}, "api.test"},
		{"request wins", "https://api.test", "/x",
			gofetch.Init{
				Method:       "POST",
				Body:         gofetch.JSON(1),
				Headers:      gofetch.Headers{"X-API-KEY": "mine", "host": "other.internal"},
				HeaderValues: http.Header{"accept": nil},
			},
			http.Header{"X-Api-Key": {"mine"}, "Accept": nil, "Content-Type": {"application/json"}}, "other.internal"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got *http.Request
			client := gofetch.New(gofetch.Config{
				BaseURL: tc.baseURL,
				Headers: configured,
				HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					got = r
					return &http.Response{StatusCode: 200, Body: http.NoBody, Request: r}, nil
				})},
			})
			res, err := client.Fetch(tc.url, tc.init)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Close()
			for k, want := range tc.want {
				if v := got.Header[k]; len(v) != len(want) || len(want) > 0 && v[0] != want[0] {
					t.Errorf("%s = %q, want %q", k, v, want)
				}
			}
			if len(got.Header) != len(tc.want) {
				t.Errorf("headers = %v, want %v", got.Header, tc.want)
			}
			if got.Host != tc.host {
				t.Errorf("Host = %q, want %q", got.Host, tc.host)
			}
		})
	}
}

func TestConfigHeadersAreCopied(t *testing.T) {
	srv := newEchoServer(t)
	headers := gofetch.Headers{"X-Test": "before"}
	client := gofetch.New(gofetch.Config{Headers: headers})
	headers["X-Test"] = "after"
	res, err := client.Fetch(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if got := readEcho(t, res).Header.Get("X-Test"); got != "before" {
		t.Errorf("X-Test = %q, want before", got)
	}
}

func TestTransportCannotChangeCallerHeaders(t *testing.T) {
	client := transportClient(gofetch.Config{Headers: gofetch.Headers{"X-Client": "a"}}, func(r *http.Request) (*http.Response, error) {
		if got := r.Header.Get("X-Client"); got != "a" {
			t.Errorf("X-Client = %q, want a", got)
		}
		r.Header["X-Client"][0] = "changed"
		r.Header["X-Init"][0] = "changed"
		return reply(r, 200, nil), nil
	})
	values := http.Header{"X-Init": {"b"}}
	for range 2 {
		if _, err := client.Fetch("http://example.test/", gofetch.Init{HeaderValues: values}); err != nil {
			t.Fatal(err)
		}
	}
	if got := values.Get("X-Init"); got != "b" {
		t.Errorf("caller's X-Init = %q, want b", got)
	}
}

func TestConfigHeadersOnRedirect(t *testing.T) {
	// a/same -> a/end, a/away -> b/end, a/bounce -> b/back -> a/end
	var a, b *httptest.Server
	var last http.Header
	loops := 0
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/same":
			http.Redirect(w, r, a.URL+"/end", http.StatusFound)
		case "/away":
			http.Redirect(w, r, b.URL+"/end", http.StatusFound)
		case "/bounce":
			http.Redirect(w, r, b.URL+"/back", http.StatusFound)
		case "/back":
			http.Redirect(w, r, a.URL+"/end", http.StatusFound)
		case "/loop":
			loops++
			http.Redirect(w, r, "/loop", http.StatusFound)
		default:
			last = r.Header
		}
	}
	a = httptest.NewServer(http.HandlerFunc(handler))
	defer a.Close()
	b = httptest.NewServer(http.HandlerFunc(handler))
	defer b.Close()

	config := gofetch.Config{BaseURL: a.URL, Headers: gofetch.Headers{"X-Api-Key": "secret"}}
	client := gofetch.New(config)
	for path, want := range map[string]string{"/same": "secret", "/away": "", "/bounce": ""} {
		res, err := client.Fetch(path, gofetch.Init{Headers: gofetch.Headers{"X-Own": "kept"}})
		if err != nil {
			t.Fatal(err)
		}
		res.Close()
		if got := last.Get("X-Api-Key"); got != want {
			t.Errorf("%s: X-Api-Key = %q, want %q", path, got, want)
		}
		if got := last.Get("X-Own"); got != "kept" {
			t.Errorf("%s: X-Own = %q, want kept", path, got)
		}
	}

	if _, err := client.Fetch("/loop"); err == nil || loops != 10 {
		t.Errorf("redirect loop: err = %v after %d requests, want an error after 10", err, loops)
	}

	stop := errors.New("stop")
	config.HTTPClient = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return stop }}
	if _, err := gofetch.New(config).Fetch("/same", gofetch.Init{Retries: 3}); !errors.Is(err, stop) {
		t.Errorf("err = %v, want the error of CheckRedirect", err)
	}
}

func TestHeaderValues(t *testing.T) {
	srv := newEchoServer(t)
	values := http.Header{"x-tag": {"a", "b"}, "User-Agent": nil, "Host": nil}
	res, err := gofetch.Fetch(srv.URL, gofetch.Init{
		Headers:      gofetch.Headers{"X-Tag": "replaced"},
		HeaderValues: values,
	})
	if err != nil {
		t.Fatal(err)
	}
	got := readEcho(t, res)
	if !reflect.DeepEqual(got.Header["X-Tag"], []string{"a", "b"}) {
		t.Errorf("X-Tag = %q, want two lines", got.Header["X-Tag"])
	}
	if _, ok := got.Header["User-Agent"]; ok {
		t.Error("User-Agent was sent")
	}
}
