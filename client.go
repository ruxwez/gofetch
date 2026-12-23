package gofetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
)

const errorPrefix = "gofetch: "

// Config configures a Client. The zero value uses http.DefaultClient.
type Config struct {
	// HTTPClient sends the requests. Nil means http.DefaultClient.
	HTTPClient *http.Client
	// MaxBodyBytes limits how many bytes Text, Bytes and JSON read from a
	// response body, counted after gzip decoding. Reading a longer body fails
	// with ErrBodyTooLarge. Zero or negative means no limit. Reading
	// Response.Body directly is never limited.
	MaxBodyBytes int64
}

// Client executes requests. The zero value is ready to use and safe for
// concurrent use. A Client never modifies the http.Client it was given.
type Client struct {
	httpClient   *http.Client
	maxBodyBytes int64
}

// New returns a Client configured with cfg.
func New(cfg Config) *Client {
	return &Client{httpClient: cfg.HTTPClient, maxBodyBytes: cfg.MaxBodyBytes}
}

// Fetch sends a request to url described by at most one Init. It returns the
// response for any HTTP status; 4xx and 5xx are not errors. The caller owns
// Response.Body and should close it, unless Text, Bytes or JSON already did.
func (c *Client) Fetch(url string, init ...Init) (*Response, error) {
	res, err := c.fetch(url, init)
	if err != nil {
		return nil, wrapError(err)
	}
	return res, nil
}

func (c *Client) fetch(url string, inits []Init) (*Response, error) {
	if len(inits) > 1 {
		return nil, fmt.Errorf("at most one Init is allowed, got %d", len(inits))
	}
	var init Init
	if len(inits) == 1 {
		init = inits[0]
	}

	ctx := init.Signal
	if ctx == nil {
		ctx = context.Background()
	}
	method := init.Method
	if method == "" {
		method = http.MethodGet
	} else {
		method = strings.ToUpper(method)
	}

	body, contentType, err := encodeBody(init.Body)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err == nil && init.Timeout < 0 {
		err = errors.New("negative Init.Timeout")
	}
	if err != nil {
		// Do closes the body even on errors, but it is never reached here.
		if closer, ok := body.(io.Closer); ok {
			_ = closer.Close()
		}
		return nil, err
	}

	// Sort keys so duplicate header names in different casings resolve
	// deterministically and the caller's map is only ever read.
	keys := make([]string, 0, len(init.Headers))
	for k := range init.Headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	hasContentType := false
	for _, k := range keys {
		v := init.Headers[k]
		if strings.EqualFold(k, "Host") {
			req.Host = v
			continue
		}
		if strings.EqualFold(k, "Content-Type") {
			hasContentType = true
		}
		req.Header.Set(k, v)
	}
	if contentType != "" && !hasContentType {
		req.Header.Set("Content-Type", contentType)
	}

	var httpClient *http.Client
	var maxBodyBytes int64
	if c != nil {
		httpClient = c.httpClient
		maxBodyBytes = c.maxBodyBytes
	}
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	if init.Timeout > 0 {
		// Copy so the caller's client is not modified. The copy shares its
		// Transport, so connections are still pooled.
		withTimeout := *httpClient
		withTimeout.Timeout = init.Timeout
		httpClient = &withTimeout
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	return newResponse(resp, maxBodyBytes), nil
}

// wrapError prefixes err with "gofetch: " once while keeping the error chain
// intact for errors.Is and errors.As.
func wrapError(err error) error {
	if err == nil {
		return nil
	}
	if strings.HasPrefix(err.Error(), errorPrefix) {
		return err
	}
	return fmt.Errorf("%s%w", errorPrefix, err)
}
