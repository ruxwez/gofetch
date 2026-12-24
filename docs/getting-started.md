# Getting started

## Requirements

Go **1.27** or later. gofetch uses generic methods, such as `res.JSON[User]()`, which earlier versions don't support.

## Installation

```sh
go get github.com/ruxwez/gofetch
```

To try changes before they are released, use the `nightly` branch. It may be unstable:

```sh
go get github.com/ruxwez/gofetch@nightly
```

## Your first request

```go
package main

import (
	"fmt"
	"log"
	"time"

	"github.com/ruxwez/gofetch"
)

type User struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

func main() {
	res, err := gofetch.Fetch("https://api.example.com/users/1", gofetch.Init{
		Timeout: 10 * time.Second,
	})
	if err != nil {
		log.Fatal(err) // no usable response: network, timeout, invalid request...
	}
	defer res.Close()

	if !res.OK {
		log.Fatalf("unexpected status: %d %s", res.Status, res.StatusText)
	}

	user, err := res.JSON[User]()
	if err != nil {
		log.Fatal(err) // the body could not be read or is not valid JSON
	}
	fmt.Println(user.Name)
}
```

Almost every request follows these steps:

1. Call `Fetch` and check `err`. It only reports that there is no usable response.
2. Defer `res.Close()` so the connection is always released.
3. Check `res.OK`. A 404 or a 500 is **not** an error.
4. Read the body with `JSON`, `Text` or `Bytes`.

> [!IMPORTANT]
> There is no timeout by default. Without one, `Fetch` can wait forever for a server that never answers. See [Timeouts and cancellation](timeouts-and-cancellation.md).

## Sending data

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

`gofetch.JSON` serializes the value and sets the `Content-Type`. [Requests](requests.md) covers the other body types.

## Calling the same API many times

Create a client with a base URL and pass only the paths:

```go
api := gofetch.New(gofetch.Config{BaseURL: "https://api.example.com/v1"})

res, err := api.Fetch("/users/1") // https://api.example.com/v1/users/1
```

See [Clients](client.md).

## Differences from JavaScript's `fetch`

The API looks familiar, but the behavior is that of `net/http`, not of a browser: there is no CORS, CSP, browser cache or browser cookies.

| JavaScript | gofetch |
| --- | --- |
| `await fetch(url, init)` | `gofetch.Fetch(url, init)`, which blocks until the response headers arrive |
| Rejected promise | Non-nil `err` |
| `response.ok`, `response.status`, `response.statusText` | `res.OK`, `res.Status`, `res.StatusText` |
| `await response.json()` | `res.JSON[T]()`, which decodes into the type you choose |
| `await response.text()` | `res.Text()` |
| `await response.bytes()` | `res.Bytes()` |
| `body: JSON.stringify(value)` | `Body: gofetch.JSON(value)`, which also sets the `Content-Type` |
| `new URLSearchParams(...)` as the body | `url.Values` as the body |
| `signal: controller.signal` | `Signal: ctx`, a `context.Context` |
| `signal: AbortSignal.timeout(5000)` | `Timeout: 5 * time.Second` |
| `redirect: "manual"` | `CheckRedirect` in your own `http.Client`; see [Redirects](client.md#redirects) |
| The body is released for you | Read it in full or call `res.Close()` |

To run several requests at once, call `Fetch` from several goroutines.
