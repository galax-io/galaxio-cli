package parser

import (
	"context"
	"maps"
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

func TestPostmanParserParseReadsTheAuthorizationBlock(t *testing.T) {
	t.Parallel()

	const collection = `{"info":{"name":"Shop","schema":"v2.1.0"},"item":[{"name":"get","request":{"method":"GET",
"url":"http://localhost/a","auth":%s}}]}`
	block := func(kind string, pairs ...string) string {
		attributes := make([]string, 0, len(pairs)/2)
		for i := 0; i < len(pairs); i += 2 {
			attributes = append(attributes, `{"key":`+strconv.Quote(pairs[i])+`,"value":`+strconv.Quote(pairs[i+1])+`}`)
		}
		return `{"type":"` + kind + `","` + kind + `":[` + strings.Join(attributes, ",") + `]}`
	}
	header := func(name string, prefix string, setting string) *codegen.Authorization {
		return &codegen.Authorization{Kind: codegen.AuthorizationHeader, Name: name, Prefix: prefix, Settings: []string{setting}}
	}
	query := func(name string, setting string) *codegen.Authorization {
		return &codegen.Authorization{Kind: codegen.AuthorizationQuery, Name: name, Settings: []string{setting}}
	}
	basic := func(username string, password string) *codegen.Authorization {
		return &codegen.Authorization{Kind: codegen.AuthorizationBasic, Settings: []string{username, password}}
	}
	signed := func(prefix string, signature codegen.Signature) *codegen.Authorization {
		return &codegen.Authorization{Kind: codegen.AuthorizationHeader, Name: "Authorization", Prefix: prefix, Signature: &signature}
	}
	signedQuery := func(name string, signature codegen.Signature) *codegen.Authorization {
		return &codegen.Authorization{Kind: codegen.AuthorizationQuery, Name: name, Signature: &signature}
	}
	plain := codegen.Signature{Algorithm: "HS256", Payload: "{}", Key: "jwtSecret"}

	for _, tt := range []struct {
		name        string
		auth        string
		want        *codegen.Authorization
		warning     string
		credentials map[string]string
	}{
		{name: "no authorization", auth: `{"type":"noauth"}`},
		{name: "a bearer token", auth: block("bearer", "token", "abc"), want: header("Authorization", "Bearer ", "token")},
		{
			name:        "a bearer variable",
			auth:        block("bearer", "token", "{{access_token}}"),
			want:        header("Authorization", "Bearer ", "accessToken"),
			credentials: map[string]string{"access_token": "accessToken"},
		},
		{name: "a user and a password", auth: block("basic", "username", "anna", "password", "pass"), want: basic("basicUsername", "basicPassword")},
		{
			name:        "variables of a user",
			auth:        block("basic", "username", "{{adminName}}", "password", "{{adminPass}}"),
			want:        basic("adminName", "adminPass"),
			credentials: map[string]string{"adminName": "adminName", "adminPass": "adminPass"},
		},
		{name: "a key in a header", auth: block("apikey", "key", "X-API-Key", "value", "abc"), want: header("X-API-Key", "", "xApiKey")},
		{
			name:        "a key named by a variable",
			auth:        block("apikey", "key", "{{keyName}}", "value", "abc"),
			want:        header("{{keyName}}", "", "apiKey"),
			credentials: nil,
		},
		{name: "a key in the query", auth: block("apikey", "key", "api_key", "value", "abc", "in", "query"), want: query("api_key", "apiKey")},
		{name: "a key without a name", auth: block("apikey", "value", "abc"), warning: "apikey authorization without a name"},
		{name: "a token of OAuth 2.0", auth: block("oauth2", "accessToken", "abc"), want: header("Authorization", "Bearer ", "token")},
		{name: "a token without a word", auth: block("oauth2", "headerPrefix", ""), want: header("Authorization", "", "token")},
		{name: "a token after its own word", auth: block("oauth2", "headerPrefix", "Token"), want: header("Authorization", "Token ", "token")},
		{name: "a token in the query", auth: block("oauth2", "addTokenTo", "queryParams"), want: query("access_token", "token")},
		{name: "a token that signs each request", auth: block("oauth2", "tokenType", "mac"), warning: "oauth2 mac authorization"},
		{name: "a token to sign", auth: block("jwt"), want: signed("Bearer ", plain)},
		{name: "a signed token in the query", auth: block("jwt", "addTokenTo", "queryParam"), want: signedQuery("token", plain)},
		{
			name: "a signed token in a named query parameter",
			auth: block("jwt", "addTokenTo", "queryParam", "queryParamKey", "jwt"),
			want: signedQuery("jwt", plain),
		},
		{
			name: "a key file and variables in the header and the claims",
			auth: block("jwt", "algorithm", "RS512", "privateKey", "{{key}}", "headerPrefix", "JWT",
				"header", `{"kid": "{{keyId}}", "n": 12345678901234567}`, "payload", `{"sub": "{{userId}}", "roles": [{"id": "{{keyId}}"}]}`),
			want: signed("JWT ", codegen.Signature{
				Algorithm: "RS512",
				Header:    `{"alg":"RS512","kid":"#{keyId}","n":12345678901234567}`,
				Payload:   `{"sub": "#{userId}", "roles": [{"id": "#{keyId}"}]}`,
				Key:       "jwtPrivateKeyFile",
				Settings:  []string{"keyId", "userId"},
			}),
			credentials: map[string]string{"key": "", "keyId": "keyId", "userId": "userId"},
		},
		{
			name:    "a password among the claims of a list",
			auth:    block("jwt", "payload", `{"users": [{"password": "x"}]}`),
			want:    header("Authorization", "Bearer ", "token"),
			warning: "jwt signature with a secret in its claims",
		},
		{name: "another kind", auth: block("ntlm"), warning: "ntlm authorization"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			data := []byte(strings.Replace(collection, "%s", tt.auth, 1))

			spec, err := NewPostmanParser().Parse(context.Background(), data)

			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if got := spec.Groups[0].Requests[0].Authorization; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("authorization = %+v, want %+v", got, tt.want)
			}
			var warnings []string
			if tt.warning != "" {
				warnings = []string{"GET http://localhost/a: the " + tt.warning + " is not generated"}
			}
			if !slices.Equal(spec.Warnings, warnings) {
				t.Errorf("warnings = %q, want %q", spec.Warnings, warnings)
			}
			if !maps.Equal(spec.CredentialVariables, tt.credentials) {
				t.Errorf("credential variables = %v, want %v", spec.CredentialVariables, tt.credentials)
			}
		})
	}
}

func TestPostmanParserParseWarnsOnceAboutAnotherCredential(t *testing.T) {
	t.Parallel()

	request := func(path string, token string) string {
		return `{"name":"` + path + `","request":{"method":"GET","url":"http://localhost/` + path +
			`","auth":{"type":"bearer","bearer":[{"key":"token","value":"` + token + `"}]}}}`
	}
	collection := `{"info":{"name":"Shop","schema":"v2.1.0"},"item":[` +
		request("a", "one") + "," + request("b", "two") + "," + request("c", "three") + `]}`

	spec, err := NewPostmanParser().Parse(context.Background(), []byte(collection))

	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	want := []string{"GET http://localhost/b: another credential than before takes the setting token"}
	if !slices.Equal(spec.Warnings, want) {
		t.Errorf("warnings = %q, want %q", spec.Warnings, want)
	}
}
