package gofetch

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/textproto"
	"os"
	"path"
	"strings"
)

// FormData is a multipart/form-data request body, for forms with files. The
// zero value is an empty form. Use url.Values for forms without files.
//
// Files are streamed, not loaded into memory, so a form with files can only be
// sent once.
type FormData struct {
	parts []formPart
}

type formPart struct {
	name     string
	value    string
	filename string
	file     io.Reader // nil for text fields
}

// Append adds a text field.
func (f *FormData) Append(name, value string) {
	f.parts = append(f.parts, formPart{name: name, value: value})
}

// AppendFile adds a file with the contents of file. Its content type is
// inferred from the extension of filename. If file implements io.Closer, Fetch
// closes it. A nil file is sent empty.
func (f *FormData) AppendFile(name string, file io.Reader, filename string) {
	if file == nil {
		file = strings.NewReader("")
	}
	f.parts = append(f.parts, formPart{name: name, filename: filename, file: file})
}

// EncodeBody implements BodyEncoder.
func (f FormData) EncodeBody() (io.Reader, string, error) {
	var buf bytes.Buffer
	return f.encode(&buf, &buf)
}

// encode builds the body. buf holds the multipart framing and text fields up to
// the next file. w writes to buf; it is a parameter so tests can make it fail.
func (f FormData) encode(buf *bytes.Buffer, w io.Writer) (io.Reader, string, error) {
	form := multipart.NewWriter(w)
	body := &fileBody{}
	var readers []io.Reader
	lengthKnown := true

	for _, p := range f.parts {
		if p.file == nil {
			if err := form.WriteField(p.name, p.value); err != nil {
				return nil, "", err
			}
			continue
		}
		contentType := mime.TypeByExtension(path.Ext(p.filename))
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		if _, err := form.CreatePart(textproto.MIMEHeader{
			"Content-Disposition": {multipart.FileContentDisposition(p.name, p.filename)},
			"Content-Type":        {contentType},
		}); err != nil {
			return nil, "", err
		}
		body.length += int64(buf.Len())
		readers = append(readers, strings.NewReader(buf.String()))
		buf.Reset()

		file := p.file
		if n, ok := readerLen(file); ok {
			body.length += n
			file = io.LimitReader(file, n) // the file may grow while it is sent
		} else {
			lengthKnown = false
		}
		readers = append(readers, file)
		body.files = append(body.files, p.file)
	}
	if err := form.Close(); err != nil {
		return nil, "", err
	}

	if len(body.files) == 0 {
		return bytes.NewReader(buf.Bytes()), form.FormDataContentType(), nil
	}
	body.length += int64(buf.Len())
	if !lengthKnown {
		body.length = -1
	}
	body.Reader = io.MultiReader(append(readers, buf)...)
	return body, form.FormDataContentType(), nil
}

// fileBody streams files, alone or inside a form.
type fileBody struct {
	io.Reader
	length int64 // -1 if unknown
	files  []io.Reader
}

// Close closes the files that can be closed.
func (b *fileBody) Close() error {
	var errs []error
	for _, file := range b.files {
		if closer, ok := file.(io.Closer); ok {
			errs = append(errs, closer.Close())
		}
	}
	return errors.Join(errs...)
}

// readerLen returns how many bytes are left in r, if that can be known.
func readerLen(r io.Reader) (int64, bool) {
	switch r := r.(type) {
	case *bytes.Reader:
		return int64(r.Len()), true
	case *bytes.Buffer:
		return int64(r.Len()), true
	case *strings.Reader:
		return int64(r.Len()), true
	case *os.File:
		info, err := r.Stat()
		// Files in /proc report a size of 0 even if they have contents.
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return 0, false
		}
		offset, err := r.Seek(0, io.SeekCurrent)
		return max(info.Size()-offset, 0), err == nil
	}
	return 0, false
}
