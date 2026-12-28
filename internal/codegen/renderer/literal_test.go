package renderer

import (
	"strings"
	"testing"
)

func TestScalaLiteralWritesANumberOnlyAsItIsWrittenBack(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		typ  string
		text string
		want string
	}{
		{typ: "integer", text: "2147483647", want: "2147483647"},
		{typ: "integer", text: "2147483648", want: "2147483648L"},
		{typ: "integer", text: "-2147483648", want: "-2147483648"},
		{typ: "integer", text: "-2147483649", want: "-2147483649L"},
		{typ: "integer", text: "18446744073709551615", want: `"18446744073709551615"`},
		{typ: "integer", text: "10,000", want: `"10,000"`},
		{typ: "integer", text: "010", want: `"010"`},
		{typ: "integer", text: "+1", want: `"+1"`},
		{typ: "number", text: "1.5", want: "1.5"},
		{typ: "number", text: "3", want: "3"},
		{typ: "number", text: "1.50", want: `"1.50"`},
		{typ: "number", text: "1e3", want: `"1e3"`},
		{typ: "number", text: "0.0001", want: `"0.0001"`},
		{typ: "number", text: "12345678.5", want: `"12345678.5"`},
		{typ: "boolean", text: "false", want: "false"},
		{typ: "boolean", text: "yes", want: `"yes"`},
		{typ: "string", text: "42", want: `"42"`},
		{typ: "", text: "x", want: `"x"`},
	} {
		if got, ok := scalaLiteral(tt.typ, tt.text); !ok || got != tt.want {
			t.Errorf("scalaLiteral(%q, %q) = %s, %t, want %s", tt.typ, tt.text, got, ok, tt.want)
		}
	}
}

func TestScalaStringEscapesWhatScalaDoesNotRead(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]string{
		"Say \"hi\"\nC:\\temp": `"Say \"hi\"\nC:\\temp"`,
		"\r\t\b\f":             `"\r\t\b\f"`,
		"\x00\a\v\x7f":         `"\u0000\u0007\u000b\u007f"`,
		`\u0041`:               `"\\u0041"`,
		"Анна 😀 $x #{y}":       `"Анна 😀 $x #{y}"`,
		"\xff":                 `"` + "\ufffd" + `"`,
	} {
		if got := scalaString(text); got != want {
			t.Errorf("scalaString(%q) = %s, want %s", text, got, want)
		}
	}
}

func TestScalaLiteralRefusesATextTheCompilerCannotHold(t *testing.T) {
	t.Parallel()

	const limit = 65535
	for _, tt := range []struct {
		name string
		text string
		want bool
	}{
		{name: "the longest", text: strings.Repeat("a", limit), want: true},
		{name: "one byte more", text: strings.Repeat("a", limit+1)},
		{name: "the longest in Cyrillic", text: strings.Repeat("я", limit/2), want: true},
		{name: "one letter more", text: strings.Repeat("я", limit/2+1)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if _, ok := scalaLiteral("string", tt.text); ok != tt.want {
				t.Errorf("literal = %t, want %t", ok, tt.want)
			}
		})
	}
}
