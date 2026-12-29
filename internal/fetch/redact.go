package fetch

import (
	"fmt"
	"net/url"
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
	return fmt.Errorf("GET %s: not a valid address", WithoutCredentials(address))
}

// credentials is the "user:password@" of an http or https address as written,
// empty when it has none. An address that does not parse is read up to its last
// "@", so a password with "/", "?", "#" or "%" in it is found too.
func credentials(address string) string {
	scheme, rest, found := strings.Cut(address, "://")
	if !found || !strings.EqualFold(scheme, "http") && !strings.EqualFold(scheme, "https") {
		return ""
	}
	if _, err := url.Parse(address); err == nil {
		if end := strings.IndexAny(rest, "/?#"); end >= 0 {
			rest = rest[:end]
		}
	}
	return rest[:strings.LastIndex(rest, "@")+1]
}
