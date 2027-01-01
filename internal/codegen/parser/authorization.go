package parser

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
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

// unnamedText is why a token with {{ that is no variable is not signed.
const unnamedText = "of a text with {{ that names no variable"

// A generated project writes the values of the registered claims of a JWT
// (RFC 7519, section 4.1) and of these parameters of its header (RFC 7515,
// section 4.1) as the source does. Any other value is given by a run.
var (
	registeredClaims     = []string{"iss", "sub", "aud", "exp", "nbf", "iat", "jti"}
	registeredParameters = []string{"alg", "typ", "cty", "kid"}
)

// credentialAttributes are the attributes of the auth blocks of Postman that
// hold a credential, beside the value of an API key.
var credentialAttributes = []string{
	"accessKey", "accessToken", "authKey", "clientSecret", "clientToken", "consumerSecret", "password", "privateKey",
	"refreshToken", "secret", "secretKey", "sessionToken", "token", "tokenSecret",
}

// tokenRequestAttributes are the attributes of an oauth2 block that list what a
// request for a token sends.
var tokenRequestAttributes = []string{"authRequestParams", "tokenRequestParams", "refreshRequestParams"}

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
	// isTemplate tells that the value is the JSON of a token, where a {{ and a }}
	// can stand in two texts and name no variable between them.
	isTemplate bool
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
		if taken.isTemplate && spansTexts(match[1]) {
			continue
		}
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

// spansTexts tells that what stands between {{ and }} holds a quote: it runs
// from one text of a JSON into another and names no variable.
func spansTexts(name string) bool {
	return strings.Contains(name, `"`)
}

// markPostmanAuth names the variables of every credential of an auth block,
// whether a request is sent with it or not: those of its credential attributes,
// of the header and the payload of a token, and of the secret parameters of a
// request for a token.
func markPostmanAuth(spec *codegen.Spec, auth *postmanAuth) {
	if auth == nil {
		return
	}
	for _, attributes := range [][]postmanAuthAttr{
		auth.Bearer, auth.Basic, auth.OAuth2, auth.JWT, auth.Digest, auth.AWSv4,
		auth.Hawk, auth.NTLM, auth.OAuth1, auth.EdgeGrid, auth.ASAP,
	} {
		for _, attribute := range attributes {
			if isCredentialAttribute(strings.TrimSpace(attribute.Key)) {
				markCredentials(spec, takenValue{value: postmanAuthRawValue(attribute.Value)})
			}
		}
	}
	for _, attribute := range auth.APIKey {
		if hasKey(attribute, "value") {
			markCredentials(spec, takenValue{value: postmanAuthRawValue(attribute.Value)})
		}
	}
	for _, attribute := range auth.JWT {
		if hasKey(attribute, "header") || hasKey(attribute, "payload") {
			markCredentials(spec, takenValue{value: postmanAuthRawValue(attribute.Value), isTemplate: true})
		}
	}
	for _, name := range tokenRequestAttributes {
		markTokenRequest(spec, findPostmanAuthValue(auth.OAuth2, name))
	}
}

// markTokenRequest names the variables of the secret parameters of a request for
// a token, a list of keys and values.
func markTokenRequest(spec *codegen.Spec, list string) {
	var params []postmanAuthAttr
	if json.Unmarshal([]byte(list), &params) != nil {
		return
	}
	for _, param := range params {
		if codegen.IsSecretName(param.Key) || isCredentialAttribute(param.Key) {
			markCredentials(spec, takenValue{value: postmanAuthRawValue(param.Value)})
		}
	}
}

// hasKey tells whether an attribute of an auth block is the one of a name.
func hasKey(attribute postmanAuthAttr, name string) bool {
	return strings.EqualFold(strings.TrimSpace(attribute.Key), name)
}

func isCredentialAttribute(name string) bool {
	return slices.ContainsFunc(credentialAttributes, func(attribute string) bool { return strings.EqualFold(attribute, name) })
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
			left = append(left, takenValue{value: findPostmanAuthValue(attributes, name), isTemplate: true})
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
		if spansTexts(match[1]) {
			return nil, nil, unnamedText
		}
		if strings.HasPrefix(match[1], "$") {
			return nil, nil, "with a dynamic variable in its claims"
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
	claims, reason := readTemplate("payload", payload)
	if reason != "" {
		return nil, nil, reason
	}
	var parameters tokenTemplate
	if header != "" {
		if parameters, reason = readTemplate("header", header); reason != "" {
			return nil, nil, reason
		}
	}
	if strings.Contains(header+payload, "#{") {
		return nil, nil, "of a text with #{"
	}

	signature := &codegen.Signature{Algorithm: algorithm, Key: setting}
	taken := []takenValue{{setting: setting, value: value}}
	if len(parameters.members) > 0 {
		parameters.members = withAlgorithm(parameters.members, algorithm)
		members, replaced := parameters.signed(registeredParameters)
		signature.Header = bindSettings(signature, parameters.text(members))
		taken = append(taken, replaced...)
	}
	members, replaced := claims.signed(registeredClaims)
	signature.Payload = bindSettings(signature, claims.text(members))
	taken = append(taken, replaced...)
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

// tokenTemplate is the header or the payload of a token, a JSON object read with a
// stand-in in the place of every {{name}}.
type tokenTemplate struct {
	members []member
	// start begins every stand-in: digits the source does not hold.
	start string
	// pairs are the stand-ins, each before what it stands for.
	pairs []string
}

// member is a member of a token template, with its value as the source writes it.
type member struct {
	name  string
	value json.RawMessage
}

// readTemplate reads the header or the payload of a token and returns why the
// project cannot sign it, empty for nothing.
func readTemplate(part string, text string) (tokenTemplate, string) {
	result := tokenTemplate{start: standInStart(text)}
	standing := postmanReference.ReplaceAllStringFunc(text, result.standIn)
	unreadable := "of a " + part + " that is no JSON object"
	if !json.Valid([]byte(standing)) {
		return tokenTemplate{}, unreadable
	}
	members, err := readMembers(standing)
	if err != nil {
		return tokenTemplate{}, unreadable
	}
	if slices.ContainsFunc(members, func(read member) bool { return postmanReference.MatchString(read.name) }) {
		return tokenTemplate{}, unnamedText
	}
	result.members = members

	return result, textsProblem(standing, result.start)
}

// standInStart returns what begins the stand-ins of a text, a number that JSON
// reads outside a string and inside one: the first that the text does not hold.
func standInStart(text string) string {
	for attempt := 0; ; attempt++ {
		if start := fmt.Sprintf("9%013d", attempt); !strings.Contains(text, start) {
			return start
		}
	}
}

// standIn returns what takes the place of reference until the template is
// written.
func (t *tokenTemplate) standIn(reference string) string {
	placeholder := fmt.Sprintf("%s%06d", t.start, len(t.pairs)/2)
	t.pairs = append(t.pairs, placeholder, reference)

	return placeholder
}

// signed returns the members as the project signs them: one with a registered
// name and a plain value, and one without a value of its own, as the source
// writes it; any other one as a setting of its name, whose value a run gives.
// The values of the source those settings take the place of come with them.
func (t *tokenTemplate) signed(registered []string) ([]member, []takenValue) {
	var taken []takenValue
	members := slices.Clone(t.members)
	for i, current := range members {
		if slices.Contains(registered, current.name) && isPlain(current.value) || !t.holdsOwnValue(current.value) {
			continue
		}
		name := strings.NewReplacer(t.pairs...).Replace(current.name)
		setting := codegen.SettingName(jwtClaimSetting+" "+name, jwtClaimSetting)
		taken = append(taken, takenValue{setting: setting, value: strings.NewReplacer(t.pairs...).Replace(string(current.value))})
		written := t.standIn("{{" + setting + "}}")
		if bytes.HasPrefix(current.value, []byte(`"`)) {
			written = `"` + written + `"`
		}
		members[i].value = json.RawMessage(written)
	}

	return members, taken
}

// text writes members as a compact JSON object with its {{name}}.
func (t *tokenTemplate) text(members []member) string {
	var object strings.Builder
	object.WriteByte('{')
	for i, current := range members {
		if i > 0 {
			object.WriteByte(',')
		}
		object.WriteString(quoteJSON(current.name) + ":" + string(current.value))
	}
	object.WriteByte('}')
	written := object.String()
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(written)); err == nil {
		written = compact.String()
	}

	return strings.NewReplacer(t.pairs...).Replace(written)
}

// quoteJSON returns a text as a string of JSON, with <, > and & as they are.
func quoteJSON(text string) string {
	var quoted bytes.Buffer
	encoder := json.NewEncoder(&quoted)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(text); err != nil {
		return `""`
	}

	return strings.TrimSuffix(quoted.String(), "\n")
}

// readMembers reads the members of a JSON object in their order, one written
// twice as often as it is written.
func readMembers(object string) ([]member, error) {
	decoder := json.NewDecoder(strings.NewReader(object))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return nil, errors.New("no json object")
	}
	var members []member
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, fmt.Errorf("read jwt claim name: %w", err)
		}
		name, _ := key.(string)
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, fmt.Errorf("read jwt claim: %w", err)
		}
		members = append(members, member{name: name, value: value})
	}

	return members, nil
}

// isPlain tells whether a value is a text, a number or a list of them, which is
// what the registered claims hold.
func isPlain(value json.RawMessage) bool {
	decoder := json.NewDecoder(bytes.NewReader(value))
	decoder.UseNumber()
	var read any
	if err := decoder.Decode(&read); err != nil {
		return false
	}
	list, isList := read.([]any)
	if !isList {
		list = []any{read}
	}

	return !slices.ContainsFunc(list, func(item any) bool {
		switch item.(type) {
		case string, json.Number, nil:
			return false
		default:
			return true
		}
	})
}

// holdsOwnValue tells whether a value holds a number, a boolean or a text
// beside the stand-ins in it. Every member of an object counts, also one written
// twice.
func (t *tokenTemplate) holdsOwnValue(value json.RawMessage) bool {
	blanks := make([]string, 0, len(t.pairs))
	for i := 0; i < len(t.pairs); i += 2 {
		blanks = append(blanks, t.pairs[i], "")
	}
	decoder := json.NewDecoder(bytes.NewReader(value))
	decoder.UseNumber()

	return readsOwnValue(decoder, strings.NewReplacer(blanks...))
}

// readsOwnValue tells it of the value decoder reads next, whose stand-ins
// blank removes. A value that cannot be read counts as one.
func readsOwnValue(decoder *json.Decoder, blank *strings.Replacer) bool {
	token, err := decoder.Token()
	if err != nil {
		return true
	}
	switch read := token.(type) {
	case nil:
		return false
	case string, json.Number:
		return blank.Replace(fmt.Sprint(read)) != ""
	case json.Delim:
		found := false
		for decoder.More() {
			if read == '{' {
				if _, err := decoder.Token(); err != nil {
					return true
				}
			}
			found = readsOwnValue(decoder, blank) || found
		}
		_, err := decoder.Token()

		return found || err != nil
	default:
		return true
	}
}

// textsProblem returns why a text of a token, a name or a value, cannot be sent
// as it is: Gatling reads #{ as the start of an expression, and no expression
// after a backslash.
func textsProblem(object string, start string) string {
	decoder := json.NewDecoder(strings.NewReader(object))
	decoder.UseNumber()
	reason := ""
	for {
		token, err := decoder.Token()
		if err != nil {
			return reason
		}
		text, ok := token.(string)
		switch {
		case !ok:
		case strings.Contains(text, "#{"):
			reason = cmp.Or(reason, "of a text with #{")
		case strings.Contains(text, `\`+start):
			reason = cmp.Or(reason, "of a text with a backslash before a variable")
		}
	}
}

// withAlgorithm returns the parameters of the header of a JWT with its alg.
func withAlgorithm(members []member, algorithm string) []member {
	value := json.RawMessage(quoteJSON(algorithm))
	found := false
	for i := range members {
		if members[i].name == "alg" {
			members[i].value, found = value, true
		}
	}
	if !found {
		members = slices.Insert(members, 0, member{name: "alg", value: value})
	}

	return members
}
