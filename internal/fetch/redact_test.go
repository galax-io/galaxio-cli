package fetch

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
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
		{name: "upper case scheme", address: "HTTP://ci:s3cret@host/p", expected: "HTTP://host/p"},
		{name: "leading space", address: " http://ci:s3cret@host/p", expected: hidden},
		{name: "no credentials", address: "http://host/repo@main/p", expected: "http://host/repo@main/p"},
		{name: "port and at sign in path", address: "http://host:8080/repo@main", expected: "http://host:8080/repo@main"},
		{name: "ipv6 and at sign in path", address: "http://[::1]/repo@main", expected: "http://[::1]/repo@main"},
		{name: "ipv6 with port", address: "http://[::1]:80/repo@main", expected: "http://[::1]:80/repo@main"},
		{name: "not an http address", address: "git@host:org/repo", expected: hidden},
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
		{name: "scp address", address: "git@host:org/repo", expected: hidden},
		{name: "a password that starts with a slash", address: "http://ci:/s3c@host/r", expected: hidden},
		{name: "a second address", address: "http://a/b,http://ci:s3cret@host", expected: hidden},
		{name: "a bracket left open", address: "http://[ci:s3c/ret@host/r", expected: hidden},
		{name: "IPv6 host", address: "http://[::1]/org/a@b", expected: "http://[::1]/org/a@b"},
		{name: "IPv6 host with a zone and a port", address: "http://[fe80::1%25en0]:8/a@b", expected: "http://[fe80::1%25en0]:8/a@b"},
		{name: "file address", address: "file:///home/u@corp/templates", expected: hidden},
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
		name    string
		address string
		shown   string
	}{
		{name: "name and password", address: "http://ci:s3cret@host/p", shown: "http://host/p"},
		{name: "double quote", address: `http://ci:s3c"ret@host/p`, shown: hidden},
		{name: "backslash", address: `http://ci:s3c\ret@host/p`, shown: hidden},
		{name: "tab", address: "http://ci:s3c\tret@host/p", shown: hidden},
		{name: "no address", address: `ci:s3c"ret@host`, shown: hidden},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			message := fmt.Sprintf("unknown command %q and %s", tt.address, tt.address)

			got := Redact(message, tt.address)

			if expected := fmt.Sprintf(`unknown command "%s" and %s`, tt.shown, tt.shown); got != expected {
				t.Errorf("Redact() = %s, want %s", got, expected)
			}
		})
	}
}

func TestIsShown(t *testing.T) {
	t.Parallel()
	directory := filepath.Join(t.TempDir(), "team@corp")
	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		value    string
		expected bool
	}{
		{name: "empty", value: "", expected: true},
		{name: "a value without an at sign", value: "ci:s3cret", expected: true},
		{name: "address with a password", value: "http://ci:s3cret@host/p", expected: true},
		{name: "address with a token", value: "https://t0ken@host/p", expected: true},
		{name: "upper case scheme", value: "HTTP://ci:s3cret@host/p", expected: true},
		{name: "percent-encoded at sign in the password", value: "http://ci:p%40ss@host/p", expected: true},
		{name: "percent-encoded at sign after the host", value: "http://ci:s3c@host/repo%40main/p", expected: true},
		{name: "at sign in the path", value: "http://host:8080/repo@main/p", expected: true},
		{name: "IPv6 host and at sign in the path", value: "http://[::1]/repo@main", expected: true},
		{name: "github source with a tagged ref", value: "github:owner/repo#pkg@1.0", expected: true},
		{name: "github source with an at sign in a directory", value: "github:owner/repo/dir@v2", expected: true},
		{name: "directory that exists", value: directory, expected: true},
		{name: "local directory that exists", value: "local:" + directory, expected: true},
		{name: "directory that does not exist", value: directory + "-missing", expected: false},
		{name: "email", value: "user@example.org", expected: false},
		{name: "scp address", value: "git@host:org/repo", expected: false},
		{name: "another scheme", value: "ftp://ci:s3cret@host/p", expected: false},
		{name: "mistyped scheme", value: "htps://ci:s3cret@host/p", expected: false},
		{name: "no scheme", value: "ci:s3cret@host/p", expected: false},
		{name: "one slash", value: "http:/ci:s3cret@host", expected: false},
		{name: "no slash", value: "http:ci:s3cret@host", expected: false},
		{name: "one slash too many", value: "https:///ci:s3cret@host", expected: false},
		{name: "leading space", value: " http://ci:s3cret@host/p", expected: false},
		{name: "percent-encoded address", value: "http%3A%2F%2Fci:s3cret@host", expected: false},
		{name: "percent-encoded host separator", value: "http://ci:s3cret%40host", expected: false},
		{name: "unescaped slash in a password", value: "http://ci:pa/ss@host/p", expected: false},
		{name: "password that starts with a slash", value: "http://ci:/s3cret@host/p", expected: false},
		{name: "at sign after the host of an address with a name", value: "http://ci:s3c@host/repo@main/p", expected: false},
		{name: "second address", value: "http://a/b,http://ci:s3cret@host", expected: false},
		{name: "token in front of a github owner", value: "github:s3cretToken@owner/repo", expected: false},
		{name: "ref written after an at sign in github", value: "github:owner/repo@main", expected: false},
		{name: "password after a slash in github", value: "github:/owner/ci:s3cret@host", expected: false},
		{name: "address behind github", value: "github:o/r/http://ci:s3cret@host", expected: false},
		{name: "address behind local", value: "local:http://ci:s3cret@host", expected: false},
		{name: "encoded at sign behind an empty port", value: "http://ci:/s3cret%40host/r", expected: false},
		{name: "encoded at sign in a second address", value: "http://a/b,http://ci:s3cret%40host", expected: false},
		{name: "encoded colon behind github", value: "github:o/r#http%3A%2F%2Fci%3As3cret@host", expected: false},
		{name: "encoded dash in a github owner", value: "github:my%2Dorg/repo#pkg@1.0", expected: true},
		{name: "port and a path", value: "http://ci:2024/s3cret@host", expected: true},
		{name: "a comma in a path", value: "http://host/a,ci:s3cret@other", expected: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := IsShown(tt.value); got != tt.expected {
				t.Errorf("IsShown(%q) = %v, want %v", tt.value, got, tt.expected)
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
				shown := []string{Mask(address), WithoutCredentials(address)}
				answers := []roundTripFunc{refused, missing}
				if !IsShown(address) {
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

func TestAnAddressThatCannotBeMaskedIsNotShown(t *testing.T) {
	t.Parallel()
	for _, address := range []string{
		"ci:s3cret@host",
		"http:/ci:s3cret@host",
		"http%3A%2F%2Fci:s3cret@host",
		"http://a/b,http://ci:s3cret@host",
	} {
		for _, shown := range []string{Mask(address), WithoutCredentials(address)} {
			if shown != "(not shown)" {
				t.Errorf("%q is shown as %q", address, shown)
			}
		}
	}
}

func TestADocumentInUTF16MayHoldAPassword(t *testing.T) {
	t.Parallel()

	if !MayHoldPassword([]byte{0xff, 0xfe, 'a', 0, ':', 0}) {
		t.Error("MayHoldPassword() = false, want a document whose bytes cannot be searched taken for one that may")
	}
}

func TestASecretValueOfAQueryIsNotShown(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		address  string
		expected string
		masked   string
	}{
		{name: "token", address: "http://host/r.yaml?token=s3c", expected: "http://host/r.yaml?token=[FILTERED]"},
		{name: "between others", address: "https://host/r?ref=main&access_token=s3c&x=1", expected: "https://host/r?ref=main&access_token=[FILTERED]&x=1"},
		{name: "two secrets", address: "http://host/r?api_key=s3c&client_secret=s3c", expected: "http://host/r?api_key=[FILTERED]&client_secret=[FILTERED]"},
		{name: "before a fragment", address: "http://host/r?token=s3c#main", expected: "http://host/r?token=[FILTERED]#main"},
		{name: "sig of a signed link", address: "http://host/r?sv=2024&sig=s3c%3D", expected: "http://host/r?sv=2024&sig=[FILTERED]"},
		{name: "signature", address: "http://host/r?Signature=s3c", expected: "http://host/r?Signature=[FILTERED]"},
		{name: "signature of a signed link", address: "http://host/r?X-Amz-Signature=s3c", expected: "http://host/r?X-Amz-Signature=[FILTERED]"},
		{name: "key", address: "http://host/r?KEY=s3c", expected: "http://host/r?KEY=[FILTERED]"},
		{name: "auth", address: "http://host/r?auth=s3c", expected: "http://host/r?auth=[FILTERED]"},
		{name: "credential of a signed link", address: "http://host/r?X-Amz-Credential=s3c", expected: "http://host/r?X-Amz-Credential=[FILTERED]"},
		{name: "short password", address: "http://host/r?pwd=s3c&passwd=s3c", expected: "http://host/r?pwd=[FILTERED]&passwd=[FILTERED]"},
		{name: "value with an equals sign", address: "http://host/r?token=s3c==", expected: "http://host/r?token=[FILTERED]"},
		{name: "does not parse", address: "http://host:x/r?token=s3c", expected: "http://host:x/r?token=[FILTERED]"},
		{name: "a directory after the query", address: "http://host/p?token=s3c/dir/galaxio-template.yaml", expected: "http://host/p?token=[FILTERED]"},
		{
			name:     "user and token",
			address:  "http://ci:pw@host/r?token=s3c",
			expected: "http://host/r?token=[FILTERED]",
			masked:   "http://***@host/r?token=[FILTERED]",
		},
		{name: "names that end as a secret", address: "http://host/r?basic_auth=s3c&db_pwd=s3c&user_passwd=s3c", expected: "http://host/r?basic_auth=[FILTERED]&db_pwd=[FILTERED]&user_passwd=[FILTERED]"},
		{name: "space in the fragment", address: "http://host/r?token=s3c#my branch", expected: "http://host/r?token=[FILTERED]#my branch"},
		{name: "bad escape in the fragment", address: "http://host/r?ref=main#100%", expected: "http://host/r?ref=main#100%"},
		{name: "a query after the fragment", address: "http://host/r#main?token=s3c", expected: "http://host/r#main?token=[FILTERED]"},
		{name: "no query", address: "http://host/token=a/r.yaml", expected: "http://host/token=a/r.yaml"},
		{name: "no secret name", address: "http://host/r?ref=main&page=1", expected: "http://host/r?ref=main&page=1"},
		{name: "no value to hide", address: "http://host/r?sig&ref=", expected: "http://host/r?sig&ref="},
		{name: "fragment only", address: "http://host/r#token=a", expected: "http://host/r#token=a"},
		{name: "ampersand in the path", address: "http://host/a&token=a/r", expected: "http://host/a&token=a/r"},
		{name: "github source", address: "github:owner/repo#main", expected: "github:owner/repo#main"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			masked := cmp.Or(tt.masked, tt.expected)

			if got := WithoutCredentials(tt.address); got != tt.expected {
				t.Errorf("WithoutCredentials(%q) = %q, want %q", tt.address, got, tt.expected)
			}
			if got := Mask(tt.address); got != masked {
				t.Errorf("Mask(%q) = %q, want %q", tt.address, got, masked)
			}
		})
	}
}

func TestHasPassword(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		value    string
		expected bool
	}{
		{name: "user and password", value: "http://ci:s3c@host/r", expected: true},
		{name: "a password that ends the host", value: "http://ci:s3c/ret@host/r", expected: true},
		{name: "a secret in the query only", value: "http://host/r?token=s3c", expected: false},
		{name: "plain", value: "http://host/r", expected: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := HasPassword(tt.value); got != tt.expected {
				t.Errorf("HasPassword(%q) = %t, want %t", tt.value, got, tt.expected)
			}
		})
	}
}

func TestRedactRemovesASecretOfAQueryAMessageQuotes(t *testing.T) {
	t.Parallel()
	address := `http://host/r?token=a"s3c`

	got := Redact(fmt.Sprintf("open %s: %q is no address", address, address), address)

	if strings.Contains(got, "s3c") || !strings.Contains(got, "token=[FILTERED]") {
		t.Errorf("message %q; want the secret masked", got)
	}
}

func TestRedactRemovesASecretOfAnAddressReadAsAPath(t *testing.T) {
	t.Parallel()
	address := " http://host/r?token=s3c"

	got := Redact("open "+filepath.Join(address, "r.yaml")+": no such file", address)

	if strings.Contains(got, "s3c") || !strings.Contains(got, "token=[FILTERED]") {
		t.Errorf("message %q; want the secret masked", got)
	}
}

func TestRedactRemovesASecretOfALocalPathNamedWithoutItsPrefix(t *testing.T) {
	t.Parallel()
	const address = "http://host/r?token=s3c"

	got := Redact("open "+filepath.Join(address, "r.yaml")+": no such file", "local:"+address)

	if strings.Contains(got, "s3c") || !strings.Contains(got, "token=[FILTERED]") {
		t.Errorf("message %q; want the secret masked", got)
	}
}

func TestRedactKeepsTheAtSignsOfAMessageAboutAPath(t *testing.T) {
	t.Parallel()
	message := `"a@b/../@" holds no "@" that is read`

	got := Redact(message, "a@b/../@")

	if expected := `"(not shown)" holds no "@" that is read`; got != expected {
		t.Errorf("message %q; want %q", got, expected)
	}
}

func TestRedactKeepsAMessageAboutAPathThatCleansAway(t *testing.T) {
	t.Parallel()
	message := "open r.yaml: no such file"

	if got := Redact(message, "x?token=s3c/.."); got != message {
		t.Errorf("message %q, want %q", got, message)
	}
}

func TestGetSendsASecretOfAQueryAndNamesItInNoError(t *testing.T) {
	t.Parallel()
	var sent atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/moved":
			http.Redirect(w, r, "http://127.0.0.1:1/r?access_token=s3c", http.StatusFound)
		case "/large":
			_, _ = io.WriteString(w, strings.Repeat("a", 2))
		default:
			sent.Store(r.URL.RawQuery)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	tests := []struct {
		name    string
		address string
		says    string
	}{
		{name: "status", address: server.URL + "/r?token=s3c"},
		{name: "redirected and refused", address: server.URL + "/moved?token=s3c", says: "127.0.0.1:1/r?access_token=[FILTERED]"},
		{name: "too large", address: server.URL + "/large?token=s3c"},
		{name: "refused", address: "http://127.0.0.1:1/r?token=s3c"},
		{name: "does not parse", address: "http://127.0.0.1:x/r?token=s3c#main"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := get(t.Context(), server.Client(), Request{URL: tt.address, Timeout: time.Minute}, 1)

			says := cmp.Or(tt.says, "token=[FILTERED]")
			if err == nil || strings.Contains(err.Error(), "s3c") || !strings.Contains(err.Error(), says) {
				t.Errorf("error %v; want one with the secret masked", err)
			}
		})
	}
	if sent.Load() != "token=s3c" {
		t.Errorf("sent query %v; want the secret sent as written", sent.Load())
	}
}
