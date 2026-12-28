package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	samples = "../../internal/codegen/testdata/"

	webhooksInput = samples + "webhook-example-openapi31.yaml"
)

var declarationPattern = regexp.MustCompile(`(?m)^(?:object|class) \S+|^  val \S+ = http\(`)

// generatedNames lists the files of a project and the objects, classes and
// requests they declare. It leaves out the files of values and the scenario of
// all groups, which describe no request.
func generatedNames(t *testing.T, project map[string]string) []string {
	t.Helper()

	var names []string
	for _, path := range slices.Sorted(maps.Keys(project)) {
		if strings.HasPrefix(path, "feeders/") || path == "scenarios/AllScenario.scala" {
			continue
		}
		names = append(names, path)
		for _, declaration := range declarationPattern.FindAllString(project[path], -1) {
			names = append(names, "  "+strings.TrimSuffix(strings.TrimSpace(declaration), " = http("))
		}
	}

	return names
}

func TestGenerateKeepsTheNamesOfThePublishedVersion(t *testing.T) {
	isolateCLI(t)

	var got strings.Builder
	for _, tt := range []struct {
		format string
		input  string
	}{
		{format: "swagger", input: "petstore-swagger2.json"},
		{format: "swagger", input: "petstore-swagger2.yaml"},
		{format: "swagger", input: "petstore-expanded.json"},
		{format: "swagger", input: "petstore-openapi3.yaml"},
		{format: "swagger", input: "petstore-openapi31.yaml"},
		{format: "har", input: "har-short.json"},
		{format: "har", input: "har-application-json.json"},
		{format: "har", input: "har-query-encoded.json"},
		{format: "postman", input: "sample-collection.json"},
	} {
		destination := t.TempDir()
		mustGenerate(t, tt.format, "--from", samples+tt.input, "--dest", destination)
		fmt.Fprintf(&got, "%s\n%s\n\n", tt.input, strings.Join(generatedNames(t, renderedProject(t, destination)), "\n"))
	}

	assertFile(t, filepath.Join("testdata", "generate", "names.txt"), got.String())
}

func TestGenerateInitOfADescriptionWithoutRequestsKeepsTheProjectOfTheTemplate(t *testing.T) {
	isolateCLI(t)

	values := []string{"--set", "Name=orders", "--set", "NameWord=orders"}
	for name, registry := range map[string]string{
		"with the inputs":    writeCurrentTemplate(t),
		"without the inputs": writeScenarioTemplate(t),
	} {
		t.Run(name, func(t *testing.T) {
			template := t.TempDir()
			if code, _, stderr := runCLI(append([]string{"template", "init", "gatling/scala-sbt", "--registry", registry, "-d", template,
				"--set", "Package=com.example.perf", "--set", "PackagePath=com/example/perf"}, values...)...); code != exitOK {
				t.Fatalf("template init exited %d and reported %q", code, stderr)
			}

			destination, stderr := generateProject(t, registry, webhooksInput, values...)

			if stderr != "" {
				t.Errorf("stderr = %q, want nothing", stderr)
			}
			assertSameProject(t, renderedProject(t, destination), renderedProject(t, template))
		})
	}
}

func TestTemplateInitReportsTheSameFieldsInJSON(t *testing.T) {
	isolateCLI(t)

	registryRoot, packRoot := writeGenerateInitTemplateCatalogFixture(t)
	destination := t.TempDir()

	code, stdout, stderr := runCLI("template", "init", "gatling/scala-sbt", "--registry", "local:"+registryRoot, "-d", destination, "-o", "json")

	if code != exitOK || stderr != "" {
		t.Fatalf("template init exited %d and reported %q", code, stderr)
	}
	want := fmt.Sprintf(`{"template":"gatling/scala-sbt","version":"1.0.0","packVersion":"0.1.0","source":%q,"destination":%q,"files":%d,"status":"rendered"}`+"\n",
		"local:"+packRoot, destination, len(renderedProject(t, destination)))
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

func readGenerated(t *testing.T, destination string, path string) string {
	t.Helper()

	content, err := os.ReadFile(filepath.Join(destination, filepath.FromSlash(path)))
	if err != nil {
		t.Fatalf("read a generated file: %v", err)
	}

	return string(content)
}
