package gofetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	neturl "net/url"
	"os"
	"slices"
	"strings"
)

const errorPrefix = "gofetch: "

// Config configures a Client. The zero value uses http.DefaultClient.
type Config struct {
	// HTTPClient sends the requests. Nil means http.DefaultClient.
	HTTPClient *http.Client
	// BaseURL is prepended to the URLs given to Client.Fetch, so they can be
	// just paths. It must be an absolute URL without query or fragment; Fetch
	// returns an error otherwise. The two are joined with a single slash and
	// the path of BaseURL is always kept. URLs with their own scheme and host
	// ignore BaseURL. Empty means no base.
	BaseURL string
	// Headers are sent with every request, unless the request sets the same
	// header. They may hold credentials, so they are only sent to one origin
	// (scheme, host and port): that of BaseURL or, if it is empty, that of the
	// requested URL. A full URL or a redirect to another origin doesn't get them.
	Headers Headers
	// Retries is the default for requests that leave Init.Retries at zero. Zero
	// or negative means no retries.
	Retries int
	// MaxBodyBytes is the default for requests that leave Init.MaxBodyBytes at
	// zero. Zero or negative means no limit.
	MaxBodyBytes int64
}

// Client executes requests. The zero value is ready to use and safe for
// concurrent use. A Client never modifies the http.Client it was given.
type Client struct {
	httpClient   *http.Client
	baseURL      string
	headers      http.Header
	retries      int
	maxBodyBytes int64
}

// New returns a Client configured with cfg.
func New(cfg Config) *Client {
	return &Client{
		httpClient:   cfg.HTTPClient,
		baseURL:      cfg.BaseURL,
		headers:      cfg.Headers.toHTTP(),
		retries:      cfg.Retries,
		maxBodyBytes: cfg.MaxBodyBytes,
	}
}

// Fetch sends a request to url described by at most one Init. If the Client has
// a Config.BaseURL, url can be just a path relative to it. It returns the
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

	body, contentType, err := encodeBody(init.Body)
	if err != nil {
		return nil, err
	}

	if file, ok := body.(*os.File); ok {
		// net/http doesn't look up the size of a file, and some servers require it.
		if n, ok := readerLen(file); ok {
			// Limited because the file may grow while it is sent.
			body = &fileBody{Reader: io.LimitReader(file, n), length: n, files: []io.Reader{file}}
		}
	}

	var req *http.Request
	url, err = resolveURL(c.baseURL, url)
	if err == nil {
		// An empty method means GET.
		req, err = http.NewRequestWithContext(ctx, strings.ToUpper(init.Method), url, body)
	}
	if err != nil {
		// Do closes the body even on errors, but it is never reached here.
		if closer, ok := body.(io.Closer); ok {
			_ = closer.Close()
		}
		return nil, err
	}

	if files, ok := body.(*fileBody); ok {
		req.ContentLength = files.length
	}
	clientHeaders := c.setHeaders(req, init, contentType)

	maxBodyBytes := c.maxBodyBytes
	if init.MaxBodyBytes != 0 {
		maxBodyBytes = init.MaxBodyBytes
	}
	retries := c.retries
	if init.Retries != 0 {
		retries = init.Retries
	}

	// Copy so the caller's client is not modified. The copy shares its
	// Transport, so connections are still pooled.
	httpClient := *http.DefaultClient
	if c.httpClient != nil {
		httpClient = *c.httpClient
	}
	if init.Timeout != 0 {
		httpClient.Timeout = max(init.Timeout, 0)
	}
	if len(clientHeaders) > 0 {
		httpClient.CheckRedirect = dropOnCrossOrigin(clientHeaders, httpClient.CheckRedirect)
	}
	resp, err := doWithRetries(&httpClient, req, retries)
	if err != nil {
		return nil, err
	}
	return newResponse(resp, maxBodyBytes), nil
}

// setHeaders sets the headers of req. For the same name, init.HeaderValues wins
// over init.Headers, then contentType, then the client's headers. It returns the
// client's headers that were used.
func (c *Client) setHeaders(req *http.Request, init Init, contentType string) http.Header {
	header := init.Headers.toHTTP()
	// Sorted for the same reason as in toHTTP.
	for _, k := range slices.Sorted(maps.Keys(init.HeaderValues)) {
		header[http.CanonicalHeaderKey(k)] = init.HeaderValues[k]
	}
	if _, ok := header["Content-Type"]; contentType != "" && !ok {
		header.Set("Content-Type", contentType)
	}

	used := http.Header{}
	base, err := neturl.Parse(c.baseURL)
	if c.baseURL == "" || err == nil && sameOrigin(base, req.URL) {
		for k, v := range c.headers {
			if _, ok := header[k]; !ok {
				used[k] = v
				header[k] = v
			}
		}
	}

	if host, ok := header["Host"]; ok {
		delete(header, "Host")
		if len(host) > 0 {
			req.Host = host[0]
		}
	}
	req.Header = header
	return used
}

// dropOnCrossOrigin returns a CheckRedirect that removes headers once a
// redirect leaves the first origin, and then calls next. net/http only does it
// for standard credentials such as Authorization, not for X-Api-Key.
func dropOnCrossOrigin(headers http.Header, next func(*http.Request, []*http.Request) error) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		// Coming back doesn't restore them: the other origin chose this URL.
		left := func(r *http.Request) bool { return !sameOrigin(via[0].URL, r.URL) }
		if left(req) || slices.ContainsFunc(via, left) {
			for k := range headers {
				req.Header.Del(k)
			}
		}
		if next != nil {
			return next(req, via)
		}
		if len(via) >= 10 { // the default of net/http
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}
}

func sameOrigin(a, b *neturl.URL) bool {
	return a.Scheme == b.Scheme && strings.EqualFold(a.Hostname(), b.Hostname()) && port(a) == port(b)
}

func port(u *neturl.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	return map[string]string{"http": "80", "https": "443"}[u.Scheme]
}

// resolveURL joins ref to base. It joins text instead of using
// url.ResolveReference, which would drop the path of base for "/users".
func resolveURL(base, ref string) (string, error) {
	if base == "" || isAbsoluteURL(ref) {
		return ref, nil
	}
	u, err := neturl.Parse(base)
	if err != nil {
		return "", fmt.Errorf("invalid Config.BaseURL: %w", err)
	}
	if u.Scheme == "" || u.Host == "" || strings.ContainsAny(base, "?#") {
		return "", errors.New("invalid Config.BaseURL: must be an absolute URL without query or fragment")
	}
	if ref == "" || ref[0] == '?' || ref[0] == '#' {
		return base + ref, nil
	}
	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(ref, "/"), nil
}

// isAbsoluteURL reports whether s starts with "scheme://". A "://" later on,
// such as in a query value, does not count.
func isAbsoluteURL(s string) bool {
	scheme, _, ok := strings.Cut(s, "://")
	return ok && scheme != "" && !strings.ContainsAny(scheme, "/?#")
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
