package parser

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

func TestPostmanParserParseBuildsSpecFromCollection(t *testing.T) {
	t.Parallel()

	fixture := readTestFixture(t, "sample-collection.json")

	spec, err := NewPostmanParser().Parse(context.Background(), fixture)
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}

	if spec.Title != "Orders API Collection" {
		t.Fatalf("expected title %q, got %q", "Orders API Collection", spec.Title)
	}
	if spec.Version != "2.1.0" {
		t.Fatalf("expected version %q, got %q", "2.1.0", spec.Version)
	}
	if len(spec.Groups) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(spec.Groups))
	}

	orders := findGroup(t, spec, "orders")
	if len(orders.Requests) != 2 {
		t.Fatalf("expected 2 requests in orders group, got %d", len(orders.Requests))
	}

	createOrder := findRequest(t, orders, "createOrder")
	if createOrder.Method != "POST" {
		t.Fatalf("expected method %q, got %q", "POST", createOrder.Method)
	}
	if createOrder.Path != "/api/v1/orders" {
		t.Fatalf("expected path %q, got %q", "/api/v1/orders", createOrder.Path)
	}
	if createOrder.Body == nil {
		t.Fatal("expected createOrder body")
	}
	if !strings.Contains(createOrder.Body.Raw, `"sku": "{{sku}}"`) {
		t.Fatalf("expected the variables in raw body, got %q", createOrder.Body.Raw)
	}
	if len(createOrder.Comments) == 0 || !strings.Contains(createOrder.Comments[0], "TODO prerequest script:") {
		t.Fatalf("expected pre-request TODO comments, got %#v", createOrder.Comments)
	}

	getOrder := findRequest(t, orders, "getOrder")
	if getOrder.Path != "/api/v1/orders/{orderId}" {
		t.Fatalf("expected path placeholder mapping, got %q", getOrder.Path)
	}
	if len(getOrder.Params) != 2 || getOrder.Params[0].Name != "orderId" || getOrder.Params[1].Name != "expand" {
		t.Fatalf("expected query param mapping, got %#v", getOrder.Params)
	}

	health := findGroup(t, spec, "default")
	if len(health.Requests) != 1 {
		t.Fatalf("expected 1 request in default group, got %d", len(health.Requests))
	}
	if health.Requests[0].Name != "healthCheck" {
		t.Fatalf("expected top-level request name %q, got %q", "healthCheck", health.Requests[0].Name)
	}

	if len(spec.AuthSchemes) != 2 {
		t.Fatalf("expected 2 auth scheme hints, got %d", len(spec.AuthSchemes))
	}
	bearer := findAuthScheme(t, spec, "collectionAuth")
	if bearer.Type != "bearer" {
		t.Fatalf("expected collection bearer auth, got %#v", bearer)
	}
	apiKey := findAuthScheme(t, spec, "ordersAuth")
	if apiKey.Type != "apikey" || apiKey.Name != "X-API-Key" || apiKey.Location != "header" {
		t.Fatalf("expected folder api key auth, got %#v", apiKey)
	}
}

func TestPostmanParserRejectsInvalidDocument(t *testing.T) {
	t.Parallel()

	_, err := NewPostmanParser().Parse(context.Background(), []byte(`{"info":{}}`))
	if err == nil {
		t.Fatal("expected invalid Postman document to return an error")
	}
}

func TestPostmanParserParseSupportsZitadelCollectionFixture(t *testing.T) {
	t.Parallel()

	fixture := readTestFixture(t, "zitadel.postman_collection.json")

	spec, err := NewPostmanParser().Parse(context.Background(), fixture)
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}

	if spec.Title != "ZITADEL with Postman" {
		t.Fatalf("expected title %q, got %q", "ZITADEL with Postman", spec.Title)
	}
	if spec.Version != "2.1.0" {
		t.Fatalf("expected version %q, got %q", "2.1.0", spec.Version)
	}

	defaultGroup := findGroup(t, spec, "default")
	if len(defaultGroup.Requests) != 7 {
		t.Fatalf("expected 7 top-level requests, got %d", len(defaultGroup.Requests))
	}

	addProject := findRequest(t, defaultGroup, "addZitadelProject")
	if addProject.Path != "{your_zitadel_domain}/management/v1/projects" {
		t.Fatalf("expected add project path, got %q", addProject.Path)
	}
	if addProject.Body == nil || !strings.Contains(addProject.Body.Raw, `"name": "MyPostmanProject"`) {
		t.Fatalf("expected raw body for add project, got %#v", addProject.Body)
	}

	loginUserinfo := findRequest(t, defaultGroup, "loginUserAndCallUserinfoEndpoint")
	if loginUserinfo.Path != "{your_zitadel_domain}/oidc/v1/userinfo" && loginUserinfo.Path != "/oidc/v1/userinfo" {
		t.Fatalf("unexpected userinfo path %q", loginUserinfo.Path)
	}

	if len(spec.AuthSchemes) == 0 {
		t.Fatal("expected auth schemes from per-request auth blocks")
	}
}

// parsePostmanForms parses the collection with the forms.
func parsePostmanForms(t *testing.T) *codegen.Spec {
	t.Helper()

	spec, err := NewPostmanParser().Parse(context.Background(), readTestFixture(t, "postman-forms.json"))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	return spec
}

func collected(text string) codegen.Value {
	return codegen.Value{Text: text, Origin: codegen.OriginVariable}
}

func TestPostmanParserParseReadsForms(t *testing.T) {
	t.Parallel()

	shop := findGroup(t, parsePostmanForms(t), "shop")
	for _, tt := range []struct {
		request   string
		mediaType string
		want      []codegen.Param
	}{
		{request: "a > b = c", mediaType: codegen.MediaTypeForm, want: []codegen.Param{
			{Name: "user", In: "formData", Type: "string", Value: collected("{{customer}}")},
			{Name: "password", In: "formData", Type: "string", Value: collected("postman-form-password")},
		}},
		{request: "uploadAvatar", mediaType: codegen.MediaTypeMultipart, want: []codegen.Param{
			{Name: "title", In: "formData", Type: "string", Value: collected("Me")},
			{Name: "photo", In: "formData", Type: "file"},
			{Name: "scan", In: "formData", Type: "file"},
		}},
	} {
		request := findRequest(t, shop, codegen.LowerCamel(tt.request))
		if !reflect.DeepEqual(request.Params, tt.want) || request.MediaType != tt.mediaType || request.Body != nil {
			t.Errorf("%s = %+v of %q with body %v, want %+v of %q", tt.request, request.Params, request.MediaType, request.Body, tt.want, tt.mediaType)
		}
	}
}

func TestPostmanParserParseLeavesOutWhatIsTurnedOff(t *testing.T) {
	t.Parallel()

	request := findRequest(t, findGroup(t, parsePostmanForms(t), "shop"), "listOrders")

	wantParams := []codegen.Param{
		{Name: "status", In: "query", Type: "string", Required: true, Value: collected("new")},
		{Name: "page", In: "query", Type: "string", Required: true, Value: collected("{{page}}")},
		{Name: "cursor", In: "query", Type: "string", Required: true, Value: collected("{{cursor}}")},
	}
	if !reflect.DeepEqual(request.Params, wantParams) {
		t.Errorf("parameters = %+v, want %+v", request.Params, wantParams)
	}
	wantHeaders := []codegen.Header{
		{Name: "X-Trace", Type: "string", Value: collected("trace-{{traceId}}")},
		{Name: "Authorization", Type: "string", Value: collected("Bearer {{jwt}}"), Secret: true, Hint: "Bearer …"},
	}
	if !reflect.DeepEqual(request.Headers, wantHeaders) {
		t.Errorf("headers = %+v, want %+v", request.Headers, wantHeaders)
	}
}

func TestPostmanParserParseReadsTheVariablesOfAPath(t *testing.T) {
	t.Parallel()

	request := findRequest(t, findGroup(t, parsePostmanForms(t), "shop"), "getOrder")

	if want := "/anything/orders/{orderId}/items/{itemId}"; request.Path != want {
		t.Errorf("path = %q, want %q", request.Path, want)
	}
	want := []codegen.Param{
		{Name: "orderId", In: "path", Type: "string", Required: true, Value: collected("42")},
		{Name: "itemId", In: "path", Type: "string", Required: true, Value: collected("{{itemId}}")},
	}
	if !reflect.DeepEqual(request.Params, want) {
		t.Errorf("parameters = %+v, want %+v", request.Params, want)
	}
}

func TestPostmanParserParseTakesAFullAddressApart(t *testing.T) {
	t.Parallel()

	const collection = `{"info":{"name":"Shop","schema":"v2.1.0"},"item":[{"name":"get","request":{"method":"GET","url":{%s}}}]}`
	for _, tt := range []struct {
		name  string
		url   string
		path  string
		query []string
	}{
		{
			name:  "with a list of the query",
			url:   `"raw":"https://anna:<password>@example.com:8443/a/:id?key=1#top","path":["a",":id"],"query":[{"key":"key","value":"2"}]`,
			path:  "https://example.com:8443/a/{id}",
			query: []string{"key=2 variablestring"},
		},
		{
			name:  "without a list",
			url:   `"raw":"https://example.com/a?key=a%20b&key={{other}}&empty"`,
			path:  "https://example.com/a",
			query: []string{"key=a b variablestring", "key={{other}} variablestring", "empty= variablestring"},
		},
		{name: "with a variable", url: `"raw":"https://{{host}}/a/b:c"`, path: "https://{host}/a/b:c"},
		{name: "with an unknown host", url: `"raw":"{{host}}/a?x=1","host":["{{host}}"],"path":["a"],"query":[{"key":"x","value":"1"}]`, path: "{host}/a", query: []string{"x=1 variablestring"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			spec, err := NewPostmanParser().Parse(context.Background(), []byte(strings.Replace(collection, "%s", tt.url, 1)))
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			request := spec.Groups[0].Requests[0]
			if request.Path != tt.path {
				t.Errorf("path = %q, want %q", request.Path, tt.path)
			}
			if got := pairs(request.Params, "query"); !slices.Equal(got, tt.query) {
				t.Errorf("query = %q, want %q", got, tt.query)
			}
		})
	}
}

func TestPostmanParserParseKeepsTheVariablesOfTheCollection(t *testing.T) {
	t.Parallel()

	spec := parsePostmanForms(t)

	if got, want := spec.Variables["traceId"], collected("{{prefix}}-1"); got != want {
		t.Errorf("traceId = %+v, want %+v", got, want)
	}
	if _, found := spec.Variables["cursor"]; found {
		t.Error("there is a variable the collection does not define")
	}
}

func TestPostmanParserParseReadsTheAuthorization(t *testing.T) {
	t.Parallel()

	spec := parsePostmanForms(t)
	shop := findGroup(t, spec, "shop")

	basic := findRequest(t, shop, "withBasic")
	if want := []codegen.Header{{Name: "Authorization", Type: "string", Secret: true, Hint: "Basic …"}}; !reflect.DeepEqual(basic.Headers, want) {
		t.Errorf("basic = %+v, want %+v", basic.Headers, want)
	}
	key := findRequest(t, shop, "withKey")
	wantKey := []codegen.Param{
		{Name: "sid", In: "cookie", Type: "string", Secret: true},
		{Name: "theme", In: "cookie", Type: "string", Secret: true},
		{Name: "X-Custom", In: "query", Type: "string", Secret: true},
	}
	if !reflect.DeepEqual(key.Params, wantKey) || len(key.Headers) != 0 {
		t.Errorf("api key = %+v and %+v, want %+v and no header", key.Params, key.Headers, wantKey)
	}
	for _, name := range []string{"open", "withDigest"} {
		if request := findRequest(t, shop, name); len(request.Headers) != 0 {
			t.Errorf("headers of %s = %+v, want none", name, request.Headers)
		}
	}
}

func TestPostmanParserParseNamesWhatItLeavesOut(t *testing.T) {
	t.Parallel()

	want := []string{
		"POST /anything/graphql: the graphql body is not generated",
		"POST /anything/import: the file body is not generated",
		"GET /anything/digest: the digest authorization is not generated",
	}
	if got := parsePostmanForms(t).Warnings; !slices.Equal(got, want) {
		t.Errorf("warnings = %q, want %q", got, want)
	}
}

// parsePostmanRequest parses a collection whose only request is request.
func parsePostmanRequest(t *testing.T, request string) (*codegen.Spec, codegen.Request) {
	t.Helper()

	spec, err := NewPostmanParser().Parse(context.Background(), []byte(`{"info":{"name":"c","schema":`+
		`"https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},"item":[{"name":"send","request":`+request+`}]}`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	return spec, spec.Groups[0].Requests[0]
}

func TestPostmanParserParseReadsARawBodyOfAForm(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name        string
		contentType string
		raw         string
		want        []codegen.Param
		warnings    []string
	}{
		{
			name: "encoded", contentType: "application/x-www-form-urlencoded", raw: `user={{customer}}&password=a+b%26c`,
			want: []codegen.Param{
				{Name: "user", In: "formData", Type: "string", Value: collected("{{customer}}")},
				{Name: "password", In: "formData", Type: "string", Value: collected("a b&c")},
			},
		},
		{
			name: "of parts", contentType: "multipart/form-data; boundary=x",
			raw:  `--x\r\nContent-Disposition: form-data; name=\"a\"\r\n\r\n1\r\n--x--\r\n`,
			want: []codegen.Param{{Name: "a", In: "formData", Type: "string", Value: collected("1")}},
		},
		{
			name: "of parts that cannot be read", contentType: "multipart/form-data", raw: `a=1`,
			warnings: []string{"POST /login: the raw form body is not generated"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			spec, request := parsePostmanRequest(t, `{"method":"POST","url":{"path":["login"]},"header":[{"key":"Content-Type","value":"`+
				tt.contentType+`"}],"body":{"mode":"raw","raw":"`+tt.raw+`"}}`)

			if !reflect.DeepEqual(request.Params, tt.want) || request.Body != nil || !slices.Equal(spec.Warnings, tt.warnings) {
				t.Errorf("params = %+v with body %v and warnings %q, want %+v and %q",
					request.Params, request.Body, spec.Warnings, tt.want, tt.warnings)
			}
		})
	}
}

func TestPostmanParserParseTakesTheTypeOfARawBodyFromItsLanguage(t *testing.T) {
	t.Parallel()

	_, request := parsePostmanRequest(t, `{"method":"POST","url":{"path":["orders"]},"body":{"mode":"raw","raw":"<order/>","options":{"raw":{"language":"xml"}}}}`)

	if request.MediaType != "application/xml" {
		t.Errorf("media type = %q, want application/xml", request.MediaType)
	}
}

func TestPostmanParserParseReadsAPathVariableThatIsNoString(t *testing.T) {
	t.Parallel()

	_, request := parsePostmanRequest(t, `{"method":"GET","url":{"path":["orders",":id"],"variable":[{"key":"id","value":42}]}}`)

	want := []codegen.Param{{Name: "id", In: "path", Type: "string", Required: true, Value: collected("42")}}
	if !reflect.DeepEqual(request.Params, want) {
		t.Errorf("params = %+v, want %+v", request.Params, want)
	}
}
