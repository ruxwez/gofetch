package gofetch_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ruxwez/gofetch"
)

type fileEncoder struct{ file *os.File }

func (e fileEncoder) EncodeBody() (io.Reader, string, error) { return e.file, "", nil }

func TestFileBody(t *testing.T) {
	var length int64
	var content string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		length, content = r.ContentLength, string(data)
	}))
	defer srv.Close()

	open := func(t *testing.T, data string) *os.File {
		t.Helper()
		path := filepath.Join(t.TempDir(), "data")
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return file
	}
	check := func(t *testing.T, client *gofetch.Client, file *os.File, body any, want string, wantLength int64) {
		t.Helper()
		res, err := client.Fetch(srv.URL, gofetch.Init{Method: "PUT", Body: body})
		if err != nil {
			t.Fatal(err)
		}
		res.Close()
		if content != want || length != wantLength {
			t.Errorf("got %q with Content-Length %d, want %q with %d", content, length, want, wantLength)
		}
		if _, err := file.Stat(); err == nil {
			t.Error("file was not closed")
		}
	}
	client := &gofetch.Client{}

	t.Run("whole", func(t *testing.T) {
		file := open(t, "hello")
		check(t, client, file, file, "hello", 5)
	})
	t.Run("from an offset", func(t *testing.T) {
		file := open(t, "skip-rest")
		if _, err := file.Seek(5, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		check(t, client, file, file, "rest", 4)
	})
	// net/http takes a length of 0 as unknown, so these are sent chunked.
	t.Run("already read", func(t *testing.T) {
		file := open(t, "hello")
		if _, err := file.Seek(0, io.SeekEnd); err != nil {
			t.Fatal(err)
		}
		check(t, client, file, file, "", -1)
	})
	t.Run("empty", func(t *testing.T) {
		file := open(t, "")
		check(t, client, file, file, "", -1)
	})
	t.Run("from a BodyEncoder", func(t *testing.T) {
		file := open(t, "hello")
		check(t, client, file, fileEncoder{file}, "hello", 5)
	})
	t.Run("pipe", func(t *testing.T) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.WriteString("piped")
		w.Close()
		check(t, client, r, r, "piped", -1)
	})
	t.Run("grows while it is sent", func(t *testing.T) {
		file := open(t, "before")
		growing := gofetch.New(gofetch.Config{HTTPClient: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if err := os.WriteFile(file.Name(), []byte("before and after"), 0o600); err != nil {
					t.Error(err)
				}
				return http.DefaultTransport.RoundTrip(r)
			}),
		}})
		check(t, growing, file, file, "before", 6)
	})
	t.Run("closed when not sent", func(t *testing.T) {
		file := open(t, "hello")
		if _, err := gofetch.Fetch("http://[::1", gofetch.Init{Body: file}); err == nil {
			t.Fatal("err = nil")
		}
		if _, err := file.Stat(); err == nil {
			t.Error("file was not closed")
		}
	})
}
