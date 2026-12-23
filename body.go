package gofetch

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
)

// BodyEncoder is implemented by values that build their own request body.
type BodyEncoder interface {
	// EncodeBody returns the body reader and its content type. A non-empty
	// content type is used unless the request headers already set one.
	EncodeBody() (body io.Reader, contentType string, err error)
}

// JSON returns a BodyEncoder that marshals v with encoding/json when the
// request is sent. The content type is "application/json".
func JSON(v any) BodyEncoder {
	return jsonBody{value: v}
}

type jsonBody struct {
	value any
}

func (b jsonBody) EncodeBody() (io.Reader, string, error) {
	data, err := json.Marshal(b.value)
	if err != nil {
		return nil, "", err
	}
	return bytes.NewReader(data), "application/json", nil
}

// encodeBody converts an Init.Body value into a request body reader and its
// inferred content type. Order matters: BodyEncoder wins over the other cases,
// and io.Reader is the fallback for readers.
func encodeBody(body any) (io.Reader, string, error) {
	switch b := body.(type) {
	case nil:
		return nil, "", nil
	case BodyEncoder:
		reader, contentType, err := b.EncodeBody()
		if err != nil {
			return nil, "", err
		}
		return reader, contentType, nil
	case string:
		return strings.NewReader(b), "text/plain;charset=UTF-8", nil
	case []byte:
		return bytes.NewReader(b), "", nil
	case url.Values:
		return strings.NewReader(b.Encode()), "application/x-www-form-urlencoded;charset=UTF-8", nil
	case io.Reader:
		return b, "", nil
	default:
		return nil, "", fmt.Errorf("unsupported body type %T: use gofetch.JSON for JSON bodies", body)
	}
}
