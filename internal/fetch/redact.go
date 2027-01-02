package fetch

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

// hidden stands for a value that is not repeated.
const hidden = "(not shown)"

// HowToWriteAnAddress says what a value with an "@" has to be to be repeated
// and read, and how a name and password are written in an address.
const HowToWriteAnAddress = `a value with "@" is an "http://" or "https://" address, a github: source or a path ` +
	`that exists; in a name or password write "@", "/", "?" and "#" as %40, %2F, %3F and %23, ` +
	`and after the host of an address with them write "@" as %40`

// repository is a "github:owner/repo[/sub][#ref]" source. No owner or
// repository name holds an "@", and no part of the source holds the ":" of a
// name and password.
var repository = regexp.MustCompile(`^github:/*[\w.-]+/[\w.-]+(/[^:#]*)?(#[^:]*)?$`)

// queryParameter is a parameter of a query that has a value.
var queryParameter = regexp.MustCompile(`[?&][^=&#?]+=[^&#]+`)

// WithoutCredentials gives value as a message names it: an address without its
// user and password and with "***" for each secret of its query, and
// "(not shown)" for what is not repeated.
func WithoutCredentials(value string) string {
	return withoutSecretParameters(shown(value, ""))
}

// Mask gives value as a command shows it: the user and password of an address
// read "***@", so that a reader sees that there are some, and each secret of its
// query "***".
func Mask(value string) string {
	return withoutSecretParameters(shown(value, "***@"))
}

// HasPassword reports a value with a user or a password of an address in it.
func HasPassword(value string) bool { return shown(value, "") != value }

// IsShown reports a value that may be repeated and read.
func IsShown(value string) bool {
	return WithoutCredentials(value) != hidden
}

// Redact gives message with every repetition of value, as typed, quoted or
// cleaned as the path of a file, written as WithoutCredentials names it.
func Redact(message, value string) string {
	named := WithoutCredentials(value)
	if named == value {
		return message
	}
	quoted := strconv.Quote(value)
	message = strings.ReplaceAll(strings.ReplaceAll(message, value, named), quoted[1:len(quoted)-1], named)
	if cleaned := filepath.Clean(value); strings.ContainsAny(cleaned, "?@") {
		message = strings.ReplaceAll(message, cleaned, named)
	}

	return message
}

// MayHoldPassword reports a document that may quote a password: one with an
// "@", also percent-encoded, with a backslash, which may escape one, or with a
// zero byte, as in UTF-16, where the bytes are not those of the text.
func MayHoldPassword(document []byte) bool {
	return bytes.ContainsAny(document, "@\\\x00") || bytes.Contains(document, []byte("%40"))
}

// shown gives value with user in place of the user and password of its address.
// A name and password are written before an "@", so a value without one is given
// as it is. One with an "@" is repeated only when net/url reads it as an HTTP
// address, when it is a github: source, or when it is the path of a file.
func shown(value, user string) string {
	if !hasAt(value) {
		return value
	}
	if parsed, err := url.Parse(value); err == nil && parsed.Host != "" &&
		(parsed.Scheme == "http" || parsed.Scheme == "https") {
		return shownAddress(value, user)
	}
	if isRepository(value) || isFile(value) {
		return value
	}

	return hidden
}

// withoutSecretParameters gives value with "***" in place of the value of each
// parameter of its query that is named as a secret, and the rest as it is.
func withoutSecretParameters(value string) string {
	start := strings.IndexByte(value, '?')
	if start < 0 {
		return value
	}

	return value[:start] + queryParameter.ReplaceAllStringFunc(value[start:], maskedParameter)
}

// maskedParameter is withoutSecretParameters for one parameter, written with the
// "?" or "&" before it.
func maskedParameter(parameter string) string {
	name, _, _ := strings.Cut(parameter[1:], "=")
	decoded, err := url.QueryUnescape(name)
	if err != nil {
		decoded = name
	}
	if !isSecretParameter(decoded) {
		return parameter
	}

	return parameter[:1] + name + "=***"
}

// isSecretParameter reports the name of a query parameter that holds a secret:
// a name of a secret, "key", or one of the signature of a signed link.
func isSecretParameter(name string) bool {
	return codegen.IsSecretName(name) || strings.EqualFold(name, "key") ||
		slices.ContainsFunc(codegen.SplitWords(name), func(word string) bool {
			return strings.EqualFold(word, "sig") || strings.EqualFold(word, "signature")
		})
}

// hasAt reports an "@", also percent-encoded.
func hasAt(text string) bool {
	return strings.Contains(text, "@") || strings.Contains(text, "%40")
}

// shownAddress is shown for a value net/url reads as an HTTP address. One with a
// user and an "@" after its host is not repeated, as it may as well be a
// password with a "/". Without a user, an "@" after the host, encoded too, is
// not repeated behind an empty port or beside a second address.
func shownAddress(value, user string) string {
	scheme, rest, _ := strings.Cut(value, "://")
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	authority, tail := rest[:end], rest[end:]
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		if strings.Contains(tail, "@") {
			return hidden
		}

		return fmt.Sprintf("%s://%s%s%s", scheme, user, authority[at+1:], tail)
	}
	if hasAt(tail) && (strings.HasSuffix(authority, ":") || strings.Contains(tail, "://")) {
		return hidden
	}

	return value
}

// isRepository reports a github: source as GitHub reads it, percent-encoded or
// not.
func isRepository(value string) bool {
	decoded, err := url.PathUnescape(value)

	return err == nil && repository.MatchString(decoded)
}

// isFile reports the path of a file or directory that exists, written bare or
// behind "local:".
func isFile(value string) bool {
	_, err := os.Stat(strings.TrimPrefix(value, "local:"))

	return err == nil
}
