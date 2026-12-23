package gofetch

// Fetch sends a request to url using a package-level default Client. It
// accepts at most one Init; passing more is an error.
//
// There is no timeout by default: set Init.Timeout or Init.Signal to avoid
// waiting forever for a server that never answers.
//
// It returns the response for any HTTP status; 4xx and 5xx are not errors.
// The caller owns Response.Body and should close it, unless Text, Bytes or
// JSON already did.
func Fetch(url string, init ...Init) (*Response, error) {
	return defaultClient.Fetch(url, init...)
}

// defaultClient backs package-level Fetch. Its zero value uses http.DefaultClient.
var defaultClient Client
