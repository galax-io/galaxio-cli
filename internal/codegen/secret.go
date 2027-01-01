package codegen

import (
	"slices"
	"strings"
)

var (
	secretWords = []string{
		"authorization", "auth", "token", "jwt", "secret", "password", "passwd", "pwd", "session", "sid",
		"credential", "credentials", "apikey", "csrf", "xsrf",
	}
	secretPairs    = []string{"api key", "subscription key", "private key", "access key"}
	secretSuffixes = []string{"token", "password", "secret", "sessionid", "sessid", "apikey"}
)

// IsSecretName tells whether a name is one of a secret.
func IsSecretName(name string) bool {
	words := SplitWords(name)
	for i := range words {
		words[i] = strings.ToLower(words[i])
	}
	for i, word := range words {
		if slices.Contains(secretWords, word) {
			return true
		}
		if i > 0 && slices.Contains(secretPairs, words[i-1]+" "+word) {
			return true
		}
		if slices.ContainsFunc(secretSuffixes, func(suffix string) bool { return strings.HasSuffix(word, suffix) }) {
			return true
		}
	}

	return false
}
