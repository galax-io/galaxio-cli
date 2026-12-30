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

// mistyped is a name and password at the start of a value without "://", also
// after a scheme that lacks one or both of its slashes; drive is the start of a
// Windows path, which reads the same way; longFlag is a flag with its "=".
var (
	mistyped = regexp.MustCompile(`^(?:[A-Za-z][A-Za-z0-9+.-]*:)?/{0,2}[^/\\\s:@]*:[^@]+@`)
	drive    = regexp.MustCompile(`^[A-Za-z]:[/\\]`)
	longFlag = regexp.MustCompile(`^--[A-Za-z][A-Za-z0-9-]*=`)
)

// WithoutCredentials gives address without the user and password written in it,
// for messages.
func WithoutCredentials(address string) string {
	if !isSeparable(address) {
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
	if !isSeparable(address) {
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

// isSeparable reports an address whose credentials can be taken out of it and
// leave the host it names: one that reads in two ways cannot.
func isSeparable(address string) bool {
	return shows(address) && !mayReachPastHost(credentials(address))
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

// HoldsPassword reports text with a name and password of an address, as
// written or percent-encoded: after any "://" in it, or at its start when the
// "://" is missing or mistyped. Of a flag its value is read, as a flag given
// where a value was forgotten is taken for the value.
func HoldsPassword(text string) bool {
	return holds(text) || holds(separators.Replace(text))
}

func holds(text string) bool {
	for strings.HasPrefix(text, "-") {
		text = flagValue(text)
	}
	if isMistyped(text) {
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

// flagValue gives what a flag was written with: what follows the "=" of a long
// one, or what is glued to a short one. A flag of neither shape is read whole,
// without its dashes. The result is always shorter than flag.
func flagValue(flag string) string {
	if name := longFlag.FindString(flag); name != "" {
		return flag[len(name):]
	}
	if strings.HasPrefix(flag, "--") {
		return strings.TrimLeft(flag, "-")
	}

	return flag[min(len(flag), 2):]
}

// isMistyped reports a name and password before any "://" of value, which
// "local:" or "github:" may precede.
func isMistyped(value string) bool {
	value = strings.TrimPrefix(strings.TrimPrefix(value, "local:"), "github:")
	head, _, _ := strings.Cut(value, "://")

	return !drive.MatchString(head) && mistyped.MatchString(head)
}
