package renderer

import (
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

type actionsTemplateData struct {
	Package    string
	ObjectName string
	Requests   []actionsRequestTemplateData
}

type actionsRequestTemplateData struct {
	Code     string
	Comments []string
}

type feederTemplateData struct {
	Package    string
	Source     string
	ObjectName string
	ValueName  string
	Entries    [][]string
}

type scenarioTemplateData struct {
	Package      string
	CasesImport  string
	FeederImport string
	ObjectName   string
	Chain        string
	Scenario     string
}

type allScenarioTemplateData struct {
	Package     string
	CasesImport string
	ObjectName  string
	Scenario    string
}

type authActionsTemplateData struct {
	Package string
	Schemes []codegen.AuthScheme
	// Values are the values the object reads, and Authorize the value that gives
	// them to a virtual user, empty for the placeholder.
	Values    []string
	Authorize string
	Signs     bool
}

// maxColumns is the longest line the scalafmt of the project template leaves in
// one piece.
const maxColumns = 128

// expression is a piece of Scala: a call with arguments, or a text that is not
// broken into lines.
type expression struct {
	text string
	call bool
	args []expression
}

func plain(text string) expression {
	return expression{text: text}
}

func call(name string, args ...expression) expression {
	return expression{text: name, call: true, args: args}
}

// quoted returns a string of Scala with variables.
func quoted(text fragments) expression {
	return plain(scalaString(text.String()))
}

func (e expression) String() string {
	if !e.call {
		return e.text
	}
	args := make([]string, 0, len(e.args))
	for _, arg := range e.args {
		args = append(args, arg.String())
	}

	return e.text + "(" + strings.Join(args, ", ") + ")"
}

// format returns the lines of the expression after prefix and before suffix, as
// scalafmt leaves them: a call that does not fit into a line has every argument
// on a line of its own.
func (e expression) format(prefix string, indent int, suffix string) string {
	line := prefix + e.String() + suffix
	if !e.call || columns(line) <= maxColumns {
		return line
	}

	var builder strings.Builder
	builder.WriteString(prefix + e.text + "(\n")
	for _, arg := range e.args {
		builder.WriteString(arg.format(strings.Repeat(" ", indent+2), indent+2, ",") + "\n")
	}
	builder.WriteString(strings.Repeat(" ", indent) + ")" + suffix)

	return builder.String()
}

// columns returns the width of a line as the JVM counts it.
func columns(line string) int {
	return len(utf16.Encode([]rune(line)))
}

// formatChain returns the value called name: the first expression and the calls
// on it, each on its line.
func formatChain(name string, first expression, calls ...expression) string {
	lines := []string{first.format("  val "+name+" = ", 2, "")}
	for _, current := range calls {
		lines = append(lines, current.format("    .", 4, ""))
	}

	return strings.Join(lines, "\n")
}

// requestCode builds the code of one request.
type requestCode struct {
	name       string
	label      string
	variables  *groupVariables
	collection collection
	calls      []pendingCall
	body       fragments
	bodyFile   string
	// attributes are the values of the session the authorization sends.
	attributes []string
}

// pendingCall is a call whose arguments have variables without a settled name.
type pendingCall func() expression

// projectCode is what the requests of a project are built with.
type projectCode struct {
	basePath   string
	collection collection
	plan       authorizationPlan
}

// buildRequest reads the parts of a request into variables and calls.
func (p projectCode) buildRequest(request codegen.Request, name string, variables *groupVariables) *requestCode {
	request.Path = strings.ReplaceAll(request.Path, "#", "%23")
	result := &requestCode{
		name:       name,
		label:      requestLabel(request),
		variables:  variables,
		collection: p.collection,
	}
	if request.Authorization != nil {
		result.attributes = p.plan.attributes(*request.Authorization)
	}

	address := result.address(joinURLPath(p.basePath, request.Path), request.Params)
	result.addMethod(request.Method, address)
	result.addParams(request)
	result.addBody(request)
	result.addCheck(request.Responses)

	return result
}

// code returns the request as a value of Scala.
func (r *requestCode) code() string {
	calls := make([]expression, 0, len(r.calls))
	for _, current := range r.calls {
		calls = append(calls, current())
	}

	return formatChain(r.name, call("http", plain(scalaString(r.label))), calls...)
}

func (r *requestCode) add(name string, args ...fragments) {
	r.calls = append(r.calls, func() expression {
		expressions := make([]expression, 0, len(args))
		for _, arg := range args {
			expressions = append(expressions, quoted(arg))
		}
		return call(name, expressions...)
	})
}

func (r *requestCode) addPlain(text string) {
	r.calls = append(r.calls, func() expression { return plain(text) })
}

func (r *requestCode) addMethod(method string, address fragments) {
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead, http.MethodOptions:
		r.add(strings.ToLower(method), address)
	default:
		r.add("httpRequest", textOf(method), address)
	}
}

func (r *requestCode) addParams(request codegen.Request) {
	var cookies fragments
	for _, param := range request.Params {
		switch strings.ToLower(param.In) {
		case "query":
			r.add("queryParam", r.literalText("query", param.Name, param.Name), r.param("query", param))
		case "cookie":
			separator := ""
			if len(cookies) > 0 {
				separator = "; "
			}
			cookies = append(cookies, r.literalText("cookie", param.Name, separator+param.Name+"=")...)
			cookies = append(cookies, r.param("cookie", param)...)
		}
	}

	inQuery := request.Authorization != nil && request.Authorization.Kind == codegen.AuthorizationQuery
	if inQuery {
		r.addAuthorization(*request.Authorization)
	}

	hasContentType := false
	for _, header := range request.Headers {
		hasContentType = hasContentType || strings.EqualFold(header.Name, "Content-Type")
		r.add("header", r.literalText("header", header.Name, header.Name), r.header(header))
	}
	if !hasContentType && request.MediaType != "" && request.Body != nil {
		r.add("header", textOf("Content-Type"), r.literalText("header", "Content-Type", request.MediaType))
	}
	if request.Authorization != nil && !inQuery {
		r.addAuthorization(*request.Authorization)
	}
	if len(cookies) > 0 {
		r.add("header", textOf("Cookie"), cookies)
	}
}

func (r *requestCode) addBody(request codegen.Request) {
	if codegen.IsForm(request.MediaType) {
		r.addForm(request)
		return
	}
	if request.Body == nil {
		return
	}

	if !hasBodyFile(request) {
		text := fragments{{variable: r.textBody(request.Body)}}
		r.calls = append(r.calls, func() expression { return call("body", call("StringBody", quoted(text))) })
		return
	}
	isJSON := codegen.IsJSON(request.MediaType)
	if request.Body.Raw != "" {
		r.body = r.recordedBody(request.Body, isJSON)
	} else {
		r.body = r.describedBody(request.Body)
	}

	r.bodyFile = r.name + ".txt"
	if isJSON {
		r.bodyFile = r.name + ".json"
	}
	r.calls = append(r.calls, func() expression {
		return call("body", call("ElFileBody", plain(scalaString(path.Join("bodies", r.bodyFile)))))
	})
	if isJSON {
		r.addPlain("asJson")
	}
}

// hasBodyFile tells whether the body of a request is a file: a recorded text or
// a JSON.
func hasBodyFile(request codegen.Request) bool {
	return request.Body != nil && !codegen.IsForm(request.MediaType) && (request.Body.Raw != "" || codegen.IsJSON(request.MediaType))
}

func (r *requestCode) addForm(request codegen.Request) {
	multipart := codegen.BaseMediaType(request.MediaType) == codegen.MediaTypeMultipart
	for _, param := range request.Params {
		if !strings.EqualFold(param.In, "formData") {
			continue
		}
		method := "formParam"
		if multipart && param.Type == typeFile {
			method = "formUpload"
		}
		r.add(method, r.literalText("form", param.Name, param.Name), r.param("form", param))
	}
	if multipart {
		r.addPlain("asMultipartForm")
		return
	}
	r.addPlain("asFormUrlEncoded")
}

func (r *requestCode) addCheck(responses []codegen.Response) {
	status := expectedStatus(responses)
	if status == 0 {
		return
	}
	if status/100 == 3 {
		r.addPlain("disableFollowRedirect")
	}
	r.addPlain("check(status is " + strconv.Itoa(status) + ")")
}

// expectedStatus returns the recorded status, or else the first success the
// specification describes, or else the first redirect, or 0.
func expectedStatus(responses []codegen.Response) int {
	redirect := 0
	for _, response := range responses {
		status, err := strconv.Atoi(response.StatusCode)
		if err != nil {
			continue
		}
		if response.Recorded || status/100 == 2 {
			return status
		}
		if status/100 == 3 && redirect == 0 {
			redirect = status
		}
	}

	return redirect
}

// param returns the value of a parameter.
func (r *requestCode) param(in string, param codegen.Param) fragments {
	return r.textIn(part{
		request: r.label, in: in, label: param.Name, key: param.Name, name: codegen.LowerCamel(param.Name),
		typ: param.Type, format: param.Format, value: param.Value, minimum: param.Minimum, maximum: param.Maximum, secret: param.Secret,
	}, param.Value)
}

// header returns the value of a header. The recorded type of a content stays in
// the code: the content and its type go together.
func (r *requestCode) header(header codegen.Header) fragments {
	p := part{
		request: r.label, in: "header", label: header.Name, key: header.Name, name: codegen.LowerCamel(header.Name),
		typ: header.Type, format: header.Format, value: header.Value, minimum: header.Minimum, maximum: header.Maximum,
		secret: header.Secret, hint: header.Hint,
	}
	if strings.EqualFold(header.Name, "Content-Type") && p.isRecorded() {
		return r.replaceReferences(p, header.Value)
	}

	return r.textIn(p, header.Value)
}

// authorizationSchemes are the words before a secret that are no secret.
var authorizationSchemes = setOf("", "basic", "bearer", "token")

// textIn returns the value of a part: one variable, or the text of a collection
// with the variables it names.
func (r *requestCode) textIn(p part, value codegen.Value) fragments {
	if value.Origin != codegen.OriginVariable || !referencePattern.MatchString(value.Text) {
		return fragments{{variable: r.variables.use(r.name, p)}}
	}

	around := strings.ToLower(strings.TrimSpace(referencePattern.ReplaceAllString(value.Text, "")))
	if _, known := authorizationSchemes[around]; !known && (p.secret || codegen.IsSecretName(p.key)) {
		p.secret, p.value = true, codegen.Value{}
		return fragments{{variable: r.variables.use(r.name, p)}}
	}

	return r.replaceReferences(p, value)
}

// text returns a text of the specification that is no value of one variable.
func (r *requestCode) text(in string, label string, value codegen.Value) fragments {
	return r.replaceReferences(part{request: r.label, in: in, label: label, key: label}, value)
}

// literalText returns a text that stays in the code.
func (r *requestCode) literalText(in string, label string, text string) fragments {
	return r.text(in, label, codegen.Value{Text: text, Origin: codegen.OriginRecorded})
}

// replaceReferences returns a text with variables: those a collection names, and
// the one that stands for the start of an expression of Gatling, which the text
// has as it is.
func (r *requestCode) replaceReferences(p part, value codegen.Value) fragments {
	p.value.Origin = value.Origin
	var result fragments
	rest := value.Text
	for value.Origin == codegen.OriginVariable {
		match := referencePattern.FindStringSubmatchIndex(rest)
		if match == nil {
			break
		}
		result = append(result, r.beforeVariable(p, r.escapeExpressions(p, rest[:match[0]]))...)
		result = append(result, fragment{variable: r.reference(p, rest[match[2]:match[3]])})
		rest = rest[match[1]:]
	}

	return append(result, r.escapeExpressions(p, rest)...)
}

func (r *requestCode) escapeExpressions(p part, text string) fragments {
	var result fragments
	for {
		before, after, found := strings.Cut(text, expressionStart)
		if !found {
			return append(result, fragment{text: before})
		}
		result = append(result, r.beforeVariable(p, textOf(before))...)
		result = append(result, fragment{variable: r.constant(p, "expressionStart", expressionStart)})
		text = after
	}
}

// beforeVariable returns a text that a variable follows. Gatling takes no
// variable after a backslash, so the backslashes at the end of the text come
// from a variable of their own.
func (r *requestCode) beforeVariable(p part, text fragments) fragments {
	last := &text[len(text)-1]
	kept := strings.TrimRight(last.text, `\`)
	backslashes := last.text[len(kept):]
	if backslashes == "" {
		return text
	}
	last.text = kept

	return append(text, fragment{variable: r.constant(p, "backslash", backslashes)})
}

// constant returns the variable called name that stands for a piece of the text
// of p which Gatling would not read as it is.
func (r *requestCode) constant(p part, name string, text string) *variable {
	p.name, p.key, p.typ, p.format, p.secret = name, "", typeString, "", false
	p.value.Text = text

	return r.variables.use(r.name, p)
}

// reference returns the variable of a collection called name, used in p.
func (r *requestCode) reference(p part, name string) *variable {
	if setting, found := r.collection.settings[name]; found {
		return &variable{name: setting}
	}
	p.name, p.key, p.typ, p.format = codegen.LowerCamel(name), name, typeString, ""
	p.value, p.secret = r.collection.resolve(name)
	p.hint = ""
	p.undefined = p.value.Origin == ""

	return r.variables.use(r.name, p)
}

var pathParameterPattern = regexp.MustCompile(`\{([^{}]*)\}`)

// address returns the path of a request with a variable for every parameter. A
// parameter the specification does not describe has no value.
func (r *requestCode) address(text string, params []codegen.Param) fragments {
	var result fragments
	for {
		match := pathParameterPattern.FindStringSubmatchIndex(text)
		if match == nil {
			return append(result, r.literalText("path", "", text)...)
		}
		name := text[match[2]:match[3]]
		before := part{request: r.label, in: "path", value: codegen.Value{Origin: codegen.OriginRecorded}}
		result = append(result, r.beforeVariable(before, r.literalText("path", "", text[:match[0]]))...)
		result = append(result, r.param("path", pathParam(name, params))...)
		text = text[match[1]:]
	}
}

func pathParam(name string, params []codegen.Param) codegen.Param {
	for _, param := range params {
		if param.In == "path" && param.Name == name {
			return param
		}
	}

	return codegen.Param{Name: name, In: "path", Type: typeString}
}

func joinURLPath(basePath string, requestPath string) string {
	basePath = strings.TrimSpace(basePath)
	requestPath = strings.TrimSpace(requestPath)

	switch {
	case basePath == "":
		return requestPath
	case requestPath == "":
		return basePath
	default:
		return strings.TrimRight(basePath, "/") + "/" + strings.TrimLeft(requestPath, "/")
	}
}

func requestLabel(request codegen.Request) string {
	return strings.TrimSpace(request.Method) + " " + strings.TrimSpace(request.Path)
}

func pascalCase(value string) string {
	var builder strings.Builder
	for _, word := range codegen.SplitWords(value) {
		builder.WriteString(codegen.UpperFirst(strings.ToLower(word)))
	}
	return builder.String()
}
