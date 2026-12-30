package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestWithoutCredentials(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		address  string
		expected string
	}{
		{name: "user and password", address: "http://ci:s3cret@host/p", expected: "http://host/p"},
		{name: "token as user", address: "https://t0ken@host/p", expected: "https://host/p"},
		{name: "at sign in password", address: "http://ci:p@ss@host/p", expected: "http://host/p"},
		{name: "hash starts password", address: "http://ci:#s3c@host/p", expected: "http://host/p"},
		{name: "slash in password", address: "http://ci:pa/ss@host/p", expected: "http://host/p"},
		{name: "query mark in password", address: "http://ci:pa?ss@host/p", expected: "http://host/p"},
		{name: "bracket in password", address: "http://ci:a]b/c@host/p", expected: "http://host/p"},
		{name: "at sign then hash", address: "http://ci:P@ssw0rd#1@host/p", expected: "http://host/p"},
		{name: "at sign then slash", address: "http://ci:p@ss/word@host/p", expected: "http://***@host/p"},
		{name: "at sign in the path", address: "http://ci:s3c@host/repo@main/p", expected: "http://***@main/p"},
		{name: "at sign then query mark", address: "http://ci:p@ss?word@host/p", expected: "http://host/p"},
		{name: "ipv6 with credentials", address: "http://ci:s3c@[::1]:80/p", expected: "http://[::1]:80/p"},
		{name: "upper case scheme", address: "HTTP://ci:s3cret@host/p", expected: "HTTP://host/p"},
		{name: "leading space", address: " http://ci:s3cret@host/p", expected: " http://host/p"},
		{name: "no credentials", address: "http://host/repo@main/p", expected: "http://host/repo@main/p"},
		{name: "port and at sign in path", address: "http://host:8080/repo@main", expected: "http://host:8080/repo@main"},
		{name: "ipv6 and at sign in path", address: "http://[::1]/repo@main", expected: "http://[::1]/repo@main"},
		{name: "ipv6 with port", address: "http://[::1]:80/repo@main", expected: "http://[::1]:80/repo@main"},
		{name: "not an http address", address: "git@host:org/repo", expected: "git@host:org/repo"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := WithoutCredentials(tt.address); got != tt.expected {
				t.Errorf("WithoutCredentials(%q) = %q, want %q", tt.address, got, tt.expected)
			}
		})
	}
}

func TestGetRefusesAnAddressWhosePasswordEndsItsHost(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		address string
		shown   string
	}{
		{name: "hash", address: "http://ci:#s3c@host/p", shown: "http://host/p"},
		{name: "slash", address: "http://ci:/s3c@host/p", shown: "http://host/p"},
		{name: "query mark", address: "http://ci:?s3c@host/p", shown: "http://host/p"},
		{name: "bracket", address: "http://ci:a]s3c/x@host/p", shown: "http://host/p"},
		{name: "at sign then hash", address: "http://ci:P@s3c#x@host/p", shown: "http://host/p"},
		{name: "at sign then query mark", address: "http://ci:p@s3c?x@host/p", shown: "http://host/p"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			requests := 0
			client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				requests++
				return nil, errors.New("no request is expected")
			})}

			_, err := Get(context.Background(), client, Request{URL: tt.address, Timeout: time.Minute})

			if requests != 0 {
				t.Errorf("%d requests were made", requests)
			}
			if err == nil || !strings.Contains(err.Error(), tt.shown+": not a valid address") || !strings.Contains(err.Error(), "%2F") {
				t.Fatalf("Get() error = %v, want %q refused with the way to write it", err, tt.shown)
			}
			if strings.Contains(err.Error(), "s3c") {
				t.Errorf("Get() error names the password: %v", err)
			}
		})
	}
}

func TestGetSendsAnEncodedAtSignAfterTheHostOfAnAddressWithAPassword(t *testing.T) {
	t.Parallel()
	var requested string
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		requested = req.URL.EscapedPath()
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	})}

	_, err := Get(context.Background(), client, Request{URL: "http://ci:s3c@host/repo%40main/p", Timeout: time.Minute})

	if err != nil || requested != "/repo%40main/p" {
		t.Errorf("Get() error = %v, requested %q", err, requested)
	}
}

func TestGetSendsAnAddressWithAnAtSignAfterItsHostAsWritten(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		address string
		path    string
		query   string
	}{
		{name: "in the path", address: "http://ci:s3c@host/repo@main/p", path: "/repo@main/p"},
		{name: "in the query", address: "http://ci:s3c@host/p?ref=a@b", path: "/p", query: "ref=a@b"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var host, path, query, user, password string
			client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				host, path, query = req.URL.Host, req.URL.Path, req.URL.RawQuery
				user, password, _ = req.BasicAuth()
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok"))}, nil
			})}

			_, err := Get(context.Background(), client, Request{URL: tt.address, Timeout: time.Minute})

			if err != nil {
				t.Fatalf("Get() error = %v", err)
			}
			if host != "host" || path != tt.path || query != tt.query || user != "ci" || password != "s3c" {
				t.Errorf("requested %q %q %q as %q:%q", host, path, query, user, password)
			}
		})
	}
}

func TestGetHidesTheCauseWhenAPasswordMayReachPastTheHost(t *testing.T) {
	t.Parallel()
	cause := errors.New("lookup s3c: no such host")
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, cause
	})}

	_, err := Get(context.Background(), client, Request{URL: "http://ci:p@s3c/x@host/p", Timeout: time.Minute})

	if !errors.Is(err, cause) {
		t.Fatalf("Get() error = %v, want the cause kept for errors.Is", err)
	}
	if !strings.Contains(err.Error(), "http://***@host/p") || !strings.Contains(err.Error(), "%40") {
		t.Errorf("Get() error = %v, want the address and the way to see the cause", err)
	}
	if strings.Contains(err.Error(), "s3c") {
		t.Errorf("Get() error names the password: %v", err)
	}
}

func TestMask(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		address  string
		expected string
	}{
		{name: "user and password", address: "http://ci:s3cret@host/p", expected: "http://***@host/p"},
		{name: "token as user", address: "https://t0ken@host/p", expected: "https://***@host/p"},
		{name: "slash in password", address: "http://ci:pa/ss@host/p", expected: "http://***@host/p"},
		{name: "at sign in the path", address: "http://ci:s3c@host/repo@main/p", expected: "http://***@main/p"},
		{name: "no credentials", address: "http://host:8080/repo@main/p", expected: "http://host:8080/repo@main/p"},
		{name: "mistyped scheme", address: "htps://ci:s3cret@host/p", expected: "htps://***@host/p"},
		{name: "another scheme", address: "ftp://ci:s3cret@host/p", expected: "ftp://***@host/p"},
		{name: "scp address", address: "git@host:org/repo", expected: "git@host:org/repo"},
		{name: "a name in brackets", address: "http://[ci:s3c]/ret@host/r", expected: "http://***@host/r"},
		{name: "a bracket left open", address: "http://[ci:s3c/ret@host/r", expected: "http://***@host/r"},
		{name: "IPv6 host", address: "http://[::1]/org/a@b", expected: "http://[::1]/org/a@b"},
		{name: "IPv6 host with a zone and a port", address: "http://[fe80::1%25en0]:8/a@b", expected: "http://[fe80::1%25en0]:8/a@b"},
		{name: "file address", address: "file:///home/u@corp/templates", expected: "file:///home/u@corp/templates"},
		{name: "github source", address: "github:owner/repo#main", expected: "github:owner/repo#main"},
		{name: "local source", address: "local:/templates", expected: "local:/templates"},
		{name: "empty", address: "", expected: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := Mask(tt.address); got != tt.expected {
				t.Errorf("Mask(%q) = %q, want %q", tt.address, got, tt.expected)
			}
		})
	}
}

func TestRedactRemovesCredentialsAMessageQuotes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		userinfo string
	}{
		{name: "double quote", userinfo: `ci:s3c"ret`},
		{name: "backslash", userinfo: `ci:s3c\ret`},
		{name: "tab", userinfo: "ci:s3c\tret"},
		{name: "token starting with a backslash", userinfo: `\s3cret`},
		{name: "token starting with a double quote", userinfo: `"s3cret`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			address := "http://" + tt.userinfo + "@host/p"

			got := Redact(fmt.Sprintf("unknown command %q", address), address)

			if expected := `unknown command "http://host/p"`; got != expected {
				t.Errorf("Redact() = %s, want %s", got, expected)
			}
		})
	}
}

func TestHoldsPassword(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		text     string
		expected bool
	}{
		{name: "address", text: "http://ci:s3cret@host", expected: true},
		{name: "behind a flag", text: "-ohttp://ci:s3cret@host", expected: true},
		{name: "second address", text: "http://a/b,http://ci:s3cret@host", expected: true},
		{name: "percent-encoded", text: "http%3a%2f%2fci:s3cret%40host", expected: true},
		{name: "beside a stray percent sign", text: "http%3A%2F%2Fci:s3c%et@host", expected: true},
		{name: "address without a password", text: "http://host/p", expected: false},
		{name: "scp address", text: "git@host:org/repo", expected: false},
		{name: "email", text: "user@example.org", expected: false},
		{name: "github source with a tag", text: "github:owner/repo#pkg@1.0", expected: false},
		{name: "no scheme", text: "ci:s3cret@host/p", expected: true},
		{name: "one slash", text: "https:/ci:s3cret@host", expected: true},
		{name: "no slash", text: "http:ci:s3cret@host", expected: true},
		{name: "no scheme behind local", text: "local:ci:s3cret@host", expected: true},
		{name: "embedded in github", text: "github:o/r/http://ci:s3cret@host", expected: true},
		{name: "junk after an IPv6 address", text: "http://[::1]s3cret/x/@host", expected: true},
		{name: "at sign in the path", text: "https://host:8080/a:b@c", expected: false},
		{name: "local directory with a version", text: "local:templates@v2", expected: false},
		{name: "windows path with a domain user", text: `C:\Users\name@corp\project`, expected: false},
		{name: "windows path with slashes", text: "C:/Users/name@corp", expected: false},
		{name: "flag glued to one with a mistyped address", text: "-ohttp:/ci:s3cret@host", expected: true},
		{name: "flag taken for a value", text: "--registry=ci:s3cret@host", expected: true},
		{name: "flag with a path", text: "--destination=./out", expected: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := HoldsPassword(tt.text); got != tt.expected {
				t.Errorf("HoldsPassword(%q) = %v, want %v", tt.text, got, tt.expected)
			}
		})
	}
}

func TestAccepts(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		address  string
		expected bool
	}{
		{name: "no password", address: "local:/templates", expected: true},
		{name: "http with a password", address: "http://ci:s3cret@host/p", expected: true},
		{name: "https with a token", address: "https://t0ken@host/p", expected: true},
		{name: "percent-encoded at sign in the password", address: "http://ci:p%40ss@host/p", expected: true},
		{name: "unescaped slash, refused later with advice", address: "http://ci:pa/ss@host/p", expected: true},
		{name: "another scheme", address: "ftp://ci:s3cret@host/p", expected: false},
		{name: "no scheme", address: "ci:s3cret@host/p", expected: false},
		{name: "second address", address: "http://a/b,http://ci:s3cret@host", expected: false},
		{name: "second address after credentials", address: "http://u:p@a/b?n=http://ci:s3cret@host", expected: false},
		{name: "percent-encoded address", address: "http%3A%2F%2Fci:s3cret@host", expected: false},
		{name: "percent-encoded host separator", address: "http://ci:s3cret%40host", expected: false},
		{name: "embedded in github", address: "github:o/r/http://ci:s3cret@host", expected: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := Accepts(tt.address); got != tt.expected {
				t.Errorf("Accepts(%q) = %v, want %v", tt.address, got, tt.expected)
			}
		})
	}
}

func TestAnAddressThatCannotBeMaskedIsNotShown(t *testing.T) {
	t.Parallel()
	for _, address := range []string{
		"ci:s3cret@host",
		"http:/ci:s3cret@host",
		"http%3A%2F%2Fci:s3cret@host",
		"http://a/b,http://ci:s3cret@host",
	} {
		for _, shown := range []string{Mask(address), WithoutCredentials(address)} {
			if shown != "(address with a password)" {
				t.Errorf("%q is shown as %q", address, shown)
			}
		}
	}
}
