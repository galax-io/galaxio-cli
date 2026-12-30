package fetch

import (
	"bytes"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// hidden stands for an address with a password that cannot be shown without it.
const hidden = "(address with a password)"

// HowToWritePassword says how an address with a password is written so that it
// is taken.
const HowToWritePassword = `in a name or password write "/", "?" and "#" as %2F, %3F and %23, ` +
	`and after the host write "@" as %40`

var (
	// named is the start of an address that names a host after "://".
	named = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://[^/?#\s]`)
	// drive is the start of a Windows path.
	drive = regexp.MustCompile(`^[A-Za-z]:[/\\]`)
	// flagLike is the start of a flag.
	flagLike = regexp.MustCompile(`^--?[A-Za-z]`)
	// longFlag is a flag with its "=".
	longFlag = regexp.MustCompile(`^--[A-Za-z][A-Za-z0-9-]*=`)
)

// WithoutCredentials gives address without the user and password written in it,
// for messages.
func WithoutCredentials(address string) string {
	return shown(address, "")
}

// Mask gives address with the user and password written in it replaced by
// "***@", for output.
func Mask(address string) string {
	return shown(address, "***@")
}

// shown gives address with mask in place of its user and password, and nothing
// of it where they cannot be told apart from the rest.
func shown(address, mask string) string {
	if !HoldsPassword(address) {
		return address
	}
	if !Accepts(address) {
		return hidden
	}

	return strings.ReplaceAll(address, credentials(address), mask)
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
	if isAmbiguous(secret) {
		mask = "***@"
	}
	quoted := strconv.Quote(secret)
	message = strings.ReplaceAll(message, quoted[1:len(quoted)-1], mask)

	return strings.ReplaceAll(message, secret, mask)
}

// isAmbiguous reports credentials that read both as a name and password
// followed by a host and more with an "@", and as a password holding "@".
func isAmbiguous(secret string) bool {
	end := strings.IndexAny(secret, "/?#")
	return end >= 0 && strings.Contains(secret[:end], "@")
}

// isSplit reports credentials with a character that ends the host of an
// address, so that the address cannot be requested as it was meant.
func isSplit(secret string) bool {
	return strings.ContainsAny(secret, "/?#")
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
	return fmt.Errorf("GET %s: not a valid address: %s", WithoutCredentials(address), HowToWritePassword)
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

// Accepts reports an address that may be read: one without a password, or one
// "http://" or "https://" address whose name and password can all be taken out
// of what is printed. Any other one with a password would be read as something
// else, a path, a second address or another host, and repeated in pieces.
func Accepts(address string) bool {
	if !HoldsPassword(address) {
		return true
	}
	if !strings.HasPrefix(address, "http://") && !strings.HasPrefix(address, "https://") {
		return false
	}
	secret := credentials(address)
	isSecondAddress := strings.Contains(separators.Replace(secret), "://")

	return !isSplit(secret) && !isSecondAddress && !HoldsPassword(strings.Replace(address, secret, "", 1))
}

// separators reads the characters that mark an address in text written
// percent-encoded, one code at a time, so that a stray "%" hides none of them;
// nameMarks reads only those of a name and password, so that an encoded "/"
// stays a part of them.
var (
	separators = strings.NewReplacer("%3A", ":", "%3a", ":", "%2F", "/", "%2f", "/", "%40", "@")
	nameMarks  = strings.NewReplacer("%3A", ":", "%3a", ":", "%40", "@")
)

// MayHoldPassword reports a document that may quote a password: one with an
// "@", also percent-encoded, or with a backslash, which may escape one.
func MayHoldPassword(document []byte) bool {
	return bytes.ContainsAny(document, `@\`) || bytes.Contains(document, []byte("%40"))
}

// HoldsPassword reports text with a name and password of an address, as
// written or percent-encoded: after any "://" in it, or as a ":" with an "@"
// after it in what is neither an address with a host nor a path. Of a flag its
// value is read, as a flag given where a value was forgotten is taken for the
// value.
func HoldsPassword(text string) bool {
	return holds(text) || holds(separators.Replace(text)) || holds(nameMarks.Replace(text))
}

func holds(text string) bool {
	for flagLike.MatchString(text) {
		text = flagValue(text)
	}
	_, rest, found := strings.Cut(text, "://")
	for found {
		if credentials("://"+rest) != "" {
			return true
		}
		_, rest, found = strings.Cut(rest, "://")
	}

	return isMistyped(text)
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

	return strings.TrimPrefix(flag[min(len(flag), 2):], "=")
}

// isMistyped reports a name and password in a value that is no address with a
// host: a ":" with an "@" after it, unless the value is a path. In an address
// that names a host, all that follows its first "," or space is read the same
// way, as a second address whose password may hold either.
func isMistyped(value string) bool {
	value = strings.TrimSpace(value)
	for _, prefix := range []string{"local:", "file://"} {
		value = strings.TrimPrefix(value, prefix)
	}
	location, isRepository := strings.CutPrefix(value, "github:")
	if isRepository {
		return isMistypedRepository(location)
	}
	if named.MatchString(value) {
		return hasSecondAddress(value)
	}

	return !isPath(value) && hasNameAndPassword(value)
}

// isMistypedRepository reports, in what follows "github:", which is no file
// path, a name and password or a token written in front of the owner. No owner
// holds an "@".
func isMistypedRepository(location string) bool {
	location = strings.TrimLeft(location, "/")
	if named.MatchString(location) {
		return hasSecondAddress(location)
	}
	owner, _, _ := strings.Cut(location, "/")

	return strings.Contains(owner, "@") || hasNameAndPassword(location)
}

// hasSecondAddress reports a name and password in what follows the first "," or
// space of an address.
func hasSecondAddress(address string) bool {
	second := strings.IndexFunc(address, isBetweenAddresses)
	return second >= 0 && hasNameAndPassword(address[second:])
}

func isBetweenAddresses(r rune) bool {
	return r == ',' || unicode.IsSpace(r)
}

func hasNameAndPassword(value string) bool {
	_, after, found := strings.Cut(value, ":")
	return found && strings.Contains(after, "@")
}

// isPath reports a value written as a path, where a ":" and an "@" are parts of
// names: one with a drive letter, one that starts with "." or "..", and one
// that starts with "~", "/" or two backslashes and whose first name holds no
// name and password.
func isPath(value string) bool {
	if drive.MatchString(value) {
		return true
	}
	for _, start := range []string{"./", "../", `.\`, `..\`} {
		if strings.HasPrefix(value, start) {
			return true
		}
	}
	if strings.HasPrefix(value, "~") {
		home := value
		if end := strings.IndexAny(value, `/\`); end >= 0 {
			home = value[:end]
		}
		return !hasNameAndPassword(home)
	}
	if share, found := strings.CutPrefix(value, `\\`); found {
		server, _, _ := strings.Cut(share, `\`)
		return !hasNameAndPassword(server)
	}
	rooted, found := strings.CutPrefix(value, "/")
	first, _, _ := strings.Cut(rooted, "/")

	return found && !strings.HasPrefix(rooted, "/") && !hasNameAndPassword(first)
}
