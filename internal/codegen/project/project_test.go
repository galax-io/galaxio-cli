package project

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/galax-io/galaxio-cli/internal/codegen"
	"github.com/galax-io/galaxio-cli/internal/codegen/renderer"
)

func TestWriteLaysTheProjectOut(t *testing.T) {
	t.Setenv("GALAXIO_CACHE_DIR", t.TempDir())

	for _, tt := range []struct {
		name        string
		scaffold    *Scaffold
		files       []string
		actions     string
		codePackage string
	}{
		{
			name: "without a template",
			files: []string{
				"cases/AuthActions.scala",
				"cases/PetsActions.scala",
				"resources/bodies/createPet.json",
				"scenarios/PetsScenario.scala",
			},
			actions:     "cases/PetsActions.scala",
			codePackage: "package org.example.cases\n",
		},
		{
			name: "over a template",
			scaffold: &Scaffold{
				Registry: writeRegistry(t),
				Template: "gatling/scala-sbt",
				Values:   map[string]string{"NameWord": "orders", "PackagePath": "org/example"},
			},
			files: []string{
				"build.sbt",
				"src/test/resources/bodies/createPet.json",
				"src/test/scala/org/example/orders/cases/AuthActions.scala",
				"src/test/scala/org/example/orders/cases/PetsActions.scala",
				"src/test/scala/org/example/orders/scenarios/PetsScenario.scala",
			},
			actions:     "src/test/scala/org/example/orders/cases/PetsActions.scala",
			codePackage: "package org.example.orders.cases\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			destination := t.TempDir()

			summary, err := Write(context.Background(), petsSpec(), Options{
				Destination: destination,
				Package:     "org.example",
				IfExists:    codegen.IfExistsSuffix,
				Scaffold:    tt.scaffold,
			})
			if err != nil {
				t.Fatalf("Write() error = %v", err)
			}

			want := Summary{Destination: destination, Actions: 2, Scenarios: 1, BodyFiles: 1, Written: len(tt.files)}
			if !reflect.DeepEqual(summary, want) {
				t.Errorf("Write() = %+v, want %+v", summary, want)
			}
			if files := listFiles(t, destination); !slices.Equal(files, tt.files) {
				t.Fatalf("files = %q, want %q", files, tt.files)
			}
			actions, err := os.ReadFile(filepath.Join(destination, tt.actions))
			if err != nil {
				t.Fatalf("ReadFile() error = %v", err)
			}
			if !strings.HasPrefix(string(actions), tt.codePackage) {
				t.Errorf("%s = %q, want it to start with %q", tt.actions, actions, tt.codePackage)
			}
		})
	}
}

func TestWriteGivesTheSettingsOfAnAuthorization(t *testing.T) {
	t.Setenv("GALAXIO_CACHE_DIR", t.TempDir())

	const (
		added   = "intensity = 1\n\ntoken = ${?TOKEN}\n" + maskLine + "\n"
		missing = "the authorization needs gatling-picatinny and these lines in simulation.conf: token = ${?TOKEN}; " + maskLine
	)

	for _, tt := range []struct {
		name     string
		template []string
		bare     bool
		warnings []string
		settings string
	}{
		{name: "into the configuration of the template", template: []string{configurationFile}, settings: added},
		{name: "a template without a configuration", warnings: []string{missing}},
		{name: "no template", bare: true, warnings: []string{missing}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			destination := t.TempDir()
			opts := Options{Destination: destination, Package: "org.example", IfExists: codegen.IfExistsSuffix}
			if !tt.bare {
				opts.Scaffold = &Scaffold{
					Registry: writeRegistry(t, tt.template...),
					Template: "gatling/scala-sbt",
					Values:   map[string]string{"NameWord": "orders", "PackagePath": "org/example"},
				}
			}

			summary, err := Write(context.Background(), tokenSpec(), opts)

			if err != nil {
				t.Fatalf("Write() error = %v", err)
			}
			if !slices.Equal(summary.Warnings, tt.warnings) {
				t.Errorf("warnings = %q, want %q", summary.Warnings, tt.warnings)
			}
			if tt.settings == "" {
				return
			}
			got, err := os.ReadFile(filepath.Join(destination, configurationFile))
			if err != nil {
				t.Fatalf("ReadFile() error = %v", err)
			}
			if string(got) != tt.settings {
				t.Errorf("%s = %q, want %q", configurationFile, got, tt.settings)
			}
		})
	}
}

func TestWriteWarnsAboutAnAuthActionsThatStays(t *testing.T) {
	const (
		earlier = "object AuthActions {}\n"
		current = "object AuthActions {\n  val authorize = exec()\n}\n"
		needs   = "the authorization needs gatling-picatinny and these lines in simulation.conf: token = ${?TOKEN}; " + maskLine
	)

	for _, tt := range []struct {
		name     string
		existing string
		ifExists string
		warning  string
	}{
		{
			name: "kept beside the new one", existing: earlier, ifExists: codegen.IfExistsSuffix,
			warning: "AuthActions.scala is kept and has no authorize: take it from AuthActions.scala.generated",
		},
		{
			name: "kept alone", existing: earlier, ifExists: codegen.IfExistsSkip,
			warning: "AuthActions.scala is kept and has no authorize: generate it with --if-exists suffix",
		},
		{name: "replaced", existing: earlier, ifExists: codegen.IfExistsOverwrite},
		{name: "one with authorize", existing: current, ifExists: codegen.IfExistsSuffix},
	} {
		t.Run(tt.name, func(t *testing.T) {
			destination := t.TempDir()
			writeTestFile(t, destination, renderer.AuthActionsPath, tt.existing)

			summary, err := Write(context.Background(), tokenSpec(), Options{Destination: destination, Package: "org.example", IfExists: tt.ifExists})

			if err != nil {
				t.Fatalf("Write() error = %v", err)
			}
			got := slices.DeleteFunc(summary.Warnings, func(warning string) bool { return strings.HasPrefix(warning, "warning: skipped ") })
			want := []string{needs}
			if tt.warning != "" {
				want = append(want, tt.warning)
			}
			if !slices.Equal(got, want) {
				t.Errorf("warnings = %q, want %q", got, want)
			}
		})
	}
}

func TestWriteWarnsAboutAConfigurationThatStays(t *testing.T) {
	t.Setenv("GALAXIO_CACHE_DIR", t.TempDir())

	const (
		earlier = "intensity = 2\n"
		current = "token = ${?TOKEN}\n" + maskLine + "\n"
	)

	for _, tt := range []struct {
		name     string
		existing string
		ifExists string
		warning  string
	}{
		{
			name: "kept beside the new one", existing: earlier, ifExists: codegen.IfExistsSuffix,
			warning: "simulation.conf is kept and lacks settings of the authorization: take them from simulation.generated.conf",
		},
		{
			name: "kept alone", existing: earlier, ifExists: codegen.IfExistsSkip,
			warning: "simulation.conf is kept and lacks settings of the authorization: add token = ${?TOKEN}; " + maskLine,
		},
		{name: "replaced", existing: earlier, ifExists: codegen.IfExistsOverwrite},
		{name: "one with the settings", existing: current, ifExists: codegen.IfExistsSuffix},
		{
			name: "one with the settings commented out", existing: "# token = ${?TOKEN}\n  // " + maskLine + "\n", ifExists: codegen.IfExistsSkip,
			warning: "simulation.conf is kept and lacks settings of the authorization: add token = ${?TOKEN}; " + maskLine,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			destination := t.TempDir()
			writeTestFile(t, destination, configurationFile, tt.existing)
			scaffold := &Scaffold{
				Registry: writeRegistry(t, configurationFile),
				Template: "gatling/scala-sbt",
				Values:   map[string]string{"NameWord": "orders", "PackagePath": "org/example"},
			}

			summary, err := Write(context.Background(), tokenSpec(), Options{
				Destination: destination, Package: "org.example", IfExists: tt.ifExists, Scaffold: scaffold,
			})

			if err != nil {
				t.Fatalf("Write() error = %v", err)
			}
			got := slices.DeleteFunc(summary.Warnings, func(warning string) bool { return strings.HasPrefix(warning, "warning: skipped ") })
			var want []string
			if tt.warning != "" {
				want = []string{tt.warning}
			}
			if !slices.Equal(got, want) {
				t.Errorf("warnings = %q, want %q", got, want)
			}
		})
	}
}

// maskLine is what keeps the value of the token out of the log of a run.
const maskLine = `picatinny.redaction.additionalSensitiveKeys = ${?picatinny.redaction.additionalSensitiveKeys} ["token"]`

// tokenSpec describes one request that is sent with a token.
func tokenSpec() *codegen.Spec {
	return &codegen.Spec{Groups: []codegen.Group{{
		Name: "pets",
		Requests: []codegen.Request{{
			Method:        "GET",
			Path:          "/pets",
			Name:          "listPets",
			Authorization: &codegen.Authorization{Kind: codegen.AuthorizationHeader, Name: "Authorization", Prefix: "Bearer ", Settings: []string{"token"}},
		}},
	}}}
}

func TestWriteFilesCountsStatuses(t *testing.T) {
	dest := t.TempDir()

	writeTestFile(t, dest, "cases/Skip.scala", "same")
	writeTestFile(t, dest, "cases/Overwrite.scala", "old")

	files := []file{
		{path: "cases/New.scala", content: []byte("new"), mode: generatedMode},
		{path: "cases/Skip.scala", content: []byte("same"), mode: generatedMode},
		{path: "cases/Overwrite.scala", content: []byte("fresh"), mode: generatedMode},
	}

	written, err := writeFiles(dest, files[:1], codegen.IfExistsOverwrite)
	if err != nil {
		t.Fatalf("writeFiles(new) error = %v", err)
	}
	if written.Written != 1 || written.Skipped != 0 || written.Overwritten != 0 {
		t.Fatalf("unexpected new-file summary: %#v", written)
	}

	skipped, err := writeFiles(dest, files[1:2], codegen.IfExistsOverwrite)
	if err != nil {
		t.Fatalf("writeFiles(skip) error = %v", err)
	}
	if skipped.Skipped != 1 || skipped.Written != 0 || skipped.Overwritten != 0 {
		t.Fatalf("unexpected skipped summary: %#v", skipped)
	}

	overwritten, err := writeFiles(dest, files[2:], codegen.IfExistsOverwrite)
	if err != nil {
		t.Fatalf("writeFiles(overwrite) error = %v", err)
	}
	if overwritten.Overwritten != 1 || overwritten.Written != 0 || overwritten.Skipped != 0 {
		t.Fatalf("unexpected overwritten summary: %#v", overwritten)
	}
}

// petsSpec describes one group with one request that has a body, and one
// authentication scheme.
func petsSpec() *codegen.Spec {
	return &codegen.Spec{
		AuthSchemes: []codegen.AuthScheme{{Key: "basicAuth", Type: "basic"}},
		Groups: []codegen.Group{{
			Name: "pets",
			Requests: []codegen.Request{{
				Method: "POST",
				Path:   "/pets",
				Name:   "createPet",
				Body:   &codegen.BodySchema{Type: "object"},
			}},
		}},
	}
}

// writeRegistry writes a registry with the template gatling/scala-sbt, which
// has the file build.sbt and the files named, and returns the source of the
// registry.
func writeRegistry(t *testing.T, names ...string) string {
	t.Helper()

	root := t.TempDir()
	writeTestFile(t, root, "registry/galaxio-registry.yaml",
		"apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: gatling\n    source: local:"+filepath.Join(root, "pack")+"\n")
	writeTestFile(t, root, "pack/galaxio-pack.yaml",
		"apiVersion: galaxio.io/v1\nkind: TemplatePack\nname: gatling\nversion: 0.1.0\ntemplates:\n  - name: scala-sbt\n    path: scala-sbt\n")
	writeTestFile(t, root, "pack/scala-sbt/galaxio-template.yaml",
		"apiVersion: galaxio.io/v1\nkind: Template\nname: scala-sbt\nengine: go-template\ninputs:\n  Name:\n    default: orders\n  ScenarioObject:\n    default: HttpScenario\n  DebugRequests:\n    default: \"1\"\n  HttpExampleEnabled:\n    default: \"true\"\nfiles:\n  - from: files\n    to: .\n")
	writeTestFile(t, root, "pack/scala-sbt/files/build.sbt", "name := \"orders\"\n")
	for _, name := range names {
		writeTestFile(t, root, "pack/scala-sbt/files/"+name, "intensity = 1\n")
	}

	return "local:" + filepath.Join(root, "registry")
}

func writeTestFile(t *testing.T, root string, name string, content string) {
	t.Helper()

	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
}

// listFiles returns the sorted slash-separated paths of the files under root.
func listFiles(t *testing.T, root string) []string {
	t.Helper()

	var files []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		relative, err := filepath.Rel(root, path)
		files = append(files, filepath.ToSlash(relative))
		return err
	})
	if err != nil {
		t.Fatalf("WalkDir() error = %v", err)
	}
	slices.Sort(files)

	return files
}
