package parser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/galax-io/galaxio-cli/internal/codegen"
	"github.com/pb33f/libopenapi"
)

func TestSwaggerParserParseBuildsSpecFromSwagger2(t *testing.T) {
	fixture := readTestFixture(t, "petstore-swagger2.json")

	spec, err := NewSwaggerParser().Parse(context.Background(), fixture)
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}

	if spec.Title != "Swagger Petstore" {
		t.Fatalf("expected title %q, got %q", "Swagger Petstore", spec.Title)
	}
	if spec.Version != "1.0.7" {
		t.Fatalf("expected version %q, got %q", "1.0.7", spec.Version)
	}
	if spec.BasePath != "/v2" {
		t.Fatalf("expected base path %q, got %q", "/v2", spec.BasePath)
	}

	if len(spec.Groups) != 3 {
		t.Fatalf("expected 3 groups, got %d", len(spec.Groups))
	}

	pet := findGroup(t, spec, "pet")
	if len(pet.Requests) != 8 {
		t.Fatalf("expected 8 requests in pet group, got %d", len(pet.Requests))
	}

	addPet := findRequest(t, pet, "addPet")
	if addPet.Method != "POST" {
		t.Fatalf("expected addPet method %q, got %q", "POST", addPet.Method)
	}
	if addPet.Path != "/pet" {
		t.Fatalf("expected addPet path %q, got %q", "/pet", addPet.Path)
	}
	if addPet.Summary != "Add a new pet to the store" {
		t.Fatalf("expected addPet summary %q, got %q", "Add a new pet to the store", addPet.Summary)
	}
	if addPet.Body == nil {
		t.Fatal("expected addPet to have a request body")
	}
	if addPet.Body.Type != "object" {
		t.Fatalf("expected body type %q, got %q", "object", addPet.Body.Type)
	}

	nameField := findField(t, addPet.Body, "name")
	if !nameField.Required {
		t.Fatal("expected name field to be required")
	}
	if nameField.Type != "string" {
		t.Fatalf("expected name field type %q, got %q", "string", nameField.Type)
	}

	photoURLsField := findField(t, addPet.Body, "photoUrls")
	if !photoURLsField.Required {
		t.Fatal("expected photoUrls field to be required")
	}
	if photoURLsField.Type != "array" {
		t.Fatalf("expected photoUrls field type %q, got %q", "array", photoURLsField.Type)
	}
	if photoURLsField.Items == nil || photoURLsField.Items.Type != "string" {
		t.Fatalf("expected photoUrls items type %q, got %#v", "string", photoURLsField.Items)
	}

	categoryField := findField(t, addPet.Body, "category")
	categoryNameField := findField(t, categoryField, "name")
	if categoryNameField.Type != "string" {
		t.Fatalf("expected nested category.name type %q, got %q", "string", categoryNameField.Type)
	}

	tagsField := findField(t, addPet.Body, "tags")
	if tagsField.Type != "array" {
		t.Fatalf("expected tags field type %q, got %q", "array", tagsField.Type)
	}
	if tagsField.Items == nil {
		t.Fatal("expected tags items schema to be resolved")
	}
	tagNameField := findField(t, tagsField.Items, "name")
	if tagNameField.Type != "string" {
		t.Fatalf("expected tag item name type %q, got %q", "string", tagNameField.Type)
	}

	if len(spec.AuthSchemes) != 2 {
		t.Fatalf("expected 2 auth schemes, got %d", len(spec.AuthSchemes))
	}

	apiKey := findAuthScheme(t, spec, "api_key")
	if apiKey.Type != "apikey" {
		t.Fatalf("expected api key auth type %q, got %q", "apikey", apiKey.Type)
	}
	if apiKey.Name != "api_key" {
		t.Fatalf("expected api key header name %q, got %q", "api_key", apiKey.Name)
	}
	if apiKey.Location != "header" {
		t.Fatalf("expected api key location %q, got %q", "header", apiKey.Location)
	}

	oauth := findAuthScheme(t, spec, "petstore_auth")
	if oauth.Type != "oauth2" {
		t.Fatalf("expected oauth auth type %q, got %q", "oauth2", oauth.Type)
	}
}

func TestSwaggerParserParseCapturesRequestShapesFromOfficialFixture(t *testing.T) {
	fixture := readTestFixture(t, "petstore-swagger2.json")

	spec, err := NewSwaggerParser().Parse(context.Background(), fixture)
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}

	pet := findGroup(t, spec, "pet")
	deletePet := findRequest(t, pet, "deletePet")
	if len(deletePet.Headers) != 1 {
		t.Fatalf("expected 1 header on deletePet, got %d", len(deletePet.Headers))
	}
	if deletePet.Headers[0].Name != "api_key" {
		t.Fatalf("expected header %q, got %q", "api_key", deletePet.Headers[0].Name)
	}
	if len(deletePet.Params) != 1 {
		t.Fatalf("expected 1 non-header param on deletePet, got %d", len(deletePet.Params))
	}
	if deletePet.Params[0].Name != "petId" {
		t.Fatalf("expected path param %q, got %q", "petId", deletePet.Params[0].Name)
	}
	if deletePet.Params[0].In != "path" {
		t.Fatalf("expected path param location %q, got %q", "path", deletePet.Params[0].In)
	}

	store := findGroup(t, spec, "store")
	if len(store.Requests) != 4 {
		t.Fatalf("expected 4 requests in store group, got %d", len(store.Requests))
	}
	placeOrder := findRequest(t, store, "placeOrder")
	if placeOrder.Body == nil {
		t.Fatal("expected placeOrder to have a request body")
	}
	shipDateField := findField(t, placeOrder.Body, "shipDate")
	if shipDateField.Format != "date-time" {
		t.Fatalf("expected shipDate format %q, got %q", "date-time", shipDateField.Format)
	}

	inventory := findRequest(t, store, "getInventory")
	if len(inventory.Responses) != 1 {
		t.Fatalf("expected 1 response on getInventory, got %d", len(inventory.Responses))
	}

	user := findGroup(t, spec, "user")
	if len(user.Requests) != 8 {
		t.Fatalf("expected 8 requests in user group, got %d", len(user.Requests))
	}
	loginUser := findRequest(t, user, "loginUser")
	if len(loginUser.Params) != 2 {
		t.Fatalf("expected 2 query params on loginUser, got %d", len(loginUser.Params))
	}
	if loginUser.Params[0].Name != "username" || loginUser.Params[1].Name != "password" {
		t.Fatalf("expected loginUser params username/password, got %#v", loginUser.Params)
	}
	if loginUser.Params[0].In != "query" || loginUser.Params[1].In != "query" {
		t.Fatalf("expected loginUser params to be query params, got %#v", loginUser.Params)
	}

	uploadFile := findRequest(t, pet, "uploadFile")
	if uploadFile.Path != "/pet/{petId}/uploadImage" {
		t.Fatalf("expected uploadFile path %q, got %q", "/pet/{petId}/uploadImage", uploadFile.Path)
	}
	if len(uploadFile.Params) != 3 {
		t.Fatalf("expected 3 params on uploadFile, got %d", len(uploadFile.Params))
	}

	createUsersWithListInput := findRequest(t, user, "createUsersWithListInput")
	if createUsersWithListInput.Body == nil {
		t.Fatal("expected createUsersWithListInput to have a body")
	}
	if createUsersWithListInput.Body.Type != "array" {
		t.Fatalf("expected createUsersWithListInput body type %q, got %q", "array", createUsersWithListInput.Body.Type)
	}
	if createUsersWithListInput.Body.Items == nil {
		t.Fatal("expected createUsersWithListInput array items to be resolved")
	}
	usernameField := findField(t, createUsersWithListInput.Body.Items, "username")
	if usernameField.Type != "string" {
		t.Fatalf("expected nested username type %q, got %q", "string", usernameField.Type)
	}
}

func TestSwaggerParserParseSupportsExpandedSwagger2Fixture(t *testing.T) {
	fixture := readTestFixture(t, "petstore-expanded.json")

	spec, err := NewSwaggerParser().Parse(context.Background(), fixture)
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}

	if spec.Title != "Swagger Petstore" {
		t.Fatalf("expected title %q, got %q", "Swagger Petstore", spec.Title)
	}
	if spec.Version != "1.0.0" {
		t.Fatalf("expected version %q, got %q", "1.0.0", spec.Version)
	}
	if spec.BasePath != "/api" {
		t.Fatalf("expected base path %q, got %q", "/api", spec.BasePath)
	}
	if len(spec.AuthSchemes) != 0 {
		t.Fatalf("expected no auth schemes, got %d", len(spec.AuthSchemes))
	}

	pets := findGroup(t, spec, "pets")
	if len(pets.Requests) != 4 {
		t.Fatalf("expected 4 requests in pets group, got %d", len(pets.Requests))
	}

	addPet := findRequest(t, pets, "addPet")
	if addPet.Body == nil {
		t.Fatal("expected addPet body to be parsed")
	}
	nameField := findField(t, addPet.Body, "name")
	if !nameField.Required {
		t.Fatal("expected expanded fixture body field name to be required")
	}
	tagField := findField(t, addPet.Body, "tag")
	if tagField.Type != "string" {
		t.Fatalf("expected tag field type %q, got %q", "string", tagField.Type)
	}

	findPetByID := findRequest(t, pets, "findPetById")
	if findPetByID.Path != "/pets/{id}" {
		t.Fatalf("expected fallback path %q, got %q", "/pets/{id}", findPetByID.Path)
	}
	if len(findPetByID.Params) != 1 {
		t.Fatalf("expected 1 path param on findPetById, got %d", len(findPetByID.Params))
	}
	if findPetByID.Params[0].Name != "id" {
		t.Fatalf("expected path param %q, got %q", "id", findPetByID.Params[0].Name)
	}

	deletePet := findRequest(t, pets, "deletePet")
	if len(deletePet.Responses) != 2 {
		t.Fatalf("expected 2 responses on deletePet, got %d", len(deletePet.Responses))
	}
}

func TestSwaggerParserParseBuildsSpecFromOpenAPI3(t *testing.T) {
	fixture := readTestFixture(t, "petstore-openapi3.yaml")

	spec, err := NewSwaggerParser().Parse(context.Background(), fixture)
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}

	if spec.Title != "Petstore OpenAPI 3" {
		t.Fatalf("expected title %q, got %q", "Petstore OpenAPI 3", spec.Title)
	}
	if spec.Version != "3.0.0" {
		t.Fatalf("expected version %q, got %q", "3.0.0", spec.Version)
	}
	if spec.BasePath != "/api/v3" {
		t.Fatalf("expected base path %q, got %q", "/api/v3", spec.BasePath)
	}

	pets := findGroup(t, spec, "pets")
	if len(pets.Requests) != 3 {
		t.Fatalf("expected 3 requests in pets group, got %d", len(pets.Requests))
	}

	createPet := findRequest(t, pets, "createPet")
	if createPet.Method != "POST" || createPet.Path != "/pets" {
		t.Fatalf("unexpected createPet request %#v", createPet)
	}
	if createPet.Body == nil || createPet.Body.Type != "object" {
		t.Fatalf("expected createPet body object, got %#v", createPet.Body)
	}
	nameField := findField(t, createPet.Body, "name")
	if !nameField.Required || nameField.Type != "string" {
		t.Fatalf("expected required string name field, got %#v", nameField)
	}
	metadataField := findField(t, createPet.Body, "metadata")
	nicknameField := findField(t, metadataField, "nickname")
	if nicknameField.Type != "string" {
		t.Fatalf("expected nested nickname field, got %#v", nicknameField)
	}

	deletePet := findRequest(t, pets, "deletePet")
	if len(deletePet.Headers) != 1 || deletePet.Headers[0].Name != "X-Trace-Id" {
		t.Fatalf("expected X-Trace-Id header, got %#v", deletePet.Headers)
	}
	if len(deletePet.Params) != 1 || deletePet.Params[0].Name != "petId" || deletePet.Params[0].In != "path" {
		t.Fatalf("expected petId path param, got %#v", deletePet.Params)
	}

	if len(spec.AuthSchemes) != 2 {
		t.Fatalf("expected 2 auth schemes, got %d", len(spec.AuthSchemes))
	}
	apiKey := findAuthScheme(t, spec, "ApiKeyAuth")
	if apiKey.Type != "apikey" || apiKey.Name != "X-API-Key" || apiKey.Location != "header" {
		t.Fatalf("expected api key auth scheme, got %#v", apiKey)
	}
	bearer := findAuthScheme(t, spec, "BearerAuth")
	if bearer.Type != "bearer" {
		t.Fatalf("expected bearer auth scheme, got %#v", bearer)
	}
}

func TestSwaggerParserParseBuildsSpecFromOpenAPI31(t *testing.T) {
	fixture := readTestFixture(t, "petstore-openapi31.yaml")

	spec, err := NewSwaggerParser().Parse(context.Background(), fixture)
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}

	if spec.Title != "Petstore OpenAPI 3.1" {
		t.Fatalf("expected title %q, got %q", "Petstore OpenAPI 3.1", spec.Title)
	}
	if spec.Version != "3.1.0" {
		t.Fatalf("expected version %q, got %q", "3.1.0", spec.Version)
	}
	if spec.BasePath != "/platform/v31" {
		t.Fatalf("expected base path %q, got %q", "/platform/v31", spec.BasePath)
	}
	if len(spec.Groups) != 1 {
		t.Fatalf("expected only paths to be rendered, got %#v", spec.Groups)
	}

	pets := findGroup(t, spec, "pets")
	upsertPet := findRequest(t, pets, "upsertPet")
	if upsertPet.Body == nil || upsertPet.Body.Type != "object" {
		t.Fatalf("expected upsertPet body object, got %#v", upsertPet.Body)
	}
	nicknameField := findField(t, upsertPet.Body, "nickname")
	if nicknameField.Type != "string" {
		t.Fatalf("expected nullable nickname to normalize to string, got %#v", nicknameField)
	}
	aliasesField := findField(t, upsertPet.Body, "aliases")
	if aliasesField.Type != "array" || aliasesField.Items == nil || aliasesField.Items.Type != "string" {
		t.Fatalf("expected aliases items to normalize to string, got %#v", aliasesField)
	}
}

func TestSwaggerParserParseSupportsOpenAPIExamplesAndWebhooksOnly(t *testing.T) {
	t.Run("official examples document falls back to default group", func(t *testing.T) {
		spec, err := NewSwaggerParser().Parse(context.Background(), readTestFixture(t, "api-with-examples-openapi3.yaml"))
		if err != nil {
			t.Fatalf("Parse() returned error: %v", err)
		}

		if len(spec.Groups) != 1 {
			t.Fatalf("expected 1 group, got %d", len(spec.Groups))
		}
		group := findGroup(t, spec, "default")
		if len(group.Requests) != 2 {
			t.Fatalf("expected 2 requests in default group, got %d", len(group.Requests))
		}
		listVersions := findRequest(t, group, "listVersionsv2")
		if listVersions.Summary != "List API versions" {
			t.Fatalf("expected summary to be preserved, got %#v", listVersions)
		}
		if len(listVersions.Responses) != 2 {
			t.Fatalf("expected response metadata to be preserved, got %#v", listVersions.Responses)
		}
	})

	t.Run("webhooks-only 3.1 document is accepted and ignored for generation", func(t *testing.T) {
		spec, err := NewSwaggerParser().Parse(context.Background(), readTestFixture(t, "webhook-example-openapi31.yaml"))
		if err != nil {
			t.Fatalf("Parse() returned error: %v", err)
		}
		if spec.Title != "Webhook Example" {
			t.Fatalf("expected title %q, got %q", "Webhook Example", spec.Title)
		}
		if len(spec.Groups) != 0 {
			t.Fatalf("expected no groups for webhooks-only document, got %#v", spec.Groups)
		}
	})
}

func TestSwaggerParserParseKeepsTheSourceOrderOfSwagger2AuthSchemes(t *testing.T) {
	const parses = 20

	oneLine := `{"swagger":"2.0","info":{"title":"Order","version":"1"},"paths":{},"securityDefinitions":{` +
		`"zulu":{"type":"basic"},"alpha":{"type":"basic"},"mike":{"type":"basic"},` +
		`"bravo":{"type":"basic"},"yankee":{"type":"basic"},"charlie":{"type":"basic"}}}`

	for _, tt := range []struct {
		name  string
		input []byte
		want  []string
	}{
		{
			name:  "yaml",
			input: readTestFixture(t, "petstore-swagger2.yaml"),
			want:  []string{"bearerAuth", "basicAuth", "apiKeyAuth"},
		},
		{
			name:  "json in one line",
			input: []byte(oneLine),
			want:  []string{"zulu", "alpha", "mike", "bravo", "yankee", "charlie"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for range parses {
				spec, err := NewSwaggerParser().Parse(context.Background(), tt.input)
				if err != nil {
					t.Fatalf("Parse() error = %v", err)
				}
				if got := authSchemeKeys(spec.AuthSchemes); !slices.Equal(got, tt.want) {
					t.Fatalf("auth schemes = %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func authSchemeKeys(schemes []codegen.AuthScheme) []string {
	keys := make([]string, 0, len(schemes))
	for _, scheme := range schemes {
		keys = append(keys, scheme.Key)
	}

	return keys
}

func readTestFixture(t *testing.T, name string) []byte {
	t.Helper()

	path := filepath.Join("..", "testdata", name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%q) error: %v", path, err)
	}

	return data
}

func findGroup(t *testing.T, spec *codegen.Spec, name string) codegen.Group {
	t.Helper()

	for _, group := range spec.Groups {
		if group.Name == name {
			return group
		}
	}

	t.Fatalf("expected group %q to exist", name)
	return codegen.Group{}
}

func findRequest(t *testing.T, group codegen.Group, name string) codegen.Request {
	t.Helper()

	for _, request := range group.Requests {
		if request.Name == name {
			return request
		}
	}

	t.Fatalf("expected request %q to exist in group %q", name, group.Name)
	return codegen.Request{}
}

func findField(t *testing.T, schema *codegen.BodySchema, name string) *codegen.BodySchema {
	t.Helper()

	for i := range schema.Fields {
		if schema.Fields[i].Name == name {
			return &schema.Fields[i]
		}
	}

	t.Fatalf("expected field %q to exist", name)
	return nil
}

func findAuthScheme(t *testing.T, spec *codegen.Spec, key string) codegen.AuthScheme {
	t.Helper()

	for _, scheme := range spec.AuthSchemes {
		if scheme.Key == key {
			return scheme
		}
	}

	t.Fatalf("expected auth scheme %q to exist", key)
	return codegen.AuthScheme{}
}

// parseBodySchema parses a document with one request, whose JSON body is root,
// and returns the body.
func parseBodySchema(t *testing.T, root string, schemas string) *codegen.BodySchema {
	t.Helper()

	spec, err := NewSwaggerParser().Parse(context.Background(), []byte(`{"openapi":"3.0.3","info":{"title":"Nodes","version":"1"},`+
		`"paths":{"/nodes":{"post":{"operationId":"createNode","requestBody":{"content":{"application/json":{"schema":`+root+`}}},`+
		`"responses":{"200":{"description":"OK"}}}}},"components":{"schemas":`+schemas+`}}`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	return spec.Groups[0].Requests[0].Body
}

// fieldPaths lists the leaves of a body as paths.
func fieldPaths(body *codegen.BodySchema, prefix string) []string {
	switch {
	case body == nil:
		return nil
	case body.Items != nil:
		return fieldPaths(body.Items, prefix+"[]")
	case len(body.Fields) == 0:
		return []string{prefix}
	}

	var paths []string
	for _, field := range body.Fields {
		paths = append(paths, fieldPaths(&field, strings.TrimPrefix(prefix+"."+field.Name, "."))...)
	}

	return paths
}

func TestSwaggerParserParseCutsARecursiveSchemaAtItsFirstRepeat(t *testing.T) {
	t.Parallel()

	const node = `{"$ref":"#/components/schemas/Node"}`

	for _, tt := range []struct {
		name    string
		schemas string
		want    []string
	}{
		{
			name:    "through a property",
			schemas: `{"Node":{"type":"object","properties":{"name":{"type":"string"},"parent":` + node + `}}}`,
			want:    []string{"name"},
		},
		{
			name:    "through an array",
			schemas: `{"Node":{"type":"object","properties":{"name":{"type":"string"},"children":{"type":"array","items":` + node + `}}}}`,
			want:    []string{"name"},
		},
		{
			name: "through two schemas",
			schemas: `{"Node":{"type":"object","properties":{"name":{"type":"string"},"owner":{"$ref":"#/components/schemas/Owner"}}},` +
				`"Owner":{"type":"object","properties":{"login":{"type":"string"},"node":` + node + `}}}`,
			want: []string{"name", "owner.login"},
		},
		{
			name:    "through a required property",
			schemas: `{"Node":{"type":"object","required":["parent"],"properties":{"name":{"type":"string"},"parent":` + node + `}}}`,
			want:    []string{"name"},
		},
		{
			name:    "through nothing but itself",
			schemas: `{"Node":{"type":"array","items":` + node + `}}`,
			want:    []string{""},
		},
		{
			name: "but not a schema of two neighbours",
			schemas: `{"Node":{"type":"object","properties":{"left":{"$ref":"#/components/schemas/Leaf"},"right":{"$ref":"#/components/schemas/Leaf"}}},` +
				`"Leaf":{"type":"object","properties":{"title":{"type":"string"}}}}`,
			want: []string{"left.title", "right.title"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := fieldPaths(parseBodySchema(t, node, tt.schemas), ""); !slices.Equal(got, tt.want) {
				t.Errorf("fields = %q, want %q", got, tt.want)
			}
		})
	}
}

// doublingSchemas returns the schema S0 with two fields of the next schema, and
// so on for the given number of levels.
func doublingSchemas(levels int) string {
	var schemas strings.Builder
	for level := range levels {
		fmt.Fprintf(&schemas, `"S%d":{"type":"object","properties":{"a":{"$ref":"#/components/schemas/S%d"},"b":{"$ref":"#/components/schemas/S%d"}}},`,
			level, level+1, level+1)
	}
	fmt.Fprintf(&schemas, `"S%d":{"type":"string"}`, levels)

	return schemas.String()
}

// doublingDocument returns a document whose POST /orders has the body S0 of
// doublingSchemas and whose POST /status has a small one.
func doublingDocument(levels int) string {
	return `{"openapi":"3.0.3","info":{"title":"Orders","version":"1"},"paths":{"/orders":{"post":{` +
		`"requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/S0"}}}},` +
		`"responses":{"200":{"description":"OK"}}}},"/status":{"post":{` +
		`"requestBody":{"content":{"application/json":{"schema":{"type":"object","properties":{"id":{"type":"integer"}}}}}},` +
		`"responses":{"200":{"description":"OK"}}}}},"components":{"schemas":{` + doublingSchemas(levels) + `}}}`
}

func TestSwaggerParserParseLimitsTheSchemaOfABody(t *testing.T) {
	t.Parallel()

	const warning = "POST /orders: the body is not generated: " +
		"the schema or the example has more than 50000 fields, elements and values with its references followed"
	for _, tt := range []struct {
		name    string
		levels  int
		leftOut bool
	}{
		{name: "32767 parts", levels: 14},
		{name: "65535 parts", levels: 15, leftOut: true},
		{name: "2^41 parts", levels: 40, leftOut: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			spec := parseDocument(t, doublingDocument(tt.levels))

			orders, status := spec.Groups[0].Requests[0], spec.Groups[1].Requests[0]
			var want []string
			if tt.leftOut {
				want = []string{warning}
			}
			if (orders.Body == nil) != tt.leftOut || !slices.Equal(spec.Warnings, want) {
				t.Errorf("body left out %v, warnings %q; want %v, %q", orders.Body == nil, spec.Warnings, tt.leftOut, want)
			}
			if status.Body == nil || len(status.Body.Fields) != 1 {
				t.Errorf("body of POST /status = %+v, want its field", status.Body)
			}
		})
	}
}

func TestSwaggerParserParseKeepsAParameterWhoseSchemaIsOverTheLimit(t *testing.T) {
	t.Parallel()

	spec := parseDocument(t, `{"openapi":"3.0.3","info":{"title":"Orders","version":"1"},"paths":{"/orders":{"get":{"parameters":[`+
		`{"name":"q","in":"query","required":true,"schema":{"$ref":"#/components/schemas/S0"}},`+
		`{"name":"page","in":"query","schema":{"type":"integer"}}],`+
		`"responses":{"200":{"description":"OK"}}}}},"components":{"schemas":{`+doublingSchemas(15)+`}}}`)

	want := []codegen.Param{{Name: "q", In: "query", Required: true}, {Name: "page", In: "query", Type: "integer"}}
	if got := spec.Groups[0].Requests[0].Params; !reflect.DeepEqual(got, want) {
		t.Errorf("parameters = %+v, want %+v", got, want)
	}
	warnings := []string{`GET /orders: the query parameter "q" has no value: ` +
		"the schema or the example has more than 50000 fields, elements and values with its references followed"}
	if !slices.Equal(spec.Warnings, warnings) {
		t.Errorf("warnings = %q, want %q", spec.Warnings, warnings)
	}
}

func TestParsingPastTheLimitOfTheDocumentLeavesOutWhatFollows(t *testing.T) {
	t.Parallel()

	const reason = "the schemas and the examples of the document have more than 2000000 " +
		"fields, elements and values with their references followed"
	for _, tt := range []struct {
		name     string
		parse    func(libopenapi.Document, *swaggerReader) (*codegen.Spec, error)
		document string
		walks    int
		warnings []string
	}{
		{
			name:  "OpenAPI 3",
			parse: parseV3Document,
			document: `{"openapi":"3.0.3","info":{"title":"Orders","version":"1"},"paths":{` +
				`"/orders":{"post":{"requestBody":{"content":{"application/json":{"example":{"id":7}}}},"responses":{"200":{"description":"OK"}}}},` +
				`"/carts":{"post":{"parameters":[{"name":"q","in":"query","schema":{"type":"string"}}],` +
				`"requestBody":{"content":{"text/plain":{"schema":{"type":"string"}}}},"responses":{"200":{"description":"OK"}}}}}}`,
			walks: 3,
			warnings: []string{
				"POST /orders: the body is not generated: " + reason,
				`POST /carts: the query parameter "q" has no value: ` + reason,
				"POST /carts: the body is not generated: " + reason,
			},
		},
		{
			name:  "Swagger 2",
			parse: parseV2Document,
			document: `{"swagger":"2.0","info":{"title":"Orders","version":"1"},"paths":{` +
				`"/orders":{"post":{"parameters":[{"name":"body","in":"body","schema":{"type":"object","properties":{"id":{"type":"integer"}}}}],"responses":{"200":{"description":"OK"}}}},` +
				`"/carts":{"post":{"consumes":["text/plain"],"parameters":[{"name":"body","in":"body","schema":{"type":"string"}}],"responses":{"200":{"description":"OK"}}}}}}`,
			walks: 2,
			warnings: []string{
				"POST /orders: the body is not generated: " + reason,
				"POST /carts: the body is not generated: " + reason,
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			document, err := libopenapi.NewDocument([]byte(tt.document))
			if err != nil {
				t.Fatalf("NewDocument() error = %v", err)
			}
			reader := &swaggerReader{interrupted: context.Background().Err, parts: maxDocumentParts}

			spec, err := tt.parse(document, reader)

			if err != nil {
				t.Fatalf("parse error = %v", err)
			}
			for _, group := range spec.Groups {
				if request := group.Requests[0]; request.Body != nil || request.MediaType != "" {
					t.Errorf("%s %s: body %+v of type %q, want none", request.Method, request.Path, request.Body, request.MediaType)
				}
			}
			if len(spec.Groups) != 2 || !slices.Equal(spec.Warnings, tt.warnings) {
				t.Errorf("%d groups, warnings %q; want 2, %q", len(spec.Groups), spec.Warnings, tt.warnings)
			}
			if reader.parts != maxDocumentParts+tt.walks {
				t.Errorf("parts = %d, want one more for each of %d walks and nothing expanded", reader.parts-maxDocumentParts, tt.walks)
			}

			cancelled, cancel := context.WithCancel(context.Background())
			cancel()
			if _, err := tt.parse(document, &swaggerReader{interrupted: cancelled.Err, parts: maxDocumentParts}); !errors.Is(err, context.Canceled) {
				t.Errorf("cancelled parse error = %v, want %v", err, context.Canceled)
			}
		})
	}
}

func TestSwaggerParserParseStopsWhenItIsCancelled(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewSwaggerParser().Parse(ctx, []byte(doublingDocument(1))); !errors.Is(err, context.Canceled) {
		t.Errorf("Parse() error = %v, want %v", err, context.Canceled)
	}
}
