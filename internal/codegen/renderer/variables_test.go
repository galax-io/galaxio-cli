package renderer

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

func example(text string) codegen.Value {
	return codegen.Value{Text: text, Origin: codegen.OriginExample}
}

func collected(text string) codegen.Value {
	return codegen.Value{Text: text, Origin: codegen.OriginVariable}
}

func recorded(text string) codegen.Value {
	return codegen.Value{Text: text, Origin: codegen.OriginRecorded}
}

func renderFiles(t *testing.T, spec *codegen.Spec) map[string]string {
	t.Helper()

	output, err := NewRenderer().Render(spec, RenderOptions{Package: "org.example", Source: "orders.yaml"})
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}
	files := make(map[string]string, len(output.Files))
	for _, file := range output.Files {
		files[file.Path] = string(file.Content)
	}

	return files
}

// request returns a GET of path with the given parameters.
func request(name string, path string, params ...codegen.Param) codegen.Request {
	return codegen.Request{Method: "GET", Path: path, Name: name, Params: params}
}

func query(name string, typ string, value codegen.Value) codegen.Param {
	return codegen.Param{Name: name, In: "query", Type: typ, Value: value}
}

// feederEntries returns the entries between the brackets of the file of values
// of the group orders, one string each, without the indents.
func feederEntries(t *testing.T, requests ...codegen.Request) []string {
	t.Helper()

	return entriesOf(t, renderFiles(t, &codegen.Spec{Groups: []codegen.Group{{Name: "orders", Requests: requests}}})["feeders/OrdersFeeder.scala"])
}

func entriesOf(t *testing.T, feeder string) []string {
	t.Helper()

	_, rest, opened := strings.Cut(feeder, "    Map[String, Any](\n")
	inside, _, closed := strings.Cut(rest, "    ),\n  ).circular\n")
	if !opened || !closed {
		t.Fatalf("file of values = %q, want a map of values in it", feeder)
	}
	entries := strings.Split(inside, "\n\n")
	for i, entry := range entries {
		var lines []string
		for line := range strings.Lines(entry) {
			lines = append(lines, strings.TrimSpace(line))
		}
		entries[i] = strings.Join(lines, "\n")
	}

	return entries
}

func assertEntries(t *testing.T, got []string, want ...string) {
	t.Helper()

	if strings.Join(got, "\n\n") != strings.Join(want, "\n\n") {
		t.Errorf("values =\n%s\n\nwant\n%s", strings.Join(got, "\n\n"), strings.Join(want, "\n\n"))
	}
}

func limited(typ string, least float64, greatest float64) codegen.Param {
	return codegen.Param{Name: "x", In: "query", Type: typ, Minimum: &least, Maximum: &greatest}
}

func TestRenderMakesAValueUpFromTheType(t *testing.T) {
	t.Parallel()

	const far = 1e9
	for _, tt := range []struct {
		name  string
		param codegen.Param
		want  string
		as    string
	}{
		{name: "integer", param: codegen.Param{Type: "integer"}, want: "1", as: "integer"},
		{name: "integer with a format", param: codegen.Param{Type: "integer", Format: "int64"}, want: "1", as: "integer (int64)"},
		{name: "integer above a limit", param: limited("integer", 5, far), want: "5", as: "integer"},
		{name: "integer below a limit", param: limited("integer", -far, -3), want: "-3", as: "integer"},
		{name: "integer at a limit", param: limited("integer", 1, 1), want: "1", as: "integer"},
		{name: "number", param: codegen.Param{Type: "number"}, want: "1.5", as: "number"},
		{name: "number above a limit", param: limited("number", 2.25, far), want: "2.25", as: "number"},
		{name: "number below a limit", param: limited("number", 0, 0.5), want: "0.5", as: "number"},
		{name: "boolean", param: codegen.Param{Type: "boolean"}, want: "true", as: "boolean"},
		{name: "string", param: codegen.Param{Type: "string"}, want: `"text"`, as: "string"},
		{name: "date", param: codegen.Param{Type: "string", Format: "date"}, want: `"2026-01-01"`, as: "string (date)"},
		{name: "date-time", param: codegen.Param{Type: "string", Format: "date-time"}, want: `"2026-01-01T00:00:00Z"`, as: "string (date-time)"},
		{name: "uuid", param: codegen.Param{Type: "string", Format: "uuid"}, want: `"00000000-0000-4000-8000-000000000001"`, as: "string (uuid)"},
		{name: "email", param: codegen.Param{Type: "string", Format: "email"}, want: `"user@example.com"`, as: "string (email)"},
		{name: "uri", param: codegen.Param{Type: "string", Format: "uri"}, want: `"https://example.com"`, as: "string (uri)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tt.param.Name, tt.param.In = "x", "query"
			assertEntries(t, feederEntries(t, request("list", "/orders", tt.param)),
				`// GET /orders, query "x": made up from the type `+tt.as+"\n"+`"x" -> `+tt.want+`,`)
		})
	}
}

func TestRenderLeavesASecretToTheUser(t *testing.T) {
	t.Parallel()

	secrets := []string{
		"accessToken", "X-Auth-Token", "Authorization", "auth", "jwt", "client_secret", "password", "passwd", "pwd", "session", "sid",
		"credential", "credentials", "apikey", "csrf", "xsrf", "X-API-Key", "Ocp-Apim-Subscription-Key", "private_key", "accessKey",
		"csrftoken", "authtoken", "userpassword", "clientsecret", "sessionid", "JSESSIONID", "PHPSESSID", "myapikey",
	}
	for _, name := range secrets {
		entries := feederEntries(t, request("list", "/orders", query(name, "string", codegen.Value{})))
		if want := `// TODO GET /orders, query "` + name + `": a secret, put your own`; !strings.HasPrefix(entries[0], want) {
			t.Errorf("value of %s = %q, want it to start with %q", name, entries[0], want)
		}
	}
	for _, name := range []string{"monkey", "tokenize", "author", "keyboard", "side", "sessions", "key"} {
		entries := feederEntries(t, request("list", "/orders", query(name, "string", codegen.Value{})))
		if want := `made up from the type string`; !strings.Contains(entries[0], want) {
			t.Errorf("value of %s = %q, want %q in it", name, entries[0], want)
		}
	}
}

func TestRenderLeavesThePasswordFormatToTheUser(t *testing.T) {
	t.Parallel()

	param := query("pin", "string", codegen.Value{})
	param.Format = "password"
	assertEntries(t, feederEntries(t, request("list", "/orders", param)),
		"// TODO GET /orders, query \"pin\": a secret, put your own\n// \"pin\" -> \"\",")
}

func TestRenderKeepsTheExampleOfASecretInADescription(t *testing.T) {
	t.Parallel()

	assertEntries(t, feederEntries(t, request("list", "/orders", query("token", "string", example("demo")))),
		"// GET /orders, query \"token\": example from the specification\n\"token\" -> \"demo\",")
}

func TestRenderNamesTheOriginOfEveryValue(t *testing.T) {
	t.Parallel()

	for origin, want := range map[codegen.Origin]string{
		codegen.OriginExample:  "example from the specification",
		codegen.OriginDefault:  "default from the specification",
		codegen.OriginEnum:     "first value of the enum",
		codegen.OriginRecorded: "recorded in the HAR",
		codegen.OriginVariable: "value from the collection",
	} {
		assertEntries(t, feederEntries(t, request("list", "/orders", query("x", "string", codegen.Value{Text: "v", Origin: origin}))),
			`// GET /orders, query "x": `+want+"\n"+`"x" -> "v",`)
	}
}

func TestRenderLeavesATooLongExampleToTheUser(t *testing.T) {
	t.Parallel()

	spec := &codegen.Spec{Groups: []codegen.Group{groupOf("orders")}}
	spec.Groups[0].Requests = []codegen.Request{request("list", "/orders", query("x", "string", example(strings.Repeat("a", 65536))))}
	output, err := NewRenderer().Render(spec, RenderOptions{Package: "org.example"})
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	if want := `GET /orders: the value of query "x" is longer than 65535 bytes and is not generated`; len(output.Warnings) != 1 || output.Warnings[0] != want {
		t.Errorf("warnings = %q, want %q", output.Warnings, want)
	}
	index := slices.IndexFunc(output.Files, func(file OutputFile) bool { return file.Path == "feeders/OrdersFeeder.scala" })
	if index < 0 {
		t.Fatal("no file of values was rendered")
	}
	assertEntries(t, entriesOf(t, string(output.Files[index].Content)), "// TODO GET /orders, query \"x\": the specification has no value\n// \"x\" -> \"\",")
}

func TestRenderSharesAVariableOnlyBetweenTheSameValues(t *testing.T) {
	t.Parallel()

	five := 5.0
	above := codegen.Param{Name: "limit", In: "query", Type: "integer", Minimum: &five}
	made := query("limit", "integer", codegen.Value{})
	path := codegen.Param{Name: "limit", In: "path", Type: "integer"}
	textPath := codegen.Param{Name: "limit", In: "path", Type: "string"}
	uuidPath := codegen.Param{Name: "limit", In: "path", Type: "string", Format: "uuid"}
	secretCookie := codegen.Param{Name: "page", In: "cookie", Type: "string", Secret: true, Value: recorded("abc")}

	for _, tt := range []struct {
		name   string
		first  codegen.Param
		second codegen.Param
		want   []string
	}{
		{
			name: "the same value", first: query("limit", "integer", example("7")), second: query("limit", "integer", example("7")),
			want: []string{"// GET /a, query \"limit\": example from the specification\n// GET /b, query \"limit\"\n\"limit\" -> 7,"},
		},
		{
			name: "a value only in the second place", first: made, second: query("limit", "integer", example("7")),
			want: []string{"// GET /b, query \"limit\": example from the specification\n// GET /a, query \"limit\"\n\"limit\" -> 7,"},
		},
		{
			name: "no value of a path and one made up", first: made, second: path,
			want: []string{"// TODO GET /b, path \"limit\": the specification has no value\n// GET /a, query \"limit\"\n// \"limit\" -> \"\","},
		},
		{
			name: "another value", first: query("limit", "integer", example("7")), second: query("limit", "integer", example("8")),
			want: []string{
				"// GET /a, query \"limit\": example from the specification\n\"limit\" -> 7,",
				"// GET /b, query \"limit\": example from the specification\n\"secondLimit\" -> 8,",
			},
		},
		{
			name: "another value made up", first: made, second: above,
			want: []string{
				"// GET /a, query \"limit\": made up from the type integer\n\"limit\" -> 1,",
				"// GET /b, query \"limit\": made up from the type integer\n\"secondLimit\" -> 5,",
			},
		},
		{
			name: "another type", first: made, second: query("limit", "string", codegen.Value{}),
			want: []string{
				"// GET /a, query \"limit\": made up from the type integer\n\"limit\" -> 1,",
				"// GET /b, query \"limit\": made up from the type string\n\"secondLimit\" -> \"text\",",
			},
		},
		{
			name: "another type without a value", first: path, second: textPath,
			want: []string{
				"// TODO GET /a/{limit}, path \"limit\": the specification has no value\n// \"limit\" -> \"\",",
				"// TODO GET /b/{limit}, path \"limit\": the specification has no value\n// \"secondLimit\" -> \"\",",
			},
		},
		{
			name: "another format without a value", first: textPath, second: uuidPath,
			want: []string{
				"// TODO GET /a/{limit}, path \"limit\": the specification has no value\n// \"limit\" -> \"\",",
				"// TODO GET /b/{limit}, path \"limit\": the specification has no value\n// \"secondLimit\" -> \"\",",
			},
		},
		{
			name: "a secret left out and a recorded value", first: secretCookie, second: query("page", "string", recorded("2")),
			want: []string{
				"// TODO GET /a, cookie \"page\": a secret, put your own\n// \"page\" -> \"\",",
				"// GET /b, query \"page\": recorded in the HAR\n\"secondPage\" -> \"2\",",
			},
		},
		{
			name: "another spelling of the name", first: query("$user-id", "string", example("7")), second: query("user_id", "string", example("7")),
			want: []string{"// GET /a, query \"$user-id\": example from the specification\n// GET /b, query \"user_id\"\n\"userId\" -> \"7\","},
		},
		{
			name: "another spelling with another value", first: query("$filter", "string", example("a")), second: query("filter", "string", example("b")),
			want: []string{
				"// GET /a, query \"$filter\": example from the specification\n\"filter\" -> \"a\",",
				"// GET /b, query \"filter\": example from the specification\n\"secondFilter\" -> \"b\",",
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			firstPath, secondPath := "/a", "/b"
			if tt.first.In == "path" {
				firstPath = "/a/{limit}"
			}
			if tt.second.In == "path" {
				secondPath = "/b/{limit}"
				tt.want[0] = strings.Replace(tt.want[0], "GET /b,", "GET /b/{limit},", 1)
			}
			assertEntries(t, feederEntries(t, request("first", firstPath, tt.first), request("second", secondPath, tt.second)), tt.want...)
		})
	}
}

func TestRenderNumbersTheValuesOneRequestRepeats(t *testing.T) {
	t.Parallel()

	got := feederEntries(t, request("list", "/a", query("tag", "string", recorded("x")), query("tag", "string", recorded("y")), query("tag", "string", recorded("z"))))

	assertEntries(t, got,
		"// GET /a, query \"tag\": recorded in the HAR\n\"tag\" -> \"x\",",
		"// GET /a, query \"tag\": recorded in the HAR\n\"listTag\" -> \"y\",",
		"// GET /a, query \"tag\": recorded in the HAR\n\"listTag2\" -> \"z\",")
}

func TestRenderKeepsTheVariablesOfGroupsApart(t *testing.T) {
	t.Parallel()

	param := func(value codegen.Value) codegen.Param {
		return codegen.Param{Name: "id", In: "path", Type: "integer", Value: value}
	}
	typed := func(typ string, format string) codegen.Param {
		return codegen.Param{Name: "id", In: "path", Type: typ, Format: format, Value: example("7")}
	}
	for _, tt := range []struct {
		name   string
		first  codegen.Param
		second codegen.Param
		want   string
	}{
		{name: "the same value", first: param(example("7")), second: param(example("7")), want: `"id" -> 7,`},
		{name: "another value", first: param(example("7")), second: param(example("8")), want: `"ordersId" -> 8,`},
		{name: "no value", first: param(example("7")), second: param(codegen.Value{}), want: `// "ordersId" -> "",`},
		{name: "no value of both", first: param(codegen.Value{}), second: param(codegen.Value{}), want: `// "ordersId" -> "",`},
		{name: "another type of the same value", first: typed("integer", ""), second: typed("number", ""), want: `"ordersId" -> 7,`},
		{name: "another format of the same value", first: typed("string", ""), second: typed("string", "uuid"), want: `"ordersId" -> "7",`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			files := renderFiles(t, &codegen.Spec{Groups: []codegen.Group{
				{Name: "pets", Requests: []codegen.Request{request("getPet", "/pets/{id}", tt.first)}},
				{Name: "orders", Requests: []codegen.Request{request("getOrder", "/orders/{id}", tt.second)}},
			}})

			if got := entriesOf(t, files["feeders/OrdersFeeder.scala"])[0]; !strings.HasSuffix(got, "\n"+tt.want) {
				t.Errorf("value of the second group = %q, want it to end with %q", got, tt.want)
			}
			name := strings.Trim(strings.Fields(strings.TrimPrefix(tt.want, "// "))[0], `"`)
			if want := `.get("/orders/#{` + name + `}")`; !strings.Contains(files["cases/OrdersActions.scala"], want) {
				t.Errorf("actions = %q, want %q in them", files["cases/OrdersActions.scala"], want)
			}
		})
	}
}

func TestRenderSendsARecordedExpressionThroughAVariable(t *testing.T) {
	t.Parallel()

	item := request("send", "/a", query("x", "string", recorded("a#{b} ${c}")))
	item.Method = "POST"
	item.Headers = []codegen.Header{{Name: "Content-Type", Type: "string", Value: recorded("text/#{x}")}}
	item.MediaType = "text/#{x}"
	item.Body = &codegen.BodySchema{Type: "string", Raw: "keep #{y} and ${z}", Value: codegen.Value{Origin: codegen.OriginRecorded}}
	files := renderFiles(t, &codegen.Spec{Groups: []codegen.Group{{Name: "orders", Requests: []codegen.Request{item}}}})

	if want := `"x" -> "a#{b} ${c}",`; !strings.Contains(files["feeders/OrdersFeeder.scala"], want) {
		t.Errorf("values = %q, want %q in them", files["feeders/OrdersFeeder.scala"], want)
	}
	if want := `"expressionStart" -> "#{",`; !strings.Contains(files["feeders/OrdersFeeder.scala"], want) {
		t.Errorf("values = %q, want %q in them", files["feeders/OrdersFeeder.scala"], want)
	}
	if got, want := files["resources/bodies/send.txt"], "keep #{expressionStart}y} and ${z}\n"; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
	if want := `.header("Content-Type", "text/#{expressionStart}x}")`; !strings.Contains(files["cases/OrdersActions.scala"], want) {
		t.Errorf("actions = %q, want %q in them", files["cases/OrdersActions.scala"], want)
	}
}

func TestRenderNamesAPathParameterTheDescriptionLeftOut(t *testing.T) {
	t.Parallel()

	assertEntries(t, feederEntries(t, request("get", "/orders/{order-id}")),
		"// TODO GET /orders/{order-id}, path \"order-id\": the specification has no value\n// \"orderId\" -> \"\",")
}

func TestRenderKeepsVariablesOutOfTheNameOfARequest(t *testing.T) {
	t.Parallel()

	files := renderFiles(t, &codegen.Spec{BasePath: "/api", Groups: []codegen.Group{{Name: "orders", Requests: []codegen.Request{request("get", "/orders/{orderId}")}}}})

	if want := "http(\"GET /orders/{orderId}\")\n    .get(\"/api/orders/#{orderId}\")"; !strings.Contains(files["cases/OrdersActions.scala"], want) {
		t.Errorf("actions = %q, want %q in them", files["cases/OrdersActions.scala"], want)
	}
}

func TestRenderWritesAFieldWithoutATypeAsJSON(t *testing.T) {
	t.Parallel()

	withField := request("send", "/a")
	withField.Method = "POST"
	withField.Body = &codegen.BodySchema{Type: "object", Fields: []codegen.BodySchema{{Name: "any"}, {Name: "item", Type: "string"}, {Name: "count", Type: "integer"}}}
	whole := request("sendAll", "/b")
	whole.Method = "POST"
	whole.Body = &codegen.BodySchema{}
	files := renderFiles(t, &codegen.Spec{Groups: []codegen.Group{{Name: "orders", Requests: []codegen.Request{withField, whole}}}})

	if got, want := files["resources/bodies/send.json"], "{\n  \"any\": #{any.jsonStringify()},\n  \"item\": #{item.jsonStringify()},\n  \"count\": #{count}\n}\n"; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
	if got, want := files["resources/bodies/sendAll.json"], "#{sendAllBody.jsonStringify()}\n"; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
	entries := entriesOf(t, files["feeders/OrdersFeeder.scala"])
	assertEntries(t, []string{entries[0], entries[3]},
		"// TODO POST /a, body \"any\": no type, write an object as a Map\n// \"any\" -> \"\",",
		"// TODO POST /b, body: no type, write an object as a Map\n// \"sendAllBody\" -> \"\",")
}

func TestRenderResolvesTheVariablesOfACollection(t *testing.T) {
	t.Parallel()

	variables := map[string]codegen.Value{
		"user":    collected("anna"),
		"mail":    collected("{{user}}@{{ domain }}"),
		"domain":  collected("example.com"),
		"loop":    collected("{{loop}}"),
		"blank":   collected(""),
		"api_url": collected("{{missing}}/api"),
		"key1":    collected("collection-secret"),
		"signed":  collected("x-{{key1}}"),
		"token":   collected("collection-token"),
	}
	secret := codegen.Header{Name: "X-Custom", Type: "string", Value: collected("{{key1}}"), Secret: true}
	const (
		noValue = "the specification has no value"
		hidden  = "a secret, put your own"
	)
	for _, tt := range []struct {
		name string
		text string
		code string
		want []string
	}{
		{name: "alone", text: "{{user}}", code: "#{user}", want: []string{"// GET /a, query \"q\": value from the collection\n\"user\" -> \"anna\","}},
		{name: "in a text", text: "to {{user}}!", code: "to #{user}!", want: []string{"// GET /a, query \"q\": value from the collection\n\"user\" -> \"anna\","}},
		{name: "of other variables", text: "{{mail}}", code: "#{mail}", want: []string{"// GET /a, query \"q\": value from the collection\n\"mail\" -> \"anna@example.com\","}},
		{name: "unknown", text: "{{cursor}}", code: "#{cursor}", want: []string{"// TODO GET /a, query \"q\": " + noValue + "\n// \"cursor\" -> \"\","}},
		{name: "of an unknown one", text: "{{api_url}}", code: "#{apiUrl}", want: []string{"// TODO GET /a, query \"q\": " + noValue + "\n// \"apiUrl\" -> \"\","}},
		{name: "of itself", text: "{{loop}}", code: "#{loop}", want: []string{"// TODO GET /a, query \"q\": " + noValue + "\n// \"loop\" -> \"\","}},
		{name: "blank", text: "{{blank}}", code: "#{blank}", want: []string{"// TODO GET /a, query \"q\": " + noValue + "\n// \"blank\" -> \"\","}},
		{name: "secret by its name", text: "{{token}}", code: "#{token}", want: []string{"// TODO GET /a, query \"q\": " + hidden + "\n// \"token\" -> \"\","}},
		{name: "secret in another place", text: "{{key1}}", code: "#{key1}", want: []string{"// TODO GET /a, query \"q\": " + hidden + "\n// GET /b, header \"X-Custom\"\n// \"key1\" -> \"\","}},
		{name: "of a secret", text: "{{signed}}", code: "#{signed}", want: []string{"// TODO GET /a, query \"q\": " + hidden + "\n// \"signed\" -> \"\","}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			first, second := request("first", "/a", query("q", "string", collected(tt.text))), request("second", "/b")
			second.Headers = []codegen.Header{secret}
			files := renderFiles(t, &codegen.Spec{Variables: variables, Groups: []codegen.Group{{Name: "orders", Requests: []codegen.Request{first, second}}}})

			if want := `.queryParam("q", "` + tt.code + `")`; !strings.Contains(files["cases/OrdersActions.scala"], want) {
				t.Errorf("actions = %q, want %q in them", files["cases/OrdersActions.scala"], want)
			}
			assertEntries(t, entriesOf(t, files["feeders/OrdersFeeder.scala"])[:1], tt.want...)
			for path, content := range files {
				if strings.Contains(content, "collection-") {
					t.Errorf("%s has a secret: %q", path, content)
				}
			}
		})
	}
}

func TestRenderLeavesOutASecretTextAroundAVariable(t *testing.T) {
	t.Parallel()

	item := request("get", "/a")
	item.Headers = []codegen.Header{
		{Name: "Authorization", Type: "string", Value: collected("Bearer {{jwt}}")},
		{Name: "X-Api-Key", Type: "string", Value: collected("secret-prefix-{{user}}")},
	}
	files := renderFiles(t, &codegen.Spec{Groups: []codegen.Group{{Name: "orders", Requests: []codegen.Request{item}}}})

	const want = "    .header(\"Authorization\", \"Bearer #{jwt}\")\n    .header(\"X-Api-Key\", \"#{xApiKey}\")\n"
	if !strings.Contains(files["cases/OrdersActions.scala"], want) {
		t.Errorf("actions = %q, want %q in them", files["cases/OrdersActions.scala"], want)
	}
}

func TestRenderReplacesTheSecretsOfARecordedJSON(t *testing.T) {
	t.Parallel()

	const (
		noted = `{ "mail": "a@b.c", "login": {"password": "x\"y", "tokens": ["t"], "pin code": 7},
 "auth": {"key": 12, "on": true, "none": null, "empty": "", "deep": [{"value": "v"}]}, "{{name}}": "{{name}} #{z}", "n": 1.50 }`
		want = `{ "mail": "a@b.c", "login": {"password": #{loginPassword.jsonStringify()}, "tokens": ["t"], "pin code": 7},
 "auth": {"key": #{authKey.jsonStringify()}, "on": true, "none": null, "empty": "", "deep": [{"value": #{authDeepItemValue.jsonStringify()}}]}, "#{name}": "#{name} #{expressionStart}z}", "n": 1.50 }
`
	)
	item := request("send", "/a")
	item.Method, item.MediaType = "POST", "text/plain"
	item.Body = &codegen.BodySchema{Raw: noted, Value: collected("")}
	files := renderFiles(t, &codegen.Spec{Groups: []codegen.Group{{Name: "orders", Requests: []codegen.Request{item}}}})

	if got := files["resources/bodies/send.txt"]; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
}

func TestRenderKeepsAVariableAfterABackslash(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name  string
		value codegen.Value
		code  string
		entry string
	}{
		{name: "one", value: collected(`CORP\{{user}}`), code: `CORP#{backslash}#{user}`, entry: `"backslash" -> "\\",`},
		{name: "several", value: collected(`CORP\\\{{user}}`), code: `CORP#{backslash}#{user}`, entry: `"backslash" -> "\\\\\\",`},
		{name: "in another place", value: collected(`a\b{{user}}\`), code: `a\\b#{user}\\`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			files := renderFiles(t, &codegen.Spec{
				Variables: map[string]codegen.Value{"user": collected("anna")},
				Groups:    []codegen.Group{{Name: "orders", Requests: []codegen.Request{request("get", "/a", query("q", "string", tt.value))}}},
			})
			if want := `.queryParam("q", "` + tt.code + `")`; !strings.Contains(files["cases/OrdersActions.scala"], want) {
				t.Errorf("actions = %q, want %q in them", files["cases/OrdersActions.scala"], want)
			}
			if !strings.Contains(files["feeders/OrdersFeeder.scala"], tt.entry) {
				t.Errorf("values = %q, want %q in them", files["feeders/OrdersFeeder.scala"], tt.entry)
			}
		})
	}
}

func TestRenderKeepsAVariableAfterABackslashOfABodyAndAPath(t *testing.T) {
	t.Parallel()

	item := request("send", `/a\{id}`)
	item.Method = "POST"
	item.Body = &codegen.BodySchema{Type: "object", Raw: `{"login":"CORP\\{{user}}","text":"\\#{x}"}`, Value: collected("")}
	files := renderFiles(t, &codegen.Spec{Groups: []codegen.Group{{Name: "orders", Requests: []codegen.Request{item}}}})

	const body = "{\n  \"login\": \"CORP#{sendBackslash}#{user}\",\n  \"text\": \"#{sendBackslash}#{expressionStart}x}\"\n}\n"
	if got := files["resources/bodies/send.json"]; got != body {
		t.Errorf("body = %q, want %q", got, body)
	}
	if want := `.post("/a#{backslash}#{id}")`; !strings.Contains(files["cases/OrdersActions.scala"], want) {
		t.Errorf("actions = %q, want %q in them", files["cases/OrdersActions.scala"], want)
	}
}

// TestRenderLeavesAVariableThatGrowsTooLongToTheUser has variables that double
// the text of the next one, 2^40 bytes in all.
func TestRenderLeavesAVariableThatGrowsTooLongToTheUser(t *testing.T) {
	t.Parallel()

	const levels = 40
	variables := map[string]codegen.Value{"v" + strconv.Itoa(levels): collected("x")}
	for level := range levels {
		next := "{{v" + strconv.Itoa(level+1) + "}}"
		variables["v"+strconv.Itoa(level)] = collected(next + next)
	}
	output, err := NewRenderer().Render(&codegen.Spec{
		Variables: variables,
		Groups:    []codegen.Group{{Name: "orders", Requests: []codegen.Request{request("list", "/orders", query("q", "string", collected("{{v0}}")))}}},
	}, RenderOptions{Package: "org.example"})
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	if want := []string{`GET /orders: the value of query "q" is longer than 65535 bytes and is not generated`}; !slices.Equal(output.Warnings, want) {
		t.Errorf("warnings = %q, want %q", output.Warnings, want)
	}
}

func TestRenderHidesEveryVariableOfALoopWithASecret(t *testing.T) {
	t.Parallel()

	variables := map[string]codegen.Value{"first": collected("{{second}}{{token}}"), "second": collected("{{first}}"), "token": collected("abc")}
	files := renderFiles(t, &codegen.Spec{
		Variables: variables,
		Groups:    []codegen.Group{{Name: "orders", Requests: []codegen.Request{request("get", "/a", query("q", "string", collected("{{first}}-{{second}}")))}}},
	})

	assertEntries(t, entriesOf(t, files["feeders/OrdersFeeder.scala"]),
		"// TODO GET /a, query \"q\": a secret, put your own\n// \"first\" -> \"\",",
		"// TODO GET /a, query \"q\": a secret, put your own\n// \"second\" -> \"\",")
}

func TestCollectionExpandHoldsNoMoreThanALiteral(t *testing.T) {
	t.Parallel()

	values := map[string]codegen.Value{"chunk": {Text: strings.Repeat("x", maxLiteralBytes)}, "w20": {Text: "{{chunk}}"}}
	for i := range 20 {
		values["w"+strconv.Itoa(i)] = codegen.Value{Text: "{{chunk}}{{w" + strconv.Itoa(i+1) + "}}"}
	}
	variables := collection{values: values, secrets: map[string]struct{}{}, expanded: map[string]expansion{}}

	got := variables.expand("w0")

	if !got.known || len(got.text) != maxLiteralBytes+1 {
		t.Errorf("expand() = %d bytes, known %t, want %d, known", len(got.text), got.known, maxLiteralBytes+1)
	}
}
