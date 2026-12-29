package fetch

import (
	"fmt"
	"strings"
)

// WithoutCredentials gives address without the user and password written in it,
// for messages.
func WithoutCredentials(address string) string {
	return Redact(address, address)
}

// Redact gives message without the user and password written in address,
// however the message spells the rest of the address.
func Redact(message, address string) string {
	secret := credentials(address)
	if secret == "" {
		return message
	}
	return strings.ReplaceAll(message, secret, "")
}

// unbuilt is the error of an address no request could be made of. Its cause
// quotes the address and pieces of it, so it is left out when a password is in it.
func unbuilt(address string, cause error) error {
	if credentials(address) == "" {
		return cause
	}
	return invalidAddress(address)
}

// invalidAddress refuses an address by its name without the password.
func invalidAddress(address string) error {
	return fmt.Errorf("GET %s: not a valid address", WithoutCredentials(address))
}

// credentials is the "user:password@" of an http or https address as written,
// empty when it has none. A password may hold "/", "?" or "#" unescaped, which
// ends the authority early: a colon followed there by something that is no port
// number says so, and the address is then read up to its last "@".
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
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		return authority[:at+1]
	}
	_, port, colon := strings.Cut(authority[strings.LastIndex(authority, "]")+1:], ":")
	isPortNumber := port != "" && strings.Trim(port, "0123456789") == ""
	if !colon || isPortNumber {
		return ""
	}
	return rest[:strings.LastIndex(rest, "@")+1]
}
