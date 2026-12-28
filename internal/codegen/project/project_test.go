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
// has one file, build.sbt, and returns the source of the registry.
func writeRegistry(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	writeTestFile(t, root, "registry/galaxio-registry.yaml",
		"apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: gatling\n    source: local:"+filepath.Join(root, "pack")+"\n")
	writeTestFile(t, root, "pack/galaxio-pack.yaml",
		"apiVersion: galaxio.io/v1\nkind: TemplatePack\nname: gatling\nversion: 0.1.0\ntemplates:\n  - name: scala-sbt\n    path: scala-sbt\n")
	writeTestFile(t, root, "pack/scala-sbt/galaxio-template.yaml",
		"apiVersion: galaxio.io/v1\nkind: Template\nname: scala-sbt\nengine: go-template\ninputs:\n  Name:\n    default: orders\n  ScenarioObject:\n    default: HttpScenario\n  DebugRequests:\n    default: \"1\"\n  HttpExampleEnabled:\n    default: \"true\"\nfiles:\n  - from: files\n    to: .\n")
	writeTestFile(t, root, "pack/scala-sbt/files/build.sbt", "name := \"orders\"\n")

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
