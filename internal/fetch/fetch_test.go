package fetch

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func answering(status int, length int64, body io.Reader) *http.Client {
	return &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode:    status,
			Status:        "404 Not Found",
			Header:        http.Header{},
			Body:          io.NopCloser(body),
			ContentLength: length,
			Request:       req,
		}, nil
	})}
}

// silentReader blocks until its request is given up, or for an hour.
type silentReader struct{ ctx context.Context }

func (r silentReader) Read([]byte) (int, error) {
	select {
	case <-r.ctx.Done():
		return 0, r.ctx.Err()
	case <-time.After(time.Hour):
		return 0, errors.New("silent server gave up after an hour")
	}
}

type unreadable struct{ t *testing.T }

func (r unreadable) Read([]byte) (int, error) {
	r.t.Error("the body was read")

	return 0, io.EOF
}

func TestGetKeepsTheSizeLimit(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		declared int64
		tooLong  bool
	}{
		{name: "at the limit", body: "1234", declared: 4},
		{name: "one byte more", body: "12345", declared: 5, tooLong: true},
		{name: "one byte more without a declared length", body: "12345", declared: -1, tooLong: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := answering(http.StatusOK, test.declared, strings.NewReader(test.body))

			body, err := get(context.Background(), client, Request{URL: "https://example.com/a", Timeout: time.Minute}, 4)

			if !test.tooLong {
				if err != nil || string(body) != test.body {
					t.Fatalf("get() = %q, %v, want %q", body, err, test.body)
				}
				return
			}
			if err == nil || body != nil || !strings.Contains(err.Error(), "GET https://example.com/a: response is larger than") {
				t.Fatalf("get() = %q, %v, want a refusal of the size", body, err)
			}
		})
	}

	t.Run("a declared length over the limit is refused unread", func(t *testing.T) {
		client := answering(http.StatusOK, MaxBytes+1, unreadable{t})

		_, err := Get(context.Background(), client, Request{URL: "https://example.com/a", Timeout: time.Minute})

		if want := "GET https://example.com/a: response is larger than 256 MiB"; err == nil || err.Error() != want {
			t.Fatalf("Get() error = %v, want %q", err, want)
		}
	})
}

func TestGetKeepsTheTimeLimit(t *testing.T) {
	silentHeaders := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		_, err := silentReader{req.Context()}.Read(nil)

		return nil, err
	})
	silentBody := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(silentReader{req.Context()}), ContentLength: -1, Request: req}, nil
	})

	for name, transport := range map[string]http.RoundTripper{"no answer": silentHeaders, "no body": silentBody} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()

				_, err := Get(context.Background(), &http.Client{Transport: transport}, Request{URL: "https://example.com/a", Timeout: ManifestTimeout})

				want := "GET https://example.com/a: no complete response within 2m0s"
				if err == nil || err.Error() != want || !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != ManifestTimeout {
					t.Fatalf("Get() error = %v after %s, want %q after %s", err, time.Since(start), want, ManifestTimeout)
				}
			})
		})
	}

	t.Run("the caller gives up first", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			time.AfterFunc(time.Second, cancel)

			_, err := Get(ctx, &http.Client{Transport: silentHeaders}, Request{URL: "https://example.com/a", Timeout: ManifestTimeout})

			if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "within") {
				t.Fatalf("Get() error = %v, want the cancellation", err)
			}
		})
	})
}

func TestGetReportsAStatusAndSendsTheHeaders(t *testing.T) {
	var sent http.Header
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		sent = req.Header
		return &http.Response{StatusCode: http.StatusNotFound, Status: "404 Not Found", Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
	})}

	_, err := Get(context.Background(), client, Request{URL: "https://example.com/a", Header: http.Header{"Accept": {"text/plain"}}, Timeout: time.Minute})

	var status StatusError
	if !errors.As(err, &status) || status.Code != http.StatusNotFound || err.Error() != "GET https://example.com/a returned 404 Not Found" {
		t.Fatalf("Get() error = %#v", err)
	}
	if sent.Get("User-Agent") != "galaxio-cli" || sent.Get("Accept") != "text/plain" {
		t.Errorf("headers = %v", sent)
	}
}

func TestGetWithoutAClientRefusesAnAddressThatIsNotOne(t *testing.T) {
	_, err := Get(context.Background(), nil, Request{URL: "https://exa mple.com", Timeout: time.Minute})

	if err == nil || !strings.Contains(err.Error(), "invalid character") {
		t.Errorf("Get() error = %v", err)
	}
}

func TestGetKeepsTheCredentialsOffARedirectToAFullAddress(t *testing.T) {
	var server *httptest.Server
	var redirected string
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/first" {
			http.Redirect(w, r, server.URL+"/second", http.StatusFound)
			return
		}
		redirected = r.Header.Get("Authorization")
	}))
	t.Cleanup(server.Close)
	address := strings.Replace(server.URL, "http://", "http://t0ken:s3cret@", 1) + "/first"

	if _, err := Get(context.Background(), nil, Request{URL: address, Timeout: time.Minute}); err != nil {
		t.Fatalf("Get() error = %v", err)
	}

	if redirected != "" {
		t.Errorf("the redirected request carries %q", redirected)
	}
}

func TestGetSendsTheCredentialsOfAnAddressAndNeverNamesThem(t *testing.T) {
	notFound := func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusNotFound, Status: "404 Not Found", Body: io.NopCloser(strings.NewReader(""))}, nil
	}
	unreachable := func(*http.Request) (*http.Response, error) { return nil, errors.New("connection refused") }

	for name, answer := range map[string]roundTripFunc{"an answer outside 2xx": notFound, "no answer": unreachable} {
		t.Run(name, func(t *testing.T) {
			var user, password string
			client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				user, password, _ = req.BasicAuth()
				return answer(req)
			})}

			_, err := Get(context.Background(), client, Request{URL: "https://t0ken:s3cret@example.com/pack.yaml", Timeout: time.Minute})

			if user != "t0ken" || password != "s3cret" {
				t.Errorf("basic auth = %q, %q", user, password)
			}
			if err == nil || !strings.Contains(err.Error(), "example.com/pack.yaml") {
				t.Fatalf("Get() error = %v, want the address in it", err)
			}
			if strings.Contains(err.Error(), "t0ken") || strings.Contains(err.Error(), "s3cret") {
				t.Errorf("Get() error names the credentials: %v", err)
			}
		})
	}
}
