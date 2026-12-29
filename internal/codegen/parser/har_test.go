package parser

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

func TestHARParserParseSupportsShortFixture(t *testing.T) {
	t.Parallel()

	fixture := readTestFixture(t, "har-short.json")

	spec, err := NewHARParser(false).Parse(context.Background(), fixture)
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}

	if spec.Title != "HAR Recording" {
		t.Fatalf("expected title %q, got %q", "HAR Recording", spec.Title)
	}
	if len(spec.Groups) != 1 {
		t.Fatalf("expected 1 group, got %d", len(spec.Groups))
	}
	group := spec.Groups[0]
	if group.Name != "httpbinOrg" {
		t.Fatalf("expected group name %q, got %q", "httpbinOrg", group.Name)
	}
	if len(group.Requests) != 1 {
		t.Fatalf("expected 1 request, got %d", len(group.Requests))
	}
	request := findRequest(t, group, "getGet")
	if request.Path != "/get" {
		t.Fatalf("expected path %q, got %q", "/get", request.Path)
	}
	if len(request.Headers) != 0 || len(request.Params) != 0 || request.Body != nil {
		t.Fatalf("expected minimal request shape, got %#v", request)
	}
}

func TestHARParserParseSupportsHeadersFixture(t *testing.T) {
	t.Parallel()

	fixture := readTestFixture(t, "har-headers.json")

	spec, err := NewHARParser(false).Parse(context.Background(), fixture)
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}

	request := findRequest(t, spec.Groups[0], "getGet")
	if len(request.Headers) != 2 {
		t.Fatalf("expected 2 request headers, got %#v", request.Headers)
	}
	if request.Headers[0].Name != "accept" || request.Headers[1].Name != "x-foo" {
		t.Fatalf("unexpected headers: %#v", request.Headers)
	}
}

func TestHARParserParseSupportsCookiesFixture(t *testing.T) {
	t.Parallel()

	fixture := readTestFixture(t, "har-cookies.json")

	spec, err := NewHARParser(false).Parse(context.Background(), fixture)
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}

	request := findRequest(t, spec.Groups[0], "getCookies")
	if len(request.Headers) != 0 || len(request.Params) != 2 {
		t.Fatalf("expected two cookies and no header, got %#v and %#v", request.Params, request.Headers)
	}
	for i, want := range []string{"foo", "bar"} {
		if cookie := request.Params[i]; cookie.Name != want || cookie.In != "cookie" || !cookie.Secret || cookie.Value.Origin != "" {
			t.Fatalf("unexpected cookie: %#v", cookie)
		}
	}
}

func TestHARParserParseSupportsEncodedQueryFixture(t *testing.T) {
	t.Parallel()

	fixture := readTestFixture(t, "har-query-encoded.json")

	spec, err := NewHARParser(false).Parse(context.Background(), fixture)
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}

	request := findRequest(t, spec.Groups[0], "getAnything")
	if len(request.Params) != 5 {
		t.Fatalf("expected 5 query params, got %#v", request.Params)
	}
	if request.Params[0].Name != "stringPound" || request.Params[4].Name != "array" {
		t.Fatalf("unexpected query params: %#v", request.Params)
	}
}

func TestHARParserParseSupportsApplicationJSONFixture(t *testing.T) {
	t.Parallel()

	fixture := readTestFixture(t, "har-application-json.json")

	spec, err := NewHARParser(false).Parse(context.Background(), fixture)
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}

	request := findRequest(t, spec.Groups[0], "postPost")
	if request.Body == nil {
		t.Fatal("expected raw request body")
	}
	if !strings.Contains(request.Body.Raw, `"number":1`) {
		t.Fatalf("expected recorded JSON body, got %q", request.Body.Raw)
	}
	if len(request.Headers) != 1 || request.Headers[0].Name != "content-type" {
		t.Fatalf("unexpected request headers: %#v", request.Headers)
	}
}

func TestHARParserParseFiltersStaticResourcesByDefault(t *testing.T) {
	t.Parallel()

	fixture := readTestFixture(t, "har-static-asset.json")

	spec, err := NewHARParser(false).Parse(context.Background(), fixture)
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}

	if len(spec.Groups) != 0 {
		t.Fatalf("expected static-only fixture to be filtered, got %#v", spec.Groups)
	}
}

func TestHARParserParseIncludesStaticWhenRequested(t *testing.T) {
	t.Parallel()

	fixture := readTestFixture(t, "har-static-asset.json")

	spec, err := NewHARParser(true).Parse(context.Background(), fixture)
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}

	if len(spec.Groups) != 1 || len(spec.Groups[0].Requests) != 1 {
		t.Fatalf("expected static entry to be preserved, got %#v", spec.Groups)
	}
	if spec.Groups[0].Requests[0].Path != "/assets/app.js" {
		t.Fatalf("expected static asset path, got %#v", spec.Groups[0].Requests[0])
	}
}

func TestHARParserRejectsInvalidDocument(t *testing.T) {
	t.Parallel()

	_, err := NewHARParser(false).Parse(context.Background(), []byte(`{"log":{}}`))
	if err == nil {
		t.Fatal("expected invalid HAR document to return an error")
	}
}

func TestHARParserParseNamesRequestsAsTheyWereNamed(t *testing.T) {
	t.Parallel()

	for url, want := range map[string]string{
		"https://example.com/userProfile":                            "getUserprofile",
		"https://example.com/%D0%B7%D0%B0%D0%BA%D0%B0%D0%B7/%D1%91ж": "getЗаказЁж",
	} {
		spec, err := NewHARParser(false).Parse(context.Background(), []byte(`{"log":{"entries":[{"request":{"method":"GET","url":"`+url+`"}}]}}`))
		if err != nil {
			t.Fatalf("Parse() error = %v", err)
		}
		if got := spec.Groups[0].Requests[0].Name; got != want {
			t.Errorf("name of %s = %q, want %q", url, got, want)
		}
	}
}

// parseHARRequest parses a recording of one request, whose members are JSON.
func parseHARRequest(t *testing.T, members string) codegen.Request {
	t.Helper()

	spec, err := NewHARParser(false).Parse(context.Background(), []byte(`{"log":{"entries":[{"request":{"method":"POST",`+members+`}}]}}`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	return spec.Groups[0].Requests[0]
}

// pairs lists the parameters of one place as name=value; a file has no value.
func pairs(params []codegen.Param, in string) []string {
	var result []string
	for _, param := range params {
		if param.In == in {
			result = append(result, param.Name+"="+param.Value.Text+" "+string(param.Value.Origin)+param.Type)
		}
	}

	return result
}

func TestHARParserParseReadsAQueryOnce(t *testing.T) {
	t.Parallel()

	const list = `"queryString":[{"name":"q","value":"a%26b"},{"name":"r","value":"100%"},{"name":"s","value":"1+1"}]`
	for _, tt := range []struct {
		name    string
		members string
		want    []string
	}{
		{
			name:    "from the address",
			members: `"url":"https://example.com/a?q=a%26b+c&q=d&w=100%25&bad=%zz",` + list,
			want:    []string{"q=a&b c recordedstring", "q=d recordedstring", "w=100% recordedstring", "bad=%zz recordedstring"},
		},
		{
			name:    "from the list without one",
			members: `"url":"https://example.com/a",` + list,
			want:    []string{"q=a&b recordedstring", "r=100% recordedstring", "s=1+1 recordedstring"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := pairs(parseHARRequest(t, tt.members).Params, "query"); !slices.Equal(got, tt.want) {
				t.Errorf("query = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestHARParserParseDecodesTheQueryOfTheFixture(t *testing.T) {
	t.Parallel()

	spec, err := NewHARParser(false).Parse(context.Background(), readTestFixture(t, "har-query-encoded.json"))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	if got, want := spec.Groups[0].Requests[0].Params[3].Value.Text, `properties["$email"] == "testing"`; got != want {
		t.Errorf("value = %q, want %q", got, want)
	}
}

func TestHARParserParseReadsAForm(t *testing.T) {
	t.Parallel()

	const (
		address = `"url":"https://example.com/a","postData":`
		parts   = `--b\r\nContent-Disposition: form-data; name=\"title\"\r\n\r\nMe\r\n--b\r\nContent-Disposition: form-data; name=\"photo\"; filename=\"me.png\"\r\n\r\nx\r\n--b--\r\n`
	)
	for _, tt := range []struct {
		name      string
		postData  string
		mediaType string
		want      []string
	}{
		{
			name:      "from the parameters",
			postData:  `{"mimeType":"application/x-www-form-urlencoded","params":[{"name":"user","value":"a%40b"},{"name":"tag","value":"x"},{"name":"tag","value":"y"}]}`,
			mediaType: codegen.MediaTypeForm,
			want:      []string{"user=a@b recordedstring", "tag=x recordedstring", "tag=y recordedstring"},
		},
		{
			name:      "from the text",
			postData:  `{"mimeType":"application/x-www-form-urlencoded; charset=UTF-8","params":[],"text":"user=a%40b&note=c+d&note=e"}`,
			mediaType: "application/x-www-form-urlencoded; charset=UTF-8",
			want:      []string{"user=a@b recordedstring", "note=c d recordedstring", "note=e recordedstring"},
		},
		{
			name:      "from the text where the parameters repeat it",
			postData:  `{"mimeType":"application/x-www-form-urlencoded","params":[{"name":"note","value":"c+d"}],"text":"note=c+d"}`,
			mediaType: codegen.MediaTypeForm,
			want:      []string{"note=c d recordedstring"},
		},
		{
			name:      "of parts from the parameters",
			postData:  `{"mimeType":"multipart/form-data; boundary=b","params":[{"name":"title","value":"100%25"},{"name":"photo","fileName":"me.png"}]}`,
			mediaType: "multipart/form-data; boundary=b",
			want:      []string{"title=100%25 recordedstring", "photo= file"},
		},
		{
			name:      "of parts from the text",
			postData:  `{"mimeType":"multipart/form-data; boundary=b","text":"` + parts + `"}`,
			mediaType: "multipart/form-data; boundary=b",
			want:      []string{"title=Me recordedstring", "photo= file"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			request := parseHARRequest(t, address+tt.postData)
			if got := pairs(request.Params, "formData"); !slices.Equal(got, tt.want) {
				t.Errorf("form = %q, want %q", got, tt.want)
			}
			if request.MediaType != tt.mediaType || request.Body != nil {
				t.Errorf("content = %q with body %v, want %q without one", request.MediaType, request.Body, tt.mediaType)
			}
		})
	}
}

func TestHARParserParseLeavesCookiesWithoutValues(t *testing.T) {
	t.Parallel()

	for _, members := range []string{
		`"cookies":[{"name":"theme","value":"dark"},{"name":"id","value":"1=2"}]`,
		`"headers":[{"name":"cookie","value":"theme=dark; id=1=2"}]`,
		`"headers":[{"name":"Cookie","value":"theme=dark; id=1=2"}],"cookies":[{"name":"theme","value":"dark"},{"name":"id","value":"1=2"}]`,
	} {
		request := parseHARRequest(t, `"url":"https://example.com/a",`+members)

		if len(request.Headers) != 0 {
			t.Errorf("headers = %+v, want none", request.Headers)
		}
		want := []codegen.Param{{Name: "theme", In: "cookie", Type: "string", Secret: true}, {Name: "id", In: "cookie", Type: "string", Secret: true}}
		if !reflect.DeepEqual(request.Params, want) {
			t.Errorf("cookies = %+v, want %+v", request.Params, want)
		}
	}
}

func TestHARParserParseNamesTheRequestsToOtherHosts(t *testing.T) {
	t.Parallel()

	spec, err := NewHARParser(false).Parse(context.Background(), readTestFixture(t, "har-form.json"))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	if want := []string{"GET /anything/ping: recorded on auth.example.com, will be sent to baseUrl"}; !slices.Equal(spec.Warnings, want) {
		t.Errorf("warnings = %q, want %q", spec.Warnings, want)
	}
}

func TestHARParserParseMarksTheStatusAsRecorded(t *testing.T) {
	t.Parallel()

	for status, want := range map[string][]codegen.Response{
		"404": {{StatusCode: "404", Recorded: true}},
		"0":   nil,
	} {
		spec, err := NewHARParser(false).Parse(context.Background(), []byte(`{"log":{"entries":[{"request":{"method":"GET","url":"https://example.com/a"},"response":{"status":`+status+`}}]}}`))
		if err != nil {
			t.Fatalf("Parse() error = %v", err)
		}
		if got := spec.Groups[0].Requests[0].Responses; !slices.Equal(got, want) {
			t.Errorf("responses to %s = %+v, want %+v", status, got, want)
		}
	}
}

func TestHARParserParseNamesAFormItCannotRead(t *testing.T) {
	t.Parallel()

	spec, err := NewHARParser(false).Parse(context.Background(), []byte(`{"log":{"entries":[{"request":{"method":"POST","url":"https://example.com/a",`+
		`"postData":{"mimeType":"multipart/form-data","text":"lost"}}}]}}`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	if want := []string{"POST /a: the form has no fields and is not generated"}; !slices.Equal(spec.Warnings, want) {
		t.Errorf("warnings = %q, want %q", spec.Warnings, want)
	}
}

func TestHARParserParseTellsAStaticResourceByItsTypeWithParameters(t *testing.T) {
	t.Parallel()

	for mimeType, static := range map[string]bool{
		"text/css":                              true,
		"text/css; charset=utf-8":               true,
		"Application/JavaScript;charset=UTF-8":  true,
		"image/svg+xml; charset=utf-8":          true,
		"application/json; charset=utf-8":       false,
		"text/html; charset=utf-8; note=text/x": false,
	} {
		spec, err := NewHARParser(false).Parse(context.Background(), []byte(`{"log":{"entries":[{"request":{"method":"GET","url":"https://example.com/assets/main"},`+
			`"response":{"status":200,"content":{"mimeType":"`+mimeType+`"}}}]}}`))
		if err != nil {
			t.Fatalf("Parse() error = %v", err)
		}
		if got := len(spec.Groups) == 0; got != static {
			t.Errorf("%s left out = %t, want %t", mimeType, got, static)
		}
	}
}
