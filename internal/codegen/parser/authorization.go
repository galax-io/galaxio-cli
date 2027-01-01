package parser

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

// The settings an authorization takes where its source names no variable.
const (
	tokenSetting      = "token"
	usernameSetting   = "basicUsername"
	passwordSetting   = "basicPassword"
	headerSetting     = "authorization"
	apiKeySetting     = "apiKey"
	jwtSecretSetting  = "jwtSecret"
	jwtKeyFileSetting = "jwtPrivateKeyFile"
	jwtClaimSetting   = "jwtClaim"
)

const (
	authorizationHeader = "Authorization"
	bearerPrefix        = "Bearer "
)

// referenceStandIn takes the place of a {{name}} to read a text as JSON: a
// number outside a string, and inside one a text no secret is made of.
const referenceStandIn = "0"

// signingAlgorithms are the algorithms of a JWT that a generated project signs.
var signingAlgorithms = []string{"HS256", "HS384", "HS512", "RS256", "RS384", "RS512", "ES256", "ES384", "ES512"}

// foundAuthorization is the authorization of one request as its source writes it.
type foundAuthorization struct {
	authorization *codegen.Authorization
	// taken are the values of the source that settings take the place of.
	taken []takenValue
	// unsupported names what no request carries, empty for nothing.
	unsupported string
}

type takenValue struct {
	setting string
	value   string
}

type credential struct {
	value  string
	warned bool
}

// credentials are the first value of each setting of one source.
type credentials map[string]*credential

// apply gives request the authorization found, and warns about what it leaves
// out and about a value that another one of the source hides.
func (c credentials) apply(spec *codegen.Spec, request *codegen.Request, found foundAuthorization) {
	warn := func(format string, args ...any) {
		spec.Warnings = append(spec.Warnings, fmt.Sprintf("%s %s: ", request.Method, request.Path)+fmt.Sprintf(format, args...))
	}

	request.Authorization = found.authorization
	if found.unsupported != "" {
		warn("the %s is not generated", found.unsupported)
	}
	for _, taken := range found.taken {
		markCredentials(spec, taken)
		if taken.setting == "" || taken.value == "" {
			continue
		}
		first, known := c[taken.setting]
		switch {
		case !known:
			c[taken.setting] = &credential{value: taken.value}
		case first.value != taken.value && !first.warned:
			first.warned = true
			warn("another credential than before takes the setting %s", taken.setting)
		}
	}
}

// markCredentials names every variable of a value that an authorization takes,
// and the setting that stands for it: the one made of its name.
func markCredentials(spec *codegen.Spec, taken takenValue) {
	for _, match := range postmanReference.FindAllStringSubmatch(taken.value, -1) {
		if spec.CredentialVariables == nil {
			spec.CredentialVariables = make(map[string]string)
		}
		setting := ""
		if codegen.SettingName(match[1], "") == taken.setting {
			setting = taken.setting
		}
		if spec.CredentialVariables[match[1]] == "" {
			spec.CredentialVariables[match[1]] = setting
		}
	}
}

// wholeReference returns the variable of a value that is one {{name}} alone.
func wholeReference(value string) (string, bool) {
	match := postmanReference.FindStringSubmatch(value)
	if match == nil || match[0] != value {
		return "", false
	}

	return match[1], true
}

// settingOf returns the setting of a value: the name of its variable when it is
// one, and fallback otherwise.
func settingOf(value string, fallback string) string {
	variable, _ := wholeReference(value)

	return codegen.SettingName(variable, fallback)
}

func isAuthorizationHeader(header codegen.Header) bool {
	return strings.EqualFold(header.Name, authorizationHeader)
}

// takeAuthorizationHeader removes the Authorization header of a request and
// returns the authorization it writes.
func takeAuthorizationHeader(request *codegen.Request) foundAuthorization {
	index := slices.IndexFunc(request.Headers, isAuthorizationHeader)
	if index < 0 || strings.TrimSpace(request.Headers[index].Value.Text) == "" {
		return foundAuthorization{}
	}
	header := request.Headers[index]
	request.Headers = slices.DeleteFunc(request.Headers, isAuthorizationHeader)

	return headerAuthorization(header.Name, strings.TrimSpace(header.Value.Text))
}

// headerAuthorization reads the value of an Authorization header by its form.
func headerAuthorization(name string, value string) foundAuthorization {
	if variable, found := wholeReference(value); found {
		return headerValue(name, "", codegen.SettingName(variable, headerSetting), value)
	}

	word, rest, _ := strings.Cut(value, " ")
	rest = strings.TrimSpace(rest)
	switch scheme := strings.ToLower(word); scheme {
	case "bearer", "token", "jwt", "apikey":
		return headerValue(name, word+" ", settingOf(rest, tokenSetting), rest)
	case "basic":
		if variable, found := wholeReference(rest); found {
			return headerValue(name, word+" ", codegen.SettingName(variable, headerSetting), rest)
		}
		return basicHeader(rest)
	case "digest", "aws4-hmac-sha256", "hawk", "ntlm", "negotiate", "oauth":
		return foundAuthorization{unsupported: scheme + " authorization"}
	default:
		return headerValue(name, "", headerSetting, value)
	}
}

func headerValue(name string, prefix string, setting string, value string) foundAuthorization {
	return foundAuthorization{
		authorization: &codegen.Authorization{Kind: codegen.AuthorizationHeader, Name: name, Prefix: prefix, Settings: []string{setting}},
		taken:         []takenValue{{setting: setting, value: value}},
	}
}

func basicHeader(encoded string) foundAuthorization {
	username, password := encoded, encoded
	if decoded, err := base64.StdEncoding.DecodeString(encoded); err == nil {
		username, password, _ = strings.Cut(string(decoded), ":")
	}

	return basicAuthorization(usernameSetting, username, passwordSetting, password)
}

func basicAuthorization(usernameName string, username string, passwordName string, password string) foundAuthorization {
	return foundAuthorization{
		authorization: &codegen.Authorization{Kind: codegen.AuthorizationBasic, Settings: []string{usernameName, passwordName}},
		taken:         []takenValue{{setting: usernameName, value: username}, {setting: passwordName, value: password}},
	}
}

// postmanAuthorization reads the auth block of a request, the zero value for
// none.
func postmanAuthorization(auth *postmanAuth) foundAuthorization {
	if auth == nil {
		return foundAuthorization{}
	}

	switch kind := strings.ToLower(strings.TrimSpace(auth.Type)); kind {
	case "", "noauth":
		return foundAuthorization{}
	case "bearer":
		token := findPostmanAuthValue(auth.Bearer, "token")
		return headerValue(authorizationHeader, bearerPrefix, settingOf(token, tokenSetting), token)
	case "basic":
		username := findPostmanAuthValue(auth.Basic, "username")
		password := findPostmanAuthValue(auth.Basic, "password")
		return basicAuthorization(settingOf(username, usernameSetting), username, settingOf(password, passwordSetting), password)
	case "apikey":
		return postmanAPIKey(auth.APIKey)
	case "oauth2":
		return postmanOAuth2(auth.OAuth2)
	case "jwt":
		return postmanJWT(auth.JWT)
	default:
		return foundAuthorization{unsupported: kind + " authorization"}
	}
}

func postmanAPIKey(attributes []postmanAuthAttr) foundAuthorization {
	name := findPostmanAuthValue(attributes, "key")
	if name == "" {
		return foundAuthorization{unsupported: "apikey authorization without a name"}
	}
	fallback := apiKeySetting
	if !postmanReference.MatchString(name) {
		fallback = codegen.SettingName(name, apiKeySetting)
	}
	value := findPostmanAuthValue(attributes, "value")
	found := headerValue(name, "", settingOf(value, fallback), value)
	if strings.EqualFold(findPostmanAuthValue(attributes, "in"), "query") {
		found.authorization.Kind = codegen.AuthorizationQuery
	}

	return found
}

func postmanOAuth2(attributes []postmanAuthAttr) foundAuthorization {
	token := findPostmanAuthValue(attributes, "accessToken")
	if strings.EqualFold(findPostmanAuthValue(attributes, "tokenType"), "mac") {
		return foundAuthorization{unsupported: "oauth2 mac authorization", taken: []takenValue{{value: token}}}
	}
	found := headerValue(authorizationHeader, headerPrefixOf(attributes), settingOf(token, tokenSetting), token)
	if strings.EqualFold(findPostmanAuthValue(attributes, "addTokenTo"), "queryParams") {
		found.authorization.Kind = codegen.AuthorizationQuery
		found.authorization.Name, found.authorization.Prefix = "access_token", ""
	}

	return found
}

// headerPrefixOf returns the word before a token with its space: Bearer for a
// block that does not say, nothing for one that says so.
func headerPrefixOf(attributes []postmanAuthAttr) string {
	prefix, found := lookupPostmanAuthValue(attributes, "headerPrefix")
	switch {
	case !found:
		return bearerPrefix
	case prefix == "":
		return ""
	default:
		return prefix + " "
	}
}

// postmanJWT reads a jwt block. A signature the project cannot make leaves a
// ready token in its place.
func postmanJWT(attributes []postmanAuthAttr) foundAuthorization {
	authorization := &codegen.Authorization{Kind: codegen.AuthorizationHeader, Name: authorizationHeader, Prefix: headerPrefixOf(attributes)}
	if strings.EqualFold(findPostmanAuthValue(attributes, "addTokenTo"), "queryParam") {
		authorization.Kind, authorization.Prefix = codegen.AuthorizationQuery, ""
		authorization.Name = findPostmanAuthValue(attributes, "queryParamKey")
		if authorization.Name == "" {
			authorization.Name = tokenSetting
		}
	}

	signature, taken, reason := readSignature(attributes)
	if reason != "" {
		authorization.Settings = []string{tokenSetting}
		keys := []takenValue{{value: findPostmanAuthValue(attributes, "secret")}, {value: findPostmanAuthValue(attributes, "privateKey")}}
		return foundAuthorization{authorization: authorization, unsupported: "jwt signature " + reason, taken: keys}
	}
	authorization.Signature = signature

	return foundAuthorization{authorization: authorization, taken: taken}
}

// readSignature returns the signature of a jwt block with the values its
// settings take the place of, or why the project cannot make it.
func readSignature(attributes []postmanAuthAttr) (*codegen.Signature, []takenValue, string) {
	attribute := func(name string) string { return findPostmanAuthValue(attributes, name) }

	algorithm := attribute("algorithm")
	if algorithm == "" {
		algorithm = signingAlgorithms[0]
	}
	if !slices.Contains(signingAlgorithms, algorithm) {
		return nil, nil, "with " + algorithm
	}

	header, payload := attribute("header"), attribute("payload")
	value := attribute("privateKey")
	setting := jwtKeyFileSetting
	if strings.HasPrefix(algorithm, "HS") {
		if strings.EqualFold(attribute("isSecretBase64Encoded"), "true") {
			return nil, nil, "with a base64 secret"
		}
		value = attribute("secret")
		setting = settingOf(value, jwtSecretSetting)
	}
	for _, text := range []string{header, payload, value} {
		for _, match := range postmanReference.FindAllStringSubmatch(text, -1) {
			if strings.HasPrefix(match[1], "$") {
				return nil, nil, "with the dynamic variable " + match[1]
			}
		}
	}

	if payload == "" {
		payload = "{}"
	}
	claims, valid := readTemplate(payload)
	if !valid {
		return nil, nil, "of a payload that is no JSON"
	}
	fields := map[string]any{}
	if header != "" {
		read, _ := readTemplate(header)
		object, isObject := read.(map[string]any)
		if !isObject {
			return nil, nil, "of a header that is no JSON object"
		}
		fields = object
	}
	if hasLiteralSecret(claims) || hasLiteralSecret(fields) {
		return nil, nil, "with a secret in its claims"
	}
	if strings.Contains(header+payload, "#{") {
		return nil, nil, "of a text with #{"
	}

	signature := &codegen.Signature{Algorithm: algorithm, Key: setting}
	taken := []takenValue{{setting: setting, value: value}}
	for _, match := range postmanReference.FindAllStringSubmatch(header+payload, -1) {
		taken = append(taken, takenValue{setting: settingOf(match[0], jwtClaimSetting), value: match[0]})
	}
	header = bindSettings(signature, header)
	signature.Payload = bindSettings(signature, payload)
	if len(fields) > 0 {
		merged, err := withAlgorithm(header, algorithm)
		if err != nil {
			return nil, nil, "of a header that is no JSON object"
		}
		signature.Header = merged
	}

	return signature, taken, ""
}

// bindSettings writes #{setting} for every {{name}} of a text and adds the
// setting to the signature.
func bindSettings(signature *codegen.Signature, text string) string {
	return postmanReference.ReplaceAllStringFunc(text, func(reference string) string {
		name := settingOf(reference, jwtClaimSetting)
		if !slices.Contains(signature.Settings, name) {
			signature.Settings = append(signature.Settings, name)
		}
		return "#{" + name + "}"
	})
}

// readTemplate reads a JSON text with {{name}} in it.
func readTemplate(text string) (any, bool) {
	var value any
	err := json.Unmarshal([]byte(postmanReference.ReplaceAllString(text, referenceStandIn)), &value)

	return value, err == nil
}

// hasLiteralSecret reports whether a claim named as a secret has a text of its
// own.
func hasLiteralSecret(value any) bool {
	switch current := value.(type) {
	case map[string]any:
		for name, claim := range current {
			text, isText := claim.(string)
			if isText && namesSecret(name) && strings.Trim(text, referenceStandIn) != "" {
				return true
			}
			if hasLiteralSecret(claim) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(current, hasLiteralSecret)
	}

	return false
}

func namesSecret(name string) bool {
	return slices.ContainsFunc(codegen.SplitWords(name), func(word string) bool {
		word = strings.ToLower(word)
		return strings.HasSuffix(word, "secret") || strings.HasSuffix(word, "password") || word == "passwd" || word == "pwd"
	})
}

// withAlgorithm returns the header of a JWT with its alg field.
func withAlgorithm(header string, algorithm string) (string, error) {
	var fields map[string]any
	decoder := json.NewDecoder(strings.NewReader(header))
	decoder.UseNumber()
	if err := decoder.Decode(&fields); err != nil {
		return "", fmt.Errorf("decode jwt header: %w", err)
	}
	fields["alg"] = algorithm
	merged, err := json.Marshal(fields)
	if err != nil {
		return "", fmt.Errorf("encode jwt header: %w", err)
	}

	return string(merged), nil
}
