# API reference

```go
import "github.com/ruxwez/gofetch"
```

## Functions

### `Fetch`

```go
func Fetch(url string, init ...Init) (*Response, error)
```

Sends a request with the default client, which uses `http.DefaultClient`. Accepts at most one `Init`. Returns a response for any HTTP status. On error, the response is `nil`.

### `New`

```go
func New(cfg Config) *Client
```

Returns a client with the given configuration. It doesn't validate it: an invalid `BaseURL` is reported by `Client.Fetch`.

### `JSON`

```go
func JSON(v any) BodyEncoder
```

Returns a request body that serializes `v` with `encoding/json` when the request is sent, with the content type `application/json`. Not to be confused with the [`Response.JSON`](#response) method, which decodes responses.

## Types

### `Init`

```go
type Init struct {
	Method       string
	Headers      Headers
	HeaderValues http.Header
	Body         any
	Signal       context.Context
	Timeout      time.Duration
	Retries      int
	MaxBodyBytes int64
}
```

Describes a request. The zero value is a `GET` with no body.

| Field | Zero value | Description |
| --- | --- | --- |
| `Method` | `GET` | HTTP method, converted to uppercase |
| `Headers` | none | [Request headers](requests.md#headers) |
| `HeaderValues` | none | [Headers sent once per value](requests.md#several-values-in-one-header) |
| `Body` | no body | [Supported types](requests.md#body) |
| `Signal` | `context.Background()` | [Context](timeouts-and-cancellation.md#signal) that controls the request |
| `Timeout` | the `http.Client`'s | [Limit for the entire request](timeouts-and-cancellation.md#timeout). A negative value removes it |
| `Retries` | the client's | [Times to retry](client.md#retries) a failed request. A negative value means none |
| `MaxBodyBytes` | the client's | [Limit for `JSON`, `Text` and `Bytes`](responses.md#limiting-the-size). A negative value removes it |

### `Headers`

```go
type Headers map[string]string
```

Request headers. Names are case-insensitive and each one is sent once; use `Init.HeaderValues` to repeat them. `Host` sets the host of the request.

### `Config`

```go
type Config struct {
	HTTPClient   *http.Client
	BaseURL      string
	Headers      Headers
	Retries      int
	MaxBodyBytes int64
}
```

Configures a [client](client.md).

| Field | Zero value | Description |
| --- | --- | --- |
| `HTTPClient` | `http.DefaultClient` | Sends the requests. It is never modified |
| `BaseURL` | no base | [Absolute URL](client.md#base-url) without query or fragment |
| `Headers` | none | [Default headers](client.md#default-headers), sent only to the origin of `BaseURL` |
| `Retries` | none | Default for requests that don't set `Init.Retries`. A negative value also means none |
| `MaxBodyBytes` | no limit | Default for requests that don't set `Init.MaxBodyBytes`. A negative value also means no limit |

### `Client`

```go
type Client struct {
	// unexported fields
}

func (c *Client) Fetch(url string, init ...Init) (*Response, error)
```

Executes requests. The zero value is ready to use, and it is safe for concurrent use. `Fetch` works like the package-level function, but applies the client's configuration.

### `Response`

```go
type Response struct {
	OK         bool
	Status     int
	StatusText string
	URL        string
	Redirected bool
	Headers    http.Header
	Body       io.ReadCloser
	Raw        *http.Response
}
```

| Field | Description |
| --- | --- |
| `OK` | `true` if `Status` is between 200 and 299 |
| `Status` | Status code |
| `StatusText` | Reason phrase without the code. If the server sends none, the standard text for the code |
| `URL` | Final URL, after redirects |
| `Redirected` | `true` if at least one redirect was followed |
| `Headers` | Response headers |
| `Body` | Unread body |
| `Raw` | Underlying `net/http` response |

```go
func (r *Response) JSON[T any]() (T, error)
func (r *Response) Text() (string, error)
func (r *Response) Bytes() ([]byte, error)
func (r *Response) Close() error
```

| Method | Description |
| --- | --- |
| `JSON` | Reads and closes the body, and decodes it into a new `T`. Returns the zero value on error |
| `Text` | Reads and closes the body, and returns it as a string |
| `Bytes` | Reads and closes the body, and returns it as bytes |
| `Close` | Closes the body without reading it. Does nothing if the response or its body is `nil` |

### `FormData`

```go
type FormData struct {
	// unexported fields
}

func (f *FormData) Append(name, value string)
func (f *FormData) AppendFile(name string, file io.Reader, filename string)
func (f FormData) EncodeBody() (io.Reader, string, error)
```

A `multipart/form-data` body, for [forms with files](requests.md#forms-with-files). The zero value is an empty form.

### `BodyEncoder`

```go
type BodyEncoder interface {
	EncodeBody() (body io.Reader, contentType string, err error)
}
```

Implemented by values that build their own request body. See [Custom encoders](requests.md#custom-encoders).

## Variables

### `ErrBodyTooLarge`

```go
var ErrBodyTooLarge error
```

Returned by `JSON`, `Text` and `Bytes` when the body exceeds `MaxBodyBytes`. Check it with `errors.Is`.
