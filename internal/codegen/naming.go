package codegen

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// LowerCamel converts human-readable identifiers into lowerCamelCase.
func LowerCamel(value string) string {
	words := SplitWords(value)
	if len(words) == 0 {
		return ""
	}

	for i := range words {
		words[i] = strings.ToLower(words[i])
	}

	result := words[0]
	for _, word := range words[1:] {
		result += UpperFirst(word)
	}

	return result
}

// UpperFirst returns value with its first letter in upper case.
func UpperFirst(value string) string {
	_, size := utf8.DecodeRuneInString(value)
	return strings.ToUpper(value[:size]) + value[size:]
}

// LowerFirst returns value with its first letter in lower case.
func LowerFirst(value string) string {
	_, size := utf8.DecodeRuneInString(value)
	return strings.ToLower(value[:size]) + value[size:]
}

// DeriveNameWord normalizes a name into a compact lower-case token for paths.
func DeriveNameWord(value string) string {
	words := SplitWords(value)
	if len(words) == 0 {
		return "generated"
	}

	var builder strings.Builder
	for _, word := range words {
		builder.WriteString(strings.ToLower(word))
	}
	return builder.String()
}

// SplitWords breaks identifiers like "PetAdmin", "pet-admin", or "pet_admin" into
// words. Whatever is not a letter or a digit separates them.
func SplitWords(value string) []string {
	parts := strings.FieldsFunc(value, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r)
	})

	words := make([]string, 0, len(parts))
	for _, part := range parts {
		var builder strings.Builder
		runes := []rune(part)
		for i, r := range runes {
			if i > 0 && unicode.IsUpper(r) && (unicode.IsLower(runes[i-1]) || i+1 < len(runes) && unicode.IsLower(runes[i+1])) {
				words = append(words, builder.String())
				builder.Reset()
			}
			builder.WriteRune(r)
		}
		words = append(words, builder.String())
	}

	return words
}
