# Errors

## What is an error

`Fetch` returns an error when there is no usable response. The response is then `nil`.

**HTTP statuses are never errors.** With a 404 or a 500, `err` is `nil` and `res.OK` is `false`:

```go
res, err := gofetch.Fetch("https://api.example.com/users/1")
if err != nil {
	return fmt.Errorf("get user: %w", err)
}
defer res.Close()

if !res.OK {
	return fmt.Errorf("get user: unexpected status %d %s", res.Status, res.StatusText)
}
```

With [retries](client.md#retries), you get the error or response of the last attempt.

## Telling errors apart

Every error starts with `gofetch: ` and wraps the original one, so use `errors.Is` and `errors.As` instead of comparing messages.

From `Fetch`:

| Cause | How to detect it |
| --- | --- |
| Timeout or deadline | `errors.Is(err, context.DeadlineExceeded)` |
| Canceled `Signal` | `errors.Is(err, context.Canceled)` |
| Network, DNS, TLS, too many redirects | `errors.As` with `*url.Error` |
| Invalid URL | `errors.As` with `*url.Error` |
| Value not serializable to JSON | `errors.As` with the `encoding/json` type, such as `*json.UnsupportedTypeError` |
| Error from your own `BodyEncoder` | `errors.Is` or `errors.As` with your error |
| Unsupported body type, more than one `Init`, `BaseURL` that is not absolute | No specific type: these are mistakes in the calling code |

From `JSON`, `Text` and `Bytes`:

| Cause | How to detect it |
| --- | --- |
| Body over `MaxBodyBytes` | `errors.Is(err, gofetch.ErrBodyTooLarge)` |
| Timeout or cancellation while reading | Same as in `Fetch` |
| Invalid JSON | `errors.As` with `*json.SyntaxError` |
| JSON that doesn't match the type | `errors.As` with `*json.UnmarshalTypeError` |
| Body already read or closed | No specific type |

Timeouts and cancellations also match `*url.Error` when they come from `Fetch`, so check them first:

```go
var urlErr *url.Error
switch {
case errors.Is(err, context.DeadlineExceeded):
	return fmt.Errorf("the server took too long: %w", err)
case errors.Is(err, context.Canceled):
	return err
case errors.As(err, &urlErr):
	return fmt.Errorf("could not reach the server: %w", err)
}
```

> [!WARNING]
> Network errors include the full URL with its query. If you put tokens in the query, they will end up in your logs. Send them in a header instead.

## Reading the body of an error response

APIs often explain the problem in the body, and you can read it as usual:

```go
type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
```

```go
if !res.OK {
	apiErr, err := res.JSON[APIError]()
	if err != nil {
		// Not the expected JSON, for example an HTML page from a proxy.
		return fmt.Errorf("unexpected status %d", res.Status)
	}
	return fmt.Errorf("%s: %s", apiErr.Code, apiErr.Message)
}
```
