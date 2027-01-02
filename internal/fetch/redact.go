package fetch

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"gitlab.com/gitlab-org/labkit/mask"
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

// unknownSecret matches a parameter of a query that holds a secret under a name
// mask.URL does not know: the signature of an Azure link, and a name that ends
// as a credential or a password written short.
var unknownSecret = regexp.MustCompile(`(?i)([?&](?:sig|[^=&#?]*(?:auth|passwd|pwd|credentials?))=)[^&#]+`)

// WithoutCredentials gives value as a message names it: an address without its
// user and password and with "[FILTERED]" for each secret of its query, and
// "(not shown)" for what is not repeated.
func WithoutCredentials(value string) string {
	return withoutSecretParameters(shown(value, ""))
}

// Mask gives value as a command shows it: the user and password of an address
// read "***@", so that a reader sees that there are some, and each secret of its
// query "[FILTERED]".
func Mask(value string) string {
	return withoutSecretParameters(shown(value, "***@"))
}

// HasPassword reports a value with a user or a password of an address in it.
func HasPassword(value string) bool { return shown(value, "") != value }

// IsShown reports a value that may be repeated and read.
func IsShown(value string) bool {
	return WithoutCredentials(value) != hidden
}

// Redact gives message with every repetition of value, as typed or quoted,
// written as WithoutCredentials names it. The secrets of a query are masked in
// value read as the path of a file too, which is cleaned and may lack "local:".
func Redact(message, value string) string {
	if named := WithoutCredentials(value); named != value {
		quoted := strconv.Quote(value)
		message = strings.ReplaceAll(strings.ReplaceAll(message, value, named), quoted[1:len(quoted)-1], named)
	}
	cleaned := filepath.Clean(strings.TrimPrefix(value, "local:"))
	if masked := withoutSecretParameters(cleaned); masked != cleaned {
		message = strings.ReplaceAll(message, cleaned, masked)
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

// withoutSecretParameters gives value with each secret of a query replaced.
// mask.URL is given what follows a "?" only, up to the next "#": it would
// rewrite a user and a fragment, and refuse a host it cannot parse.
func withoutSecretParameters(value string) string {
	parts := strings.Split(value, "#")
	for i, part := range parts {
		if start := strings.IndexByte(part, '?'); start >= 0 {
			query := unknownSecret.ReplaceAllString(part[start:], "${1}"+mask.RedactionString)
			parts[i] = part[:start] + mask.URL(query)
		}
	}

	return strings.Join(parts, "#")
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
