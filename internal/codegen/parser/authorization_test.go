package parser

import (
	"context"
	"fmt"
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
			reason:     "jwt signature with a dynamic variable in its claims",
		},
		{
			name:       "a payload that is no JSON",
			attributes: []string{attribute("secret", "s"), attribute("payload", `{"a":`)},
			reason:     "jwt signature of a payload that is no JSON object",
		},
		{
			name:       "a payload that is a list",
			attributes: []string{attribute("secret", "s"), attribute("payload", `["a"]`)},
			reason:     "jwt signature of a payload that is no JSON object",
		},
		{
			name:       "a header that is no JSON object",
			attributes: []string{attribute("secret", "s"), attribute("header", `[1]`)},
			reason:     "jwt signature of a header that is no JSON object",
		},
		{
			name:       "an escaped start of an expression",
			attributes: []string{attribute("secret", "s"), attribute("header", `{"k": "\u0023{basicPassword}"}`)},
			reason:     "jwt signature of a text with #{",
		},
		{
			name:       "an escaped start of an expression in a name",
			attributes: []string{attribute("secret", "s"), attribute("payload", `{"\u0023{a}": 1}`)},
			reason:     "jwt signature of a text with #{",
		},
		{
			name:       "a backslash before a variable",
			attributes: []string{attribute("secret", "s"), attribute("payload", `{"a": "\\{{x}}"}`)},
			reason:     "jwt signature of a text with a backslash before a variable",
		},
		{
			name:       "an escaped backslash before a variable",
			attributes: []string{attribute("secret", "s"), attribute("header", `{"a": "\u005c{{x}}"}`)},
			reason:     "jwt signature of a text with a backslash before a variable",
		},
		{
			name:       "a dynamic variable in a secret",
			attributes: []string{attribute("secret", "my{{$part}}Pass")},
			reason:     "jwt signature with a dynamic variable in its key",
		},
		{
			name:       "a variable that spans claims",
			attributes: []string{attribute("secret", "s"), attribute("payload", `{"a": "{{", "password": "x", "b": "}}"}`)},
			reason:     "jwt signature of a text with {{ that names no variable",
		},
		{
			name:       "a dynamic variable that spans claims",
			attributes: []string{attribute("secret", "s"), attribute("header", `{"a": "{{$x", "password": "y", "b": "}}"}`)},
			reason:     "jwt signature of a text with {{ that names no variable",
		},
		{
			name:       "a claim name that writes a variable with escapes",
			attributes: []string{attribute("secret", "s"), attribute("payload", `{"\u007b\u007bmyVal\u007d\u007d": ""}`)},
			reason:     "jwt signature of a text with {{ that names no variable",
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

func TestPostmanParserParseKeepsTheHeaderOfABlockWithNothingToSign(t *testing.T) {
	t.Parallel()

	const collection = `{"info":{"name":"Shop","schema":"v2.1.0"},"item":[{"name":"get","request":{"method":"GET",
"url":"http://localhost/a","header":[%s],"auth":%s}}]}`
	header := func(value string) string { return `{"key":"Authorization","value":"` + value + `"}` }

	for _, tt := range []struct {
		name    string
		headers string
		auth    string
		prefix  string
		setting string
		signed  bool
	}{
		{
			name: "a jwt block without a secret", headers: header("{{Authorization}}"),
			auth: `{"type":"jwt","jwt":[{"key":"algorithm","value":"HS256"}]}`, setting: "authorization",
		},
		{
			name: "a jwt block without a private key", headers: header("Token def"),
			auth:   `{"type":"jwt","jwt":[{"key":"algorithm","value":"RS256"},{"key":"secret","value":"s"}]}`,
			prefix: "Token ", setting: "token",
		},
		{
			name: "a bearer block without a token", headers: header("Token def"),
			auth: `{"type":"bearer","bearer":[{"key":"token","value":""}]}`, prefix: "Token ", setting: "token",
		},
		{
			name: "an OAuth 2.0 block without a token", headers: header("Token def"),
			auth: `{"type":"oauth2","oauth2":[]}`, prefix: "Token ", setting: "token",
		},
		{
			name: "a jwt block with a secret", headers: header("Token def"),
			auth: `{"type":"jwt","jwt":[{"key":"secret","value":"s"}]}`, prefix: "Bearer ", signed: true,
		},
		{
			name: "a jwt block without a secret and without a header",
			auth: `{"type":"jwt","jwt":[]}`, prefix: "Bearer ", signed: true,
		},
		{
			name: "a bearer block with a token", headers: header("Token def"),
			auth: `{"type":"bearer","bearer":[{"key":"token","value":"abc"}]}`, prefix: "Bearer ", setting: "token",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			spec, err := NewPostmanParser().Parse(context.Background(), []byte(fmt.Sprintf(collection, tt.headers, tt.auth)))

			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			request := spec.Groups[0].Requests[0]
			got := request.Authorization
			if got == nil || got.Prefix != tt.prefix || (got.Signature != nil) != tt.signed {
				t.Fatalf("authorization = %+v, want prefix %q, signed %t", got, tt.prefix, tt.signed)
			}
			if !tt.signed && !slices.Equal(got.Settings, []string{tt.setting}) {
				t.Errorf("settings = %q, want %q", got.Settings, tt.setting)
			}
			if len(request.Headers) != 0 {
				t.Errorf("headers = %+v, want the authorization header taken", request.Headers)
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
			name:    "a key named by a variable",
			auth:    block("apikey", "key", "{{keyName}}", "value", "abc"),
			warning: "apikey authorization with a variable in its name or prefix",
		},
		{
			name:    "a prefix that is a variable",
			auth:    block("oauth2", "headerPrefix", "{{word}}"),
			warning: "oauth2 authorization with a variable in its name or prefix",
		},
		{
			name:    "a query parameter named by a variable",
			auth:    block("jwt", "addTokenTo", "queryParam", "queryParamKey", "{{param}}"),
			warning: "jwt authorization with a variable in its name or prefix",
		},
		{
			name: "a prefix without a value",
			auth: `{"type":"oauth2","oauth2":[{"key":"headerPrefix","type":"string"}]}`,
			want: header("Authorization", "Bearer ", "token"),
		},
		{
			name: "the registered claims are written as they are",
			auth: block("jwt", "payload", `{"iss": "load", "sub": "anna", "aud": ["a", "b"], "exp": 1900000000, "nbf": 0, "iat": 1700000000, "jti": "1"}`),
			want: signed("Bearer ", codegen.Signature{
				Algorithm: "HS256",
				Payload:   `{"iss":"load","sub":"anna","aud":["a","b"],"exp":1900000000,"nbf":0,"iat":1700000000,"jti":"1"}`,
				Key:       "jwtSecret",
			}),
		},
		{
			name: "any other claim with a value of its own is a setting",
			auth: block("jwt", "payload", `{"department": "qa", "pin": 4921, "admin": true, "profile": {"name": "anna"}, "tags": ["x"], "secret": "open"}`),
			want: signed("Bearer ", codegen.Signature{
				Algorithm: "HS256",
				Payload:   `{"department":"#{jwtClaimDepartment}","pin":#{jwtClaimPin},"admin":#{jwtClaimAdmin},"profile":#{jwtClaimProfile},"tags":#{jwtClaimTags},"secret":"#{jwtClaimSecret}"}`,
				Key:       "jwtSecret",
				Settings:  []string{"jwtClaimDepartment", "jwtClaimPin", "jwtClaimAdmin", "jwtClaimProfile", "jwtClaimTags", "jwtClaimSecret"},
			}),
		},
		{
			name: "claims without a value of their own stay",
			auth: block("jwt", "payload", `{"a": null, "b": "", "c": {}, "d": [], "e": "{{p}}", "f": {"id": "{{userId}}", "n": [{{num}}]}}`),
			want: signed("Bearer ", codegen.Signature{
				Algorithm: "HS256",
				Payload:   `{"a":null,"b":"","c":{},"d":[],"e":"#{p}","f":{"id":"#{userId}","n":[#{num}]}}`,
				Key:       "jwtSecret",
				Settings:  []string{"p", "userId", "num"},
			}),
			credentials: map[string]string{"p": "p", "userId": "userId", "num": "num"},
		},
		{
			name: "a text beside a variable is a value of its own",
			auth: block("jwt", "payload", `{"greeting": "hi {{who}}"}`),
			want: signed("Bearer ", codegen.Signature{
				Algorithm: "HS256",
				Payload:   `{"greeting":"#{jwtClaimGreeting}"}`,
				Key:       "jwtSecret",
				Settings:  []string{"jwtClaimGreeting"},
			}),
			credentials: map[string]string{"who": ""},
		},
		{
			name: "a registered claim that is an object is a setting",
			auth: block("jwt", "payload", `{"sub": {"password": "x"}, "aud": [{"id": "y"}]}`),
			want: signed("Bearer ", codegen.Signature{
				Algorithm: "HS256",
				Payload:   `{"sub":#{jwtClaimSub},"aud":#{jwtClaimAud}}`,
				Key:       "jwtSecret",
				Settings:  []string{"jwtClaimSub", "jwtClaimAud"},
			}),
		},
		{
			name: "a member written twice in an object counts both times",
			auth: block("jwt", "payload", `{"ctx": {"a": "x", "a": "{{v}}"}}`),
			want: signed("Bearer ", codegen.Signature{
				Algorithm: "HS256",
				Payload:   `{"ctx":#{jwtClaimCtx}}`,
				Key:       "jwtSecret",
				Settings:  []string{"jwtClaimCtx"},
			}),
			credentials: map[string]string{"v": ""},
		},
		{
			name: "claims in a list",
			auth: block("jwt", "payload", `{"users": [{"password": "x"}]}`),
			want: signed("Bearer ", codegen.Signature{
				Algorithm: "HS256",
				Payload:   `{"users":#{jwtClaimUsers}}`,
				Key:       "jwtSecret",
				Settings:  []string{"jwtClaimUsers"},
			}),
		},
		{
			name: "a claim named by an address",
			auth: block("jwt", "payload", `{"https://x.io/roles": "r"}`),
			want: signed("Bearer ", codegen.Signature{
				Algorithm: "HS256",
				Payload:   `{"https://x.io/roles":"#{jwtClaimHttpsXIoRoles}"}`,
				Key:       "jwtSecret",
				Settings:  []string{"jwtClaimHttpsXIoRoles"},
			}),
		},
		{
			name: "the header has the same rule",
			auth: block("jwt", "header", `{"typ": "at+jwt", "kid": "k1", "tenant": "acme", "ver": {{ver}}}`),
			want: signed("Bearer ", codegen.Signature{
				Algorithm: "HS256",
				Header:    `{"alg":"HS256","typ":"at+jwt","kid":"k1","tenant":"#{jwtClaimTenant}","ver":#{ver}}`,
				Payload:   `{}`,
				Key:       "jwtSecret",
				Settings:  []string{"jwtClaimTenant", "ver"},
			}),
			credentials: map[string]string{"ver": "ver"},
		},
		{
			name: "an algorithm written as a variable",
			auth: block("jwt", "header", `{"alg": "{{signing}}"}`),
			want: signed("Bearer ", codegen.Signature{
				Algorithm: "HS256", Header: `{"alg":"HS256"}`, Payload: "{}", Key: "jwtSecret",
			}),
			credentials: map[string]string{"signing": ""},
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
				Header:    `{"alg":"RS512","kid":"#{keyId}","n":#{jwtClaimN}}`,
				Payload:   `{"sub":"#{userId}","roles":[{"id":"#{keyId}"}]}`,
				Key:       "jwtPrivateKeyFile",
				Settings:  []string{"keyId", "jwtClaimN", "userId"},
			}),
			credentials: map[string]string{"key": "", "keyId": "keyId", "userId": "userId"},
		},
		{
			name: "a claim named with a variable",
			auth: block("jwt", "payload", `{"{{ns}}/roles": "admin"}`),
			want: signed("Bearer ", codegen.Signature{
				Algorithm: "HS256",
				Payload:   `{"#{ns}/roles":"#{jwtClaimNsRoles}"}`,
				Key:       "jwtSecret",
				Settings:  []string{"ns", "jwtClaimNsRoles"},
			}),
			credentials: map[string]string{"ns": "ns"},
		},
		{
			name: "numbers that look like what stands for a variable",
			auth: block("jwt", "payload", `{"jti": 90000000000000000000, "team": 90000000000000123456, "sub": "{{who}}"}`),
			want: signed("Bearer ", codegen.Signature{
				Algorithm: "HS256",
				Payload:   `{"jti":90000000000000000000,"team":#{jwtClaimTeam},"sub":"#{who}"}`,
				Key:       "jwtSecret",
				Settings:  []string{"jwtClaimTeam", "who"},
			}),
			credentials: map[string]string{"who": "who"},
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

func TestPostmanParserParseWarnsAboutClaimsThatShareASetting(t *testing.T) {
	t.Parallel()

	request := func(path string, part string, text string) string {
		return `{"name":"` + path + `","request":{"method":"GET","url":"http://localhost/` + path +
			`","auth":{"type":"jwt","jwt":[{"key":"secret","value":"{{key}}"},{"key":"` + part + `","value":` +
			strconv.Quote(text) + `}]}}}`
	}

	for _, tt := range []struct {
		name   string
		part   string
		first  string
		second string
		want   []string
	}{
		{
			name: "a claim that differs", part: "payload", first: `{"role": "admin"}`, second: `{"role": "guest"}`,
			want: []string{"GET http://localhost/b: another credential than before takes the setting jwtClaimRole"},
		},
		{name: "an alg that the algorithm replaces", part: "header", first: `{"alg": true}`, second: `{"alg": false}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			collection := `{"info":{"name":"Shop","schema":"v2.1.0"},"item":[` +
				request("a", tt.part, tt.first) + "," + request("b", tt.part, tt.second) + `]}`

			spec, err := NewPostmanParser().Parse(context.Background(), []byte(collection))

			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if !slices.Equal(spec.Warnings, tt.want) {
				t.Errorf("warnings = %q, want %q", spec.Warnings, tt.want)
			}
		})
	}
}

func TestPostmanParserParseMarksTheVariablesOfEveryCredential(t *testing.T) {
	t.Parallel()

	const collection = `{"info":{"name":"Shop","schema":"v2.1.0"}%s,"item":[{"name":"get","request":{"method":"GET",
"url":%s,"header":[%s]%s}}]}`
	const address = `"http://localhost/a"`
	attributes := func(kind string, pairs ...string) string {
		list := make([]string, 0, len(pairs)/2)
		for i := 0; i < len(pairs); i += 2 {
			list = append(list, `{"key":`+strconv.Quote(pairs[i])+`,"value":`+strconv.Quote(pairs[i+1])+`}`)
		}
		return `{"type":"` + kind + `","` + kind + `":[` + strings.Join(list, ",") + `]}`
	}
	header := func(name string, value string) string {
		return `{"key":` + strconv.Quote(name) + `,"value":` + strconv.Quote(value) + `}`
	}

	for _, tt := range []struct {
		name    string
		top     string
		url     string
		headers string
		auth    string
		want    map[string]string
	}{
		{
			name: "every credential of OAuth 2.0",
			auth: attributes("oauth2", "accessToken", "{{at}}", "clientSecret", "{{cs}}", "refreshToken", "{{rt}}",
				"password", "{{pw}}", "clientId", "{{id}}", "accessTokenUrl", "{{authUrl}}/token"),
			want: map[string]string{"at": "at", "cs": "", "rt": "", "pw": ""},
		},
		{
			name: "a block the request overrides",
			top:  `,"auth":` + attributes("bearer", "token", "{{parent}}"),
			auth: `{"type":"noauth"}`,
			want: map[string]string{"parent": ""},
		},
		{name: "a kind no request carries", auth: attributes("digest", "username", "{{u}}", "password", "{{p}}"), want: map[string]string{"p": ""}},
		{name: "a signature of AWS", auth: attributes("awsv4", "accessKey", "{{ak}}", "secretKey", "{{sk}}"), want: map[string]string{"ak": "", "sk": ""}},
		{name: "a key without a name", auth: attributes("apikey", "value", "{{v}}"), want: map[string]string{"v": ""}},
		{name: "a header no request carries", headers: header("Authorization", `Digest username="{{u}}", response="{{r}}"`), want: map[string]string{"u": "", "r": ""}},
		{
			name:    "a header that is turned off",
			headers: `{"key":"Authorization","value":"Bearer {{old}}","disabled":true}`,
			want:    map[string]string{"old": ""},
		},
		{
			name:    "a header the block replaces",
			headers: header("Authorization", "Bearer {{old}}"),
			auth:    attributes("bearer", "token", "abc"),
			want:    map[string]string{"old": ""},
		},
		{
			name: "a parameter the block replaces",
			url:  `{"raw":"http://localhost/a?key={{old}}"}`,
			auth: attributes("apikey", "key", "key", "value", "abc", "in", "query"),
			want: map[string]string{"old": ""},
		},
		{
			name:    "a second Authorization header",
			headers: header("Authorization", "Bearer abc") + "," + header("authorization", "Bearer {{other}}"),
			want:    map[string]string{"other": ""},
		},
		{
			name: "the claims of a token no project signs",
			auth: attributes("jwt", "algorithm", "PS256", "header", `{"kid": "{{kid}}"}`, "payload", `{"sub": "{{who}}"}`),
			want: map[string]string{"kid": "", "who": ""},
		},
		{
			name: "the claims of a token no request is sent with",
			top:  `,"auth":` + attributes("jwt", "algorithm", "HS256", "secret", "s", "header", `{"kid": "{{kid}}"}`, "payload", `{"password": "{{mine}}"}`),
			auth: `{"type":"noauth"}`,
			want: map[string]string{"kid": "", "mine": ""},
		},
		{
			name: "the claims of a token with a variable in its prefix",
			auth: attributes("jwt", "algorithm", "HS256", "secret", "s", "headerPrefix", "{{prefix}}", "payload", `{"password": "{{mine}}"}`),
			want: map[string]string{"mine": ""},
		},
		{
			name: "a claim of a header written twice",
			auth: attributes("jwt", "algorithm", "HS256", "secret", "s", "header", `{"password": "{{mine}}", "password": ""}`),
			want: map[string]string{"mine": "mine"},
		},
		{
			name: "text between braces that is no variable",
			auth: attributes("jwt", "algorithm", "HS256", "secret", "s", "payload", `{"a": "{{", "password": "x", "b": "}}"}`),
		},
		{
			name: "a client secret among the parameters of a token request",
			auth: `{"type":"oauth2","oauth2":[{"key":"tokenRequestParams","value":[{"key":"client_secret","value":"{{cs}}"},{"key":"audience","value":"{{aud}}"}]}]}`,
			want: map[string]string{"cs": ""},
		},
		{name: "a block written as version 2.0 writes it", auth: `{"type":"digest","digest":{"username":"{{u}}","password":"{{p}}"}}`, want: map[string]string{"p": ""}},
		{name: "a variable with a quote in its name", auth: attributes("bearer", "token", `{{my"var}}`), want: map[string]string{`my"var`: "myVar"}},
		{
			name: "a payload written twice",
			auth: attributes("jwt", "algorithm", "HS256", "secret", "s", "payload", `{"sub": "a"}`, "payload", `{"sub": "{{mine}}"}`),
			want: map[string]string{"mine": ""},
		},
		{name: "a value of a key written twice", auth: attributes("apikey", "key", "X", "value", "abc", "value", "{{mine}}"), want: map[string]string{"mine": ""}},
		{
			name: "text between braces of a token no project signs",
			auth: attributes("jwt", "algorithm", "PS256", "payload", `{"a": "{{", "password": "x", "b": "}}"}`),
		},
		{name: "a variable that is a part of a token", headers: header("Authorization", "Bearer v1-{{token}}"), want: map[string]string{"token": ""}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			url := tt.url
			if url == "" {
				url = address
			}
			auth := tt.auth
			if auth != "" {
				auth = `,"auth":` + auth
			}
			data := fmt.Sprintf(collection, tt.top, url, tt.headers, auth)

			spec, err := NewPostmanParser().Parse(context.Background(), []byte(data))

			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if !maps.Equal(spec.CredentialVariables, tt.want) {
				t.Errorf("credential variables = %v, want %v", spec.CredentialVariables, tt.want)
			}
		})
	}
}

func TestPostmanParserParseSendsAnAuthorizationInItsPlaceAlone(t *testing.T) {
	t.Parallel()

	const collection = `{"info":{"name":"Shop","schema":"v2.1.0"},"auth":{"type":"bearer","bearer":[{"key":"token","value":"abc"}]},
"item":[{"name":"get","request":{"method":"GET","url":{"raw":"http://localhost/a?access_token=o&token=o&key=o&page=1"},
"header":[%s],"auth":%s}}]}`
	const manual = `{"key":"Authorization","value":"Bearer def"}`

	for _, tt := range []struct {
		name    string
		headers string
		auth    string
		kind    codegen.AuthorizationKind
		query   []string
		left    []string
	}{
		{
			name: "a signed token in the query keeps the header", headers: manual,
			auth: `{"type":"jwt","jwt":[{"key":"addTokenTo","value":"queryParam"},{"key":"secret","value":"s"}]}`,
			kind: codegen.AuthorizationQuery, query: []string{"access_token", "key", "page"}, left: []string{"Authorization"},
		},
		{
			name: "OAuth 2.0 in the query takes the header", headers: manual,
			auth: `{"type":"oauth2","oauth2":[{"key":"addTokenTo","value":"queryParams"},{"key":"accessToken","value":"t"}]}`,
			kind: codegen.AuthorizationQuery, query: []string{"token", "key", "page"},
		},
		{
			name: "OAuth 2.0 in a header takes the parameter", auth: `{"type":"oauth2","oauth2":[]}`,
			kind: codegen.AuthorizationHeader, query: []string{"token", "key", "page"},
		},
		{
			name: "a key in the query keeps the header", headers: manual,
			auth: `{"type":"apikey","apikey":[{"key":"key","value":"key"},{"key":"in","value":"query"}]}`,
			kind: codegen.AuthorizationQuery, query: []string{"access_token", "token", "page"}, left: []string{"Authorization"},
		},
		{
			name: "a block without a type is inherited", headers: manual, auth: `{}`,
			kind: codegen.AuthorizationHeader, query: []string{"access_token", "token", "key", "page"},
		},
		{
			name:    "an empty header before one with a token",
			headers: `{"key":"Authorization","value":""},` + manual, auth: `{"type":"noauth"}`,
			kind: codegen.AuthorizationHeader, query: []string{"access_token", "token", "key", "page"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			data := fmt.Sprintf(collection, tt.headers, tt.auth)

			spec, err := NewPostmanParser().Parse(context.Background(), []byte(data))

			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			request := spec.Groups[0].Requests[0]
			if request.Authorization == nil || request.Authorization.Kind != tt.kind {
				t.Fatalf("authorization = %+v, want one of kind %d", request.Authorization, tt.kind)
			}
			var query, left []string
			for _, param := range request.Params {
				query = append(query, param.Name)
			}
			for _, current := range request.Headers {
				left = append(left, current.Name)
			}
			if !slices.Equal(query, tt.query) {
				t.Errorf("query = %q, want %q", query, tt.query)
			}
			if !slices.Equal(left, tt.left) {
				t.Errorf("headers = %q, want %q", left, tt.left)
			}
		})
	}
}

func TestPostmanParserParseWarnsAboutAnEmptyPasswordBesideAnother(t *testing.T) {
	t.Parallel()

	request := func(path string, password string) string {
		return `{"name":"` + path + `","request":{"method":"GET","url":"http://localhost/` + path +
			`","auth":{"type":"basic","basic":[{"key":"username","value":"anna"},{"key":"password","value":"` + password + `"}]}}}`
	}
	collection := `{"info":{"name":"Shop","schema":"v2.1.0"},"item":[` + request("a", "") + "," + request("b", "two") + `]}`

	spec, err := NewPostmanParser().Parse(context.Background(), []byte(collection))

	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	want := []string{"GET http://localhost/b: another credential than before takes the setting basicPassword"}
	if !slices.Equal(spec.Warnings, want) {
		t.Errorf("warnings = %q, want %q", spec.Warnings, want)
	}
}
