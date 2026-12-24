# gofetch

Small Go library with an API similar to JavaScript's `fetch`, built on `net/http`. No external dependencies.

Its behavior (redirects, transparent gzip, connection pooling) is that of `net/http`, not of a browser: there is no CORS, browser cookies, CSP or anything else specific to the web environment.

Requires **Go 1.27** or later (it uses generic methods, such as `res.JSON[User]()`).

## Installation

```sh
go get github.com/ruxwez/gofetch
```

## GET with JSON

```go
type User struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

res, err := gofetch.Fetch("https://api.example.com/users/1")
if err != nil {
	return fmt.Errorf("fetch: %w", err)
}
defer res.Close()

if !res.OK {
	return fmt.Errorf("unexpected response: %d %s", res.Status, res.StatusText)
}

user, err := res.JSON[User]()
if err != nil {
	return fmt.Errorf("decode: %w", err)
}
fmt.Println(user.Name)
```

`JSON`, `Text` and `Bytes` read the whole body and close it, so the `defer res.Close()` is harmless after calling them.

## POST with JSON

```go
res, err := gofetch.Fetch("https://api.example.com/users", gofetch.Init{
	Method: "POST",
	Body:   gofetch.JSON(User{Name: "Ada"}),
})
if err != nil {
	return err
}
defer res.Close()
```

`Init` is optional, and at most one is allowed per call. An empty `Method` means `GET`; any other value is converted to uppercase.

## Timeout and cancellation

**There is no timeout by default**: if the server doesn't respond, `Fetch` can wait forever. To set a limit on a request, use `Timeout`:

```go
res, err := gofetch.Fetch("https://api.example.com/slow", gofetch.Init{
	Timeout: 5 * time.Second,
})
```

`Timeout` is optional and covers the entire request, including redirects and reading the body. If set, it replaces the `http.Client`'s `Timeout` for that request; if zero, the client's own timeout applies; if negative, there is no limit.

To cancel from outside, or to share a deadline across several operations, use `Signal`:

```go
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()

res, err := gofetch.Fetch("https://api.example.com/slow", gofetch.Init{Signal: ctx})
if err != nil {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("timeout: %w", err)
	}
	return err
}
defer res.Close()
```

`Signal` is a `context.Context`; if it is `nil`, `context.Background()` is used. It can be combined with `Timeout`: whichever expires first wins. In both cases, `errors.Is(err, context.DeadlineExceeded)` detects the timeout.

## Custom client

```go
client := gofetch.New(gofetch.Config{
	HTTPClient: &http.Client{Timeout: 10 * time.Second},
})

res, err := client.Fetch("https://api.example.com/users/1")
```

A nil `Config.HTTPClient` uses `http.DefaultClient`. The zero value of `Client` (`var c gofetch.Client`) also works and is safe for concurrent use. `gofetch.Fetch` uses a package-level default client.

### Base URL

With `BaseURL` you create a client that points to an API and then pass only the paths:

```go
api := gofetch.New(gofetch.Config{BaseURL: "https://api.example.com/v1"})

res, err := api.Fetch("/users/1") // https://api.example.com/v1/users/1
```

- The base and the path are joined with a single `/`, so `users/1` and `/users/1` give the same result. The base's path (`/v1`) is always kept.
- You can also add the query: `api.Fetch("/users?page=2")`.
- A full URL, such as `https://other.example.com/x`, is used as is and ignores the base. For this reason, don't pass unvalidated user input to `Fetch`: users could choose the host. To insert a value into the path, use `url.PathEscape`.
- `BaseURL` must be an absolute URL with no query or fragment; otherwise, `Fetch` returns an error.

### Default headers

```go
api := gofetch.New(gofetch.Config{
	BaseURL: "https://api.example.com/v1",
	Headers: gofetch.Headers{"Authorization": "Bearer " + token},
})
```

They are sent with every request, unless `Init` sets the same header. To avoid leaking credentials, they are only sent to the scheme, host and port of `BaseURL`: a full URL or a redirect to another one doesn't get them. Without a `BaseURL`, they go to any URL you request, but don't follow redirects to other origins.

### Retries

There are none by default. Set `Retries` in `Config` or in `Init` to repeat requests that fail for a temporary reason:

```go
api := gofetch.New(gofetch.Config{Retries: 3}) // up to 4 attempts
```

- Network errors, timeouts and statuses 408, 429, 500, 502, 503 and 504 are retried, with exponential backoff or after the time the server sets in `Retry-After`.
- Only requests that are safe to repeat are retried: `GET`, `HEAD`, `OPTIONS`, `TRACE`, `PUT` and `DELETE`, or any with an `Idempotency-Key` header.
- `Timeout` applies to each attempt. Use `Signal` to limit them all.

See [Retries](docs/client.md#retries) for the details.

### Response size limit

`Text`, `Bytes` and `JSON` load the entire body into memory. With servers you don't trust, you can limit it with `MaxBodyBytes`:

```go
res, err := gofetch.Fetch("https://api.example.com/users", gofetch.Init{
	MaxBodyBytes: 10 << 20, // 10 MiB
})
if err != nil {
	return err
}
users, err := res.JSON[[]User]()
if errors.Is(err, gofetch.ErrBodyTooLarge) {
	// the response exceeds the limit
}
```

It is optional, and there is no limit by default. It counts bytes after decompression and doesn't affect code that reads `res.Body` directly.

To apply the same limit to all of a client's requests, set it in `Config`:

```go
client := gofetch.New(gofetch.Config{MaxBodyBytes: 10 << 20})
```

The value in `Init` takes precedence over the one in `Config`: zero uses the client's value, and a negative value removes the limit for that request.

## Headers and Host

```go
res, err := gofetch.Fetch(endpoint, gofetch.Init{
	Headers: gofetch.Headers{
		"Accept": "application/json",
		"Host":   "api.internal", // applied to req.Host, not as a regular header
	},
})
```

Names are compared case-insensitively. The caller's map is never modified. A `Content-Type` in `Headers` (in any capitalization) takes precedence over the inferred one.

Each name is sent only once. To send several values, join them in the same string: with commas for headers that accept lists, such as `Accept`, and with semicolons for `Cookie`:

```go
gofetch.Headers{
	"Accept": "application/json, text/plain",
	"Cookie": "a=1; b=2",
}
```

In HTTP, a comma-separated list is equivalent to repeating the header. If a server needs separate lines, use `HeaderValues`, which is an `http.Header`. Response headers also keep all their values, because `res.Headers` is an `http.Header`: use `res.Headers.Values("Set-Cookie")`.

## `Body` types

| `Body` type | Inferred Content-Type |
| --- | --- |
| `nil` | no body, no Content-Type |
| `gofetch.JSON(v)` | `application/json` |
| `string` | `text/plain;charset=UTF-8` |
| `[]byte` | none |
| `url.Values` | `application/x-www-form-urlencoded;charset=UTF-8` |
| `gofetch.FormData` | `multipart/form-data` with its boundary |
| `io.Reader` | none |
| value implementing `gofetch.BodyEncoder` | whatever `EncodeBody()` returns |

If the body implements `io.Closer` (for example, an `*os.File`), `Fetch` closes it, just like `net/http`.

To upload files, use `FormData`. They are streamed, not loaded into memory:

```go
var form gofetch.FormData
form.Append("title", "My file")
form.AppendFile("file", file, "photo.png") // closed by Fetch

res, err := gofetch.Fetch(endpoint, gofetch.Init{Method: "POST", Body: form})
```

Any other type returns an error that states the type and suggests `gofetch.JSON`. If `v` can't be serialized to JSON, the error appears when `Fetch` is called.

```go
type BodyEncoder interface {
	EncodeBody() (body io.Reader, contentType string, err error)
}
```

## Errors

- 4xx and 5xx statuses are **not** errors: `err` is `nil` and you need to check `res.OK` (and `res.Status`, `res.StatusText`). When there is an error, the response is `nil`.
- Actual errors (network, context, unsupported body, JSON, more than one `Init`) carry the `gofetch: ` prefix exactly once and wrap the original, so `errors.Is` and `errors.As` work:

```go
res, err := gofetch.Fetch(endpoint, gofetch.Init{Signal: ctx})
if err != nil {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		// canceled or timed out
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		// net/http network error
	}
	return err
}
```

A response without a body, such as a `204 No Content`, is not valid JSON: `res.JSON[T]()` returns an error. Check `res.Status` before decoding if the server may respond this way.

## When to call `Close`

The response body (`res.Body`) is lazy and must be closed to release the connection:

- If you use `res.Text()`, `res.Bytes()` or `res.JSON[T]()`, the body is read in full and closed automatically, even if there is an error.
- If you aren't going to read the body (for example, because `!res.OK` and you don't care about the details), or you read it yourself directly from `res.Body`, call `res.Close()`.

```go
res, err := gofetch.Fetch(endpoint)
if err != nil {
	return err
}
defer res.Close()
```

## License

[MIT](LICENSE)
