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
		{name: "hash starts password", address: "http://ci:#s3c@host/p", expected: hidden},
		{name: "slash in password", address: "http://ci:pa/ss@host/p", expected: hidden},
		{name: "query mark in password", address: "http://ci:pa?ss@host/p", expected: hidden},
		{name: "bracket in password", address: "http://ci:a]b/c@host/p", expected: hidden},
		{name: "at sign then hash", address: "http://ci:P@ssw0rd#1@host/p", expected: hidden},
		{name: "at sign then slash", address: "http://ci:p@ss/word@host/p", expected: hidden},
		{name: "at sign in the path", address: "http://ci:s3c@host/repo@main/p", expected: hidden},
		{name: "at sign then query mark", address: "http://ci:p@ss?word@host/p", expected: hidden},
		{name: "ipv6 with credentials", address: "http://ci:s3c@[::1]:80/p", expected: "http://[::1]:80/p"},
		{name: "upper case scheme", address: "HTTP://ci:s3cret@host/p", expected: hidden},
		{name: "leading space", address: " http://ci:s3cret@host/p", expected: hidden},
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
		{name: "hash", address: "http://ci:#s3c@host/p", shown: hidden},
		{name: "slash", address: "http://ci:/s3c@host/p", shown: hidden},
		{name: "query mark", address: "http://ci:?s3c@host/p", shown: hidden},
		{name: "bracket", address: "http://ci:a]s3c/x@host/p", shown: hidden},
		{name: "at sign then hash", address: "http://ci:P@s3c#x@host/p", shown: hidden},
		{name: "at sign then query mark", address: "http://ci:p@s3c?x@host/p", shown: hidden},
		{name: "at sign then slash", address: "http://ci:p@s3c/x@host/p", shown: hidden},
		{name: "at sign in the path", address: "http://ci:s3c@host/repo@main/p", shown: hidden},
		{name: "at sign in the query", address: "http://ci:s3c@host/p?ref=a@b", shown: hidden},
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

func TestGetNamesNoUserOfAnAddressInTheErrorOfTheClient(t *testing.T) {
	t.Parallel()
	cause := errors.New("connection refused")
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, cause
	})}

	_, err := Get(context.Background(), client, Request{URL: "http://t0k%2Fen:s3cret@host/p", Timeout: time.Minute})

	if !errors.Is(err, cause) || !strings.Contains(err.Error(), `"http://host/p"`) {
		t.Fatalf("Get() error = %v, want the cause and the address without its credentials", err)
	}
	if strings.Contains(err.Error(), "t0k") || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("Get() error names the user or password: %v", err)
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
		{name: "slash in password", address: "http://ci:pa/ss@host/p", expected: hidden},
		{name: "a second at sign that moves the host", address: "http://a@127.0.0.1:8765/x@galaxio.invalid/pack.yaml", expected: hidden},
		{name: "at sign in the path", address: "http://ci:s3c@host/repo@main/p", expected: hidden},
		{name: "no credentials", address: "http://host:8080/repo@main/p", expected: "http://host:8080/repo@main/p"},
		{name: "mistyped scheme", address: "htps://ci:s3cret@host/p", expected: hidden},
		{name: "another scheme", address: "ftp://ci:s3cret@host/p", expected: hidden},
		{name: "scp address", address: "git@host:org/repo", expected: "git@host:org/repo"},
		{name: "a name in brackets", address: "http://[ci:s3c]/ret@host/r", expected: hidden},
		{name: "a bracket left open", address: "http://[ci:s3c/ret@host/r", expected: hidden},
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
		{name: "token in front of a github owner", text: "github:s3cretToken@owner/repo", expected: true},
		{name: "password after a slash in github", text: "github:/owner/ci:s3cret@host", expected: true},
		{name: "ref written after an at sign in github", text: "github:owner/repo@main", expected: false},
		{name: "github source with a colon and a tagged ref", text: "github:owner/repo/v1:2#pkg", expected: false},
		{name: "password after a name that starts with a dash", text: "--registry=-:s3cret@host", expected: true},
		{name: "windows long path", text: `\\?\C:\Users\name@corp\api.yaml`, expected: false},
		{name: "windows share with a domain user", text: `\\server\share\dir:1\name@corp`, expected: false},
		{name: "password after a tilde", text: "~ci:s3cret@host", expected: true},
		{name: "path in another home", text: `~alice\repo\v1:2@main`, expected: false},
		{name: "password after two backslashes", text: `\\ci:s3cret@host\share`, expected: true},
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
		{name: "encoded slash in a token", text: "https://tok%2Fen@host", expected: true},
		{name: "encoded slash in a token behind github", text: "github:o/r/https://tok%2Fen@host", expected: true},
		{name: "no scheme, slash in password", text: "ci:ab/s3cret@host", expected: true},
		{name: "no scheme, space in password", text: "ci:s3c ret@host", expected: true},
		{name: "no scheme, slash first in password", text: "ci:/s3cret@host", expected: true},
		{name: "equals in a password glued to dashes", text: "--ci:s3c=ret@host", expected: true},
		{name: "at sign in the query after a port", text: "http://127.0.0.1:1?ref=a@b", expected: false},
		{name: "flag with a local directory tag", text: "--registry=local:x@v2", expected: false},
		{name: "flag with a windows path", text: "--destination=C:/Users/name@corp", expected: false},
		{name: "windows path behind local", text: "local:C:/Users/name@corp", expected: false},
		{name: "scheme without its colon", text: "http//ci:s3cret@host", expected: true},
		{name: "semicolon for the colon", text: "https;//ci:s3cret@host", expected: true},
		{name: "one slash too many", text: "https:///ci:s3cret@host", expected: true},
		{name: "query mark before the name", text: "http://?ci:s3cret@host", expected: true},
		{name: "empty password without a scheme", text: "token:@host", expected: true},
		{name: "leading space", text: " ci:s3cret@host", expected: true},
		{name: "second value of a list", text: "stats, ci:s3cret@host", expected: true},
		{name: "second address after a comma", text: "http://a.invalid/b,ci:s3cret@host", expected: true},
		{name: "backslash behind github", text: `github:\ci:s3cret@host/r`, expected: true},
		{name: "encoded scheme and slash in a token", text: "github:o/r/http%3A%2F%2Ftok%2Fen@host", expected: true},
		{name: "directory with a colon and an at sign", text: "local:/dir:1/repo@main", expected: false},
		{name: "short flag, equals and a windows path", text: "-o=C:/Users/name@corp", expected: false},
		{name: "relative path", text: "./a:b@c", expected: false},
		{name: "path below home", text: "~/a:b@c", expected: false},
		{name: "file address", text: "file:///home/u@corp/templates", expected: false},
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

// TestNoSpecialCharacterShowsAPassword puts every ASCII character, raw and
// percent-encoded, beside a password in each shape of address. A raw "/", "?"
// or "#" in a name or in a token alone is left out: such an address names a
// host, and nothing tells it apart from one that was meant to.
func TestNoSpecialCharacterShowsAPassword(t *testing.T) {
	t.Parallel()
	const secret = "Zq9xS3cret"
	characters := []string{"\t", "\n", "é", "%C3%A9", "%", "%%", "%2", "%252F", "%00", "%0A", "://", "@@", "%3A%2F%2F", "[", "]"}
	for code := rune(' '); code <= '~'; code++ {
		characters = append(characters, string(code), fmt.Sprintf("%%%02X", code), fmt.Sprintf("%%%02x", code))
	}
	forms := []struct {
		name        string
		form        string
		isNamedHost bool
	}{
		{name: "token", form: "http://" + secret + "{c}x@host", isNamedHost: true},
		{name: "end of a token", form: "http://x{c}" + secret + "@host", isNamedHost: true},
		{name: "user", form: "http://" + secret + "{c}x:pw@host", isNamedHost: true},
		{name: "password", form: "http://ci:" + secret + "{c}x@host"},
		{name: "end of a password", form: "http://ci:x{c}" + secret + "@host"},
		{name: "beside a path", form: "https://ci:" + secret + "@host/a{c}b"},
		{name: "no scheme", form: "ci:x{c}" + secret + "@host"},
		{name: "empty password", form: secret + "{c}x:@host"},
		{name: "scheme without its colon", form: "http//ci:x{c}" + secret + "@host"},
		{name: "one slash too many", form: "https:///ci:x{c}" + secret + "@host"},
		{name: "after a comma", form: "http://host/a,ci:x{c}" + secret + "@host"},
		{name: "one slash", form: "http:/ci:x{c}" + secret + "@host"},
		{name: "behind github", form: "github:o/r/http://ci:" + secret + "{c}x@host"},
		{name: "behind local", form: "local:http://ci:x{c}" + secret + "@host"},
		{name: "glued to a flag", form: "-rhttp://ci:x{c}" + secret + "@host"},
		{name: "after the equals of a flag", form: "--registry=ci:x{c}" + secret + "@host"},
	}
	refused := func(*http.Request) (*http.Response, error) { return nil, errors.New("connection refused") }
	missing := func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusNotFound, Status: "404 Not Found", Body: http.NoBody}, nil
	}

	for _, tt := range forms {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			for _, character := range characters {
				if tt.isNamedHost && (character == "/" || character == "?" || character == "#") {
					continue
				}
				address := strings.ReplaceAll(tt.form, "{c}", character)
				if !HoldsPassword(address) {
					t.Errorf("HoldsPassword(%q) = false", address)
				}
				shown := []string{Mask(address), WithoutCredentials(address)}
				answers := []roundTripFunc{refused, missing}
				if !Accepts(address) {
					answers = nil
				}
				for _, answer := range answers {
					_, err := Get(context.Background(), &http.Client{Transport: answer}, Request{URL: address, Timeout: time.Minute})
					if err == nil {
						t.Errorf("Get(%q) succeeded", address)
						continue
					}
					shown = append(shown, err.Error())
				}
				for _, text := range shown {
					if strings.Contains(text, secret[:6]) {
						t.Errorf("%q shows the password: %s", address, text)
					}
				}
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
		{name: "unescaped slash", address: "http://ci:pa/ss@host/p", expected: false},
		{name: "at sign after the host", address: "http://ci:s3c@host/repo@main/p", expected: false},
		{name: "encoded at sign after the host", address: "http://ci:s3c@host/repo%40main/p", expected: true},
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
