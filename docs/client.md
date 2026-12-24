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
> When a redirect leads to an unrelated domain, `net/http` removes `Authorization` and `Cookie`, but **not** custom headers such as `X-Api-Key`. If you send secrets in custom headers, disable redirects or check the destination in `CheckRedirect`.

### Common headers

`Config` has no option for default headers. Use a [custom transport](recipes.md#send-a-token-in-every-request) or a small function that builds the `Init`.
