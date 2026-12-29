package fetch

import (
	"context"
	"errors"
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
		{name: "at sign then slash", address: "http://ci:p@ss/word@host/p", expected: "http://host/p"},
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

func TestRedactFindsTheCredentialsInAMessageThatRewritesThePath(t *testing.T) {
	t.Parallel()

	got := Redact("HTTP:/ci:s3c@host/repo@main/p not found", "HTTP://ci:s3c@host//repo@main")

	if got != "HTTP:/host/repo@main/p not found" {
		t.Errorf("Redact() = %q", got)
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
		{name: "at sign then slash", address: "http://ci:p@s3c/x@host/p", shown: "http://host/p"},
		{name: "raw at sign after the host", address: "http://ci:s3c@host/repo@main/p", shown: "http://main/p"},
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
			if err == nil || !strings.Contains(err.Error(), tt.shown+": not a valid address") || !strings.Contains(err.Error(), "%40") {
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
