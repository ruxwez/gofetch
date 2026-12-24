# Responses

`Fetch` returns a `*gofetch.Response` as soon as the headers arrive. The body is read later, when you ask for it.

## Status

| Field | Example | Description |
| --- | --- | --- |
| `OK` | `false` | `true` for statuses 200 to 299 |
| `Status` | `404` | Status code |
| `StatusText` | `"Not Found"` | Reason phrase, without the code |

4xx and 5xx responses are not errors, so check `OK` or `Status`:

```go
if res.Status == http.StatusNotFound {
	return errNotFound
}
if !res.OK {
	return fmt.Errorf("unexpected status: %d %s", res.Status, res.StatusText)
}
```

## Headers

`res.Headers` is an `http.Header`, which keeps repeated headers:

```go
contentType := res.Headers.Get("Content-Type")
cookies := res.Headers.Values("Set-Cookie")
```

## Reading the body

| Method | Returns |
| --- | --- |
| `res.JSON[T]()` | The body decoded into a new `T` |
| `res.Text()` | The body as a `string` |
| `res.Bytes()` | The body as a `[]byte` |

All three read the whole body into memory and close it, even if they fail. **The body can only be read once**: a second call returns an error. If you need the body twice, call `Bytes` and reuse the result.

None of them check the status. Check `res.OK` first, or you may decode an error page into your type.

### JSON

`T` can be any type that `encoding/json` can decode:

```go
users, err := res.JSON[[]User]()
```

On any error it returns the zero value of `T`, never a partially decoded one.

An empty body, such as that of a `204 No Content`, is not valid JSON and returns an error. If the server may answer that way, check `res.Status` before decoding.

### Reading the body directly

`res.Body` is an `io.ReadCloser`. Use it for bodies that don't fit in memory or that arrive little by little. In this case you must close it:

```go
defer res.Close()
if _, err := io.Copy(dst, res.Body); err != nil {
	return err
}
```

[Recipes](recipes.md#download-a-file) has complete examples.

## Closing the response

An open body holds on to its connection. To avoid leaks, close every response or read it with `JSON`, `Text` or `Bytes`.

The simplest rule is to always defer `Close` after checking the error:

```go
res, err := gofetch.Fetch("https://api.example.com/users")
if err != nil {
	return err
}
defer res.Close()
```

It is harmless if the body was already read. `Close` also does nothing on a nil `Response`.

In a loop, `defer` doesn't run until the function returns. Move the body of the loop to its own function, or call `Close` explicitly.

## Limiting the size

By default there is no limit to how much `JSON`, `Text` and `Bytes` load into memory. Set `MaxBodyBytes` for servers you don't trust:

```go
res, err := gofetch.Fetch("https://api.example.com/users", gofetch.Init{
	MaxBodyBytes: 10 << 20, // 10 MiB
})
if err != nil {
	return err
}
users, err := res.JSON[[]User]()
if errors.Is(err, gofetch.ErrBodyTooLarge) {
	return fmt.Errorf("the user list is too long: %w", err)
}
```

- The error comes from the method that reads the body, not from `Fetch`, and no partial data is returned.
- A body of exactly `MaxBodyBytes` is accepted.
- Bytes are counted after decompressing gzip, so it also protects you from small responses that expand to a huge size.
- It doesn't apply if you read `res.Body` directly. Use `io.LimitReader` there.

`Config.MaxBodyBytes` sets a default for all of a client's requests:

| `Init.MaxBodyBytes` | Limit used |
| --- | --- |
| Zero | `Config.MaxBodyBytes`, which is no limit by default |
| Positive | That value, even if it is higher than the client's |
| Negative | No limit |

## Redirects

`net/http` follows up to 10 redirects. Afterwards:

- `res.URL` is the final URL.
- `res.Redirected` is `true` if at least one redirect was followed.

See [Redirects](client.md#redirects) to change this behavior.

## Compression

`net/http` requests gzip and decompresses it transparently, unless you set `Accept-Encoding` yourself. `res.Raw.Uncompressed` tells you whether the response was decompressed.

## The underlying response

`res.Raw` is the original `*http.Response`, with everything gofetch doesn't expose, such as `Proto`, `TLS`, `Trailer` or `Cookies()`. It shares its body with `res.Body`, so read only one of them.
