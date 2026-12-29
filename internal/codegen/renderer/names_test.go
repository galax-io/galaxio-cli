package renderer

import (
	"maps"
	"path"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

func groupOf(name string, requests ...string) codegen.Group {
	group := codegen.Group{Name: name}
	for _, request := range requests {
		group.Requests = append(group.Requests, codegen.Request{Method: "GET", Path: "/", Name: request})
	}

	return group
}

// requestNames returns the names nameProject gives to the requests of one group.
func requestNames(requests ...string) []string {
	return nameProject(&codegen.Spec{Groups: []codegen.Group{groupOf("orders", requests...)}}, false)[0].requests
}

func groupObjects(spec *codegen.Spec, scaffold bool) []string {
	var objects []string
	for _, group := range nameProject(spec, scaffold) {
		objects = append(objects, group.object)
	}

	return objects
}

func TestNameProjectReplacesTheWordsScalaDoesNotAllow(t *testing.T) {
	t.Parallel()

	for _, word := range []string{
		"abstract", "case", "catch", "class", "def", "do", "else", "extends", "false", "final", "finally", "for",
		"forSome", "if", "implicit", "import", "lazy", "macro", "match", "new", "null", "object", "override", "package",
		"private", "protected", "return", "sealed", "super", "this", "throw", "trait", "try", "true", "type", "val",
		"var", "while", "with", "yield",
		"enum", "export", "given", "then",
		"clone", "finalize", "getClass", "hashCode", "notify", "notifyAll", "toString", "wait",
		"http", "status",
	} {
		if got, want := requestNames(word), []string{word + "Request"}; !slices.Equal(got, want) {
			t.Errorf("name of %q = %q, want %q", word, got, want)
		}
	}
}

func TestNameProjectKeepsTheWordsScalaAllows(t *testing.T) {
	t.Parallel()

	want := []string{"equals", "eq", "scenario", "exec", "get", "body", "end", "listOrders", "создатьЗаказ"}
	if got := requestNames(want...); !slices.Equal(got, want) {
		t.Errorf("names = %q, want %q", got, want)
	}
}

func TestNameProjectNamesWhatHasNoNameOrStartsWithADigit(t *testing.T) {
	t.Parallel()

	if got, want := requestNames("2fa", ""), []string{"request2fa", "request"}; !slices.Equal(got, want) {
		t.Errorf("names = %q, want %q", got, want)
	}
	spec := &codegen.Spec{Groups: []codegen.Group{groupOf("2024", "a"), groupOf("", "b")}}
	if got, want := groupObjects(spec, false), []string{"Request2024", "Default"}; !slices.Equal(got, want) {
		t.Errorf("groups = %q, want %q", got, want)
	}
}

func TestNameProjectNumbersARepeatedName(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		in   []string
		want []string
	}{
		{name: "in the order of the description", in: []string{"postPets", "postPets", "postPets"}, want: []string{"postPets", "postPets2", "postPets3"}},
		{name: "without taking a name that is there", in: []string{"a", "a", "a2"}, want: []string{"a", "a3", "a2"}},
		{name: "whatever the case", in: []string{"listpets", "listPets"}, want: []string{"listpets", "listPets2"}},
		{name: "after a replaced word", in: []string{"typeRequest", "type"}, want: []string{"typeRequest", "typeRequest2"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := requestNames(tt.in...); !slices.Equal(got, tt.want) {
				t.Errorf("names = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNameProjectNumbersARequestRepeatedInAnotherGroup(t *testing.T) {
	t.Parallel()

	groups := nameProject(&codegen.Spec{Groups: []codegen.Group{groupOf("pets", "create"), groupOf("orders", "create")}}, false)

	if got, want := groups[1].requests, []string{"create2"}; !slices.Equal(got, want) {
		t.Errorf("names = %q, want %q", got, want)
	}
}

func TestNameProjectKeepsGroupsApartFromTheFilesOfTheProject(t *testing.T) {
	t.Parallel()

	groups := []codegen.Group{
		groupOf("auth", "a"), groupOf("http", "b"), groupOf("kafka", "c"), groupOf("jdbc", "d"), groupOf("amqp", "e"),
		groupOf("all", "f"), groupOf("petAdmin", "g"), groupOf("petadmin", "h"),
	}
	for _, tt := range []struct {
		name     string
		spec     *codegen.Spec
		scaffold bool
		want     []string
	}{
		{
			name: "sources", spec: &codegen.Spec{Groups: groups},
			want: []string{"Auth", "Http", "Kafka", "Jdbc", "Amqp", "All2", "PetAdmin", "Petadmin2"},
		},
		{
			name: "authentication and a template", scaffold: true,
			spec: &codegen.Spec{Groups: groups, AuthSchemes: []codegen.AuthScheme{{Key: "basic"}}},
			want: []string{"Auth2", "Http2", "Kafka2", "Jdbc2", "Amqp2", "All2", "PetAdmin", "Petadmin2"},
		},
		{name: "one group", spec: &codegen.Spec{Groups: groups[5:6]}, want: []string{"All"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := groupObjects(tt.spec, tt.scaffold); !slices.Equal(got, tt.want) {
				t.Errorf("groups = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestRenderCallsAFileByANameAFileSystemAllows allows 255 bytes for the name of
// a file, with .generated and a number in it.
func TestRenderCallsAFileByANameAFileSystemAllows(t *testing.T) {
	t.Parallel()

	const greatest = 255
	long := strings.Repeat("segment", 40)
	body := &codegen.BodySchema{Type: "object"}
	for _, name := range []string{long, strings.Repeat("я", 140), strings.Repeat("a", 236), strings.Repeat("b", 250)} {
		files := renderFiles(t, &codegen.Spec{Groups: []codegen.Group{
			{Name: name, Requests: []codegen.Request{
				{Method: "POST", Path: "/a", Name: name, Body: body}, {Method: "POST", Path: "/b", Name: name, Body: body},
			}},
			{Name: name + "Other", Requests: []codegen.Request{request("get", "/c")}},
		}})

		bodies, actions := 0, 0
		for file, content := range files {
			if base := path.Base(file); len(base)+len(".generated") > greatest || !utf8.ValidString(base) {
				t.Errorf("name of a file = %q with %d bytes, want text that leaves room for .generated in %d", base, len(base), greatest)
			}
			switch path.Dir(file) {
			case "resources/bodies":
				bodies++
				if !slices.ContainsFunc(slices.Collect(maps.Values(files)), func(code string) bool {
					return strings.Contains(code, `"bodies/`+path.Base(file)+`"`)
				}) {
					t.Errorf("no request sends the body %s, content %q", file, content)
				}
			case "cases":
				actions++
			}
		}
		if bodies != 2 || actions != 2 {
			t.Errorf("%d bodies and %d files of requests, want 2 and 2", bodies, actions)
		}
	}
}

func TestRenderKeepsTheLongNameOfARequestWithoutAFile(t *testing.T) {
	t.Parallel()

	name := strings.Repeat("segment", 40)
	if got := requestNames(name); !slices.Equal(got, []string{name}) {
		t.Errorf("names = %q, want %q", got, name)
	}
}
