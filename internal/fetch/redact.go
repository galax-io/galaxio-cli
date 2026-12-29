package fetch

import (
	"fmt"
	"path/filepath"
	"strings"
)

// WithoutCredentials gives address without the user and password written in it,
// for messages.
func WithoutCredentials(address string) string {
	return Redact(address, address)
}

// Redact gives message without the user and password written in address,
// however the message spells the rest of the address. Every part of them that
// ends with "@" goes too, as written and as a cleaned file path, because an
// address read as a path is rewritten that way.
func Redact(message, address string) string {
	secret := credentials(address)
	for end := len(secret); end > 0; end = strings.LastIndex(secret[:end-1], "@") + 1 {
		message = strings.ReplaceAll(message, secret[:end], "")
		message = strings.ReplaceAll(message, filepath.Clean(secret[:end]), "")
	}
	return message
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
		`as %%2F, %%3F and %%23, and after the host of an address with a password write "@" as %%40`,
		WithoutCredentials(address))
}

// credentials is the "user:password@" of an http or https address as written,
// empty when it has none. An address has them when what comes before its first
// "/", "?" or "#" holds an "@", or a colon followed by something that is no port
// number. A password may hold any of these unescaped, so everything up to the
// last "@" of such an address is taken for them.
func credentials(address string) string {
	scheme, rest, found := strings.Cut(address, "://")
	scheme = strings.TrimSpace(scheme)
	isHTTP := strings.EqualFold(scheme, "http") || strings.EqualFold(scheme, "https")
	if !found || !isHTTP {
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
// number follows.
func hasNoPortAfterColon(host string) bool {
	if strings.HasPrefix(host, "[") {
		host = host[strings.LastIndex(host, "]")+1:]
	}
	_, port, hasColon := strings.Cut(host, ":")
	isPortNumber := port != "" && strings.Trim(port, "0123456789") == ""
	return hasColon && !isPortNumber
}
