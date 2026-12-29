package parser

import (
	"reflect"
	"slices"
	"testing"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

const orderSchema = `"schema":{"type":"object","properties":{"item":{"type":"string"}}}`

func TestSwaggerParserParseNamesTheMediaTypeOfABody(t *testing.T) {
	t.Parallel()

	for mediaType, want := range map[string]string{
		"application/json":             "",
		"*/*":                          "",
		"application/*":                "",
		"application/merge-patch+json": "application/merge-patch+json",
		"application/xml":              "application/xml",
	} {
		_, request := parseV3Body(t, mediaType, orderSchema)
		if request.MediaType != want || request.Body == nil {
			t.Errorf("media type of %s = %q with body %v, want %q and a body", mediaType, request.MediaType, request.Body, want)
		}
	}
}

func TestSwaggerParserParsePrefersJSONAmongTheMediaTypes(t *testing.T) {
	t.Parallel()

	request := parseV3(t, "3.0.3", `"requestBody":{"content":{"application/xml":{`+orderSchema+`},"application/json":{`+orderSchema+`}}}`).Groups[0].Requests[0]

	if request.MediaType != "" {
		t.Errorf("media type = %q, want that of JSON", request.MediaType)
	}
}

func TestSwaggerParserParseReadsTheMediaTypeOfSwagger2FromConsumes(t *testing.T) {
	t.Parallel()

	const (
		body = `"parameters":[{"name":"body","in":"body",` + orderSchema + `}]`
		form = `"parameters":[{"name":"user","in":"formData","type":"string"}]`
		file = `"parameters":[{"name":"photo","in":"formData","type":"file"}]`
	)
	for _, tt := range []struct {
		name      string
		document  string
		operation string
		want      string
	}{
		{name: "none", operation: body},
		{name: "of the document", document: `"consumes":["application/xml"],`, operation: body, want: "application/xml"},
		{name: "of the operation", document: `"consumes":["application/xml"],`, operation: `"consumes":["text/csv"],` + body, want: "text/csv"},
		{name: "with JSON among them", operation: `"consumes":["application/xml","application/json"],` + body},
		{name: "form without consumes", operation: form, want: "application/x-www-form-urlencoded"},
		{name: "form that consumes JSON", document: `"consumes":["application/json"],`, operation: form, want: "application/x-www-form-urlencoded"},
		{name: "form of parts", operation: `"consumes":["multipart/form-data"],` + form, want: "multipart/form-data"},
		{name: "form with a file", operation: file, want: "multipart/form-data"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := parseV2(t, tt.document, tt.operation).MediaType; got != tt.want {
				t.Errorf("media type = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSwaggerParserParseReadsAFormAsParameters(t *testing.T) {
	t.Parallel()

	const schema = `"example":{"user":"anna"},"schema":{"type":"object","required":["user"],"properties":{` +
		`"user":{"type":"string"},"tags":{"type":"array","items":{"type":"integer","example":7}},` +
		`"file":{"type":"string","format":"binary"},"files":{"type":"array","items":{"type":"string","format":"binary"}},` +
		`"address":{"type":"object","properties":{"city":{"type":"string"}}}}}`

	for _, mediaType := range []string{"multipart/form-data", "application/x-www-form-urlencoded"} {
		spec, request := parseV3Body(t, mediaType, schema)

		want := []codegen.Param{
			{Name: "user", In: "formData", Type: "string", Required: true, Value: example("anna")},
			{Name: "tags", In: "formData", Type: "integer", Value: example("7")},
			{Name: "file", In: "formData", Type: "file"},
			{Name: "files", In: "formData", Type: "file"},
		}
		if !reflect.DeepEqual(request.Params, want) {
			t.Errorf("parameters = %+v, want %+v", request.Params, want)
		}
		if request.Body != nil || request.MediaType != mediaType {
			t.Errorf("body = %v of %q, want none of %q", request.Body, request.MediaType, mediaType)
		}
		if want := []string{`POST /orders/{id}: the form field "address" is an object and is not generated`}; !slices.Equal(spec.Warnings, want) {
			t.Errorf("warnings = %q, want %q", spec.Warnings, want)
		}
	}
}

func TestSwaggerParserParseWarnsAboutAFormWithoutFields(t *testing.T) {
	t.Parallel()

	spec, _ := parseV3Body(t, "application/x-www-form-urlencoded", `"schema":{"allOf":[{"type":"object"}]}`)

	if want := []string{"POST /orders/{id}: the form has no fields and is not generated"}; !slices.Equal(spec.Warnings, want) {
		t.Errorf("warnings = %q, want %q", spec.Warnings, want)
	}
}

func TestSwaggerParserParseWarnsAboutABodyWithoutSchemaAndExample(t *testing.T) {
	t.Parallel()

	for _, mediaType := range []string{"application/json", "application/octet-stream", "multipart/form-data"} {
		t.Run(mediaType, func(t *testing.T) {
			t.Parallel()

			spec, request := parseV3Body(t, mediaType, "")

			want := []string{"POST /orders/{id}: the body " + mediaType + " has no schema and no example and is not generated"}
			if !slices.Equal(spec.Warnings, want) || request.Body != nil {
				t.Errorf("warnings = %q with body %v, want %q and none", spec.Warnings, request.Body, want)
			}
		})
	}
}

func TestSwaggerParserParseBuildsABodyWithoutASchemaFromItsExample(t *testing.T) {
	t.Parallel()

	_, request := parseV3Body(t, "application/json", `"example":{"name":"Rex","age":3,"weight":1.5,"good":true,"tags":["a"],"owner":{"id":1},"none":null}`)

	want := &codegen.BodySchema{Type: "object", Fields: []codegen.BodySchema{
		{Name: "name", Type: "string", Value: example("Rex")},
		{Name: "age", Type: "integer", Value: example("3")},
		{Name: "weight", Type: "number", Value: example("1.5")},
		{Name: "good", Type: "boolean", Value: example("true")},
		{Name: "tags", Type: "array", Items: &codegen.BodySchema{Type: "string", Value: example("a")}},
		{Name: "owner", Type: "object", Fields: []codegen.BodySchema{{Name: "id", Type: "integer", Value: example("1")}}},
		{Name: "none"},
	}}
	if !reflect.DeepEqual(request.Body, want) {
		t.Errorf("body = %+v, want %+v", request.Body, want)
	}
}

func TestSwaggerParserParseReadsABodyThatIsNotJSONAsText(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		members string
		want    codegen.BodySchema
	}{
		{name: "with an example", members: `"example":"<note/>",` + orderSchema, want: codegen.BodySchema{Type: "string", Value: example("<note/>")}},
		{name: "without a schema", members: `"example":"<note/>"`, want: codegen.BodySchema{Type: "string", Value: example("<note/>")}},
		{name: "an object without an example", members: orderSchema},
		{name: "a text without an example", members: `"schema":{"type":"string"}`, want: codegen.BodySchema{Type: "string"}},
		{name: "a file", members: `"schema":{"type":"string","format":"binary"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, request := parseV3Body(t, "application/xml", tt.members)
			if request.Body == nil || !reflect.DeepEqual(*request.Body, tt.want) {
				t.Errorf("body = %+v, want %+v", request.Body, tt.want)
			}
		})
	}
}

func TestSwaggerParserParseReadsTheBodyOfASwagger2FormAsParameters(t *testing.T) {
	t.Parallel()

	request := parseV2(t, `"consumes":["application/x-www-form-urlencoded"],`,
		`"parameters":[{"name":"body","in":"body",`+orderSchema+`}]`)

	want := []codegen.Param{{Name: "item", In: "formData", Type: "string"}}
	if !reflect.DeepEqual(request.Params, want) || request.Body != nil {
		t.Errorf("params = %+v with body %v, want %+v and no body", request.Params, request.Body, want)
	}
}

func TestSwaggerParserParsePrefersJSONWithParametersAmongTheMediaTypes(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		content string
		want    string
	}{
		{name: "after another type", content: `"application/xml":{` + orderSchema + `},"Application/JSON; charset=utf-8":{` + orderSchema + `}`},
		{name: "a range is not preferred", content: `"application/xml":{` + orderSchema + `},"*/*":{` + orderSchema + `}`, want: "application/xml"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := parseV3(t, "3.0.3", `"requestBody":{"content":{`+tt.content+`}}`).Groups[0].Requests[0].MediaType; got != tt.want {
				t.Errorf("media type = %q, want %q", got, tt.want)
			}
		})
	}
}
