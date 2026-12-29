package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	generateData = "testdata/generate/"

	simulations = "src/test/scala/com/example/perf/shop/"
)

// writeScenarioTemplate writes a template whose simulations run a scenario, as
// the published one does, and returns the source of its registry. The template
// has the named inputs next to those of every project.
func writeScenarioTemplate(t *testing.T, inputs ...string) string {
	t.Helper()

	registryRoot, packRoot := writeGenerateInitTemplateCatalogFixture(t)
	manifest := `apiVersion: galaxio.io/v1
kind: Template
name: scala-sbt
engine: go-template
inputs:
  Name:
    default: shop
  NameWord:
    default: shop
  Package:
    default: org.example
  PackagePath:
    default: org/example
`
	scenario, requests, example := "HttpScenario", "1", ""
	for _, input := range inputs {
		switch input {
		case "ScenarioObject":
			manifest += "  ScenarioObject:\n    default: HttpScenario\n"
			scenario = "{{ .ScenarioObject }}"
		case "DebugRequests":
			manifest += "  DebugRequests:\n    default: \"1\"\n"
			requests = "{{ .DebugRequests }}"
		case "HttpExampleEnabled":
			manifest += "  HttpExampleEnabled:\n    default: \"true\"\n"
			example = "    if: '{{ .HttpExampleEnabled }}'\n"
		}
	}
	writeGenerateFile(t, packRoot, "scala-sbt/galaxio-template.yaml", manifest+
		"files:\n  - from: files\n    to: .\n  - from: examples/http\n    to: .\n"+example)

	const directory = "/src/test/scala/{{ .PackagePath }}/{{ .NameWord }}/"
	for _, simulation := range []string{"Debug", "Stability", "MaxPerformance"} {
		writeGenerateFile(t, packRoot, "scala-sbt/files"+directory+simulation+".scala",
			"setUp("+scenario+"().inject(profile))\nfailedRequests.count.lte(0)\nsuccessfulRequests.count.gte("+requests+")\n")
	}
	writeGenerateFile(t, packRoot, "scala-sbt/examples/http"+directory+"cases/HttpActions.scala", "object HttpActions\n")
	writeGenerateFile(t, packRoot, "scala-sbt/examples/http"+directory+"scenarios/HttpScenario.scala", "object HttpScenario\n")

	return "local:" + registryRoot
}

func writeCurrentTemplate(t *testing.T) string {
	t.Helper()

	return writeScenarioTemplate(t, "ScenarioObject", "DebugRequests", "HttpExampleEnabled")
}

// writeSpec writes an OpenAPI description with the given paths and returns its
// path.
func writeSpec(t *testing.T, paths string) string {
	t.Helper()

	return writeInput(t, "shop.yaml", "openapi: 3.0.3\ninfo: {title: Shop, version: 1.0.0}\npaths:\n"+paths)
}

func writeInput(t *testing.T, name string, content string) string {
	t.Helper()

	directory := t.TempDir()
	writeGenerateFile(t, directory, name, content)

	return filepath.Join(directory, name)
}

// generateProject runs generate with --init over the template of registry, and
// returns the directory of the project and what the command reported.
func generateProject(t *testing.T, registry string, input string, flags ...string) (string, string) {
	t.Helper()

	destination := t.TempDir()
	code, _, stderr := runCLI(append([]string{"generate", "swagger", "--from", input, "--dest", destination,
		"--init", "--registry", registry, "--set", "Name=shop"}, flags...)...)
	if code != exitOK {
		t.Fatalf("generate exited %d and reported %q", code, stderr)
	}

	return destination, stderr
}

func assertContains(t *testing.T, name string, content string, wants ...string) {
	t.Helper()

	for _, want := range wants {
		if !strings.Contains(content, want) {
			t.Errorf("%s = %q, want %q in it", name, content, want)
		}
	}
}

// assertSimulations checks which scenario the simulations of a project run and
// how many successful requests Debug waits for.
func assertSimulations(t *testing.T, destination string, scenario string, requests int) {
	t.Helper()

	for _, simulation := range []string{"Debug", "Stability", "MaxPerformance"} {
		assertContains(t, simulation, readGenerated(t, destination, simulations+simulation+".scala"), "setUp("+scenario+"().inject(profile))\n")
	}
	assertContains(t, "Debug", readGenerated(t, destination, simulations+"Debug.scala"),
		"failedRequests.count.lte(0)", fmt.Sprintf("successfulRequests.count.gte(%d)", requests))
}

// httpExample returns the files of the example of the template in a project.
func httpExample(t *testing.T, destination string) []string {
	t.Helper()

	var found []string
	for path := range renderedProject(t, destination) {
		if strings.Contains(path, "/Http") {
			found = append(found, path)
		}
	}
	slices.Sort(found)

	return found
}

const oneGroup = `  /pets:
    get: {operationId: listPets, responses: {"200": {description: OK}}}
    post: {operationId: createPet, responses: {"201": {description: OK}}}
  /pets/{petId}:
    get: {operationId: getPet, responses: {"200": {description: OK}}}
`

const twoGroups = `  /pets:
    get: {tags: [pets], operationId: listPets, responses: {"200": {description: OK}}}
  /orders:
    get: {tags: [orders], operationId: listOrders, responses: {"200": {description: OK}}}
  /pets/first:
    get: {tags: [pets], operationId: getFirst, responses: {"200": {description: OK}}}
`

func TestGenerateInitRunsTheScenarioOfOneGroup(t *testing.T) {
	isolateCLI(t)

	destination, stderr := generateProject(t, writeCurrentTemplate(t), writeSpec(t, oneGroup))

	if stderr != "" {
		t.Errorf("stderr = %q, want nothing", stderr)
	}
	assertSimulations(t, destination, "PetsScenario", 3)
	if found := httpExample(t, destination); len(found) != 0 {
		t.Errorf("the project has the example of the template: %q", found)
	}
	assertContains(t, "PetsActions", readGenerated(t, destination, simulations+"cases/PetsActions.scala"), "val listPets", "val createPet", "val getPet")
}

func TestGenerateInitRunsEveryGroupInOneScenario(t *testing.T) {
	isolateCLI(t)

	destination, _ := generateProject(t, writeCurrentTemplate(t), writeSpec(t, twoGroups))

	assertSimulations(t, destination, "AllScenario", 3)
	assertFile(t, filepath.Join(destination, filepath.FromSlash(simulations+"scenarios/AllScenario.scala")), `package com.example.perf.shop.scenarios

import io.gatling.core.Predef._
import io.gatling.core.structure.ScenarioBuilder

object AllScenario {
  def apply(): ScenarioBuilder = new AllScenario().scn
}

class AllScenario {

  val scn: ScenarioBuilder = scenario("All Scenario")
    .exec(new PetsScenario().chain)
    .exec(new OrdersScenario().chain)

}
`)
}

func TestGenerateInitCountsARequestThatWaitsForAValue(t *testing.T) {
	isolateCLI(t)

	destination, _ := generateProject(t, writeCurrentTemplate(t), writeSpec(t, oneGroup))

	assertContains(t, "PetsFeeder", readGenerated(t, destination, simulations+"feeders/PetsFeeder.scala"), `// "petId" -> "",`)
	assertSimulations(t, destination, "PetsScenario", 3)
}

func TestGenerateInitWarnsAboutATemplateThatTakesNoScenario(t *testing.T) {
	isolateCLI(t)

	const warning = "template gatling/scala-sbt has no inputs %s: its simulations do not run the generated PetsScenario"
	for _, tt := range []struct {
		name    string
		inputs  []string
		missing string
	}{
		{name: "none", missing: "ScenarioObject, DebugRequests, HttpExampleEnabled"},
		{name: "without the scenario", inputs: []string{"DebugRequests", "HttpExampleEnabled"}, missing: "ScenarioObject"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			registry := writeScenarioTemplate(t, tt.inputs...)
			input := writeSpec(t, oneGroup)
			want := fmt.Sprintf(warning, tt.missing)

			if _, stderr := generateProject(t, registry, input); stderr != "warning: "+want+"\n" {
				t.Errorf("stderr = %q, want the warning %q", stderr, want)
			}

			code, stdout, _ := runCLI("generate", "swagger", "--from", input, "--dest", t.TempDir(), "--init", "--registry", registry, "-o", "json")
			var output generateOutput
			if err := json.Unmarshal([]byte(stdout), &output); err != nil || code != exitOK {
				t.Fatalf("generate exited %d and printed %q: %v", code, stdout, err)
			}
			if !slices.Equal(output.Warnings, []string{want}) {
				t.Errorf("warnings = %q, want %q", output.Warnings, want)
			}
		})
	}
}

func TestGenerateInitKeepsAGroupNamedAsTheExampleApart(t *testing.T) {
	isolateCLI(t)

	spec := writeSpec(t, `  /pets:
    get: {tags: [http], operationId: listPets, responses: {"200": {description: OK}}}
`)
	destination, _ := generateProject(t, writeCurrentTemplate(t), spec, "--set", "HttpExampleEnabled=true")

	for path := range renderedProject(t, destination) {
		if strings.HasSuffix(path, ".generated") {
			t.Errorf("%s is a copy the build leaves out", path)
		}
	}
	if found := httpExample(t, destination); len(found) <= 2 {
		t.Errorf("files of the example and of the group = %q", found)
	}
}

func TestGenerateInitPrefersTheScenarioOfTheUser(t *testing.T) {
	isolateCLI(t)

	values := writeInput(t, "values.yaml", "DebugRequests: \"7\"\nHttpExampleEnabled: \"true\"\n")
	for _, tt := range []struct {
		name     string
		flags    []string
		scenario string
		requests int
		example  int
	}{
		{name: "scenario", flags: []string{"--set", "ScenarioObject=HttpScenario"}, scenario: "HttpScenario", requests: 3, example: 2},
		{name: "count and example", flags: []string{"--values", values}, scenario: "PetsScenario", requests: 7, example: 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			destination, _ := generateProject(t, writeCurrentTemplate(t), writeSpec(t, oneGroup), tt.flags...)

			assertSimulations(t, destination, tt.scenario, tt.requests)
			if found := httpExample(t, destination); len(found) != tt.example {
				t.Errorf("files of the example = %q, want %d", found, tt.example)
			}
		})
	}
}

func TestGenerateInitNamesTheProjectAfterTheCurrentDirectory(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "orders")
	if err := os.Mkdir(directory, 0o755); err != nil {
		t.Fatalf("create directory: %v", err)
	}
	t.Chdir(directory)

	values, err := resolveGenerateTemplateValues(generateOptions{dest: ".", pkg: "org.example"})

	if err != nil || values["Name"] != "orders" || values["NameWord"] != "orders" {
		t.Errorf("Name = %q, NameWord = %q, error %v; want orders", values["Name"], values["NameWord"], err)
	}
}

func TestGenerateWritesNothingAfterAnInterrupt(t *testing.T) {
	spec := writeSpec(t, "  /a:\n    get:\n      responses:\n        '200': {description: ok}\n")
	destination := filepath.Join(t.TempDir(), "out")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stderr bytes.Buffer

	code := executeContext(ctx, []string{"generate", "swagger", "--from", spec, "--dest", destination}, io.Discard, &stderr)

	if _, err := os.Stat(destination); !errors.Is(err, os.ErrNotExist) || code != exitRuntime {
		t.Errorf("exit %d, stat %v, stderr %q; want a failure that writes nothing", code, err, stderr.String())
	}
}

// generateFrom runs generate over an input into a directory that does not exist
// yet, and returns that directory with the exit code and what was reported.
func generateFrom(t *testing.T, format string, name string, content string) (string, int, string) {
	t.Helper()

	destination := filepath.Join(t.TempDir(), "out")
	code, _, stderr := runCLI("generate", format, "--from", writeInput(t, name, content), "--dest", destination)

	return destination, code, stderr
}

// generatedText returns the text of the files of destination that match pattern.
func generatedText(t *testing.T, destination string, pattern string) string {
	t.Helper()

	files, err := filepath.Glob(filepath.Join(destination, filepath.FromSlash(pattern)))
	if err != nil || len(files) == 0 {
		t.Fatalf("no file matches %s: %v", pattern, err)
	}
	var builder strings.Builder
	for _, file := range files {
		payload, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		builder.Write(payload)
	}

	return builder.String()
}

func TestGenerateKeepsTheTypeOfAnAuthSchemeInItsComment(t *testing.T) {
	destination, code, stderr := generateFrom(t, "swagger", "auth.yaml", "swagger: \"2.0\"\ninfo: {title: a, version: \"1\"}\n"+
		"securityDefinitions:\n  k: {type: \"x\\n  val leaked = 1\"}\npaths:\n  /a:\n    get:\n      responses: {\"200\": {description: ok}}\n")

	if code != exitOK {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	for line := range strings.Lines(generatedText(t, destination, "cases/AuthActions.scala")) {
		if strings.Contains(line, "val leaked") && !strings.HasPrefix(strings.TrimSpace(line), "//") {
			t.Errorf("the type left its comment: %q", line)
		}
	}
}
