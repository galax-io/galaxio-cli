package parser

import (
	"context"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

func TestHARParserParseReadsTheAuthorizationHeader(t *testing.T) {
	t.Parallel()

	const recording = `{"log":{"version":"1.2","entries":[{"request":{"method":"GET","url":"http://localhost/a",
"headers":[{"name":"authorization","value":%s}]},"response":{"status":200}}]}}`
	header := func(prefix string, setting string) *codegen.Authorization {
		return &codegen.Authorization{Kind: codegen.AuthorizationHeader, Name: "authorization", Prefix: prefix, Settings: []string{setting}}
	}
	basic := &codegen.Authorization{Kind: codegen.AuthorizationBasic, Settings: []string{"basicUsername", "basicPassword"}}

	for _, tt := range []struct {
		name    string
		value   string
		want    *codegen.Authorization
		warning string
	}{
		{name: "bearer", value: "Bearer abc.def", want: header("Bearer ", "token")},
		{name: "another word of a token", value: "Token abc", want: header("Token ", "token")},
		{name: "basic", value: "Basic dXNlcjpwYXNz", want: basic},
		{name: "a word and a variable", value: "Bearer {{service_token}}", want: header("Bearer ", "serviceToken")},
		{name: "basic and a variable", value: "Basic {{basicCredentials}}", want: header("Basic ", "basicCredentials")},
		{name: "a variable alone", value: "{{authHeader}}", want: header("", "authHeader")},
		{name: "a value of no known form", value: "abc", want: header("", "authorization")},
		{name: "a word nobody knows", value: "Secret abc", want: header("", "authorization")},
		{name: "a signature of the request", value: `Digest username="a"`, warning: "GET /a: the digest authorization is not generated"},
		{name: "a signature of AWS", value: "AWS4-HMAC-SHA256 Credential=a", warning: "GET /a: the aws4-hmac-sha256 authorization is not generated"},
		{name: "a handshake", value: "Negotiate abc", warning: "GET /a: the negotiate authorization is not generated"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			data := []byte(strings.Replace(recording, "%s", strconv.Quote(tt.value), 1))
			spec, err := NewHARParser(false).Parse(context.Background(), data)

			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			request := spec.Groups[0].Requests[0]
			if !reflect.DeepEqual(request.Authorization, tt.want) {
				t.Errorf("authorization = %+v, want %+v", request.Authorization, tt.want)
			}
			if len(request.Headers) != 0 {
				t.Errorf("headers = %+v, want none", request.Headers)
			}
			var warnings []string
			if tt.warning != "" {
				warnings = []string{tt.warning}
			}
			if !slices.Equal(spec.Warnings, warnings) {
				t.Errorf("warnings = %q, want %q", spec.Warnings, warnings)
			}
		})
	}
}

func TestPostmanParserParseKeepsAnAuthorizationHeaderWithoutAValue(t *testing.T) {
	t.Parallel()

	const collection = `{"info":{"name":"Shop","schema":"v2.1.0"},"item":[{"name":"get","request":{"method":"GET",
"url":"http://localhost/a","header":[{"key":"Authorization","value":" "}]}}]}`

	spec, err := NewPostmanParser().Parse(context.Background(), []byte(collection))

	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	request := spec.Groups[0].Requests[0]
	if request.Authorization != nil || len(request.Headers) != 1 {
		t.Errorf("authorization = %+v and headers = %+v, want the header alone", request.Authorization, request.Headers)
	}
}

func TestPostmanParserParseReadsTheSignatureOfAToken(t *testing.T) {
	t.Parallel()

	const collection = `{"info":{"name":"Shop","schema":"v2.1.0"},"item":[{"name":"get","request":{"method":"GET","url":"http://localhost/a",
"auth":{"type":"jwt","jwt":[%s]}}}]}`
	attribute := func(key string, value string) string {
		return `{"key":` + strconv.Quote(key) + `,"value":` + strconv.Quote(value) + `}`
	}
	ready := &codegen.Authorization{Kind: codegen.AuthorizationHeader, Name: "Authorization", Prefix: "Bearer ", Settings: []string{"token"}}

	for _, tt := range []struct {
		name       string
		attributes []string
		reason     string
	}{
		{name: "an RSA-PSS algorithm", attributes: []string{attribute("algorithm", "PS256"), attribute("privateKey", "k")}, reason: "jwt signature with PS256"},
		{
			name:       "a secret in base64",
			attributes: []string{attribute("algorithm", "HS256"), attribute("secret", "c2VjcmV0"), attribute("isSecretBase64Encoded", "true")},
			reason:     "jwt signature with a base64 secret",
		},
		{
			name:       "a dynamic variable",
			attributes: []string{attribute("secret", "s"), attribute("payload", `{"iat": {{$timestamp}}}`)},
			reason:     "jwt signature with the dynamic variable $timestamp",
		},
		{
			name:       "a payload that is no JSON",
			attributes: []string{attribute("secret", "s"), attribute("payload", `{"a":`)},
			reason:     "jwt signature of a payload that is no JSON",
		},
		{
			name:       "a header that is no JSON object",
			attributes: []string{attribute("secret", "s"), attribute("header", `[1]`)},
			reason:     "jwt signature of a header that is no JSON object",
		},
		{
			name:       "a secret among the claims",
			attributes: []string{attribute("secret", "s"), attribute("payload", `{"user": {"client_secret": "x"}}`)},
			reason:     "jwt signature with a secret in its claims",
		},
		{
			name:       "the start of an expression of Gatling",
			attributes: []string{attribute("secret", "s"), attribute("payload", `{"a": "#{b}"}`)},
			reason:     "jwt signature of a text with #{",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			data := strings.Replace(collection, "%s", strings.Join(tt.attributes, ","), 1)

			spec, err := NewPostmanParser().Parse(context.Background(), []byte(data))

			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if got := spec.Groups[0].Requests[0].Authorization; !reflect.DeepEqual(got, ready) {
				t.Errorf("authorization = %+v, want %+v", got, ready)
			}
			if want := []string{"GET http://localhost/a: the " + tt.reason + " is not generated"}; !slices.Equal(spec.Warnings, want) {
				t.Errorf("warnings = %q, want %q", spec.Warnings, want)
			}
		})
	}
}
