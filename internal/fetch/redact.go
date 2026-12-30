package fetch

import (
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

// hidden stands for an address whose name and password cannot be told apart
// from the rest of it.
const hidden = "(address with a password)"

// nameAndPassword is how a name and password read without "://", and mistyped
// is the same at the start of a value, also after a scheme that lacks one or
// both of its slashes.
var (
	nameAndPassword = regexp.MustCompile(`[^/\\\s:@]*:[^/\\\s@]+@`)
	mistyped        = regexp.MustCompile(`^(?:[A-Za-z][A-Za-z0-9+.-]*:)?/{0,2}[^/\\\s:@]*:[^/\\\s@]+@`)
)

// WithoutCredentials gives address without the user and password written in it,
// for messages.
func WithoutCredentials(address string) string {
	if !shows(address) {
		return hidden
	}

	return Redact(address, address)
}

// Redact gives message without the user and password written in address,
// however the message spells the rest of the address, and also where it quotes
// them. Where what it takes out may also have been a host and a path, "***@" is
// left in its place.
func Redact(message, address string) string {
	secret := credentials(address)
	if secret == "" {
		return message
	}
	mask := ""
	if mayReachPastHost(secret) {
		mask = "***@"
	}
	quoted := strconv.Quote(secret)
	message = strings.ReplaceAll(message, quoted[1:len(quoted)-1], mask)

	return strings.ReplaceAll(message, secret, mask)
}

// mayReachPastHost reports credentials that read both as a name and password
// followed by a host and a path with an "@", and as a password holding "@" and
// "/". Such an address is requested the first way, as the URL standard reads
// it, and is written as if the second were true.
func mayReachPastHost(secret string) bool {
	end := strings.IndexAny(secret, "/?#")
	return end >= 0 && secret[end] == '/' && strings.Contains(secret[:end], "@")
}

// splitsPassword reports credentials that end the host of their address too
// early, so that it cannot be requested.
func splitsPassword(secret string) bool {
	return strings.ContainsAny(secret, "/?#") && !mayReachPastHost(secret)
}

// unbuilt is the error of an address no request could be made of. Its cause
// quotes the address and pieces of it, so it is left out when a password is in it.
func unbuilt(address string, cause error) error {
	if credentials(address) == "" {
		return cause
	}
	return invalidAddress(address)
}

// invalidAddress refuses an address by its name without the password and says
// how to write the characters that make a password ambiguous.
func invalidAddress(address string) error {
	return fmt.Errorf(`GET %s: not a valid address: in a name or password write "/", "?" and "#" `+
		`as %%2F, %%3F and %%23`, WithoutCredentials(address))
}

// credentials is the "user:password@" of an address written with "://", whatever
// its scheme, as a mistyped one holds a password too; empty when it has none. An address has them when what comes before its first
// "/", "?" or "#" holds an "@", or a colon followed by something that is no port
// number. A password may hold any of these unescaped, so everything up to the
// last "@" of such an address is taken for them.
func credentials(address string) string {
	_, rest, found := strings.Cut(address, "://")
	if !found {
		return ""
	}
	authority := rest
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		authority = rest[:end]
	}
	if !strings.Contains(authority, "@") && !hasNoPortAfterColon(authority) {
		return ""
	}
	return rest[:strings.LastIndex(rest, "@")+1]
}

// hasNoPortAfterColon reports a colon of a host without user that no port
// number follows, and brackets around what is no IP address, which hold a name
// and password as well.
func hasNoPortAfterColon(host string) bool {
	if strings.HasPrefix(host, "[") {
		literal, after, closed := strings.Cut(host[1:], "]")
		_, err := netip.ParseAddr(literal)
		isJunkAfter := after != "" && !strings.HasPrefix(after, ":")
		if err != nil || !closed || isJunkAfter {
			return true
		}
		host = after
	}
	_, port, hasColon := strings.Cut(host, ":")
	isPortNumber := port != "" && strings.Trim(port, "0123456789") == ""
	return hasColon && !isPortNumber
}

// Mask gives address with the user and password written in it replaced by
// "***@", for output.
func Mask(address string) string {
	if !shows(address) {
		return hidden
	}
	secret := credentials(address)
	if secret == "" {
		return address
	}

	return strings.ReplaceAll(address, secret, "***@")
}

// Accepts reports an address that may be read: one without a password, or one
// "http://" or "https://" address whose name and password can all be taken out
// of what is printed. Any other one with a password would be read as something
// else, a path or a second address, and repeated in pieces.
func Accepts(address string) bool {
	if !HoldsPassword(address) {
		return true
	}
	isHTTP := strings.HasPrefix(address, "http://") || strings.HasPrefix(address, "https://")

	return isHTTP && shows(address)
}

// shows reports that taking the credentials of address out of it leaves no name
// and password, and that they swallow no second address.
func shows(address string) bool {
	secret := credentials(address)
	if strings.Contains(separators.Replace(secret), "://") {
		return false
	}

	return !HoldsPassword(strings.Replace(address, secret, "", 1))
}

// separators reads the characters that mark an address in text written
// percent-encoded, one code at a time, so that a stray "%" hides none of them.
var separators = strings.NewReplacer("%3A", ":", "%3a", ":", "%2F", "/", "%2f", "/", "%40", "@")

// HoldsPassword reports text with a name and password of an address, also
// written percent-encoded: after any "://" in it, at its start when the "://"
// is missing or mistyped, or anywhere in what reads as a flag, as a flag given
// where a value was forgotten is taken for the value.
func HoldsPassword(text string) bool {
	text = separators.Replace(text)
	if strings.HasPrefix(text, "-") && nameAndPassword.MatchString(text) {
		return true
	}
	if mistyped.MatchString(strings.TrimPrefix(strings.TrimPrefix(text, "local:"), "github:")) {
		return true
	}
	_, rest, found := strings.Cut(text, "://")
	for found {
		if credentials("://"+rest) != "" {
			return true
		}
		_, rest, found = strings.Cut(rest, "://")
	}

	return false
}
