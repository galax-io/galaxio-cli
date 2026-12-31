package fetch

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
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

// WithoutCredentials gives value as a message names it: an address without its
// user and password, and "(not shown)" for what is not repeated.
func WithoutCredentials(value string) string {
	return shown(value, "")
}

// Mask gives value as a command shows it: the user and password of an address
// read "***@", so that a reader sees that there are some.
func Mask(value string) string {
	return shown(value, "***@")
}

// IsShown reports a value that may be repeated and read.
func IsShown(value string) bool {
	return WithoutCredentials(value) != hidden
}

// Redact gives message with every repetition of value, as typed or quoted,
// written as WithoutCredentials names it.
func Redact(message, value string) string {
	named := WithoutCredentials(value)
	if named == value {
		return message
	}
	quoted := strconv.Quote(value)

	return strings.ReplaceAll(strings.ReplaceAll(message, value, named), quoted[1:len(quoted)-1], named)
}

// MayHoldPassword reports a document that may quote a password: one with an
// "@", also percent-encoded, or with a backslash, which may escape one.
func MayHoldPassword(document []byte) bool {
	return bytes.ContainsAny(document, `@\`) || bytes.Contains(document, []byte("%40"))
}

// shown gives value with user in place of the user and password of its address.
// A name and password are written before an "@", so a value without one is given
// as it is. One with an "@" is repeated only when net/url reads it as an HTTP
// address, when it is a github: source, or when it is the path of a file.
func shown(value, user string) string {
	if !strings.Contains(value, "@") && !strings.Contains(value, "%40") {
		return value
	}
	if parsed, err := url.Parse(value); err == nil && parsed.Host != "" &&
		(parsed.Scheme == "http" || parsed.Scheme == "https") {
		return shownAddress(value, user)
	}
	if repository.MatchString(value) || isFile(value) {
		return value
	}

	return hidden
}

// shownAddress is shown for a value net/url reads as an HTTP address. One with
// an "@" after its host is not repeated when it has a user or an empty port, as
// it may as well be a password with a "/", nor when a second address follows.
func shownAddress(value, user string) string {
	scheme, rest, _ := strings.Cut(value, "://")
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	authority, tail := rest[:end], rest[end:]
	at := strings.LastIndex(authority, "@")
	isTwoWays := at >= 0 || strings.HasSuffix(authority, ":") || strings.Contains(tail, "://")
	if strings.Contains(tail, "@") && isTwoWays {
		return hidden
	}
	if at < 0 {
		return value
	}

	return fmt.Sprintf("%s://%s%s%s", scheme, user, authority[at+1:], tail)
}

// isFile reports the path of a file or directory that exists, written bare or
// behind "local:".
func isFile(value string) bool {
	_, err := os.Stat(strings.TrimPrefix(value, "local:"))

	return err == nil
}
