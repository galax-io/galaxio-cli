package parser

import (
	"reflect"
	"slices"
	"testing"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

// loopDocument returns a document whose body has an example that contains
// itself, with the given lines of the media type beside it.
func loopDocument(lines string) string {
	return `openapi: 3.0.3
info: {title: Orders, version: "1"}
paths:
  /orders:
    post:
      requestBody:
        content:
          application/json:
            example: &loop {name: Rex, self: *loop}
` + lines + `      responses: {"200": {description: OK}}
`
}

func TestSwaggerParserParseLeavesOutAnExampleThatContainsItself(t *testing.T) {
	t.Parallel()

	spec := parseDocument(t, loopDocument(""))

	want := []string{"POST /orders: the body is not generated: " +
		"the schema or the example has more than 50000 fields, elements and values with its references followed"}
	if body := spec.Groups[0].Requests[0].Body; body != nil || !slices.Equal(spec.Warnings, want) {
		t.Errorf("body %+v, warnings %q; want no body and %q", body, spec.Warnings, want)
	}
}

func TestSwaggerParserParseReadsAnExampleThatContainsItselfAsFarAsTheSchemaGoes(t *testing.T) {
	t.Parallel()

	spec := parseDocument(t, loopDocument(`            schema:
              type: object
              properties:
                name: {type: string}
                self: {type: object, properties: {name: {type: string}}}
`))

	want := map[string]codegen.Value{".name": example("Rex"), ".self.name": example("Rex")}
	if got := leafValues(spec.Groups[0].Requests[0].Body, "", map[string]codegen.Value{}); !reflect.DeepEqual(got, want) {
		t.Errorf("values = %+v, want %+v", got, want)
	}
}

func TestSwaggerParserParseReadsAParameterExampleThatContainsItselfAsFarAsTheSchemaGoes(t *testing.T) {
	t.Parallel()

	spec := parseDocument(t, `openapi: 3.0.3
info: {title: Orders, version: "1"}
paths:
  /orders:
    get:
      parameters:
        - {name: q, in: query, schema: {type: string}, example: &loop {name: Rex, self: *loop}}
      responses: {"200": {description: OK}}
`)

	if params := spec.Groups[0].Requests[0].Params; len(params) != 1 || params[0].Name != "q" || params[0].Type != "string" {
		t.Errorf("params = %+v, want one string called q", params)
	}
}
