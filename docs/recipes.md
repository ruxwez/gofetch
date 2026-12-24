# Recipes

- [A typed helper](#a-typed-helper)
- [Send a token that changes](#send-a-token-that-changes)
- [Download a file](#download-a-file)
- [Read a stream of JSON lines](#read-a-stream-of-json-lines)
- [Run requests in parallel](#run-requests-in-parallel)
- [Test code that uses gofetch](#test-code-that-uses-gofetch)

## A typed helper

If most of your requests expect JSON and a 2xx status, a short function removes the repetition:

```go
func getJSON[T any](ctx context.Context, c *gofetch.Client, path string) (T, error) {
	var zero T
	res, err := c.Fetch(path, gofetch.Init{
		Signal:  ctx,
		Headers: gofetch.Headers{"Accept": "application/json"},
	})
	if err != nil {
		return zero, err
	}
	defer res.Close()

	if !res.OK {
		return zero, fmt.Errorf("GET %s: unexpected status %d", path, res.Status)
	}
	return res.JSON[T]()
}
```

```go
user, err := getJSON[User](ctx, api, "/users/1")
```

## Send a token that changes

For a fixed token, use [`Config.Headers`](client.md#default-headers). If it expires and has to be renewed, add the header in a custom `http.RoundTripper`. Check the host, because the transport also handles redirects, which may lead to other servers:

```go
type authTransport struct {
	token func() string // must be safe for concurrent use
	host  string
	base  http.RoundTripper
}

func (t authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme == "https" && req.URL.Host == t.host {
		req = req.Clone(req.Context()) // a RoundTripper must not modify the request
		req.Header.Set("Authorization", "Bearer "+t.token())
	}
	return t.base.RoundTrip(req)
}
```

```go
api := gofetch.New(gofetch.Config{
	BaseURL: "https://api.example.com/v1",
	HTTPClient: &http.Client{Transport: authTransport{
		token: currentToken,
		host:  "api.example.com",
		base:  http.DefaultTransport,
	}},
})
```

## Download a file

Copy `res.Body` to disk instead of loading it into memory:

```go
func download(ctx context.Context, endpoint, path string) (err error) {
	res, err := gofetch.Fetch(endpoint, gofetch.Init{Signal: ctx})
	if err != nil {
		return err
	}
	defer res.Close()

	if !res.OK {
		return fmt.Errorf("download: unexpected status %d", res.Status)
	}

	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, file.Close())
	}()

	_, err = io.Copy(file, res.Body)
	return err
}
```

If it fails halfway, an incomplete file is left on disk. `MaxBodyBytes` doesn't apply here.

## Read a stream of JSON lines

`Fetch` returns when the headers arrive, so you can process each value as the server sends it:

```go
type Event struct {
	Name string `json:"name"`
}

func watch(ctx context.Context, endpoint string, handle func(Event)) error {
	res, err := gofetch.Fetch(endpoint, gofetch.Init{Signal: ctx})
	if err != nil {
		return err
	}
	defer res.Close()

	if !res.OK {
		return fmt.Errorf("watch: unexpected status %d", res.Status)
	}

	decoder := json.NewDecoder(res.Body)
	for {
		var event Event
		if err := decoder.Decode(&event); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		handle(event)
	}
}
```

Don't set `Timeout` for long-lived streams, because it includes reading the body. Cancel them with `Signal`.

## Run requests in parallel

`Client` and `gofetch.Fetch` are safe for concurrent use:

```go
func fetchAll(ctx context.Context, urls []string) ([]string, error) {
	bodies := make([]string, len(urls))
	errs := make([]error, len(urls))

	var wg sync.WaitGroup
	for i, url := range urls {
		wg.Go(func() {
			res, err := gofetch.Fetch(url, gofetch.Init{Signal: ctx})
			if err != nil {
				errs[i] = err
				return
			}
			bodies[i], errs[i] = res.Text()
		})
	}
	wg.Wait()
	return bodies, errors.Join(errs...)
}
```

This starts one request per URL at the same time. For long lists, limit how many run at once.

## Test code that uses gofetch

Accept a `*gofetch.Client` in your code and point it to an `httptest.Server` in the tests:

```go
func TestGetUser(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/users/1" {
			t.Errorf("path = %q, want /users/1", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"id":1,"name":"Ada"}`)
	}))
	defer srv.Close()

	client := gofetch.New(gofetch.Config{BaseURL: srv.URL})
	user, err := getJSON[User](t.Context(), client, "/users/1")
	if err != nil {
		t.Fatal(err)
	}
	if user.Name != "Ada" {
		t.Errorf("Name = %q, want Ada", user.Name)
	}
}
```

To simulate network failures, use a custom `http.RoundTripper` that returns an error.
