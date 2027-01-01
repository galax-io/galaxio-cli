package parser

import (
	"cmp"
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
// number outside a string, and inside one a text no source is likely to have.
const referenceStandIn = "90000000000000001"

const secretInClaims = "with a secret in its claims"

// credentialAttributes are the attributes of the auth blocks of Postman that
// hold a credential, beside the value of an API key.
var credentialAttributes = []string{
	"accessKey", "accessToken", "authKey", "clientSecret", "clientToken", "consumerSecret", "password", "privateKey",
	"refreshToken", "secret", "secretKey", "sessionToken", "token", "tokenSecret",
}

// plainClaims are claims of OpenID Connect and of common servers whose names
// look like those of secrets and whose values are none.
var plainClaims = []string{"auth_time", "session_state", "sid", "token_type", "token_use"}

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
	// countsEmpty tells that an empty value is one the setting is given.
	countsEmpty bool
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
		if taken.setting == "" || taken.value == "" && !taken.countsEmpty {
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

// markCredentials names every variable of a value that holds a credential, and
// the setting that stands for it: the one made of its name, when the value is
// that variable alone.
func markCredentials(spec *codegen.Spec, taken takenValue) {
	_, whole := wholeReference(taken.value)
	for _, match := range postmanReference.FindAllStringSubmatch(taken.value, -1) {
		if spec.CredentialVariables == nil {
			spec.CredentialVariables = make(map[string]string)
		}
		setting := ""
		if whole && codegen.SettingName(match[1], "") == taken.setting {
			setting = taken.setting
		}
		if spec.CredentialVariables[match[1]] == "" {
			spec.CredentialVariables[match[1]] = setting
		}
	}
}

// markPostmanAuth names the variables of every credential of an auth block,
// whether a request is sent with it or not.
func markPostmanAuth(spec *codegen.Spec, auth *postmanAuth) {
	if auth == nil {
		return
	}
	for _, attributes := range [][]postmanAuthAttr{
		auth.Bearer, auth.Basic, auth.OAuth2, auth.JWT, auth.Digest, auth.AWSv4,
		auth.Hawk, auth.NTLM, auth.OAuth1, auth.EdgeGrid, auth.ASAP,
	} {
		for _, attribute := range attributes {
			key := strings.TrimSpace(attribute.Key)
			if slices.ContainsFunc(credentialAttributes, func(name string) bool { return strings.EqualFold(name, key) }) {
				markCredentials(spec, takenValue{value: postmanAuthRawValue(attribute.Value)})
			}
		}
	}
	markCredentials(spec, takenValue{value: findPostmanAuthValue(auth.APIKey, "value")})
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

// dropHeaders removes the headers of a name and returns their values, which
// hold credentials.
func dropHeaders(request *codegen.Request, name string) []takenValue {
	var dropped []takenValue
	request.Headers = slices.DeleteFunc(request.Headers, func(header codegen.Header) bool {
		if !strings.EqualFold(header.Name, name) {
			return false
		}
		dropped = append(dropped, takenValue{value: header.Value.Text})
		return true
	})

	return dropped
}

// dropQuery removes the query parameters of a name and returns their values,
// which hold credentials.
func dropQuery(request *codegen.Request, name string) []takenValue {
	var dropped []takenValue
	request.Params = slices.DeleteFunc(request.Params, func(param codegen.Param) bool {
		if param.In != "query" || param.Name != name {
			return false
		}
		dropped = append(dropped, takenValue{value: param.Value.Text})
		return true
	})

	return dropped
}

// takeAuthorizationHeader removes the Authorization headers of a request and
// returns the authorization the first one with a value writes.
func takeAuthorizationHeader(request *codegen.Request) foundAuthorization {
	index := slices.IndexFunc(request.Headers, func(header codegen.Header) bool {
		return isAuthorizationHeader(header) && strings.TrimSpace(header.Value.Text) != ""
	})
	if index < 0 {
		return foundAuthorization{}
	}
	header := request.Headers[index]
	found := headerAuthorization(header.Name, strings.TrimSpace(header.Value.Text))
	found.taken = append(found.taken, dropHeaders(request, authorizationHeader)...)

	return found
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
		return foundAuthorization{unsupported: scheme + " authorization", taken: []takenValue{{value: value}}}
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
		taken: []takenValue{
			{setting: usernameName, value: username},
			{setting: passwordName, value: password, countsEmpty: username != ""},
		},
	}
}

// postmanAuthorization reads the auth block of a request, the zero value for
// none.
func postmanAuthorization(auth *postmanAuth) foundAuthorization {
	if !auth.applies() {
		return foundAuthorization{}
	}

	kind := strings.ToLower(strings.TrimSpace(auth.Type))
	found := readPostmanAuth(kind, auth)
	if sent := found.authorization; sent != nil && postmanReference.MatchString(sent.Name+sent.Prefix) {
		return foundAuthorization{unsupported: kind + " authorization with a variable in its name or prefix"}
	}

	return found
}

// readPostmanAuth reads an auth block by its kind.
func readPostmanAuth(kind string, auth *postmanAuth) foundAuthorization {
	switch kind {
	case "noauth":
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
		var left []takenValue
		for _, name := range []string{"header", "payload"} {
			left = append(left, takenValue{value: findPostmanAuthValue(attributes, name)})
		}
		return foundAuthorization{authorization: authorization, unsupported: "jwt signature " + reason, taken: left}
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
	for _, match := range postmanReference.FindAllStringSubmatch(header+payload, -1) {
		if strings.HasPrefix(match[1], "$") {
			return nil, nil, "with the dynamic variable " + match[1]
		}
	}
	for _, match := range postmanReference.FindAllStringSubmatch(value, -1) {
		if strings.HasPrefix(match[1], "$") {
			return nil, nil, "with a dynamic variable in its key"
		}
	}

	if payload == "" {
		payload = "{}"
	}
	if _, reason := readTemplate("payload", payload); reason != "" {
		return nil, nil, reason
	}
	var fields map[string]any
	if header != "" {
		read, reason := readTemplate("header", header)
		if reason != "" {
			return nil, nil, reason
		}
		if !json.Valid([]byte(postmanReference.ReplaceAllString(header, "x"))) {
			return nil, nil, "of a header with a variable outside a text"
		}
		fields = read
	}
	if strings.Contains(header+payload, "#{") {
		return nil, nil, "of a text with #{"
	}

	signature := &codegen.Signature{Algorithm: algorithm, Key: setting}
	bound := bindSettings(signature, header)
	signature.Payload = bindSettings(signature, payload)
	if len(fields) > 0 {
		merged, err := withAlgorithm(bound, algorithm)
		if err != nil {
			return nil, nil, "of a header that is no JSON object"
		}
		signature.Header = merged
	}
	signature.Settings = slices.DeleteFunc(signature.Settings, func(name string) bool {
		return !strings.Contains(signature.Header+signature.Payload, "#{"+name+"}")
	})

	taken := []takenValue{{setting: setting, value: value}}
	for _, match := range postmanReference.FindAllStringSubmatch(header+payload, -1) {
		if name := settingOf(match[0], jwtClaimSetting); slices.Contains(signature.Settings, name) {
			taken = append(taken, takenValue{setting: name, value: match[0]})
		}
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

// readTemplate reads the header or the payload of a token, a JSON object with
// {{name}} in it, and returns why the project cannot sign it, empty for nothing.
func readTemplate(part string, text string) (map[string]any, string) {
	standing := postmanReference.ReplaceAllString(text, referenceStandIn)
	unreadable := "of a " + part + " that is no JSON object"
	var object map[string]any
	if json.Unmarshal([]byte(standing), &object) != nil || object == nil {
		return nil, unreadable
	}
	decoder := json.NewDecoder(strings.NewReader(standing))
	decoder.UseNumber()
	reason, err := claimProblem(decoder, false)
	if err != nil {
		return nil, unreadable
	}

	return object, reason
}

// claimProblem reads a JSON value token by token, so that a claim written twice
// is read twice, and returns why the project cannot sign it: a claim named as a
// secret with a value of its own, or a text that Gatling would not send as it
// is. secret tells that the value is under such a name.
func claimProblem(decoder *json.Decoder, secret bool) (string, error) {
	token, err := decoder.Token()
	if err != nil {
		return "", fmt.Errorf("read jwt claim: %w", err)
	}

	switch value := token.(type) {
	case json.Delim:
		return membersProblem(decoder, value == '{', secret)
	case string:
		if secret && strings.ReplaceAll(value, referenceStandIn, "") != "" {
			return secretInClaims, nil
		}
		return textProblem(value), nil
	case json.Number:
		if secret && value.String() != referenceStandIn {
			return secretInClaims, nil
		}
	}

	return "", nil
}

// membersProblem reads the members of an object or of a list up to its end.
func membersProblem(decoder *json.Decoder, named bool, secret bool) (string, error) {
	reason := ""
	for decoder.More() {
		under := secret
		if named {
			key, err := decoder.Token()
			if err != nil {
				return "", fmt.Errorf("read jwt claim name: %w", err)
			}
			name, _ := key.(string)
			reason = cmp.Or(reason, textProblem(name))
			under = secret || isSecretClaim(name)
		}
		found, err := claimProblem(decoder, under)
		if err != nil {
			return "", err
		}
		reason = cmp.Or(reason, found)
	}
	if _, err := decoder.Token(); err != nil {
		return "", fmt.Errorf("read jwt claims: %w", err)
	}

	return reason, nil
}

// textProblem returns why a decoded text of a token cannot be sent as it is:
// Gatling reads #{ as the start of an expression, and no expression after a
// backslash.
func textProblem(text string) string {
	switch {
	case strings.Contains(text, "#{"):
		return "of a text with #{"
	case strings.Contains(text, `\`+referenceStandIn):
		return "of a text with a backslash before a variable"
	default:
		return ""
	}
}

func isSecretClaim(name string) bool {
	return codegen.IsSecretName(name) && !slices.Contains(plainClaims, name)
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
