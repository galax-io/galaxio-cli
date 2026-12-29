package renderer

import (
	"strings"
	"testing"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

// TestRenderKeepsASchemeInItsComment gives every field of a scheme each
// character that ends a line comment of Scala, and expects nothing but the
// comments of the placeholder.
func TestRenderKeepsASchemeInItsComment(t *testing.T) {
	t.Parallel()

	const code = "val leaked = 1"
	for name, end := range map[string]string{"line feed": "\n", "carriage return": "\r", "end of the source": "\x1a"} {
		text := "x" + end + code
		for field, scheme := range map[string]codegen.AuthScheme{
			"key":      {Key: text},
			"type":     {Type: text},
			"name":     {Name: text},
			"location": {Location: text},
		} {
			t.Run(field+" with a "+name, func(t *testing.T) {
				t.Parallel()

				files := renderFiles(t, &codegen.Spec{AuthSchemes: []codegen.AuthScheme{scheme}})
				placeholder := files["cases/AuthActions.scala"]
				if !strings.Contains(placeholder, "x "+code) || strings.ContainsAny(placeholder, "\r\x1a") {
					t.Errorf("placeholder = %q, want the text of the scheme on one line", placeholder)
				}
				for line := range strings.Lines(placeholder) {
					if strings.HasPrefix(strings.TrimSpace(line), code) {
						t.Errorf("placeholder has the line %q outside a comment", line)
					}
				}
			})
		}
	}
}
