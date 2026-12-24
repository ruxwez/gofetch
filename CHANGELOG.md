# Changelog

Versions follow [semantic versioning](https://semver.org). Before 1.0.0, a minor version may contain breaking changes.

## 0.1.0

### Added

- `Config.BaseURL`, to pass only paths to `Client.Fetch`.
- `Config.Headers`, default headers that are only sent to their own origin.
- `Config.Retries` and `Init.Retries`, to retry temporary failures with backoff and `Retry-After`.
- `Init.Timeout`, to limit a request.
- `Config.MaxBodyBytes`, `Init.MaxBodyBytes` and `ErrBodyTooLarge`, to limit how much of a response is loaded into memory.
- `Init.HeaderValues`, to send the same header on several lines or omit it.
- `FormData`, for `multipart/form-data` bodies with files.
- Documentation guides.

### Fixed

- A request body that implements `io.Closer` is closed when the request can't be sent, for example because the URL is invalid.
- A non-empty `*os.File` used as the body is sent with its `Content-Length` instead of chunked transfer encoding.

## 0.0.1

First version.
