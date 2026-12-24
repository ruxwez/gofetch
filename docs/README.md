# gofetch documentation

gofetch is a small Go library with an API similar to JavaScript's `fetch`, built on `net/http` and with no external dependencies.

New here? Start with [Getting started](getting-started.md).

## Guides

| Page | What it covers |
| --- | --- |
| [Getting started](getting-started.md) | Installation, first requests, differences from JavaScript's `fetch` |
| [Requests](requests.md) | Methods, headers, body types, file uploads, custom encoders |
| [Responses](responses.md) | Status, reading the body, closing it, size limits, redirects |
| [Clients](client.md) | Reusable clients, base URL, default headers, retries, custom `http.Client` |
| [Timeouts and cancellation](timeouts-and-cancellation.md) | `Timeout`, `Signal` and how they combine |
| [Errors](errors.md) | What counts as an error and how to tell errors apart |
| [Recipes](recipes.md) | Authentication, downloads, streaming, testing |

## Reference

- [API reference](api-reference.md): every exported type, function and method.
- `go doc github.com/ruxwez/gofetch`: the same information in your terminal.
- [Changelog](../CHANGELOG.md): what changed in each version.
