package renderer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

// describedBody returns the JSON of a described body.
func (r *requestCode) describedBody(body *codegen.BodySchema) fragments {
	return r.bodyValue(body, bodyPath{}, 0)
}

// bodyPath is the way to a value of a body.
type bodyPath struct {
	// label is the way as the comments write it, name the name of the variable
	// of the value, and key the name of the nearest field.
	label string
	name  string
	key   string
}

func (p bodyPath) field(name string) bodyPath {
	return bodyPath{
		label: strings.TrimPrefix(p.label+"."+name, "."),
		name:  joinCamel(p.name, codegen.LowerCamel(name)),
		key:   name,
	}
}

func (p bodyPath) element() bodyPath {
	return bodyPath{label: p.label + "[]", name: joinCamel(p.name, "item"), key: p.key}
}

func joinCamel(first string, second string) string {
	if first == "" {
		return second
	}

	return first + codegen.UpperFirst(second)
}

// bodyPart returns the part of the request at the path.
func (r *requestCode) bodyPart(path bodyPath) part {
	if path.name == "" {
		path.name = r.name + "Body"
	}

	return part{request: r.label, in: "body", label: path.label, key: path.key, name: path.name}
}

// of returns the part with the type and the value of schema.
func (p part) of(schema *codegen.BodySchema) part {
	p.typ, p.format, p.value, p.minimum, p.maximum = schema.Type, schema.Format, schema.Value, schema.Minimum, schema.Maximum
	return p
}

func (r *requestCode) bodyValue(schema *codegen.BodySchema, path bodyPath, indent int) fragments {
	switch {
	case schema.Type == "object":
		return r.bodyObject(schema, path, indent)
	case schema.Type == "array" && schema.Items == nil:
		return textOf("[]")
	case schema.Type == "array":
		result := textOf("[\n" + strings.Repeat(" ", indent+2))
		result = append(result, r.bodyValue(schema.Items, path.element(), indent+2)...)
		return append(result, fragment{text: "\n" + strings.Repeat(" ", indent) + "]"})
	}

	asJSON := schema.Type != "integer" && schema.Type != "number" && schema.Type != "boolean"

	return fragments{{variable: r.variables.use(r.name, r.bodyPart(path).of(schema)), asJSON: asJSON}}
}

// textBody returns the variable that is the whole body. A body without a type is
// a file or a text only the user can write.
func (r *requestCode) textBody(body *codegen.BodySchema) *variable {
	p := r.bodyPart(bodyPath{}).of(body)
	if p.typ == "" {
		p.typ = typeFile
	}

	return r.variables.use(r.name, p)
}

func (r *requestCode) bodyObject(schema *codegen.BodySchema, path bodyPath, indent int) fragments {
	if len(schema.Fields) == 0 {
		return textOf("{}")
	}

	result := textOf("{")
	for i, field := range schema.Fields {
		separator := ","
		if i == 0 {
			separator = ""
		}
		result = append(result, fragment{text: separator + "\n" + strings.Repeat(" ", indent+2)})
		result = append(result, r.literalText("body", field.Name, jsonString(field.Name))...)
		result = append(result, fragment{text: ": "})
		result = append(result, r.bodyValue(&field, path.field(field.Name), indent+2)...)
	}

	return append(result, fragment{text: "\n" + strings.Repeat(" ", indent) + "}"})
}

func jsonString(text string) string {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(text); err != nil {
		return strconv.Quote(text)
	}

	return strings.TrimSuffix(buffer.String(), "\n")
}

// recordedBody returns the text of a recorded body with its variables. The
// values of the fields of a JSON that are secret become variables too; with
// pretty the JSON is indented.
func (r *requestCode) recordedBody(body *codegen.BodySchema, pretty bool) fragments {
	document := parseRecordedJSON(strings.TrimSpace(body.Raw), body.Value.Origin == codegen.OriginVariable)
	if document == nil {
		return r.text("body", "", codegen.Value{Text: strings.TrimSpace(body.Raw), Origin: body.Value.Origin})
	}

	holes := make([]fragments, 0, len(document.holes))
	for _, hole := range document.holes {
		holes = append(holes, r.fillHole(hole, body.Value.Origin))
	}

	return document.fill(holes, pretty)
}

// fillHole returns what stands in a hole of a recorded JSON.
func (r *requestCode) fillHole(hole jsonHole, origin codegen.Origin) fragments {
	p := r.bodyPart(hole.path)
	switch hole.kind {
	case holeSecret:
		p.typ, p.secret = typeString, true
		return fragments{{variable: r.variables.use(r.name, p), asJSON: true}}
	case holeWhole:
		return fragments{{variable: r.reference(p, hole.text), asJSON: true}}
	case holeBare:
		return fragments{{variable: r.reference(p, hole.text)}}
	default:
		return r.replaceReferences(p, codegen.Value{Text: hole.text, Origin: origin})
	}
}

// secretReferences returns the variables of a collection that stand in the
// secret fields of a recorded JSON.
func secretReferences(raw string) []string {
	document := parseRecordedJSON(strings.TrimSpace(raw), true)
	if document == nil {
		return nil
	}

	var names []string
	for _, hole := range document.holes {
		if !hole.secret {
			continue
		}
		if hole.kind == holeWhole || hole.kind == holeBare {
			names = append(names, hole.text)
			continue
		}
		for _, match := range referencePattern.FindAllStringSubmatch(hole.text, -1) {
			names = append(names, match[1])
		}
	}

	return names
}

type holeKind int

const (
	// holeText is a text inside a string of the JSON.
	holeText holeKind = iota
	// holeWhole is a string that is one variable of the collection.
	holeWhole
	// holeBare is a variable of the collection without quotes.
	holeBare
	// holeSecret is a secret value.
	holeSecret
)

// jsonHole is a piece of a recorded JSON that a variable or a text with
// variables takes the place of.
type jsonHole struct {
	kind   holeKind
	path   bodyPath
	text   string
	secret bool
}

// recordedJSON is a JSON whose holes are marked. The mark of a hole is a string,
// so the text stays a JSON; around holeText the quotes stay.
type recordedJSON struct {
	mark  string
	text  string
	holes []jsonHole
}

// parseRecordedJSON returns the JSON objects and lists of raw, and nil for any
// other text. With references, {{name}} is a variable, also without quotes.
func parseRecordedJSON(raw string, references bool) *recordedJSON {
	if !strings.HasPrefix(raw, "{") && !strings.HasPrefix(raw, "[") {
		return nil
	}
	document := &recordedJSON{mark: "@"}
	for strings.Contains(raw, document.mark) {
		document.mark += "@"
	}
	if references {
		raw = document.quoteBareReferences(raw)
	}
	if !json.Valid([]byte(raw)) {
		return nil
	}

	walk := jsonWalk{document: document, rest: raw, references: references}
	walk.value(bodyPath{}, false)
	document.text = walk.result.String()

	return document
}

// bareMark starts the string that stands for a variable without quotes.
func (d *recordedJSON) bareMark() string {
	return `"` + d.mark + "bare:"
}

func (d *recordedJSON) quoteBareReferences(raw string) string {
	var builder strings.Builder
	inString := false
	for i := 0; i < len(raw); i++ {
		switch {
		case inString && raw[i] == '\\' && i+1 < len(raw):
			builder.WriteByte(raw[i])
			i++
		case raw[i] == '"':
			inString = !inString
		case !inString:
			if match := referencePattern.FindStringSubmatchIndex(raw[i:]); match != nil && match[0] == 0 {
				builder.WriteString(d.bareMark() + strings.Trim(jsonString(raw[i+match[2]:i+match[3]]), `"`) + `"`)
				i += match[1] - 1
				continue
			}
		}
		builder.WriteByte(raw[i])
	}

	return builder.String()
}

func (d *recordedJSON) hole(hole jsonHole) string {
	d.holes = append(d.holes, hole)
	return d.mark + strconv.Itoa(len(d.holes)-1) + d.mark
}

// fill returns the JSON with fragments in its holes.
func (d *recordedJSON) fill(holes []fragments, pretty bool) fragments {
	text := d.text
	if pretty {
		var compact, indented bytes.Buffer
		if json.Compact(&compact, []byte(text)) == nil && json.Indent(&indented, compact.Bytes(), "", "  ") == nil {
			text = indented.String()
		}
	}

	var result fragments
	for i, content := range holes {
		mark := d.mark + strconv.Itoa(i) + d.mark
		if d.holes[i].kind != holeText {
			mark = `"` + mark + `"`
		}
		before, after, _ := strings.Cut(text, mark)
		result = append(result, fragment{text: before})
		result = append(result, content...)
		text = after
	}

	return append(result, fragment{text: text})
}

// jsonWalk copies a valid JSON and marks its holes.
type jsonWalk struct {
	document   *recordedJSON
	references bool
	rest       string
	result     strings.Builder
}

// take copies the next size bytes.
func (w *jsonWalk) take(size int) {
	w.result.WriteString(w.rest[:size])
	w.rest = w.rest[size:]
}

func (w *jsonWalk) space() {
	w.take(len(w.rest) - len(strings.TrimLeft(w.rest, " \t\r\n")))
}

// value copies one value. A value in a secret field is secret.
func (w *jsonWalk) value(path bodyPath, secret bool) {
	w.space()
	switch w.rest[0] {
	case '{':
		w.items('}', func() {
			key := w.cutString()
			var name string
			if json.Unmarshal([]byte(key), &name) != nil {
				name = key
			}
			w.writeString(path, key, false)
			w.space()
			w.take(1)
			w.value(path.field(name), secret || codegen.IsSecretName(name))
		})
	case '[':
		w.items(']', func() { w.value(path.element(), secret) })
	case '"':
		w.stringValue(path, secret)
	default:
		w.scalar(path, secret)
	}
	w.space()
}

// items copies what stands between two brackets, item by item.
func (w *jsonWalk) items(end byte, item func()) {
	w.take(1)
	w.space()
	for w.rest[0] != end {
		if w.rest[0] == ',' {
			w.take(1)
			w.space()
		}
		item()
	}
	w.take(1)
}

// cutString removes a string with its quotes.
func (w *jsonWalk) cutString() string {
	end := 1
	for w.rest[end] != '"' {
		if w.rest[end] == '\\' {
			end++
		}
		end++
	}
	text := w.rest[:end+1]
	w.rest = w.rest[end+1:]

	return text
}

func (w *jsonWalk) stringValue(path bodyPath, secret bool) {
	quoted := w.cutString()
	if name, bare := strings.CutPrefix(quoted, w.document.bareMark()); bare && w.references {
		w.writeHole(jsonHole{kind: holeBare, path: path, text: strings.TrimSuffix(name, `"`), secret: secret})
		return
	}
	text := quoted[1 : len(quoted)-1]
	if match := referencePattern.FindStringSubmatch(text); w.references && match != nil && match[0] == text {
		w.writeHole(jsonHole{kind: holeWhole, path: path, text: match[1], secret: secret})
		return
	}
	if secret && text != "" {
		w.writeHole(jsonHole{kind: holeSecret, path: path, text: text, secret: true})
		return
	}
	w.writeString(path, quoted, secret)
}

func (w *jsonWalk) writeHole(hole jsonHole) {
	w.result.WriteString(`"` + w.document.hole(hole) + `"`)
}

// writeString writes a string, whose text is a hole when it has something for
// Gatling to read.
func (w *jsonWalk) writeString(path bodyPath, quoted string, secret bool) {
	text := quoted[1 : len(quoted)-1]
	if strings.Contains(text, expressionStart) || w.references && referencePattern.MatchString(text) {
		fmt.Fprintf(&w.result, `"%s"`, w.document.hole(jsonHole{path: path, text: text, secret: secret}))
		return
	}
	w.result.WriteString(quoted)
}

// scalar copies a number, a boolean or null. Only a number can be a secret.
func (w *jsonWalk) scalar(path bodyPath, secret bool) {
	end := strings.IndexAny(w.rest, ",]} \t\r\n")
	if end < 0 {
		end = len(w.rest)
	}
	if secret && !strings.Contains("true false null", w.rest[:end]) {
		w.writeHole(jsonHole{kind: holeSecret, path: path, text: w.rest[:end], secret: true})
		w.rest = w.rest[end:]
		return
	}
	w.take(end)
}
