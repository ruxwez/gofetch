# Timeouts and cancellation

**There is no timeout by default.** If the server doesn't answer, `Fetch` can wait forever. Set a limit in any code that runs in production.

## Which one to use

| You want to | Use |
| --- | --- |
| Limit one request | `Init.Timeout` |
| Limit every request of a client | `Timeout` in the `http.Client` passed to `Config.HTTPClient` |
| Cancel from outside, or share a deadline across several operations | `Init.Signal` |

## Timeout

```go
res, err := gofetch.Fetch("https://api.example.com/slow", gofetch.Init{
	Timeout: 5 * time.Second,
})
```

It covers the entire request: connecting, following redirects and **reading the body**. This means that `JSON`, `Text` and `Bytes` can also fail with a timeout, and that a long download needs a long timeout or none.

`Timeout` replaces that of the `http.Client` for that request, whether it is shorter or longer:

| `Init.Timeout` | Limit used |
| --- | --- |
| Zero | The `http.Client`'s own `Timeout`, which is none for `http.DefaultClient` |
| Positive | That value |
| Negative | None, even if the `http.Client` has one |

To set a default for a client:

```go
client := gofetch.New(gofetch.Config{
	HTTPClient: &http.Client{Timeout: 10 * time.Second},
})
```

With [retries](client.md#retries), `Timeout` applies to each attempt, so the total can be several times longer. Use `Signal` to limit them all, including the waits.

## Signal

`Signal` is a `context.Context`. If it is `nil`, `context.Background()` is used.

In a server, pass the context of the incoming request so that work stops when the client disconnects:

```go
func handler(w http.ResponseWriter, r *http.Request) {
	res, err := gofetch.Fetch("https://api.example.com/users", gofetch.Init{
		Signal:  r.Context(),
		Timeout: 5 * time.Second,
	})
	if err != nil {
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
		return
	}
	defer res.Close()

	if _, err := io.Copy(w, res.Body); err != nil {
		log.Print(err)
	}
}
```

`Signal` and `Timeout` can be combined, and whichever expires first wins.

The context also covers reading the body. Don't call `cancel` until you have finished reading:

```go
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel() // runs after the body has been read

res, err := gofetch.Fetch("https://api.example.com/users", gofetch.Init{Signal: ctx})
if err != nil {
	return err
}
users, err := res.JSON[[]User]()
```

## Detecting them

```go
switch {
case errors.Is(err, context.DeadlineExceeded):
	// Timeout or the deadline of Signal expired
case errors.Is(err, context.Canceled):
	// Signal was canceled
}
```

This works with errors from `Fetch` and from the methods that read the body.
