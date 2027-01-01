package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/galax-io/galaxio-cli/internal/codegen"
)

const openAPIInput = "../../internal/codegen/testdata/petstore-openapi3.yaml"

// generateInputs names one input of every format generate reads.
var generateInputs = []struct {
	name   string
	format string
	input  string
}{
	{name: "swagger2", format: "swagger", input: swaggerInput},
	{name: "openapi3", format: "swagger", input: openAPIInput},
	{name: "har", format: "har", input: harInput},
	{name: "postman", format: "postman", input: postmanInput},
}

// mustGenerate runs generate with args, checks that it succeeds without a word
// on stderr, and returns what it printed.
func mustGenerate(t *testing.T, args ...string) string {
	t.Helper()

	code, stdout, stderr := runCLI(append([]string{"generate"}, args...)...)
	if code != exitOK || stderr != "" && stderr != sampleSettingsWarning {
		t.Fatalf("generate %q exited %d and reported %q, want %d and at most the settings of the sample collection", args, code, stderr, exitOK)
	}

	return stdout
}

// mustGenerateReporting is mustGenerate for a run that reports want on stderr.
func mustGenerateReporting(t *testing.T, want string, args ...string) string {
	t.Helper()

	code, stdout, stderr := runCLI(append([]string{"generate"}, args...)...)
	if code != exitOK || stderr != want {
		t.Fatalf("generate %q exited %d and reported %q, want %d and %q", args, code, stderr, exitOK, want)
	}

	return stdout
}

// editedReport is what generate says when it runs again with suffix over the
// input of name after an edit of the first file of the project, which for the
// collection is AuthActions.
func editedReport(name string) string {
	if name != "postman" {
		return ""
	}

	return sampleSettingsWarning + "warning: AuthActions.scala is kept and has no authorize: take it from AuthActions.scala.generated\n"
}

// assertSameProject compares two results of renderedProject and names every
// file that differs.
func assertSameProject(t *testing.T, got map[string]string, want map[string]string) {
	t.Helper()

	for path, content := range want {
		if current, ok := got[path]; !ok {
			t.Errorf("%s is missing", path)
		} else if current != content {
			t.Errorf("%s = %q, want %q", path, current, content)
		}
	}
	for path := range got {
		if _, ok := want[path]; !ok {
			t.Errorf("%s is not expected", path)
		}
	}
}

func TestGenerateFirstRunWritesTheRecordedFiles(t *testing.T) {
	isolateCLI(t)

	for _, tt := range []struct {
		recorded string
		format   string
		input    string
	}{
		{recorded: "openapi3", format: "swagger", input: openAPIInput},
		{recorded: "har", format: "har", input: harInput},
		{recorded: "postman", format: "postman", input: postmanInput},
	} {
		t.Run(tt.recorded, func(t *testing.T) {
			destination := t.TempDir()

			mustGenerate(t, tt.format, "--from", tt.input, "--dest", destination)

			assertSameProject(t, renderedProject(t, destination),
				renderedProject(t, filepath.Join("testdata", "generate", tt.recorded)))
		})
	}
}

func TestGenerateNamesARelativeDestinationByItsAbsolutePath(t *testing.T) {
	isolateCLI(t)

	input, err := filepath.Abs(postmanInput)
	if err != nil {
		t.Fatalf("resolve the input: %v", err)
	}

	for _, destination := range []struct {
		name      string
		flags     []string
		directory string
	}{
		{name: "default"},
		{name: "relative", flags: []string{"--dest", "out"}, directory: "out"},
	} {
		for _, output := range []struct {
			format string
			names  string
		}{
			{format: outputText, names: " body files in %s\n"},
			{format: outputJSON, names: `,"destination":%q,`},
		} {
			t.Run(destination.name+" "+output.format, func(t *testing.T) {
				work := t.TempDir()
				t.Chdir(work)

				stdout := mustGenerate(t, append([]string{"postman", "--from", input, "-o", output.format}, destination.flags...)...)

				if want := fmt.Sprintf(output.names, filepath.Join(work, destination.directory)); !strings.Contains(stdout, want) {
					t.Errorf("stdout = %q, want it to contain %q", stdout, want)
				}
			})
		}
	}
}

func TestGenerateInitReportsTheOptionsItWasGiven(t *testing.T) {
	isolateCLI(t)

	registryRoot, _ := writeGenerateInitTemplateCatalogFixture(t)
	destination := t.TempDir()

	stdout := mustGenerate(t, "postman", "--from", postmanInput, "--dest", destination, "--package", "org.example",
		"--if-exists", "merge", "--init", "--registry", "local:"+registryRoot, "-o", "json")

	want := fmt.Sprintf(`{"template":"scala-sbt","source":%q,"destination":%q,"package":"org.example",`+
		`"ifExists":"merge",%s"init":true,"actions":3,"scenarios":2,"bodyFiles":1,`+
		`"filesWritten":%d,"filesSkipped":0,"filesConflicted":0,"filesOverwritten":0}`+"\n",
		postmanInput, destination, sampleWarnings, len(renderedProject(t, destination)))
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

func TestGenerateInitWithUnreadableValuesCreatesNoDestination(t *testing.T) {
	isolateCLI(t)

	registryRoot, _ := writeGenerateInitTemplateCatalogFixture(t)
	destination := filepath.Join(t.TempDir(), "project")
	missing := filepath.Join(t.TempDir(), "missing.yaml")

	code, _, _ := runCLI("generate", "postman", "--from", postmanInput, "--dest", destination,
		"--init", "--registry", "local:"+registryRoot, "--values", missing)

	if code != exitUsage {
		t.Errorf("exit code = %d, want %d", code, exitUsage)
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Errorf("stat of the destination gave %v, want it not to exist", err)
	}
}

func TestGenerateInitNamesAnOccupiedDestinationBeforeUnreadableValues(t *testing.T) {
	isolateCLI(t)

	registryRoot, _ := writeGenerateInitTemplateCatalogFixture(t)
	destination := t.TempDir()
	writeGenerateFile(t, destination, "existing.txt", "keep\n")

	invocation{
		args: []string{"generate", "postman", "--from", postmanInput, "--dest", destination,
			"--init", "--registry", "local:" + registryRoot, "--values", filepath.Join(t.TempDir(), "missing.yaml")},
		code: exitRuntime,
		stderr: fmt.Sprintf("Error: write generated files: destination %q already contains files; "+
			"rerun with --if-exists to allow project regeneration\n", destination),
	}.check(t)
}

func TestGenerateWithoutInitIgnoresUnreadableValues(t *testing.T) {
	isolateCLI(t)

	mustGenerate(t, "postman", "--from", postmanInput, "--dest", t.TempDir(),
		"--values", filepath.Join(t.TempDir(), "missing.yaml"))
}

func TestGenerateInitKeepsTheTemplateFileOnASharedPath(t *testing.T) {
	isolateCLI(t)

	registryRoot, packRoot := writeGenerateInitTemplateCatalogFixture(t)
	writeGenerateFile(t, packRoot, "scala-sbt/files/src/test/resources/bodies/createOrder.json", "template\n")
	destination := t.TempDir()

	mustGenerate(t, "postman", "--from", postmanInput, "--dest", destination, "--init", "--registry", "local:"+registryRoot)

	generated, err := os.ReadFile(filepath.Join("testdata", "generate", "postman", "resources", "bodies", "createOrder.json"))
	if err != nil {
		t.Fatalf("read the recorded body: %v", err)
	}
	bodies := filepath.Join(destination, "src", "test", "resources", "bodies")
	assertFile(t, filepath.Join(bodies, "createOrder.json"), "template\n")
	assertFile(t, filepath.Join(bodies, "createOrder.generated.json"), string(generated))
}

func TestGenerateSkipWarnsAboutEveryMatchingFile(t *testing.T) {
	isolateCLI(t)

	destination := t.TempDir()
	args := []string{"har", "--from", harInput, "--dest", destination, "--if-exists", "skip"}
	mustGenerate(t, args...)

	invocation{
		args: append([]string{"generate"}, args...),
		stdout: fmt.Sprintf("Generated 1 action files, 1 scenario files, 0 body files in %s\n"+
			"Files written: 0, skipped: 2, conflicts: 0, overwritten: 0\n", destination),
		stderr: fmt.Sprintf("warning: skipped existing file %s\nwarning: skipped existing file %s\n",
			filepath.Join(destination, "cases", "HttpbinOrgActions.scala"),
			filepath.Join(destination, "scenarios", "HttpbinOrgScenario.scala")),
	}.check(t)
}

func TestGenerateSwaggerWritesTheSameFilesEveryTime(t *testing.T) {
	const runs = 20

	isolateCLI(t)

	var first map[string]string
	for range runs {
		destination := t.TempDir()
		mustGenerate(t, "swagger", "--from", swaggerInput, "--dest", destination)

		files := renderedProject(t, destination)
		if first == nil {
			first = files
		}
		assertSameProject(t, files, first)
		if t.Failed() {
			return
		}
	}

	const schemes = "  // - bearerAuth (type=bearer, name=Authorization, in=header)\n" +
		"  // - basicAuth (type=basic, name=, in=)\n" +
		"  // - apiKeyAuth (type=apikey, name=X-API-Key, in=header)\n"
	if auth := first["cases/AuthActions.scala"]; !strings.Contains(auth, schemes) {
		t.Errorf("AuthActions.scala = %q, want the schemes in the order of the source:\n%s", auth, schemes)
	}
}

// assertCounts checks the line that sums up what a run did with its files.
func assertCounts(t *testing.T, stdout string, written, skipped, conflicts int) {
	t.Helper()

	want := fmt.Sprintf("\nFiles written: %d, skipped: %d, conflicts: %d, overwritten: 0\n", written, skipped, conflicts)
	if !strings.HasSuffix(stdout, want) {
		t.Errorf("stdout = %q, want it to end with %q", stdout, want)
	}
}

// editOneFile replaces the content of one file of the project in destination,
// and returns its slash-separated path and what renderedProject said of it.
func editOneFile(t *testing.T, destination string, content string) (string, string) {
	t.Helper()

	files := renderedProject(t, destination)
	path := slices.Min(slices.Collect(maps.Keys(files)))
	writeGenerateFile(t, destination, path, content)

	return path, files[path]
}

func TestGenerateAgainLeavesMatchingFilesUntouched(t *testing.T) {
	isolateCLI(t)

	registryRoot, _ := writeGenerateInitTemplateCatalogFixture(t)

	for _, layout := range []struct {
		name  string
		flags []string
	}{
		{name: "sources"},
		{name: "init", flags: []string{"--init", "--registry", "local:" + registryRoot}},
	} {
		for _, tt := range generateInputs {
			for _, strategy := range []string{"suffix", "merge"} {
				t.Run(layout.name+" "+tt.name+" "+strategy, func(t *testing.T) {
					destination := t.TempDir()
					args := append([]string{tt.format, "--from", tt.input, "--dest", destination, "--if-exists", strategy}, layout.flags...)
					mustGenerate(t, args...)
					first := renderedProject(t, destination)

					stdout := mustGenerate(t, args...)

					assertCounts(t, stdout, 0, len(first), 0)
					assertSameProject(t, renderedProject(t, destination), first)
				})
			}
		}
	}
}

func TestGenerateAgainWithSuffixCopiesOnlyTheEditedFile(t *testing.T) {
	isolateCLI(t)

	for _, tt := range generateInputs {
		t.Run(tt.name, func(t *testing.T) {
			destination := t.TempDir()
			args := []string{tt.format, "--from", tt.input, "--dest", destination, "--if-exists", "suffix"}
			mustGenerate(t, args...)
			edited, generated := editOneFile(t, destination, "edited\n")
			want := renderedProject(t, destination)
			files := len(want)
			want[edited+".generated"] = generated

			stdout := mustGenerateReporting(t, editedReport(tt.name), args...)

			assertCounts(t, stdout, 1, files-1, 0)
			assertSameProject(t, renderedProject(t, destination), want)
		})
	}
}

func TestGenerateAgainWithSuffixLeavesAMatchingCopyUntouched(t *testing.T) {
	isolateCLI(t)

	for _, tt := range generateInputs {
		t.Run(tt.name, func(t *testing.T) {
			destination := t.TempDir()
			args := []string{tt.format, "--from", tt.input, "--dest", destination, "--if-exists", "suffix"}
			mustGenerate(t, args...)
			files := len(renderedProject(t, destination))
			editOneFile(t, destination, "edited\n")
			mustGenerateReporting(t, editedReport(tt.name), args...)
			second := renderedProject(t, destination)

			stdout := mustGenerateReporting(t, editedReport(tt.name), args...)

			assertCounts(t, stdout, 0, files, 0)
			assertSameProject(t, renderedProject(t, destination), second)
		})
	}
}

func TestGenerateAgainWithMergeMarksOnlyTheEditedFile(t *testing.T) {
	isolateCLI(t)

	for _, tt := range generateInputs {
		t.Run(tt.name, func(t *testing.T) {
			destination := t.TempDir()
			args := []string{tt.format, "--from", tt.input, "--dest", destination, "--if-exists", "merge"}
			mustGenerate(t, args...)
			edited, generated := editOneFile(t, destination, "edited\n")
			want := renderedProject(t, destination)
			permissions, content, _ := strings.Cut(generated, " ")
			want[edited] = permissions + " <<<< generated\n" + content + "====\nedited\n>>>> existing\n"

			stdout := mustGenerate(t, args...)

			assertCounts(t, stdout, 0, len(want)-1, 1)
			assertSameProject(t, renderedProject(t, destination), want)
		})
	}
}

func TestGenerateHelpDescribesEverySourceOfFrom(t *testing.T) {
	const described = "path to the source file: Swagger or OpenAPI, HAR, or Postman collection\n"

	for _, command := range []string{"generate", "generate swagger", "generate har", "generate postman"} {
		t.Run(command, func(t *testing.T) {
			_, help, _ := runCLI(append(strings.Fields(command), "--help")...)

			var from string
			for line := range strings.Lines(help) {
				if strings.Contains(line, "--from string") {
					from = line
				}
			}
			if !strings.HasSuffix(from, " "+described) {
				t.Errorf("--help describes --from as %q, want %q", from, described)
			}
		})
	}
}

func TestGenerateInitReadsTheValuesOnce(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no /dev/fd to name a pipe with")
	}

	isolateCLI(t)

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("create pipe: %v", err)
	}
	t.Cleanup(func() { _ = reader.Close() })
	if _, err := writer.WriteString("NameWord: fromfile\n"); err != nil {
		t.Fatalf("write values: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close values: %v", err)
	}
	registryRoot, _ := writeGenerateInitTemplateCatalogFixture(t)
	destination := t.TempDir()

	mustGenerate(t, "postman", "--from", postmanInput, "--dest", destination, "--init",
		"--registry", "local:"+registryRoot, "--values", fmt.Sprintf("/dev/fd/%d", reader.Fd()))

	actions, err := os.ReadFile(filepath.Join(destination, "src", "test", "scala", "com", "example", "perf", "fromfile", "cases", "OrdersActions.scala"))
	if err != nil {
		t.Fatalf("read generated actions: %v", err)
	}
	if want := "package com.example.perf.fromfile.cases\n"; !strings.HasPrefix(string(actions), want) {
		t.Errorf("generated actions = %q, want them to start with %q", actions, want)
	}
}

func TestGenerateInitPrefersSetOverValues(t *testing.T) {
	isolateCLI(t)

	registryRoot, _ := writeGenerateInitTemplateCatalogFixture(t)
	values := filepath.Join(t.TempDir(), "values.yaml")
	if err := os.WriteFile(values, []byte("NameWord: fromfile\n"), 0o600); err != nil {
		t.Fatalf("write values: %v", err)
	}
	destination := t.TempDir()

	mustGenerate(t, "postman", "--from", postmanInput, "--dest", destination, "--init",
		"--registry", "local:"+registryRoot, "--values", values, "--set", "NameWord=fromset")

	if _, err := os.Stat(filepath.Join(destination, "src", "test", "scala", "com", "example", "perf", "fromset", "cases", "OrdersActions.scala")); err != nil {
		t.Errorf("generated actions are not in the package --set names: %v", err)
	}
}

func TestGenerateInitKeepsTheTemplateFileOnASharedPathInALargerProject(t *testing.T) {
	const files = 17

	isolateCLI(t)

	registryRoot, packRoot := writeGenerateInitTemplateCatalogFixture(t)
	writeGenerateFile(t, packRoot, "scala-sbt/files/src/test/resources/bodies/createPet.json", "template\n")
	writeGenerateFile(t, packRoot, "scala-sbt/files/z0.txt", "z0\n")
	destination := t.TempDir()

	stdout := mustGenerate(t, "swagger", "--from", swaggerInput, "--dest", destination, "--init", "--registry", "local:"+registryRoot)

	assertCounts(t, stdout, files, 0, 0)
	assertFile(t, filepath.Join(destination, "src", "test", "resources", "bodies", "createPet.json"), "template\n")
}

// probeParser is a format no command has. It describes one request in a group
// named after its input, or fails with err.
type probeParser struct{ err error }

func (p probeParser) Parse(_ context.Context, data []byte) (*codegen.Spec, error) {
	if p.err != nil {
		return nil, p.err
	}

	return &codegen.Spec{Groups: []codegen.Group{{
		Name: string(data),
		Requests: []codegen.Request{{
			Method: "POST",
			Path:   "/probe",
			Name:   "createProbe",
			Body:   &codegen.BodySchema{Type: "object"},
		}},
	}}}, nil
}

// probeOptions returns the options of a run that reads a file with the word
// orders and writes to a directory of its own.
func probeOptions(t *testing.T) generateOptions {
	t.Helper()

	source := t.TempDir()
	writeGenerateFile(t, source, "probe.txt", "orders")

	return generateOptions{
		from:     filepath.Join(source, "probe.txt"),
		template: "scala-sbt",
		dest:     t.TempDir(),
		pkg:      "org.example",
		ifExists: "suffix",
	}
}

func TestRunGenerateWritesTheProjectOfAnyFormat(t *testing.T) {
	opts := probeOptions(t)

	result, err := runGenerate(context.Background(), opts, generateFormat{name: "probe", parser: probeParser{}})
	if err != nil {
		t.Fatalf("runGenerate() error = %v", err)
	}

	want := generateOutput{
		Template: "scala-sbt", Source: opts.from, Destination: opts.dest, Package: "org.example", IfExists: "suffix",
		Actions: 1, Scenarios: 1, BodyFiles: 1, FilesWritten: 3,
	}
	if !reflect.DeepEqual(result, want) {
		t.Errorf("runGenerate() = %+v, want %+v", result, want)
	}
	files := slices.Sorted(maps.Keys(renderedProject(t, opts.dest)))
	if want := []string{"cases/OrdersActions.scala", "resources/bodies/createProbe.json", "scenarios/OrdersScenario.scala"}; !slices.Equal(files, want) {
		t.Errorf("files = %q, want %q", files, want)
	}
}

func TestRunGenerateNamesTheFormatItCannotParse(t *testing.T) {
	broken := errors.New("broken")

	_, err := runGenerate(context.Background(), probeOptions(t), generateFormat{name: "probe", parser: probeParser{err: broken}})

	if !errors.Is(err, broken) || err.Error() != "parse probe input: broken" {
		t.Errorf("runGenerate() error = %v, want %q", err, "parse probe input: broken")
	}
}

func TestGenerateInitKeepsThePermissionsOfTheTemplate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no executable bit")
	}

	isolateCLI(t)

	registryRoot, packRoot := writeGenerateInitTemplateCatalogFixture(t)
	writeGenerateFile(t, packRoot, "scala-sbt/files/run.sh", "#!/bin/sh\n")
	if err := os.Chmod(filepath.Join(packRoot, "scala-sbt", "files", "run.sh"), 0o755); err != nil {
		t.Fatalf("make the template file executable: %v", err)
	}
	registry := "local:" + registryRoot

	rendered := t.TempDir()
	if code, _, stderr := runCLI("template", "init", "gatling/scala-sbt", "--registry", registry, "-d", rendered); code != exitOK {
		t.Fatalf("template init exited %d and reported %q", code, stderr)
	}
	destination := t.TempDir()
	mustGenerate(t, "postman", "--from", postmanInput, "--dest", destination, "--init", "--registry", registry)

	for name, executable := range map[string]bool{"run.sh": true, "build.sbt": false} {
		got, want := permissions(t, filepath.Join(destination, name)), permissions(t, filepath.Join(rendered, name))
		if got != want {
			t.Errorf("permissions of %s = %v, want %v as template init gives", name, got, want)
		}
		if got&0o100 != 0 != executable {
			t.Errorf("permissions of %s = %v, want executable: %t", name, got, executable)
		}
	}

	generated := permissions(t, filepath.Join(destination, "src", "test", "resources", "bodies", "createOrder.json"))
	if want := permissions(t, filepath.Join(destination, "build.sbt")); generated != want {
		t.Errorf("permissions of a generated file = %v, want %v as build.sbt has", generated, want)
	}
}

func TestGenerateInitRewritesAReadOnlyFileOfTheTemplate(t *testing.T) {
	for _, tt := range []struct {
		strategy string
		written  string
	}{
		{strategy: "suffix", written: "notes.generated.txt"},
		{strategy: "merge", written: "notes.txt"},
		{strategy: "overwrite", written: "notes.txt"},
	} {
		t.Run(tt.strategy, func(t *testing.T) {
			isolateCLI(t)

			registryRoot, packRoot := writeGenerateInitTemplateCatalogFixture(t)
			writeGenerateFile(t, packRoot, "scala-sbt/files/notes.txt", "{{ .Name }}\n")
			if err := os.Chmod(filepath.Join(packRoot, "scala-sbt", "files", "notes.txt"), 0o444); err != nil {
				t.Fatalf("make the template file read-only: %v", err)
			}
			destination := t.TempDir()

			for _, name := range []string{"first", "second", "third"} {
				mustGenerate(t, "postman", "--from", postmanInput, "--dest", destination, "--init", "--if-exists", tt.strategy,
					"--registry", "local:"+registryRoot, "--set", "NameWord=svc", "--set", "Name="+name)
			}

			content, err := os.ReadFile(filepath.Join(destination, tt.written))
			if err != nil {
				t.Fatalf("read the rewritten file: %v", err)
			}
			if !strings.Contains(string(content), "third\n") {
				t.Errorf("%s = %q, want the text of the third run in it", tt.written, content)
			}
			got, want := permissions(t, filepath.Join(destination, "notes.txt")), permissions(t, filepath.Join(destination, "build.sbt"))
			if got != want {
				t.Errorf("permissions of notes.txt = %v, want %v as build.sbt has", got, want)
			}
		})
	}
}

func permissions(t *testing.T, path string) os.FileMode {
	t.Helper()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}

	return info.Mode().Perm()
}
