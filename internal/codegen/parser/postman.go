package parser

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

type PostmanParser struct{}

var _ Parser = (*PostmanParser)(nil)

func NewPostmanParser() *PostmanParser {
	return &PostmanParser{}
}

func (p *PostmanParser) Parse(_ context.Context, data []byte) (*codegen.Spec, error) {
	var collection postmanCollection
	if err := json.Unmarshal(data, &collection); err != nil {
		return nil, fmt.Errorf("decode postman collection: %w", err)
	}
	if strings.TrimSpace(collection.Info.Name) == "" || !strings.Contains(collection.Info.Schema, "v2.1.0") {
		return nil, fmt.Errorf("decode postman collection: expected collection v2.1")
	}
	if len(collection.Items) == 0 {
		return nil, fmt.Errorf("decode postman collection: missing items")
	}

	spec := &codegen.Spec{
		Title:     collection.Info.Name,
		Version:   "2.1.0",
		Variables: make(map[string]codegen.Value, len(collection.Variables)),
	}
	for _, variable := range collection.Variables {
		key := strings.TrimSpace(variable.Key)
		if key != "" && !variable.Disabled {
			spec.Variables[key] = codegen.Value{Text: string(variable.Value), Origin: codegen.OriginVariable}
		}
	}
	authSchemes := make([]codegen.AuthScheme, 0)
	authSeen := make(map[string]struct{})
	collectPostmanAuth(authSeen, &authSchemes, "collectionAuth", collection.Auth)
	markPostmanAuth(spec, collection.Auth)

	groupOrder := make([]string, 0)
	groups := make(map[string]*codegen.Group)
	ensureGroup := func(name string) *codegen.Group {
		if group, ok := groups[name]; ok {
			return group
		}
		group := &codegen.Group{Name: name}
		groups[name] = group
		groupOrder = append(groupOrder, name)
		return group
	}

	defaultScripts := extractPreRequestScripts(collection.Events)
	taken := credentials{}
	for _, item := range collection.Items {
		if err := walkPostmanItem(item, postmanWalkContext{
			groupName:       "default",
			authScopeName:   "collection",
			inheritedAuth:   collection.Auth,
			inheritedEvents: defaultScripts,
			spec:            spec,
			ensureGroup:     ensureGroup,
			authSeen:        authSeen,
			authSchemes:     &authSchemes,
			taken:           taken,
		}); err != nil {
			return nil, err
		}
	}

	spec.AuthSchemes = authSchemes
	spec.Groups = make([]codegen.Group, 0, len(groupOrder))
	for _, name := range groupOrder {
		spec.Groups = append(spec.Groups, *groups[name])
	}
	return spec, nil
}

type postmanCollection struct {
	Info      postmanInfo       `json:"info"`
	Items     []postmanItem     `json:"item"`
	Variables []postmanVariable `json:"variable"`
	Auth      *postmanAuth      `json:"auth"`
	Events    []postmanEvent    `json:"event"`
}

type postmanInfo struct {
	Name   string `json:"name"`
	Schema string `json:"schema"`
}

type postmanVariable struct {
	Key      string      `json:"key"`
	Value    postmanText `json:"value"`
	Disabled bool        `json:"disabled"`
}

// postmanText is the value of a variable, which a collection can write as any
// JSON value.
type postmanText string

// UnmarshalJSON reads a value as its text: a number and a boolean as they are
// written, null as none.
func (t *postmanText) UnmarshalJSON(data []byte) error {
	*t = postmanText(postmanAuthRawValue(data))
	return nil
}

type postmanItem struct {
	Name    string          `json:"name"`
	Items   []postmanItem   `json:"item"`
	Request *postmanRequest `json:"request"`
	Auth    *postmanAuth    `json:"auth"`
	Events  []postmanEvent  `json:"event"`
}

type postmanRequest struct {
	Method string         `json:"method"`
	Header postmanHeaders `json:"header"`
	Body   *postmanBody   `json:"body"`
	URL    postmanURL     `json:"url"`
	Auth   *postmanAuth   `json:"auth"`
}

// UnmarshalJSON reads a request, which a collection can write as its address
// alone.
func (r *postmanRequest) UnmarshalJSON(data []byte) error {
	if _, isText := jsonText(data); isText {
		return json.Unmarshal(data, &r.URL)
	}

	type object postmanRequest

	return json.Unmarshal(data, (*object)(r))
}

// jsonText returns the text of a JSON string, and false for any other value.
func jsonText(data []byte) (string, bool) {
	var text string
	if len(data) == 0 || data[0] != '"' || json.Unmarshal(data, &text) != nil {
		return "", false
	}

	return text, true
}

type postmanHeaders []postmanHeader

// UnmarshalJSON reads headers, which a collection can write as the text of a
// request has them, one on a line.
func (h *postmanHeaders) UnmarshalJSON(data []byte) error {
	text, isText := jsonText(data)
	if !isText {
		return json.Unmarshal(data, (*[]postmanHeader)(h))
	}
	for line := range strings.Lines(text) {
		name, value, _ := strings.Cut(line, ":")
		*h = append(*h, postmanHeader{Key: strings.TrimSpace(name), Value: strings.TrimSpace(value)})
	}

	return nil
}

type postmanHeader struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	Disabled bool   `json:"disabled"`
}

type postmanBody struct {
	Mode       string             `json:"mode"`
	Raw        string             `json:"raw"`
	URLEncoded []postmanFormField `json:"urlencoded"`
	FormData   []postmanFormField `json:"formdata"`
	Options    postmanBodyOptions `json:"options"`
	Disabled   bool               `json:"disabled"`
}

type postmanFormField struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	Type     string `json:"type"`
	Disabled bool   `json:"disabled"`
}

type postmanBodyOptions struct {
	Raw struct {
		Language string `json:"language"`
	} `json:"raw"`
}

type postmanURL struct {
	Raw      string         `json:"raw"`
	Host     postmanHost    `json:"host"`
	Path     postmanPath    `json:"path"`
	Query    []postmanQuery `json:"query"`
	Protocol string         `json:"protocol"`
	Port     string         `json:"port"`
	// Variable holds the values of the :name segments of the path.
	Variable []postmanVariable `json:"variable"`
}

// UnmarshalJSON reads an address, which a collection can write as one text. The
// host and the path of the text stand where those of an object do.
func (u *postmanURL) UnmarshalJSON(data []byte) error {
	text, isText := jsonText(data)
	if !isText {
		type object postmanURL

		return json.Unmarshal(data, (*object)(u))
	}

	u.Raw = text
	address, _, _ := strings.Cut(strings.TrimSpace(text), "#")
	address, _, _ = strings.Cut(address, "?")
	if _, rest, found := strings.Cut(address, "://"); found {
		address = rest
	}
	host, path, _ := strings.Cut(address, "/")
	u.Host, u.Path = postmanHost{host}, strings.Split(path, "/")

	return nil
}

type postmanHost []string

// UnmarshalJSON reads a host, which is a text or a list of its parts.
func (h *postmanHost) UnmarshalJSON(data []byte) error {
	if text, isText := jsonText(data); isText {
		*h = postmanHost{text}
		return nil
	}

	return json.Unmarshal(data, (*[]string)(h))
}

type postmanPath []string

// UnmarshalJSON reads a path, which is a text or a list of its segments. A
// segment is a text or an object with one.
func (p *postmanPath) UnmarshalJSON(data []byte) error {
	if text, isText := jsonText(data); isText {
		*p = strings.Split(text, "/")
		return nil
	}

	var segments []json.RawMessage
	if err := json.Unmarshal(data, &segments); err != nil {
		return err
	}
	for _, segment := range segments {
		text, isText := jsonText(segment)
		if !isText {
			var object struct {
				Value string `json:"value"`
			}
			if err := json.Unmarshal(segment, &object); err != nil {
				return err
			}
			text = object.Value
		}
		*p = append(*p, text)
	}

	return nil
}

type postmanQuery struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	Disabled bool   `json:"disabled"`
}

type postmanEvent struct {
	Listen string        `json:"listen"`
	Script postmanScript `json:"script"`
}

type postmanScript struct {
	Exec postmanLines `json:"exec"`
}

type postmanLines []string

// UnmarshalJSON reads a script, which is a text or a list of its lines.
func (l *postmanLines) UnmarshalJSON(data []byte) error {
	if text, isText := jsonText(data); isText {
		*l = strings.Split(text, "\n")
		return nil
	}

	return json.Unmarshal(data, (*[]string)(l))
}

type postmanAuth struct {
	Type   string              `json:"type"`
	Bearer []postmanAuthAttr   `json:"bearer"`
	APIKey []postmanAuthAttr   `json:"apikey"`
	OAuth2 []postmanAuthAttr   `json:"oauth2"`
	Basic  []postmanAuthAttr   `json:"basic"`
	JWT    looseAuthAttributes `json:"jwt"`
	// The blocks of the kinds no request carries hold credentials too.
	Digest   looseAuthAttributes `json:"digest"`
	AWSv4    looseAuthAttributes `json:"awsv4"`
	Hawk     looseAuthAttributes `json:"hawk"`
	NTLM     looseAuthAttributes `json:"ntlm"`
	OAuth1   looseAuthAttributes `json:"oauth1"`
	EdgeGrid looseAuthAttributes `json:"edgegrid"`
	ASAP     looseAuthAttributes `json:"asap"`
}

// looseAuthAttributes are the attributes of a block whose shape fails no
// collection: a list of keys and values, as version 2.1 writes it, or an object,
// as version 2.0 does. Anything else holds none.
type looseAuthAttributes []postmanAuthAttr

// UnmarshalJSON reads either shape and returns no error.
func (a *looseAuthAttributes) UnmarshalJSON(data []byte) error {
	var list []postmanAuthAttr
	if json.Unmarshal(data, &list) == nil {
		*a = list
		return nil
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(data, &object) != nil {
		return nil
	}
	for _, key := range slices.Sorted(maps.Keys(object)) {
		*a = append(*a, postmanAuthAttr{Key: key, Value: object[key]})
	}

	return nil
}

// applies tells whether a block says how a request is sent. Postman inherits
// over one without a type.
func (a *postmanAuth) applies() bool {
	return a != nil && strings.TrimSpace(a.Type) != ""
}

type postmanAuthAttr struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

type postmanWalkContext struct {
	groupName       string
	authScopeName   string
	inheritedAuth   *postmanAuth
	inheritedEvents []string
	spec            *codegen.Spec
	ensureGroup     func(string) *codegen.Group
	authSeen        map[string]struct{}
	authSchemes     *[]codegen.AuthScheme
	taken           credentials
}

func walkPostmanItem(item postmanItem, ctx postmanWalkContext) error {
	currentAuth := ctx.inheritedAuth
	currentScope := ctx.authScopeName
	markPostmanAuth(ctx.spec, item.Auth)
	if item.Auth.applies() {
		currentAuth = item.Auth
		currentScope = codegen.LowerCamel(item.Name)
		if currentScope == "" {
			currentScope = "item"
		}
		collectPostmanAuth(ctx.authSeen, ctx.authSchemes, currentScope+"Auth", item.Auth)
	}

	currentEvents := append([]string{}, ctx.inheritedEvents...)
	currentEvents = append(currentEvents, extractPreRequestScripts(item.Events)...)

	if len(item.Items) > 0 {
		groupName := codegen.LowerCamel(item.Name)
		if groupName == "" {
			groupName = ctx.groupName
		}
		for _, child := range item.Items {
			if err := walkPostmanItem(child, postmanWalkContext{
				groupName:       groupName,
				authScopeName:   currentScope,
				inheritedAuth:   currentAuth,
				inheritedEvents: currentEvents,
				spec:            ctx.spec,
				ensureGroup:     ctx.ensureGroup,
				authSeen:        ctx.authSeen,
				authSchemes:     ctx.authSchemes,
				taken:           ctx.taken,
			}); err != nil {
				return err
			}
		}
		return nil
	}

	if item.Request == nil {
		return nil
	}

	markPostmanAuth(ctx.spec, item.Request.Auth)
	request, found := buildPostmanRequest(item, currentAuth, currentEvents, ctx.spec)
	ctx.taken.apply(ctx.spec, &request, found)
	ctx.ensureGroup(ctx.groupName).Requests = append(ctx.ensureGroup(ctx.groupName).Requests, request)
	if item.Request.Auth != nil {
		scope := codegen.LowerCamel(item.Name)
		if scope == "" {
			scope = "request"
		}
		collectPostmanAuth(ctx.authSeen, ctx.authSchemes, scope+"Auth", item.Request.Auth)
	}
	return nil
}

func buildPostmanRequest(item postmanItem, inheritedAuth *postmanAuth, inheritedEvents []string, spec *codegen.Spec) (codegen.Request, foundAuthorization) {
	requestName := codegen.LowerCamel(item.Name)
	if requestName == "" {
		requestName = "request"
	}

	address := readPostmanAddress(item.Request.URL, spec.Variables)
	req := codegen.Request{
		Method:  strings.ToUpper(strings.TrimSpace(item.Request.Method)),
		Path:    address.path,
		Name:    requestName,
		Summary: item.Name,
		Params:  address.params,
	}
	if req.Method == "" {
		req.Method = "GET"
	}

	for _, script := range inheritedEvents {
		req.Comments = append(req.Comments, "TODO prerequest script: "+script)
	}

	for _, header := range item.Request.Header {
		key := strings.TrimSpace(header.Key)
		if header.Disabled && strings.EqualFold(key, authorizationHeader) {
			markCredentials(spec, takenValue{value: header.Value})
		}
		if key == "" || header.Disabled {
			continue
		}
		if strings.EqualFold(key, "Cookie") {
			req.Params = append(req.Params, secretCookies(header.Value)...)
			continue
		}
		req.Headers = append(req.Headers, codegen.Header{
			Name:  key,
			Type:  "string",
			Value: codegen.Value{Text: header.Value, Origin: codegen.OriginVariable},
		})
	}

	left := addPostmanBody(&req, item.Request.Body)
	auth := item.Request.Auth
	if !auth.applies() {
		auth = inheritedAuth
	}
	for _, part := range left {
		spec.Warnings = append(spec.Warnings, fmt.Sprintf("%s %s: the %s is not generated", req.Method, req.Path, part))
	}

	return req, addPostmanAuth(&req, auth)
}

// addPostmanBody adds the body of a request and returns what it leaves out: the
// fields of a form become parameters, a text becomes a body.
func addPostmanBody(request *codegen.Request, body *postmanBody) []string {
	if body == nil || body.Disabled {
		return nil
	}

	switch body.Mode {
	case "urlencoded":
		addPostmanForm(request, codegen.MediaTypeForm, body.URLEncoded)
	case "formdata":
		addPostmanForm(request, codegen.MediaTypeMultipart, body.FormData)
	case "raw", "":
		request.Body = recordedBody(body.Raw, codegen.OriginVariable)
		if request.Body != nil {
			request.MediaType = recordedMediaType("", request.Headers, request.Body.Raw)
			if hasHeader(request.Headers, "Content-Type") {
				if codegen.IsForm(request.MediaType) {
					return addPostmanRawForm(request)
				}
				break
			}
			if declared, known := postmanLanguages[body.Options.Raw.Language]; known {
				request.MediaType = requestMediaType(declared)
			}
		}
	default:
		return []string{body.Mode + " body"}
	}

	return nil
}

// addPostmanRawForm reads a raw body written as a form into its fields, so that
// a secret is told by the name of its field, and returns what it leaves out.
func addPostmanRawForm(request *codegen.Request) []string {
	text := request.Body.Raw
	request.Body = nil

	var pairs []recordedPair
	if codegen.BaseMediaType(request.MediaType) == codegen.MediaTypeMultipart {
		pairs = multipartPairs(request.MediaType, text)
	} else {
		pairs = decodePairs(text)
	}
	if len(pairs) == 0 {
		return []string{"raw form body"}
	}
	request.Params = append(request.Params, recordedParams("formData", pairs, codegen.OriginVariable)...)

	return nil
}

// postmanLanguages are the content types of the languages of a raw body.
var postmanLanguages = map[string]string{
	"json":       "application/json",
	"xml":        "application/xml",
	"html":       "text/html",
	"javascript": "application/javascript",
	"text":       "text/plain",
}

func hasHeader(headers []codegen.Header, name string) bool {
	return slices.ContainsFunc(headers, func(header codegen.Header) bool { return strings.EqualFold(header.Name, name) })
}

func addPostmanForm(request *codegen.Request, mediaType string, fields []postmanFormField) {
	var pairs []recordedPair
	for _, field := range fields {
		if field.Key != "" && !field.Disabled {
			pairs = append(pairs, recordedPair{name: field.Key, value: field.Value, file: field.Type == "file"})
		}
	}
	if len(pairs) == 0 {
		return
	}
	request.MediaType = mediaType
	request.Params = append(request.Params, recordedParams("formData", pairs, codegen.OriginVariable)...)
}

// postmanAddress is where a request goes, with its path and query parameters.
type postmanAddress struct {
	path   string
	params []codegen.Param
}

// readPostmanAddress reads the path alone when the host is a variable of the
// collection, which gives way to baseUrl, and otherwise the whole address
// without its query, its fragment, its user and its password.
func readPostmanAddress(source postmanURL, variables map[string]codegen.Value) postmanAddress {
	var address postmanAddress
	raw, _, _ := strings.Cut(strings.TrimSpace(source.Raw), "#")
	raw, query, _ := strings.Cut(raw, "?")

	if shouldUsePostmanRawURL(source, variables) {
		scheme, rest, found := strings.Cut(raw, "://")
		if found {
			scheme += "://"
		} else {
			scheme, rest = "", raw
		}
		host, path, _ := strings.Cut(rest, "/")
		host = host[strings.LastIndex(host, "@")+1:]
		address.path = address.text(scheme+host) + address.segments(strings.Split(path, "/"), source.Variable)
	} else {
		address.path = address.segments(source.Path, source.Variable)
	}
	if address.path == "" {
		address.path = "/"
	}

	pairs := decodePairs(query)
	if source.Query != nil {
		pairs = nil
		for _, param := range source.Query {
			if name := strings.TrimSpace(param.Key); name != "" && !param.Disabled {
				pairs = append(pairs, recordedPair{name: name, value: unescape(param.Value, url.QueryUnescape)})
			}
		}
	}
	address.params = append(address.params, recordedParams("query", pairs, codegen.OriginVariable)...)

	return address
}

// segments returns the segments of a path, each after a slash. A segment that
// starts with a colon is a parameter, whose value is among values.
func (a *postmanAddress) segments(segments []string, values []postmanVariable) string {
	var builder strings.Builder
	for _, segment := range segments {
		segment = strings.TrimSpace(segment)
		if segment == "" {
			continue
		}
		builder.WriteByte('/')
		if name, found := strings.CutPrefix(segment, ":"); found && name != "" {
			builder.WriteString("{" + name + "}")
			a.add(name, pathValue(name, values))
			continue
		}
		builder.WriteString(a.text(segment))
	}

	return builder.String()
}

func pathValue(name string, values []postmanVariable) codegen.Value {
	for _, value := range values {
		if value.Key == name && value.Value != "" {
			return codegen.Value{Text: string(value.Value), Origin: codegen.OriginVariable}
		}
	}

	return codegen.Value{}
}

var postmanReference = regexp.MustCompile(`\{\{\s*([^{}]*?)\s*\}\}`)

// text returns a part of an address with {name} for every {{name}}. A brace that
// is no variable is encoded.
func (a *postmanAddress) text(value string) string {
	encode := strings.NewReplacer("{", "%7B", "}", "%7D")
	var builder strings.Builder
	for {
		match := postmanReference.FindStringSubmatchIndex(value)
		if match == nil {
			builder.WriteString(encode.Replace(value))
			return builder.String()
		}
		name := value[match[2]:match[3]]
		builder.WriteString(encode.Replace(value[:match[0]]) + "{" + name + "}")
		a.add(name, codegen.Value{Text: "{{" + name + "}}", Origin: codegen.OriginVariable})
		value = value[match[1]:]
	}
}

func (a *postmanAddress) add(name string, value codegen.Value) {
	a.params = append(a.params, codegen.Param{Name: name, In: "path", Type: "string", Required: true, Value: value})
}

func shouldUsePostmanRawURL(u postmanURL, variables map[string]codegen.Value) bool {
	raw := strings.TrimSpace(u.Raw)
	if raw == "" {
		return false
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return true
	}
	if len(u.Host) == 1 {
		if match := postmanReference.FindStringSubmatch(u.Host[0]); match != nil && match[0] == strings.TrimSpace(u.Host[0]) {
			_, known := variables[match[1]]
			return !known
		}
	}
	return false
}

func extractPreRequestScripts(events []postmanEvent) []string {
	var scripts []string
	for _, event := range events {
		if !strings.EqualFold(event.Listen, "prerequest") {
			continue
		}
		for _, line := range event.Script.Exec {
			line = strings.TrimSpace(line)
			if line != "" {
				scripts = append(scripts, line)
			}
		}
	}
	return scripts
}

func collectPostmanAuth(seen map[string]struct{}, schemes *[]codegen.AuthScheme, key string, auth *postmanAuth) {
	if auth == nil {
		return
	}
	scheme := normalizePostmanAuth(key, auth)
	if scheme.Key == "" {
		return
	}
	dedupe := scheme.Key + "|" + scheme.Type + "|" + scheme.Name + "|" + scheme.Location
	if _, ok := seen[dedupe]; ok {
		return
	}
	seen[dedupe] = struct{}{}
	*schemes = append(*schemes, scheme)
}

func normalizePostmanAuth(key string, auth *postmanAuth) codegen.AuthScheme {
	if auth == nil {
		return codegen.AuthScheme{}
	}
	switch strings.ToLower(strings.TrimSpace(auth.Type)) {
	case "bearer":
		return codegen.AuthScheme{Key: key, Type: "bearer", Name: "Authorization", Location: "header"}
	case "apikey":
		name := findPostmanAuthValue(auth.APIKey, "key")
		location := findPostmanAuthValue(auth.APIKey, "in")
		if location == "" {
			location = "header"
		}
		return codegen.AuthScheme{Key: key, Type: "apikey", Name: name, Location: location}
	case "oauth2":
		return codegen.AuthScheme{Key: key, Type: "oauth2", Name: "Authorization", Location: "header"}
	case "basic":
		return codegen.AuthScheme{Key: key, Type: "basic", Name: "Authorization", Location: "header"}
	default:
		return codegen.AuthScheme{Key: key, Type: strings.ToLower(strings.TrimSpace(auth.Type))}
	}
}

// addPostmanAuth applies the auth block of a request over its headers and query
// parameters as Postman sends them, and returns the authorization. Without a
// block, or with one that has nothing to sign with, the Authorization header of
// the request is the authorization.
func addPostmanAuth(request *codegen.Request, auth *postmanAuth) foundAuthorization {
	found := postmanAuthorization(auth)
	if found.authorization == nil {
		if found.unsupported != "" {
			return found
		}
		return takeAuthorizationHeader(request)
	}
	if hasNothingToSign(auth) {
		if own := takeAuthorizationHeader(request); own.authorization != nil || own.unsupported != "" {
			return own
		}
	}
	found.taken = append(found.taken, clearPlaceOf(request, auth.Type, *found.authorization)...)

	return found
}

// hasNothingToSign reports whether a block lacks the token or the key that
// Postman needs: it then sends the request as written, without the block.
func hasNothingToSign(auth *postmanAuth) bool {
	switch strings.ToLower(strings.TrimSpace(auth.Type)) {
	case "bearer":
		return findPostmanAuthValue(auth.Bearer, "token") == ""
	case "oauth2":
		return findPostmanAuthValue(auth.OAuth2, "accessToken") == ""
	case "jwt":
		key := "privateKey"
		if algorithm := findPostmanAuthValue(auth.JWT, "algorithm"); algorithm == "" || strings.HasPrefix(algorithm, "HS") {
			key = "secret"
		}
		return findPostmanAuthValue(auth.JWT, key) == ""
	default:
		return false
	}
}

// clearPlaceOf removes what Postman replaces with the authorization of a block:
// for OAuth 2.0 the Authorization header and the access_token parameter, for any
// other the header or the parameter it is sent in.
func clearPlaceOf(request *codegen.Request, kind string, authorization codegen.Authorization) []takenValue {
	if strings.EqualFold(strings.TrimSpace(kind), "oauth2") {
		return append(dropHeaders(request, authorizationHeader), dropQuery(request, "access_token")...)
	}

	switch authorization.Kind {
	case codegen.AuthorizationQuery:
		return dropQuery(request, authorization.Name)
	case codegen.AuthorizationBasic:
		return dropHeaders(request, authorizationHeader)
	default:
		return dropHeaders(request, authorization.Name)
	}
}

func findPostmanAuthValue(attrs []postmanAuthAttr, key string) string {
	value, _ := lookupPostmanAuthValue(attrs, key)
	return value
}

// lookupPostmanAuthValue returns the value of an attribute, and whether the
// block has one: null is none.
func lookupPostmanAuthValue(attrs []postmanAuthAttr, key string) (string, bool) {
	for _, attr := range attrs {
		if hasKey(attr, key) && len(attr.Value) > 0 && string(attr.Value) != "null" {
			return strings.TrimSpace(postmanAuthRawValue(attr.Value)), true
		}
	}
	return "", false
}

func postmanAuthRawValue(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}

	var asString string
	if err := json.Unmarshal(raw, &asString); err == nil {
		return asString
	}

	var asArray []string
	if err := json.Unmarshal(raw, &asArray); err == nil {
		return strings.Join(asArray, ",")
	}

	return string(raw)
}
