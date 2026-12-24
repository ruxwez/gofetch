package gofetch_test

import (
	"bytes"
	"io"
	"mime"
	"mime/multipart"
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
		form.AppendFile("disk", file, "data")
		form.Append("title", "My file")
		form.AppendFile("image", strings.NewReader("png"), `a"b.png`)
		form.AppendFile("bytes", bytes.NewReader([]byte("bytes")), "b.bin")
		form.AppendFile("buffer", bytes.NewBufferString("buffer"), "c.zzz")
		form.AppendFile("nil", nil, "empty")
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

	t.Run("file that grows while it is sent", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "log")
		if err := os.WriteFile(path, []byte("before"), 0o600); err != nil {
			t.Fatal(err)
		}
		file, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var form gofetch.FormData
		form.AppendFile("log", file, "log")
		body, contentType, err := form.EncodeBody()
		if err != nil {
			t.Fatal(err)
		}
		defer body.(io.Closer).Close()
		if err := os.WriteFile(path, []byte("before and after"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, params, err := mime.ParseMediaType(contentType)
		if err != nil {
			t.Fatal(err)
		}
		part, err := multipart.NewReader(body, params["boundary"]).NextPart()
		if err != nil {
			t.Fatal(err)
		}
		if data, err := io.ReadAll(part); string(data) != "before" || err != nil {
			t.Errorf("content = %q, %v, want before", data, err)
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
		form.AppendFile("pipe", r, "p")
		form.AppendFile("reader", io.MultiReader(strings.NewReader("stream")), "r")
		send(t, "/", form)
		if length != -1 || files["pipe"].content != "piped" || files["reader"].content != "stream" {
			t.Errorf("length = %d, files = %+v", length, files)
		}
	})

	t.Run("file that reports no size", func(t *testing.T) {
		want, err := os.ReadFile("/proc/version")
		if err != nil {
			t.Skip("needs /proc")
		}
		file, err := os.Open("/proc/version")
		if err != nil {
			t.Fatal(err)
		}
		var form gofetch.FormData
		form.AppendFile("proc", file, "version")
		send(t, "/", form)
		if files["proc"].content != string(want) {
			t.Errorf("content = %q, want %q", files["proc"].content, want)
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
		form.AppendFile("f", tb, "f")
		if _, err := gofetch.Fetch("http://[::1", gofetch.Init{Body: form}); err == nil {
			t.Fatal("err = nil")
		}
		if tb.closes != 1 {
			t.Errorf("closed %d times, want 1", tb.closes)
		}
	})
}
