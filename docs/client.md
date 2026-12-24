# Clients

`gofetch.Fetch` uses a default client. Create your own with `gofetch.New` to set options for all its requests:

```go
api := gofetch.New(gofetch.Config{
	BaseURL:      "https://api.example.com/v1",
	MaxBodyBytes: 10 << 20,
	HTTPClient:   &http.Client{Timeout: 10 * time.Second},
})

res, err := api.Fetch("/users/1")
```

All fields are optional:

| Field | Default | Description |
| --- | --- | --- |
| `BaseURL` | none | Prepended to the URLs passed to `Fetch` |
| `Headers` | none | [Default headers](#default-headers) for its requests |
| `Retries` | none | How many times to [retry](#retries) a failed request |
| `HTTPClient` | `http.DefaultClient` | Sends the requests |
| `MaxBodyBytes` | no limit | See [Limiting the size](responses.md#limiting-the-size) |

A `Client` is safe for concurrent use: create one and share it. Its zero value (`var c gofetch.Client`) also works and behaves like `gofetch.Fetch`.

## Base URL

With the base `https://api.example.com/v1`:

| Passed to `Fetch` | Requested URL |
| --- | --- |
| `/users/1` | `https://api.example.com/v1/users/1` |
| `users/1` | `https://api.example.com/v1/users/1` |
| `/users?page=2` | `https://api.example.com/v1/users?page=2` |
| `?page=2` | `https://api.example.com/v1?page=2` |
| empty string | `https://api.example.com/v1` |
| `//other.example.com/x` | `https://api.example.com/v1/other.example.com/x` |
| `https://other.example.com/x` | `https://other.example.com/x` |

The base and the path are joined with a single `/`, and the path of the base (`/v1`) is always kept. This differs from `new URL(path, base)` in JavaScript, which drops it when the path starts with `/`.

A full URL ignores the base.

`BaseURL` must be an absolute URL, with scheme and host and without query or fragment. `New` doesn't validate it: if it is invalid, `Fetch` returns the error.

### Don't pass unvalidated input

> [!WARNING]
> If users control the string passed to `Fetch`, they can choose the host by providing a full URL, even if the client has a `BaseURL`.

Build the path yourself and escape each value you insert into it:

```go
res, err := api.Fetch("/users/" + url.PathEscape(userID))
```

`url.PathEscape` escapes `/`, `?` and `#`, but it leaves `.` and `..` as they are, and some servers resolve `/users/..` to the parent path. Validate the value if you can, for example by requiring it to be a number.

## Default headers

```go
api := gofetch.New(gofetch.Config{
	BaseURL: "https://api.example.com/v1",
	Headers: gofetch.Headers{
		"Authorization": "Bearer " + token,
		"User-Agent":    "my-app/1.0",
	},
})
```

They are sent with every request. For the same name, the first of these wins:

1. `Init.HeaderValues`
2. `Init.Headers`
3. The `Content-Type` inferred from the body
4. `Config.Headers`

Default headers often hold credentials, so they never leave their origin, that is, the scheme, host and port of `BaseURL`:

- A full URL to another origin doesn't get them.
- A redirect to another origin removes them, even if it later comes back. This includes a redirect from `http` to `https`, so use the final URL as the base.

Without a `BaseURL`, they are sent to any URL you pass to `Fetch`, and removed if a redirect leaves its origin.

`New` copies the map, so later changes to it have no effect. For a token that changes over time, see [Send a token that changes](recipes.md#send-a-token-that-changes).

## Retries

By default a request is sent once. `Retries` is how many more times it can be sent if it fails:

```go
api := gofetch.New(gofetch.Config{
	BaseURL: "https://api.example.com/v1",
	Retries: 3, // up to 4 attempts
})
```

`Init.Retries` replaces it for one request, and a negative value disables it.

**What is retried.** Network errors, timeouts and statuses 408, 429, 500, 502, 503 and 504. Invalid certificates, requests that `net/http` refuses to send (an unsupported URL scheme or an invalid header), errors from `CheckRedirect` and anything after `Signal` ends are not.

**Which requests.** Only those that are safe to repeat:

- `GET`, `HEAD`, `OPTIONS`, `TRACE`, `PUT` and `DELETE`.
- Any other method, such as `POST`, if it has an `Idempotency-Key` or `X-Idempotency-Key` header. Only send it if the server supports it, because it is what prevents duplicates.
- The body can't be a stream, such as a file, because it can only be read once.

**How long it waits.** What the server asks for in `Retry-After` or, without it, an exponential backoff that starts at up to 250 ms and doubles each time, up to 30 seconds. If the server asks for more than 30 seconds, or the deadline of `Signal` would expire first, it doesn't wait and returns what it has.

If all attempts fail, `Fetch` returns the last response or error, so keep checking `err` and `res.OK`. Errors while reading the body are not retried, because `Fetch` has already returned.

## Custom `http.Client`

Anything related to connections, redirects or cookies is configured in the `http.Client`. gofetch never modifies the one you provide.

### Transport

Clone the default transport to keep its settings, such as proxy support:

```go
transport := http.DefaultTransport.(*http.Transport).Clone()
transport.MaxIdleConnsPerHost = 20

client := gofetch.New(gofetch.Config{
	HTTPClient: &http.Client{Transport: transport},
})
```

Create the transport once and reuse it, because it holds the pool of connections.

### Cookies

Cookies are not stored by default. Add a jar to keep them between requests:

```go
jar, err := cookiejar.New(nil)
if err != nil {
	return err
}
client := gofetch.New(gofetch.Config{HTTPClient: &http.Client{Jar: jar}})
```

### Redirects

To receive the redirect instead of following it:

```go
client := gofetch.New(gofetch.Config{HTTPClient: &http.Client{
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	},
}})

res, err := client.Fetch("https://example.com/old")
if err != nil {
	return err
}
defer res.Close()
fmt.Println(res.Status, res.Headers.Get("Location"))
```

When redirects are followed, a `POST` becomes a `GET` without a body after a 301, 302 or 303, and is sent again as is after a 307 or 308.

> [!WARNING]
> When a redirect leads to an unrelated domain, `net/http` removes `Authorization` and `Cookie`, but **not** custom headers such as `X-Api-Key` that you set in `Init`. Put secrets in [`Config.Headers`](#default-headers), which gofetch removes, or check the destination in `CheckRedirect`.
