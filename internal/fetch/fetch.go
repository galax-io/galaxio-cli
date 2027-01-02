// Package fetch reads one HTTP resource within a time and a size limit.
package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"time"
)

const (
	// ManifestTimeout bounds a manifest, the metadata of a release and its
	// checksums.
	ManifestTimeout = 2 * time.Minute
	// ArchiveTimeout bounds an archive of templates or of a release.
	ArchiveTimeout = 30 * time.Minute
	// MaxBytes is the longest response that is read.
	MaxBytes = 256 << 20
)

// Request is one GET. Timeout bounds the whole exchange, the body included.
type Request struct {
	URL     string
	Header  http.Header
	Timeout time.Duration
}

// StatusError reports an answer outside 2xx.
type StatusError struct {
	URL    string
	Status string
	Code   int
}

func (e StatusError) Error() string { return fmt.Sprintf("GET %s returned %s", e.URL, e.Status) }

// timeoutError reports a request that its own time limit ended. It keeps the
// error of the client, so that context.DeadlineExceeded is still found in it.
type timeoutError struct {
	url   string
	limit time.Duration
	err   error
}

func (e timeoutError) Error() string {
	return fmt.Sprintf("GET %s: no complete response within %s", e.url, e.limit)
}

func (e timeoutError) Unwrap() error { return e.err }

// Get returns the body of the request, whole or not at all. A nil client is
// http.DefaultClient. A user, a password and a secret of the query written in
// the address are sent and never named in an error.
func Get(ctx context.Context, client *http.Client, request Request) ([]byte, error) {
	return get(ctx, client, request, MaxBytes)
}

func get(ctx context.Context, client *http.Client, request Request, limit int64) ([]byte, error) {
	if client == nil {
		client = http.DefaultClient
	}
	limited, cancel := context.WithTimeout(ctx, request.Timeout)
	defer cancel()

	named := WithoutCredentials(request.URL)
	if named == hidden {
		return nil, fmt.Errorf("GET %s: not a valid address: %s", named, HowToWriteAnAddress)
	}
	req, err := http.NewRequestWithContext(limited, http.MethodGet, request.URL, nil)
	if err != nil {
		var failed *url.Error
		if errors.As(err, &failed) {
			failed.URL = WithoutCredentials(failed.URL)
		}
		return nil, err
	}
	maps.Copy(req.Header, request.Header)
	req.Header.Set("User-Agent", "galaxio-cli")
	hasUser := HasPassword(request.URL)
	request.URL = named

	resp, err := client.Do(req)
	if err != nil {
		var failed *url.Error
		if errors.As(err, &failed) {
			failed.URL = failedAddress(failed.URL, named, hasUser)
		}
		return nil, request.explain(ctx, limited, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, StatusError{URL: request.URL, Status: resp.Status, Code: resp.StatusCode}
	}
	tooLong := fmt.Errorf("GET %s: response is larger than %d MiB", request.URL, limit>>20)
	if resp.ContentLength > limit {
		return nil, tooLong
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, request.explain(ctx, limited, err)
	}
	if int64(len(body)) > limit {
		return nil, tooLong
	}

	return body, nil
}

// failedAddress is the address to name in an error of the client. The client
// spells the name of a user unescaped, which cannot be read back, so where the
// address asked for had one, it is named instead of the client's.
func failedAddress(clients, asked string, hasUser bool) string {
	if hasUser {
		return asked
	}
	return WithoutCredentials(clients)
}

// explain names the time limit when it is what ended the request, and leaves
// the error of a caller that gave up first as it is.
func (r Request) explain(caller context.Context, limited context.Context, err error) error {
	if caller.Err() == nil && errors.Is(limited.Err(), context.DeadlineExceeded) {
		return timeoutError{url: r.URL, limit: r.Timeout, err: err}
	}

	return err
}
