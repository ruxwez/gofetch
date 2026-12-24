# Requests

A request is a URL plus an optional `gofetch.Init`:

```go
res, err := gofetch.Fetch("https://api.example.com/users", gofetch.Init{
	Method:  "POST",
	Headers: gofetch.Headers{"Accept": "application/json"},
	Body:    gofetch.JSON(User{Name: "Ada"}),
	Timeout: 10 * time.Second,
})
```

You can pass at most one `Init` per call; passing more is an error. Without it, `Fetch` sends a `GET` with no body.

`Fetch` never modifies the `Init` or its `Headers` map, so you can reuse them. The exception is an `io.Reader` body: it is consumed by the first request.

## Method

An empty `Method` means `GET`. Any other value is converted to uppercase, so `"post"` and `"POST"` are equivalent.

## Query parameters

Build the query with `url.Values`, which escapes the values for you:

```go
query := url.Values{
	"q":    {"ada lovelace"},
	"page": {"2"},
}
res, err := gofetch.Fetch("https://api.example.com/users?" + query.Encode())
```

## Headers

```go
res, err := gofetch.Fetch("https://api.example.com/users", gofetch.Init{
	Headers: gofetch.Headers{
		"Accept":        "application/json",
		"Authorization": "Bearer " + token,
	},
})
```

Names are case-insensitive. If the map contains the same name in two capitalizations, only one is sent, so avoid it.

### Several values in one header

Each header is sent once. To send several values, join them in one string: with commas for headers that accept lists, such as `Accept`, and with semicolons for `Cookie`.

```go
headers := gofetch.Headers{
	"Accept": "application/json, text/plain",
	"Cookie": "a=1; b=2",
}
```

Both forms are equivalent in HTTP, but some servers need the same header on separate lines. For those, use `HeaderValues`, which is an `http.Header`:

```go
res, err := gofetch.Fetch("https://api.example.com/users", gofetch.Init{
	HeaderValues: http.Header{"X-Tag": {"a", "b"}},
})
```

It replaces the headers with the same name in `Headers`. An empty list omits a header, which is how you remove one of the [client's default headers](client.md#default-headers) from a request:

```go
HeaderValues: http.Header{"Authorization": nil}
```

### Headers with special treatment

| Header | Behavior |
| --- | --- |
| `Host` | Sets the host of the request (`http.Request.Host`) instead of adding a header. The connection still goes to the host in the URL. |
| `Content-Type` | Replaces the one inferred from the body. |
| `Content-Length` | Ignored. `net/http` calculates it from the body. |
| `Accept-Encoding` | Leave it unset. If you set it, `net/http` stops decompressing gzip and you receive the compressed bytes. |

## Body

The type of `Body` decides how it is sent and which `Content-Type` is inferred:

| `Body` type | Inferred `Content-Type` |
| --- | --- |
| `nil` | none, no body is sent |
| `gofetch.JSON(v)` | `application/json` |
| `string` | `text/plain;charset=UTF-8` |
| `[]byte` | none |
| `url.Values` | `application/x-www-form-urlencoded;charset=UTF-8` |
| `gofetch.FormData` | `multipart/form-data` with its boundary |
| `io.Reader` | none |
| a value implementing `gofetch.BodyEncoder` | the one returned by `EncodeBody` |

Any other type is an error. In particular, structs and maps must be wrapped in `gofetch.JSON`:

```text
gofetch: unsupported body type int: use gofetch.JSON for JSON bodies
```

When the type infers no `Content-Type`, set it yourself in `Headers` if the server needs it.

### JSON

```go
res, err := gofetch.Fetch("https://api.example.com/users", gofetch.Init{
	Method: "POST",
	Body:   gofetch.JSON(map[string]any{"name": "Ada", "admin": true}),
})
```

The value is serialized with `encoding/json` when the request is sent, so a value that can't be serialized makes `Fetch` return the error.

A string is sent as plain text. If you already have serialized JSON, set the header:

```go
res, err := gofetch.Fetch("https://api.example.com/users", gofetch.Init{
	Method:  "POST",
	Headers: gofetch.Headers{"Content-Type": "application/json"},
	Body:    `{"name":"Ada"}`,
})
```

### Forms

```go
res, err := gofetch.Fetch("https://example.com/login", gofetch.Init{
	Method: "POST",
	Body:   url.Values{"user": {"ada"}, "remember": {"1"}},
})
```

### Forms with files

`gofetch.FormData` builds a `multipart/form-data` body, like the `FormData` of JavaScript:

```go
file, err := os.Open("photo.png")
if err != nil {
	return err
}
var form gofetch.FormData
form.Append("title", "My photo")
form.AppendFile("file", file, "photo.png") // closed by Fetch

res, err := gofetch.Fetch("https://example.com/photos", gofetch.Init{
	Method: "POST",
	Body:   form,
})
```

- Don't set the `Content-Type` yourself: it includes a boundary that only the form knows.
- The content type of each file is inferred from the extension of its name. If it is unknown, it is `application/octet-stream`.
- Files are streamed, not loaded into memory. For this reason, a form with files can only be sent once: it isn't retried, and a 307 or 308 redirect isn't followed.
- The `Content-Length` is sent if all files are a non-empty `*os.File`, `*bytes.Reader`, `*bytes.Buffer` or `*strings.Reader`. With any other reader, the form is sent with chunked transfer encoding over HTTP/1.1.

### Readers and files

An `io.Reader` is streamed without loading it into memory:

```go
file, err := os.Open("backup.tar.gz")
if err != nil {
	return err
}
res, err := gofetch.Fetch("https://example.com/backups", gofetch.Init{
	Method:  "PUT",
	Headers: gofetch.Headers{"Content-Type": "application/gzip"},
	Body:    file, // closed by Fetch
})
```

Keep in mind:

- **Closing.** If the reader implements `io.Closer`, as `*os.File` does, it is closed for you once it is sent or the request fails.
- **Length.** The `Content-Length` is sent for `*bytes.Reader`, `*bytes.Buffer`, `*strings.Reader` and regular files opened as `*os.File`. Any other reader, or a file with nothing left to read, is sent with chunked transfer encoding over HTTP/1.1, which some servers reject.
- **Redirects.** `*bytes.Reader`, `*bytes.Buffer` and `*strings.Reader` can be sent again. With any other reader, including a file, a 307 or 308 redirect is not followed, and you receive the 307 or 308 response itself.

### Custom encoders

Implement `gofetch.BodyEncoder` to support another format:

```go
type XML struct{ Value any }

func (x XML) EncodeBody() (io.Reader, string, error) {
	data, err := xml.Marshal(x.Value)
	if err != nil {
		return nil, "", err
	}
	return bytes.NewReader(data), "application/xml", nil
}
```

Then use it like any other body:

```go
res, err := gofetch.Fetch("https://example.com/feed", gofetch.Init{
	Method: "POST",
	Body:   XML{Value: feed},
})
```

Return an empty content type to infer none. A type that implements both `BodyEncoder` and `io.Reader` is treated as a `BodyEncoder`.
