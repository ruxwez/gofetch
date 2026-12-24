package gofetch

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
)

// These tests cover errors that can't happen through the public API.

var errTest = errors.New("test error")

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errTest }

func TestFormDataWriteErrors(t *testing.T) {
	var text, file, empty FormData
	text.Append("name", "value")
	file.AppendFile("name", strings.NewReader("data"), "file")
	for name, form := range map[string]FormData{"text": text, "file": file, "closing": empty} {
		body, contentType, err := form.encode(new(bytes.Buffer), failingWriter{})
		if !errors.Is(err, errTest) || body != nil || contentType != "" {
			t.Errorf("%s: encode() = %v, %q, %v, want only the error", name, body, contentType, err)
		}
	}
}

type failingTransport struct{ attempts int }

func (f *failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	f.attempts++
	return nil, errors.New("connection reset")
}

func TestRetryGetBodyError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		req, err := http.NewRequest("PUT", "http://example.test/", strings.NewReader("x"))
		if err != nil {
			t.Fatal(err)
		}
		req.GetBody = func() (io.ReadCloser, error) { return nil, errTest }
		transport := &failingTransport{}
		resp, err := doWithRetries(&http.Client{Transport: transport}, req, 3)
		if resp != nil || !errors.Is(err, errTest) || transport.attempts != 1 {
			t.Errorf("doWithRetries() = %v, %v after %d attempts, want the error of GetBody after 1", resp, err, transport.attempts)
		}
	})
}
