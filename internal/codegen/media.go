package codegen

import "strings"

const (
	// MediaTypeForm is the content type of a form of names and values.
	MediaTypeForm = "application/x-www-form-urlencoded"
	// MediaTypeMultipart is the content type of a form of parts.
	MediaTypeMultipart = "multipart/form-data"
)

// BaseMediaType returns a content type in lower case without its parameters.
func BaseMediaType(mediaType string) string {
	base, _, _ := strings.Cut(mediaType, ";")
	return strings.ToLower(strings.TrimSpace(base))
}

// IsJSON tells whether a content type is JSON. An empty one and one that allows
// any type are.
func IsJSON(mediaType string) bool {
	switch base := BaseMediaType(mediaType); base {
	case "", "application/json", "*/*", "application/*":
		return true
	default:
		return strings.HasSuffix(base, "+json")
	}
}

// IsForm tells whether a content type is one of a form.
func IsForm(mediaType string) bool {
	base := BaseMediaType(mediaType)
	return base == MediaTypeForm || base == MediaTypeMultipart
}
