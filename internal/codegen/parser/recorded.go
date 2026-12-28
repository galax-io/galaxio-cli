package parser

import (
	"net/url"
	"strings"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

// recordedPair is a name and a value of a recorded request.
type recordedPair struct {
	name  string
	value string
	file  bool
}

// decodePairs returns the pairs of a query or a form, in their order. A pair
// that is not encoded as it should be stays as it is.
func decodePairs(encoded string) []recordedPair {
	var pairs []recordedPair
	for item := range strings.SplitSeq(encoded, "&") {
		name, value, _ := strings.Cut(item, "=")
		if name == "" {
			continue
		}
		pairs = append(pairs, recordedPair{name: unescape(name, url.QueryUnescape), value: unescape(value, url.QueryUnescape)})
	}

	return pairs
}

func unescape(text string, decode func(string) (string, error)) string {
	decoded, err := decode(text)
	if err != nil {
		return text
	}

	return decoded
}

// recordedParams returns the parameters of one place with the values of origin.
func recordedParams(in string, pairs []recordedPair, origin codegen.Origin) []codegen.Param {
	params := make([]codegen.Param, 0, len(pairs))
	for _, pair := range pairs {
		param := codegen.Param{Name: pair.name, In: in, Type: "string", Required: in == "query"}
		if pair.file {
			param.Type = "file"
		} else {
			param.Value = codegen.Value{Text: pair.value, Origin: origin}
		}
		params = append(params, param)
	}

	return params
}

// secretCookies returns the cookies of a Cookie header as parameters. Any
// recorded cookie can open a session, so none has a value.
func secretCookies(header string) []codegen.Param {
	var params []codegen.Param
	for cookie := range strings.SplitSeq(header, ";") {
		name, _, _ := strings.Cut(strings.TrimSpace(cookie), "=")
		if name = strings.TrimSpace(name); name != "" {
			params = append(params, codegen.Param{Name: name, In: "cookie", Type: "string", Secret: true})
		}
	}

	return params
}

// recordedMediaType returns the content type of a recorded body: the declared
// one, or that of the headers, or the one its text looks like.
func recordedMediaType(declared string, headers []codegen.Header, text string) string {
	if strings.TrimSpace(declared) == "" {
		for _, header := range headers {
			if strings.EqualFold(header.Name, "Content-Type") {
				declared = header.Value.Text
			}
		}
	}
	switch {
	case strings.TrimSpace(declared) != "":
		return requestMediaType(declared)
	case strings.HasPrefix(text, "{"), strings.HasPrefix(text, "["):
		return ""
	default:
		return "text/plain"
	}
}

// recordedBody returns a recorded body, or nil without one.
func recordedBody(text string, origin codegen.Origin) *codegen.BodySchema {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}

	bodyType := "string"
	if strings.HasPrefix(text, "{") {
		bodyType = "object"
	}
	if strings.HasPrefix(text, "[") {
		bodyType = "array"
	}

	return &codegen.BodySchema{Type: bodyType, Required: true, Raw: text, Value: codegen.Value{Origin: origin}}
}
