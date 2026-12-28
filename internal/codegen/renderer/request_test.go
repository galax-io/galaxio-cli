package renderer

import (
	"strings"
	"testing"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

// renderCall returns the code of the only request of a specification, from its
// name to the end, and the files of the project.
func renderCall(t *testing.T, request codegen.Request) (string, map[string]string) {
	t.Helper()

	files := renderFiles(t, &codegen.Spec{Groups: []codegen.Group{{Name: "orders", Requests: []codegen.Request{request}}}})
	_, rest, found := strings.Cut(files["cases/OrdersActions.scala"], "  val ")
	code, end := strings.CutSuffix(rest, "\n\n}\n")
	if !found || !end {
		t.Fatalf("actions = %q, want one request in an object with empty lines around it", files["cases/OrdersActions.scala"])
	}

	return code, files
}

func assertCall(t *testing.T, got string, want string) {
	t.Helper()

	if got != want {
		t.Errorf("request =\n%s\n\nwant\n%s", got, want)
	}
}

func TestRenderChecksTheStatusTheDescriptionPromises(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name     string
		codes    []string
		recorded bool
		want     string
	}{
		{name: "the first success", codes: []string{"400", "200", "201"}, want: "\n    .check(status is 200)"},
		{name: "a redirect", codes: []string{"400", "302"}, want: "\n    .disableFollowRedirect\n    .check(status is 302)"},
		{name: "a success after a redirect", codes: []string{"302", "204"}, want: "\n    .check(status is 204)"},
		{name: "only errors", codes: []string{"404", "default"}},
		{name: "a range", codes: []string{"2XX"}},
		{name: "a recorded error", codes: []string{"404"}, recorded: true, want: "\n    .check(status is 404)"},
		{name: "a recorded redirect", codes: []string{"302"}, recorded: true, want: "\n    .disableFollowRedirect\n    .check(status is 302)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			item := request("get", "/a")
			for _, code := range tt.codes {
				item.Responses = append(item.Responses, codegen.Response{StatusCode: code, Recorded: tt.recorded})
			}
			got, _ := renderCall(t, item)
			assertCall(t, got, "get = http(\"GET /a\")\n    .get(\"/a\")"+tt.want)
		})
	}
}

func TestRenderSendsEveryMethod(t *testing.T) {
	t.Parallel()

	for method, want := range map[string]string{
		"GET": `.get("/a")`, "POST": `.post("/a")`, "PUT": `.put("/a")`, "PATCH": `.patch("/a")`,
		"DELETE": `.delete("/a")`, "HEAD": `.head("/a")`, "OPTIONS": `.options("/a")`,
		"TRACE": `.httpRequest("TRACE", "/a")`, "PROPFIND": `.httpRequest("PROPFIND", "/a")`,
	} {
		item := request("send", "/a")
		item.Method = method
		got, _ := renderCall(t, item)
		assertCall(t, got, "send = http(\""+method+" /a\")\n    "+want)
	}
}

func TestRenderSendsABodyWithItsContentType(t *testing.T) {
	t.Parallel()

	object := &codegen.BodySchema{Type: "object", Fields: []codegen.BodySchema{{Name: "item", Type: "string"}}}
	raw := func(text string) *codegen.BodySchema {
		return &codegen.BodySchema{Type: "string", Raw: text, Value: codegen.Value{Origin: codegen.OriginRecorded}}
	}
	for _, tt := range []struct {
		name      string
		mediaType string
		headers   []codegen.Header
		body      *codegen.BodySchema
		want      string
		file      string
	}{
		{name: "JSON", body: object, want: "\n    .body(ElFileBody(\"bodies/send.json\"))\n    .asJson", file: "resources/bodies/send.json"},
		{
			name: "a kind of JSON", mediaType: "application/merge-patch+json", body: object,
			want: "\n    .header(\"Content-Type\", \"application/merge-patch+json\")\n    .body(ElFileBody(\"bodies/send.json\"))\n    .asJson",
			file: "resources/bodies/send.json",
		},
		{
			name: "a described text", mediaType: "application/xml", body: &codegen.BodySchema{Type: "string"},
			want: "\n    .header(\"Content-Type\", \"application/xml\")\n    .body(StringBody(\"#{sendBody}\"))",
		},
		{
			name: "a recorded text", mediaType: "text/plain", body: raw("hello"),
			want: "\n    .header(\"Content-Type\", \"text/plain\")\n    .body(ElFileBody(\"bodies/send.txt\"))",
			file: "resources/bodies/send.txt",
		},
		{
			name: "a recorded content type", mediaType: "text/plain", body: raw("hello"),
			headers: []codegen.Header{{Name: "content-type", Type: "string", Value: recorded("text/plain; charset=utf-8")}},
			want:    "\n    .header(\"content-type\", \"text/plain; charset=utf-8\")\n    .body(ElFileBody(\"bodies/send.txt\"))",
			file:    "resources/bodies/send.txt",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			item := request("send", "/a")
			item.Method, item.MediaType, item.Headers, item.Body = "POST", tt.mediaType, tt.headers, tt.body
			got, files := renderCall(t, item)
			assertCall(t, got, "send = http(\"POST /a\")\n    .post(\"/a\")"+tt.want)

			var bodies []string
			for path := range files {
				if strings.HasPrefix(path, "resources/") {
					bodies = append(bodies, path)
				}
			}
			if got := strings.Join(bodies, " "); got != tt.file {
				t.Errorf("body files = %q, want %q", got, tt.file)
			}
		})
	}
}

func TestRenderSendsAForm(t *testing.T) {
	t.Parallel()

	user := codegen.Param{Name: "user", In: "formData", Type: "string"}
	file := codegen.Param{Name: "file", In: "formData", Type: "file"}
	for mediaType, want := range map[string]string{
		codegen.MediaTypeForm:      "\n    .formParam(\"user\", \"#{user}\")\n    .formParam(\"file\", \"#{file}\")\n    .asFormUrlEncoded",
		codegen.MediaTypeMultipart: "\n    .formParam(\"user\", \"#{user}\")\n    .formUpload(\"file\", \"#{file}\")\n    .asMultipartForm",
	} {
		item := request("send", "/a", user, file)
		item.Method, item.MediaType = "POST", mediaType
		got, files := renderCall(t, item)
		assertCall(t, got, "send = http(\"POST /a\")\n    .post(\"/a\")"+want)
		assertEntries(t, entriesOf(t, files["feeders/OrdersFeeder.scala"])[1:],
			"// TODO POST /a, form \"file\": the specification has no value\n// \"file\" -> \"\",")
	}
}

func TestRenderSendsCookiesInOneHeader(t *testing.T) {
	t.Parallel()

	got, _ := renderCall(t, request("get", "/a", codegen.Param{Name: "session", In: "cookie", Type: "string"}, codegen.Param{Name: "theme-id", In: "cookie", Type: "string"}))

	assertCall(t, got, "get = http(\"GET /a\")\n    .get(\"/a\")\n    .header(\"Cookie\", \"session=#{session}; theme-id=#{themeId}\")")
}

func TestRenderWrapsALineLongerThanTheFormatAllows(t *testing.T) {
	t.Parallel()

	const columns = 128
	for _, letter := range []string{"a", "я"} {
		fitting := "/" + strings.Repeat(letter, columns-len(`    .get("/")`))
		item := request("get", fitting)
		got, _ := renderCall(t, item)
		assertCall(t, got, "get = http(\n    \"GET "+fitting+"\",\n  )\n    .get(\""+fitting+"\")")

		long := fitting + letter
		got, _ = renderCall(t, request("get", long))
		assertCall(t, got, "get = http(\n    \"GET "+long+"\",\n  )\n    .get(\n      \""+long+"\",\n    )")
	}
}

func TestRenderWrapsEveryArgumentOfALongCall(t *testing.T) {
	t.Parallel()

	name := strings.Repeat("n", 100)
	got, _ := renderCall(t, request("get", "/a", query(name, "string", codegen.Value{})))

	assertCall(t, got, "get = http(\"GET /a\")\n    .get(\"/a\")\n    .queryParam(\n      \""+name+"\",\n      \"#{"+name+"}\",\n    )")
}

func TestRenderRunsAGroupWithoutVariablesWithoutAFileOfValues(t *testing.T) {
	t.Parallel()

	files := renderFiles(t, &codegen.Spec{Groups: []codegen.Group{groupOf("orders", "a", "b")}})

	if _, found := files["feeders/OrdersFeeder.scala"]; found {
		t.Error("there is a file of values without a value")
	}
	const want = `package org.example.scenarios

import io.gatling.core.Predef._
import io.gatling.core.structure.{ChainBuilder, ScenarioBuilder}
import org.example.cases._

object OrdersScenario {
  def apply(): ScenarioBuilder = new OrdersScenario().scn
}

class OrdersScenario {

  val chain: ChainBuilder = exec(OrdersActions.a)
    .exec(OrdersActions.b)

  val scn: ScenarioBuilder = scenario("Orders Scenario")
    .exec(chain)

}
`
	if got := files["scenarios/OrdersScenario.scala"]; got != want {
		t.Errorf("scenario = %q, want %q", got, want)
	}
}
