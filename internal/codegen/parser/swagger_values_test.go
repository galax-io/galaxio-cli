package parser

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

func parseDocument(t *testing.T, document string) *codegen.Spec {
	t.Helper()

	spec, err := NewSwaggerParser().Parse(context.Background(), []byte(document))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	return spec
}

// parseV3 parses a document whose only operation is POST /orders/{id} with the
// given members.
func parseV3(t *testing.T, version string, operation string) *codegen.Spec {
	t.Helper()

	return parseDocument(t, fmt.Sprintf(`{"openapi":%q,"info":{"title":"Orders","version":"1"},"paths":{"/orders/{id}":{"post":{%s,`+
		`"responses":{"200":{"description":"OK"}}}}}}`, version, operation))
}

func parseV3Param(t *testing.T, members string) codegen.Param {
	t.Helper()

	return parseV3(t, "3.1.0", `"parameters":[{"name":"p","in":"query",`+members+`}]`).Groups[0].Requests[0].Params[0]
}

// parseV3Body parses the media type of a body, by its name.
func parseV3Body(t *testing.T, mediaType string, members string) (*codegen.Spec, codegen.Request) {
	t.Helper()

	spec := parseV3(t, "3.0.3", fmt.Sprintf(`"requestBody":{"content":{%q:{%s}}}`, mediaType, members))

	return spec, spec.Groups[0].Requests[0]
}

// parseV2 parses a Swagger 2 document whose only operation is POST /orders/{id}.
func parseV2(t *testing.T, document string, operation string) codegen.Request {
	t.Helper()

	return parseDocument(t, `{"swagger":"2.0","info":{"title":"Orders","version":"1"},`+document+`"paths":{"/orders/{id}":{"post":{`+operation+
		`,"responses":{"200":{"description":"OK"}}}}}}`).Groups[0].Requests[0]
}

// leafValues maps the path of every leaf of a body to its value.
func leafValues(body *codegen.BodySchema, prefix string, values map[string]codegen.Value) map[string]codegen.Value {
	switch {
	case body == nil:
	case body.Items != nil:
		leafValues(body.Items, prefix+"[]", values)
	case len(body.Fields) > 0:
		for _, field := range body.Fields {
			leafValues(&field, prefix+"."+field.Name, values)
		}
	default:
		values[prefix] = body.Value
	}

	return values
}

func example(text string) codegen.Value {
	return codegen.Value{Text: text, Origin: codegen.OriginExample}
}

func TestSwaggerParserParseTakesTheFirstSourceOfAParameter(t *testing.T) {
	t.Parallel()

	const (
		def  = `"default":"from default"`
		enum = `"enum":["from enum","other"]`
	)
	for _, tt := range []struct {
		name    string
		members string
		want    codegen.Value
	}{
		{
			name: "example of the parameter",
			members: `"example":"1","examples":{"a":{"value":"2"}},` +
				`"schema":{"type":"string","example":"3","examples":["4"],` + def + `,` + enum + `}`,
			want: example("1"),
		},
		{
			name:    "examples of the parameter",
			members: `"examples":{"a":{"value":"2"},"b":{"value":"x"}},"schema":{"type":"string","example":"3","examples":["4"],` + def + `,` + enum + `}`,
			want:    example("2"),
		},
		{
			name:    "example of the schema",
			members: `"schema":{"type":"string","example":"3","examples":["4"],` + def + `,` + enum + `}`,
			want:    example("3"),
		},
		{
			name:    "examples of the schema",
			members: `"schema":{"type":"string","examples":["4","x"],` + def + `,` + enum + `}`,
			want:    example("4"),
		},
		{
			name:    "default",
			members: `"schema":{"type":"string",` + def + `,` + enum + `}`,
			want:    codegen.Value{Text: "from default", Origin: codegen.OriginDefault},
		},
		{
			name:    "enum",
			members: `"schema":{"type":"string",` + enum + `}`,
			want:    codegen.Value{Text: "from enum", Origin: codegen.OriginEnum},
		},
		{name: "nothing", members: `"schema":{"type":"string"}`},
		{name: "null", members: `"example":null,"schema":{"type":"string","example":"3"}`, want: example("3")},
		{name: "content", members: `"content":{"application/json":{"example":"c","schema":{"type":"string"}}}`, want: example("c")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := parseV3Param(t, tt.members).Value; got != tt.want {
				t.Errorf("value = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestSwaggerParserParseTakesTheElementOfAnArrayParameter(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		members string
		want    codegen.Param
	}{
		{
			name:    "from an example of the array",
			members: `"example":[7,8],"schema":{"type":"array","items":{"type":"integer","format":"int64","minimum":3}}`,
			want:    codegen.Param{Type: "integer", Format: "int64", Value: example("7")},
		},
		{
			name:    "from the element",
			members: `"schema":{"type":"array","items":{"type":"string","enum":["new","old"]}}`,
			want:    codegen.Param{Type: "string", Value: codegen.Value{Text: "new", Origin: codegen.OriginEnum}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := parseV3Param(t, tt.members)
			if got.Type != tt.want.Type || got.Format != tt.want.Format || got.Value != tt.want.Value {
				t.Errorf("parameter = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestSwaggerParserParseLeavesAnObjectParameterWithoutAValue(t *testing.T) {
	t.Parallel()

	spec := parseV3(t, "3.0.3", `"parameters":[{"name":"filter","in":"query","example":{"a":1},"schema":{"type":"object"}}]`)

	if got := spec.Groups[0].Requests[0].Params[0].Value; got != (codegen.Value{}) {
		t.Errorf("value = %+v, want none", got)
	}
	if want := []string{`POST /orders/{id}: the query parameter "filter" is an object and has no value`}; !slices.Equal(spec.Warnings, want) {
		t.Errorf("warnings = %q, want %q", spec.Warnings, want)
	}
}

func TestSwaggerParserParseReadsTheLimitsOfANumber(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name     string
		schema   string
		min, max float64
	}{
		{name: "included", schema: `"type":"integer","minimum":5,"maximum":9`, min: 5, max: 9},
		{name: "excluded", schema: `"type":"integer","exclusiveMinimum":5,"exclusiveMaximum":9`, min: 6, max: 8},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := parseV3Param(t, `"schema":{`+tt.schema+`}`)
			if got.Minimum == nil || *got.Minimum != tt.min || got.Maximum == nil || *got.Maximum != tt.max {
				t.Errorf("limits = %v and %v, want %v and %v", got.Minimum, got.Maximum, tt.min, tt.max)
			}
		})
	}
}

func TestSwaggerParserParseReadsTheValuesOfSwagger2(t *testing.T) {
	t.Parallel()

	request := parseV2(t, "", `"parameters":[`+
		`{"name":"a","in":"query","type":"integer","default":5,"enum":[6],"minimum":2},`+
		`{"name":"b","in":"query","type":"string","enum":["x","y"]},`+
		`{"name":"c","in":"query","type":"array","items":{"type":"integer","format":"int64","default":3}},`+
		`{"name":"X-Header","in":"header","type":"string","default":"h"},`+
		`{"name":"body","in":"body","schema":{"type":"object","example":{"name":"Rex"},"properties":{"name":{"type":"string"},"age":{"type":"integer","default":2}}}}]`)

	two := 2.0
	want := []codegen.Param{
		{Name: "a", In: "query", Type: "integer", Value: codegen.Value{Text: "5", Origin: codegen.OriginDefault}, Minimum: &two},
		{Name: "b", In: "query", Type: "string", Value: codegen.Value{Text: "x", Origin: codegen.OriginEnum}},
		{Name: "c", In: "query", Type: "integer", Format: "int64", Value: codegen.Value{Text: "3", Origin: codegen.OriginDefault}},
	}
	if !reflect.DeepEqual(request.Params, want) {
		t.Errorf("parameters = %+v, want %+v", request.Params, want)
	}
	if got, want := request.Headers[0].Value, (codegen.Value{Text: "h", Origin: codegen.OriginDefault}); got != want {
		t.Errorf("header = %+v, want %+v", got, want)
	}
	values := map[string]codegen.Value{".name": example("Rex"), ".age": {Text: "2", Origin: codegen.OriginDefault}}
	if got := leafValues(request.Body, "", map[string]codegen.Value{}); !reflect.DeepEqual(got, values) {
		t.Errorf("body = %+v, want %+v", got, values)
	}
}

func TestSwaggerParserParseSpreadsTheExampleOfABodyOverItsFields(t *testing.T) {
	t.Parallel()

	const schema = `"schema":{"type":"object","properties":{` +
		`"name":{"type":"string","example":"own"},` +
		`"note":{"type":"string","default":"none"},` +
		`"tag":{"type":"string"},` +
		`"customer":{"type":"object","properties":{"email":{"type":"string"}}},` +
		`"items":{"type":"array","items":{"type":"object","properties":{"sku":{"type":"string"},"count":{"type":"integer","enum":[4]}}}}}}`

	for _, members := range []string{
		`"example":{"name":"Rex","customer":{"email":"a@b.c"},"items":[{"sku":"s-1"},{"sku":"s-2"}]},` + schema,
		`"examples":{"first":{"value":{"name":"Rex","customer":{"email":"a@b.c"},"items":[{"sku":"s-1"}]}}},` + schema,
	} {
		_, request := parseV3Body(t, "application/json", members)

		want := map[string]codegen.Value{
			".name":           example("Rex"),
			".note":           {Text: "none", Origin: codegen.OriginDefault},
			".tag":            {},
			".customer.email": example("a@b.c"),
			".items[].sku":    example("s-1"),
			".items[].count":  {Text: "4", Origin: codegen.OriginEnum},
		}
		if got := leafValues(request.Body, "", map[string]codegen.Value{}); !reflect.DeepEqual(got, want) {
			t.Errorf("values = %+v, want %+v", got, want)
		}
	}
}

func TestSwaggerParserParseTellsAnEmptyValueFromNone(t *testing.T) {
	t.Parallel()

	_, request := parseV3Body(t, "application/json", `"example":{"text":"","count":0,"gift":false},`+
		`"schema":{"type":"object","properties":{"text":{"type":"string","default":"x"},"count":{"type":"integer","default":5},"gift":{"type":"boolean","default":true}}}`)

	want := map[string]codegen.Value{".text": example(""), ".count": example("0"), ".gift": example("false")}
	if got := leafValues(request.Body, "", map[string]codegen.Value{}); !reflect.DeepEqual(got, want) {
		t.Errorf("values = %+v, want %+v", got, want)
	}
}

func TestSwaggerParserParseReplacesAParameterOfThePath(t *testing.T) {
	t.Parallel()

	const parameter = `{"name":%q,"in":%q,"required":true,%s}`
	v3 := func(value string) string { return fmt.Sprintf(`"example":%q,"schema":{"type":"string"}`, value) }
	v2 := func(value string) string { return fmt.Sprintf(`"type":"string","default":%q`, value) }

	for _, tt := range []struct {
		name  string
		start string
		value func(string) string
	}{
		{name: "OpenAPI 3", start: `"openapi":"3.0.3"`, value: v3},
		{name: "Swagger 2", start: `"swagger":"2.0"`, value: v2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			spec := parseDocument(t, `{`+tt.start+`,"info":{"title":"Orders","version":"1"},"paths":{"/orders/{id}":{"parameters":[`+
				fmt.Sprintf(parameter, "id", "path", tt.value("shared"))+`,`+
				fmt.Sprintf(parameter, "X-Trace", "header", tt.value("shared"))+`],"get":{"parameters":[`+
				fmt.Sprintf(parameter, "id", "path", tt.value("own"))+`,`+
				fmt.Sprintf(parameter, "id", "query", tt.value("query"))+`,`+
				fmt.Sprintf(parameter, "x-trace", "header", tt.value("own"))+`],"responses":{"200":{"description":"OK"}}}}}}`)

			request := spec.Groups[0].Requests[0]
			var got []string
			for _, param := range request.Params {
				got = append(got, param.In+" "+param.Name+" "+param.Value.Text)
			}
			for _, header := range request.Headers {
				got = append(got, "header "+header.Name+" "+header.Value.Text)
			}
			if want := []string{"path id own", "query id query", "header x-trace own"}; !slices.Equal(got, want) {
				t.Errorf("parameters = %q, want %q", got, want)
			}
		})
	}
}

func TestSwaggerParserParseTakesAcceptOnlyWithAValue(t *testing.T) {
	t.Parallel()

	request := parseV3(t, "3.0.3", `"parameters":[`+
		`{"name":"Accept","in":"header","schema":{"type":"string"}},`+
		`{"name":"content-type","in":"header","schema":{"type":"string"}},`+
		`{"name":"Accept-Language","in":"header","schema":{"type":"string"}},`+
		`{"name":"accept","in":"header","example":"text/csv","schema":{"type":"string"}}]`).Groups[0].Requests[0]

	var got []string
	for _, header := range request.Headers {
		got = append(got, header.Name+" "+header.Value.Text)
	}
	if want := []string{"accept text/csv", "Accept-Language "}; !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))) {
		t.Errorf("headers = %q, want %q", got, want)
	}
}

func TestSwaggerParserParsePutsTheDefaultsOfServerVariablesIntoThePath(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name   string
		server string
		want   string
	}{
		{name: "in the path", server: `"url":"https://api.example.com/{version}/shop","variables":{"version":{"default":"v2"}}`, want: "/v2/shop"},
		{
			name:   "in the host too",
			server: `"url":"https://{region}.example.com:{port}/{version}","variables":{"region":{"default":"eu"},"port":{"default":"8443"},"version":{"default":"v2"}}`,
			want:   "/v2",
		},
		{name: "in the host without a default", server: `"url":"https://{tenant}.example.com/v1/"`, want: "/v1"},
		{name: "in the scheme without a default", server: `"url":"{scheme}://example.com/v1?x=/y#/z"`, want: "/v1"},
		{name: "in the port and the path without a default", server: `"url":"https://example.com:{port}/{version}"`, want: "/{version}"},
		{name: "in the host without a path", server: `"url":"https://{tenant}.example.com"`},
		{name: "before a server without variables", server: `"url":"https://{tenant}.example.com/v1"},{"url":"https://api.example.com/v2"`, want: "/v2"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			spec := parseDocument(t, `{"openapi":"3.0.3","info":{"title":"Orders","version":"1"},"servers":[{`+tt.server+`}],"paths":{}}`)
			if spec.BasePath != tt.want {
				t.Errorf("base path = %q, want %q", spec.BasePath, tt.want)
			}
		})
	}
}
