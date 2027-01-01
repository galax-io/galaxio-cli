package renderer

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

const (
	// expressionStart is the text Gatling reads as the start of a variable.
	expressionStart = "#{"

	typeString = "string"
	typeFile   = "file"

	noteNoValue = "the specification has no value"
	noteSecret  = "a secret, put your own"
	noteNoType  = "no type, write an object as a Map"
)

// part is a part of a request that takes its value from a variable.
type part struct {
	// request is the method and the path of the request.
	request string
	// in is path, query, header, cookie, form or body.
	in string
	// label is the name in the specification, empty for a whole body, and key
	// the last part of it, which tells a secret.
	label string
	key   string
	// name is the name of the variable, before anything else takes it.
	name    string
	typ     string
	format  string
	value   codegen.Value
	minimum *float64
	maximum *float64
	secret  bool
	hint    string
	// undefined tells that a collection names a variable it does not define.
	undefined bool
}

// place names a part in a comment.
func (p part) place() string {
	place := p.request + ", " + p.in
	if p.label != "" {
		place += " " + strconv.Quote(p.label)
	}

	return oneLine(place)
}

// isRecorded tells whether the value was taken from a real exchange and not from
// a published description.
func (p part) isRecorded() bool {
	return p.value.Origin == codegen.OriginRecorded || p.value.Origin == codegen.OriginVariable
}

// certainty orders the values one variable can get from its parts.
type certainty int

const (
	// madeUp is a value built from the type.
	madeUp certainty = iota
	// missing is a value only the user knows.
	missing
	// described is a value of the specification.
	described
)

// choice is the value chosen for a part: a literal of Scala, unless it is
// missing, and the comment on it.
type choice struct {
	certainty certainty
	literal   string
	note      string
	// hidden tells that the value was recorded, and left out as a secret.
	hidden bool
	// tooLong tells that the specification has a value the code cannot hold.
	tooLong bool
}

var originNotes = map[codegen.Origin]string{
	codegen.OriginExample:  "example from the specification",
	codegen.OriginDefault:  "default from the specification",
	codegen.OriginEnum:     "first value of the enum",
	codegen.OriginRecorded: "recorded in the HAR",
	codegen.OriginVariable: "value from the collection",
}

// choose returns the value of p. A secret of a description is published with it;
// a recorded one is not repeated.
func (p part) choose() choice {
	secret := p.secret || p.format == "password" || isSecretName(p.key)
	if p.value.Origin != "" && (!secret || !p.isRecorded()) {
		literal, ok := scalaLiteral(p.typ, p.value.Text)
		if !ok {
			return choice{certainty: missing, note: noteNoValue, tooLong: true}
		}
		return choice{certainty: described, literal: literal, note: originNotes[p.value.Origin]}
	}

	if secret {
		note := noteSecret
		if p.hint != "" {
			note += ", as " + p.hint
		}
		return choice{certainty: missing, note: note, hidden: p.secret || p.isRecorded()}
	}
	literal, ok := p.makeUp()
	switch {
	case !ok && p.in == "body" && p.typ == "":
		return choice{certainty: missing, note: noteNoType}
	case !ok || p.in == "path" || p.undefined:
		return choice{certainty: missing, note: noteNoValue}
	}

	kind := p.typ
	if p.format != "" {
		kind += " (" + p.format + ")"
	}

	return choice{certainty: madeUp, literal: literal, note: oneLine("made up from the type " + kind)}
}

var madeUpStrings = map[string]string{
	"date":      "2026-01-01",
	"date-time": "2026-01-01T00:00:00Z",
	"uuid":      "00000000-0000-4000-8000-000000000001",
	"email":     "user@example.com",
	"uri":       "https://example.com",
}

// makeUp returns a value of the type and the format, the same every time.
func (p part) makeUp() (string, bool) {
	switch p.typ {
	case "integer":
		return p.madeUpNumber(1, math.Ceil, math.Floor), true
	case "number":
		same := func(value float64) float64 { return value }
		return p.madeUpNumber(1.5, same, same), true
	case "boolean":
		return "true", true
	case typeString:
		if text, found := madeUpStrings[p.format]; found {
			return scalaString(text), true
		}
		return scalaString("text"), true
	default:
		return "", false
	}
}

func (p part) madeUpNumber(value float64, up func(float64) float64, down func(float64) float64) string {
	if p.minimum != nil && value < *p.minimum {
		value = up(*p.minimum)
	}
	if p.maximum != nil && value > *p.maximum {
		value = down(*p.maximum)
	}
	literal, _ := scalaLiteral(p.typ, strconv.FormatFloat(value, 'f', -1, 64))

	return literal
}

var (
	secretWords = setOf(
		"authorization", "auth", "token", "jwt", "secret", "password", "passwd", "pwd", "session", "sid",
		"credential", "credentials", "apikey", "csrf", "xsrf",
	)
	secretPairs    = setOf("api key", "subscription key", "private key", "access key")
	secretSuffixes = []string{"token", "password", "secret", "sessionid", "sessid", "apikey"}
)

// isSecretName tells whether a name is one of a secret.
func isSecretName(name string) bool {
	words := codegen.SplitWords(name)
	for i := range words {
		words[i] = strings.ToLower(words[i])
	}
	for i, word := range words {
		if _, found := secretWords[word]; found {
			return true
		}
		if i > 0 {
			if _, found := secretPairs[words[i-1]+" "+word]; found {
				return true
			}
		}
		if slices.ContainsFunc(secretSuffixes, func(suffix string) bool { return strings.HasSuffix(word, suffix) }) {
			return true
		}
	}

	return false
}

// variable is a value the parts of one group share.
type variable struct {
	name string
	base string
	part
	choice
	// places are the parts it stands in, first the one its value is from.
	places []string
}

// accepts tells whether another part, with the value found for it, can use the
// variable: when the values are the same or one of the two has none. A secret
// that was left out takes no value of another part.
func (v *variable) accepts(p part, found choice) bool {
	if v.typ != p.typ || v.format != p.format || v.hidden != found.hidden {
		return false
	}

	return v.certainty != found.certainty || v.literal == found.literal
}

func (v *variable) add(p part, found choice) {
	place := p.place()
	if found.certainty > v.certainty {
		v.part, v.choice = p, found
		v.places = slices.Insert(v.places, 0, place)
		return
	}
	if !slices.Contains(v.places, place) {
		v.places = append(v.places, place)
	}
}

// sameValue tells whether two groups can call their variables alike.
func (v *variable) sameValue(other *variable) bool {
	return v.certainty != missing && other.certainty != missing &&
		v.typ == other.typ && v.format == other.format && v.literal == other.literal
}

// entry returns the lines of the variable in the file of values.
func (v *variable) entry() []string {
	lines := make([]string, 0, len(v.places)+1)
	for i, place := range v.places {
		switch {
		case i > 0:
			lines = append(lines, "// "+place)
		case v.certainty == missing:
			lines = append(lines, "// TODO "+place+": "+v.note)
		default:
			lines = append(lines, "// "+place+": "+v.note)
		}
	}
	if v.certainty == missing {
		return append(lines, "// "+scalaString(v.name)+` -> "",`)
	}

	return append(lines, scalaString(v.name)+" -> "+v.literal+",")
}

// groupVariables are the variables of one group in the order of their parts.
type groupVariables struct {
	variables []*variable
	// reserved are the names the session already has, which no variable takes.
	reserved map[string]struct{}
	// byBase holds the variables by base, and names the names they have.
	byBase   map[string][]*variable
	names    map[string]struct{}
	warnings []string
}

func newGroupVariables(reserved map[string]struct{}) *groupVariables {
	return &groupVariables{reserved: reserved, byBase: make(map[string][]*variable), names: make(map[string]struct{})}
}

// use returns the variable of p, which is a part of the request called request.
func (g *groupVariables) use(request string, p part) *variable {
	if p.name == "" {
		p.name = "value"
	}
	found := p.choose()
	if found.tooLong {
		g.warnings = append(g.warnings, fmt.Sprintf("%s: the value of %s is longer than %d bytes and is not generated",
			p.request, strings.TrimPrefix(p.place(), p.request+", "), maxLiteralBytes))
	}

	for _, current := range g.byBase[p.name] {
		if current.accepts(p, found) {
			current.add(p, found)
			return current
		}
	}

	name := p.name
	if g.has(name) {
		name = freeName(request+codegen.UpperFirst(name), g.has)
	}
	created := &variable{name: name, base: p.name, part: p, choice: found, places: []string{p.place()}}
	g.variables = append(g.variables, created)
	g.byBase[p.name] = append(g.byBase[p.name], created)
	g.names[name] = struct{}{}

	return created
}

func (g *groupVariables) has(name string) bool {
	if _, found := g.reserved[name]; found {
		return true
	}
	_, found := g.names[name]
	return found
}

func (g *groupVariables) rename(current *variable, name string) {
	delete(g.names, current.name)
	current.name = name
	g.names[name] = struct{}{}
}

// separate gives the variables of different groups different names, unless their
// values are the same: a user passes every group with one session, so a value of
// one group would stay for the next.
func separate(names []groupNames, groups []*groupVariables) {
	taken := make(map[string]*variable)
	for i, group := range groups {
		for _, current := range group.variables {
			if other, found := taken[current.name]; found && !current.sameValue(other) {
				group.rename(current, freeName(codegen.LowerFirst(names[i].object)+codegen.UpperFirst(current.name), func(name string) bool {
					_, found := taken[name]
					return found || group.has(name)
				}))
			}
			taken[current.name] = current
		}
	}
}

// fragment is a piece of generated text: a text as it is, or a variable.
type fragment struct {
	text     string
	variable *variable
	// asJSON writes the value of the variable as JSON.
	asJSON bool
}

// fragments is a text with variables whose names are not settled yet.
type fragments []fragment

func textOf(text string) fragments {
	return fragments{{text: text}}
}

func (f fragments) String() string {
	var builder strings.Builder
	for _, current := range f {
		switch {
		case current.variable == nil:
			builder.WriteString(current.text)
		case current.asJSON:
			builder.WriteString(expressionStart + current.variable.name + ".jsonStringify()}")
		default:
			builder.WriteString(expressionStart + current.variable.name + "}")
		}
	}

	return builder.String()
}

// referencePattern finds the variables of a Postman collection in a text.
var referencePattern = regexp.MustCompile(`\{\{\s*([^{}]*?)\s*\}\}`)

// collection holds the variables of a Postman collection.
type collection struct {
	values  map[string]codegen.Value
	secrets map[string]struct{}
	// expanded holds the variables expand has read.
	expanded map[string]expansion
	// settings are the variables that a setting of the run stands for, by their
	// names.
	settings map[string]string
}

// expansion is the text of a variable with its own variables replaced. It is
// not known when one of them is not defined or leads back to the variable.
type expansion struct {
	text  string
	known bool
}

// collectVariables finds the variables of a collection that are secret: by their
// name, by one place where they are used, or by a variable made of them.
func collectVariables(spec *codegen.Spec) collection {
	result := collection{values: spec.Variables, secrets: make(map[string]struct{}), expanded: make(map[string]expansion)}
	for name := range spec.CredentialVariables {
		result.markSecret(name)
	}
	for name := range spec.Variables {
		if isSecretName(name) {
			result.markSecret(name)
		}
	}
	for _, group := range spec.Groups {
		for _, request := range group.Requests {
			for _, param := range request.Params {
				if param.Secret || isSecretName(param.Name) {
					result.markReferences(param.Value)
				}
			}
			for _, header := range request.Headers {
				if header.Secret || isSecretName(header.Name) {
					result.markReferences(header.Value)
				}
			}
			if request.Body != nil && request.Body.Value.Origin == codegen.OriginVariable {
				for _, name := range secretReferences(request.Body.Raw) {
					result.markSecret(name)
				}
			}
		}
	}

	return result
}

func (c collection) markReferences(value codegen.Value) {
	if value.Origin != codegen.OriginVariable {
		return
	}
	for _, match := range referencePattern.FindAllStringSubmatch(value.Text, -1) {
		c.markSecret(match[1])
	}
}

func (c collection) markSecret(name string) {
	if _, found := c.secrets[name]; found {
		return
	}
	c.secrets[name] = struct{}{}
	c.markReferences(c.values[name])
}

// resolve returns the value of a variable, whose own variables are replaced, and
// whether it is a secret. An empty value is none: Postman exports a variable
// without its current value so.
func (c collection) resolve(name string) (codegen.Value, bool) {
	if c.leadsToSecret(name, make(map[string]struct{})) {
		return codegen.Value{}, true
	}
	found := c.expand(name)
	if !found.known || found.text == "" {
		return codegen.Value{}, false
	}

	return codegen.Value{Text: found.text, Origin: codegen.OriginVariable}, false
}

// leadsToSecret tells whether a variable is a secret or is made of one. The
// variables in visited were asked before.
func (c collection) leadsToSecret(name string, visited map[string]struct{}) bool {
	if _, secret := c.secrets[name]; secret || isSecretName(name) {
		return true
	}
	if _, found := visited[name]; found {
		return false
	}
	visited[name] = struct{}{}

	return slices.ContainsFunc(referencePattern.FindAllStringSubmatch(c.values[name].Text, -1), func(match []string) bool {
		return c.leadsToSecret(match[1], visited)
	})
}

// expand replaces the variables a variable is made of. Every variable is read
// once, and one that is still being read is not known. The code holds no text
// longer than maxLiteralBytes, so a text is cut one byte past that, which still
// tells that it is too long: a few variables made of each other would fill the
// memory.
func (c collection) expand(name string) expansion {
	if found, read := c.expanded[name]; read {
		return found
	}
	value, defined := c.values[name]
	c.expanded[name] = expansion{}
	if !defined {
		return expansion{}
	}

	var builder strings.Builder
	write := func(text string) {
		builder.WriteString(text[:min(len(text), maxLiteralBytes+1-builder.Len())])
	}
	known, rest := true, value.Text
	for {
		match := referencePattern.FindStringSubmatchIndex(rest)
		if match == nil {
			break
		}
		inner := c.expand(rest[match[2]:match[3]])
		known = known && inner.known
		write(rest[:match[0]])
		write(inner.text)
		rest = rest[match[1]:]
	}
	write(rest)
	c.expanded[name] = expansion{text: builder.String(), known: known}

	return c.expanded[name]
}

// endOfSource is the character Scala reads as the end of a source file. It ends
// a comment too.
const endOfSource = '\x1a'

// oneLine returns text without the characters that end a line comment of Scala.
func oneLine(text string) string {
	return strings.Join(strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || r == endOfSource }), " ")
}
