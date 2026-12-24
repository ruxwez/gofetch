package gofetch_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ruxwez/gofetch"
)

func TestFormData(t *testing.T) {
	type gotFile struct{ filename, contentType, content string }
	var length int64
	var title string
	var files map[string]gotFile
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/", http.StatusTemporaryRedirect)
			return
		}
		length, files = r.ContentLength, map[string]gotFile{}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		title = r.FormValue("title")
		for name, headers := range r.MultipartForm.File {
			f, err := headers[0].Open()
			if err != nil {
				t.Error(err)
				return
			}
			data, _ := io.ReadAll(f)
			files[name] = gotFile{headers[0].Filename, headers[0].Header.Get("Content-Type"), string(data)}
		}
	}))
	defer srv.Close()
	send := func(t *testing.T, path string, body any) {
		t.Helper()
		res, err := gofetch.Fetch(srv.URL+path, gofetch.Init{Method: "POST", Body: body})
		if err != nil {
			t.Fatal(err)
		}
		if text, _ := res.Text(); !res.OK {
			t.Fatalf("%d: %s", res.Status, text)
		}
	}

	t.Run("files with a known length", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "data")
		if err := os.WriteFile(path, []byte("skip-disk"), 0o600); err != nil {
			t.Fatal(err)
		}
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Seek(5, io.SeekStart); err != nil {
			t.Fatal(err)
		}

		var form gofetch.FormData
		form.AppendFile("disk", "data", file)
		form.Append("title", "My file")
		form.AppendFile("image", `a"b.png`, strings.NewReader("png"))
		form.AppendFile("bytes", "b.bin", bytes.NewReader([]byte("bytes")))
		form.AppendFile("buffer", "c.zzz", bytes.NewBufferString("buffer"))
		form.AppendFile("nil", "empty", nil)
		send(t, "/", &form)

		if length <= 0 {
			t.Errorf("Content-Length = %d, want it known", length)
		}
		if title != "My file" {
			t.Errorf("title = %q", title)
		}
		const binary = "application/octet-stream"
		want := map[string]gotFile{
			"disk":   {"data", binary, "disk"},
			"image":  {`a"b.png`, "image/png", "png"},
			"bytes":  {"b.bin", binary, "bytes"},
			"buffer": {"c.zzz", binary, "buffer"},
			"nil":    {"empty", binary, ""},
		}
		for name, w := range want {
			if files[name] != w {
				t.Errorf("%s = %+v, want %+v", name, files[name], w)
			}
		}
		if _, err := file.Stat(); err == nil {
			t.Error("file was not closed")
		}
	})

	t.Run("unknown length", func(t *testing.T) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.WriteString("piped")
		w.Close()
		var form gofetch.FormData
		form.AppendFile("pipe", "p", r)
		form.AppendFile("reader", "r", io.MultiReader(strings.NewReader("stream")))
		send(t, "/", form)
		if length != -1 || files["pipe"].content != "piped" || files["reader"].content != "stream" {
			t.Errorf("length = %d, files = %+v", length, files)
		}
	})

	t.Run("text only can be resent", func(t *testing.T) {
		var form gofetch.FormData
		form.Append("title", "again")
		send(t, "/redirect", form)
		if title != "again" {
			t.Errorf("title = %q, want again", title)
		}
	})

	t.Run("files are closed when not sent", func(t *testing.T) {
		tb := &trackingBody{reader: strings.NewReader("x")}
		var form gofetch.FormData
		form.AppendFile("f", "f", tb)
		if _, err := gofetch.Fetch("http://[::1", gofetch.Init{Body: form}); err == nil {
			t.Fatal("err = nil")
		}
		if tb.closes != 1 {
			t.Errorf("closed %d times, want 1", tb.closes)
		}
	})
}
