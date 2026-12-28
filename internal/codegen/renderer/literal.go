package renderer

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxLiteralBytes is the longest text a class file holds as a constant.
const maxLiteralBytes = math.MaxUint16

// scalaLiteral returns a value of a schema type as Scala code. A number and a
// boolean are written as such only when Scala prints them as text has them, and
// as a string otherwise. It reports false for a text the compiler refuses.
func scalaLiteral(typ string, text string) (string, bool) {
	switch typ {
	case "integer":
		if literal, ok := integerLiteral(text); ok {
			return literal, true
		}
	case "number":
		if literal, ok := integerLiteral(text); ok {
			return literal, true
		}
		if isPlainDecimal(text) {
			return text, true
		}
	case "boolean":
		if text == "true" || text == "false" {
			return text, true
		}
	}

	return scalaString(text), constantBytes(text) <= maxLiteralBytes
}

func integerLiteral(text string) (string, bool) {
	value, err := strconv.ParseInt(text, 10, 64)
	if err != nil || strconv.FormatInt(value, 10) != text {
		return "", false
	}
	if value < math.MinInt32 || value > math.MaxInt32 {
		return text + "L", true
	}

	return text, true
}

// isPlainDecimal tells whether a Double of Scala prints as text: with a point,
// no exponent and no more digits than a Double keeps.
func isPlainDecimal(text string) bool {
	const (
		least     = 1e-3
		excess    = 1e7
		maxDigits = 15
	)
	value, err := strconv.ParseFloat(text, 64)
	if err != nil || !strings.Contains(text, ".") || len(text) > maxDigits {
		return false
	}
	size := math.Abs(value)

	return size >= least && size < excess && strconv.FormatFloat(value, 'f', -1, 64) == text
}

// constantBytes returns the size of text in a class file, which writes the null
// character in two bytes and a character outside the basic plane in six.
func constantBytes(text string) int {
	size := 0
	for _, r := range text {
		switch {
		case r == 0:
			size += 2
		case r > math.MaxUint16:
			size += 6
		default:
			size += utf8.RuneLen(r)
		}
	}

	return size
}

// scalaString returns text as a string of Scala, whose escapes are not those of
// Go.
func scalaString(text string) string {
	var builder strings.Builder
	builder.WriteByte('"')
	for _, r := range text {
		switch r {
		case '"', '\\':
			builder.WriteByte('\\')
			builder.WriteRune(r)
		case '\n':
			builder.WriteString(`\n`)
		case '\r':
			builder.WriteString(`\r`)
		case '\t':
			builder.WriteString(`\t`)
		case '\b':
			builder.WriteString(`\b`)
		case '\f':
			builder.WriteString(`\f`)
		default:
			if unicode.IsControl(r) {
				fmt.Fprintf(&builder, `\u%04x`, r)
				continue
			}
			builder.WriteRune(r)
		}
	}
	builder.WriteByte('"')

	return builder.String()
}
