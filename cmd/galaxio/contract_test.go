package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/galax-io/galaxio-cli/internal/buildinfo"
	"github.com/galax-io/galaxio-cli/internal/selfupdate"
	"github.com/spf13/cobra"
)

const (
	swaggerInput = "../../internal/codegen/testdata/petstore-swagger2.yaml"
	harInput     = "../../internal/codegen/testdata/har-short.json"
	postmanInput = "../../internal/codegen/testdata/sample-collection.json"
)

// sampleSettingsWarning is what a run without a configuration to write to says
// about the authorization of postmanInput.
var sampleSettingsWarning = settingsWarning("apiKey = ${?API_KEY}", "accessToken = ${?ACCESS_TOKEN}")

// sampleWarnings is sampleSettingsWarning as the field of -o json.
var sampleWarnings = fmt.Sprintf(`"warnings":[%q],`,
	strings.TrimSuffix(strings.TrimPrefix(sampleSettingsWarning, "warning: "), "\n"))

var errNetworkRefused = errors.New("the test allows no network")

// refusingTransport fails every request and counts them.
type refusingTransport struct{ requests int }

func (r *refusingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	r.requests++

	return nil, errNetworkRefused
}

// isolateCLI keeps the commands of a test away from the user's configuration,
// the user's cache and the network, and returns the transport that counts the
// requests they tried to make.
func isolateCLI(t *testing.T) *refusingTransport {
	t.Helper()

	t.Setenv(configEnv, filepath.Join(t.TempDir(), "config.yaml"))
	t.Setenv("GALAXIO_CACHE_DIR", t.TempDir())

	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })

	refusing := &refusingTransport{}
	http.DefaultTransport = refusing

	return refusing
}

// invocation is one call of the CLI and everything its caller sees.
type invocation struct {
	name   string
	args   []string
	code   int
	stdout string
	stderr string
}

func (want invocation) check(t *testing.T) {
	t.Helper()

	code, stdout, stderr := runCLI(want.args...)
	if code != want.code {
		t.Errorf("%q exited %d, want %d", want.args, code, want.code)
	}
	if stdout != want.stdout {
		t.Errorf("%q printed %q, want %q", want.args, stdout, want.stdout)
	}
	if stderr != want.stderr {
		t.Errorf("%q reported %q, want %q", want.args, stderr, want.stderr)
	}
}

func checkAll(t *testing.T, invocations []invocation) {
	t.Helper()

	for _, want := range invocations {
		t.Run(want.name, want.check)
	}
}

// formatCase is a valid invocation of a command whose -o is text or json, what
// it prints in each, and whether its text is a result, which --quiet keeps.
type formatCase struct {
	name   string
	args   []string
	text   string
	json   string
	stderr string
	result bool
}

// formatCases returns every command with a format except update, which needs
// the network. Each call has destinations of its own, so that no case meets the
// files another one wrote.
func formatCases(t *testing.T) []formatCase {
	t.Helper()

	setBuildInfo(t, "v1.2.3", "abc1234", "2026-01-02T03:04:05Z")

	registryRoot, packRoot := writeRenderableTemplateCatalogFixture(t)
	registry, pack := "local:"+registryRoot, "local:"+packRoot
	pendingRegistryRoot, pendingPackRoot := writeTemplateCatalogFixture(t)
	project := t.TempDir()
	postman := generateCase(t, "postman", postmanInput, "", 3, 2, 1, 8)
	postman.stderr = sampleSettingsWarning
	postman.json = strings.Replace(postman.json, `"init":`, sampleWarnings+`"init":`, 1)

	return []formatCase{
		{
			name:   "version",
			args:   []string{"version"},
			text:   "galaxio 1.2.3 (commit abc1234, built 2026-01-02T03:04:05Z)\n",
			json:   `{"version":"1.2.3","commit":"abc1234","date":"2026-01-02T03:04:05Z"}` + "\n",
			result: true,
		},
		{
			name: "template list",
			args: []string{"template", "list", "--registry", registry},
			text: "Pack: examples\nPack version: 0.1.0\nSource: " + pack + "\n" +
				"Template  Version  Description\nservice   1.2.3    Example service\n",
			json: fmt.Sprintf(`[{"name":"examples/service","pack":"examples","packVersion":"0.1.0","version":"1.2.3",`+
				`"source":%q,"description":"Example service","templates":1,"placeholder":false}]`+"\n", pack),
			result: true,
		},
		{
			name: "doctor",
			args: []string{"doctor", "--registry", registry},
			text: "OK template registry: " + registry + "\nOK template entries: 1\n",
			json: fmt.Sprintf(`{"registry":%q,"status":"ok","templateEntries":1}`+"\n", registry),
		},
		{
			name: "template init",
			args: []string{"template", "init", "examples/service", "--registry", registry, "-d", project},
			text: "Rendered examples/service to " + project + " (1 files)\n",
			json: fmt.Sprintf(`{"template":"examples/service","version":"1.2.3","packVersion":"0.1.0",`+
				`"source":%q,"destination":%q,"files":1,"status":"rendered"}`+"\n", pack, project),
		},
		{
			name: "template init of a template that is coming soon",
			args: []string{"template", "init", "gatling/scala-sbt", "--registry", "local:" + pendingRegistryRoot},
			text: "Template gatling/scala-sbt is coming soon\n",
			json: fmt.Sprintf(`{"template":"gatling/scala-sbt","packVersion":"0.1.0",`+
				`"source":%q,"destination":"","files":0,"status":"coming_soon"}`+"\n", "local:"+pendingPackRoot),
		},
		{
			name: "template validate",
			args: []string{"template", "validate", pack},
			text: "Template pack " + pack + " is valid\n",
			json: fmt.Sprintf(`{"source":%q,"status":"valid"}`+"\n", pack),
		},
		generateCase(t, "swagger", swaggerInput, "", 4, 3, 1, 12),
		generateCase(t, "har", harInput, `"includeStatic":false,`, 1, 1, 0, 2),
		postman,
	}
}

func generateCase(t *testing.T, format, input, extraJSON string, actions, scenarios, bodies, written int) formatCase {
	t.Helper()

	destination := t.TempDir()

	return formatCase{
		name: "generate " + format,
		args: []string{"generate", format, "--from", input, "--dest", destination},
		text: fmt.Sprintf("Generated %d action files, %d scenario files, %d body files in %s\n"+
			"Files written: %d, skipped: 0, conflicts: 0, overwritten: 0\n", actions, scenarios, bodies, destination, written),
		json: fmt.Sprintf(`{"template":"scala-sbt","source":%q,"destination":%q,"package":"com.example.perf",`+
			`"ifExists":"suffix","init":false,%s"actions":%d,"scenarios":%d,"bodyFiles":%d,`+
			`"filesWritten":%d,"filesSkipped":0,"filesConflicted":0,"filesOverwritten":0}`+"\n",
			input, destination, extraJSON, actions, scenarios, bodies, written),
	}
}

func setBuildInfo(t *testing.T, version, commit, date string) {
	t.Helper()

	originalVersion, originalCommit, originalDate := buildinfo.Version, buildinfo.Commit, buildinfo.Date
	t.Cleanup(func() {
		buildinfo.Version, buildinfo.Commit, buildinfo.Date = originalVersion, originalCommit, originalDate
	})

	buildinfo.Version, buildinfo.Commit, buildinfo.Date = version, commit, date
}

func TestFormatCommandsPrintTheFormatAsked(t *testing.T) {
	modes := []struct {
		name  string
		flags []string
		want  func(formatCase) string
	}{
		{name: "default", want: func(c formatCase) string { return c.text }},
		{name: "text", flags: []string{"-o", "text"}, want: func(c formatCase) string { return c.text }},
		{name: "json", flags: []string{"-o", "json"}, want: func(c formatCase) string { return c.json }},
	}

	for _, mode := range modes {
		t.Run(mode.name, func(t *testing.T) {
			isolateCLI(t)
			for _, c := range formatCases(t) {
				t.Run(c.name, invocation{args: append(c.args, mode.flags...), stdout: mode.want(c), stderr: c.stderr}.check)
			}
		})
	}
}

func TestQuietSilencesStatusText(t *testing.T) {
	isolateCLI(t)

	for _, c := range formatCases(t) {
		if !c.result {
			t.Run(c.name, invocation{args: append(c.args, "--quiet"), stderr: c.stderr}.check)
		}
	}

	t.Run("template clear-cache", invocation{args: []string{"template", "clear-cache", "--quiet"}}.check)
}

func TestQuietKeepsResultText(t *testing.T) {
	isolateCLI(t)

	for _, c := range formatCases(t) {
		if c.result {
			t.Run(c.name, invocation{args: append(c.args, "--quiet"), stdout: c.text, stderr: c.stderr}.check)
		}
	}

	path, err := configPath()
	if err != nil {
		t.Fatalf("config path: %v", err)
	}
	configuration := "config: " + path + "\nregistry: github:galax-io/galaxio-template-registry\n"

	checkAll(t, []invocation{
		{name: "template configure", args: []string{"template", "configure", "--show"}, stdout: configuration},
		{name: "template configure under --quiet", args: []string{"template", "configure", "--show", "--quiet"}, stdout: configuration},
	})
}

func TestQuietKeepsJSON(t *testing.T) {
	isolateCLI(t)

	for _, c := range formatCases(t) {
		t.Run(c.name, invocation{args: append(c.args, "--quiet", "-o", "json"), stdout: c.json, stderr: c.stderr}.check)
	}
}

func TestUpdateResultFollowsFormatAndQuiet(t *testing.T) {
	tests := []struct {
		name   string
		result selfupdate.Result
		text   string
		json   string
	}{
		{
			name:   "updated",
			result: selfupdate.Result{CurrentVersion: "0.1.0", TargetVersion: "0.2.0", Updated: true},
			text:   "Updated galaxio from 0.1.0 to 0.2.0\n",
			json:   `{"currentVersion":"0.1.0","targetVersion":"0.2.0","updated":true,"dryRun":false}` + "\n",
		},
		{
			name:   "available",
			result: selfupdate.Result{CurrentVersion: "0.1.0", TargetVersion: "0.2.0", DryRun: true, AssetName: "galaxio.tar.gz"},
			text:   "Update available: 0.1.0 -> 0.2.0 (galaxio.tar.gz)\n",
			json:   `{"currentVersion":"0.1.0","targetVersion":"0.2.0","updated":false,"dryRun":true,"assetName":"galaxio.tar.gz"}` + "\n",
		},
		{
			name:   "up to date",
			result: selfupdate.Result{CurrentVersion: "0.2.0", TargetVersion: "0.2.0"},
			text:   "galaxio is already up to date (0.2.0)\n",
			json:   `{"currentVersion":"0.2.0","targetVersion":"0.2.0","updated":false,"dryRun":false}` + "\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var text, quietText, quietJSON, loudJSON bytes.Buffer

			if err := errors.Join(
				printUpdateResult(printingCommand(&text, false), tt.result, outputText),
				printUpdateResult(printingCommand(&quietText, true), tt.result, outputText),
				printUpdateResult(printingCommand(&loudJSON, false), tt.result, outputJSON),
				printUpdateResult(printingCommand(&quietJSON, true), tt.result, outputJSON),
			); err != nil {
				t.Fatalf("print: %v", err)
			}

			if text.String() != tt.text {
				t.Errorf("text = %q, want %q", text.String(), tt.text)
			}
			if quietText.Len() != 0 {
				t.Errorf("text under --quiet = %q, want none", quietText.String())
			}
			if loudJSON.String() != tt.json {
				t.Errorf("json = %q, want %q", loudJSON.String(), tt.json)
			}
			if quietJSON.String() != tt.json {
				t.Errorf("json under --quiet = %q, want %q", quietJSON.String(), tt.json)
			}
		})
	}
}

// printingCommand returns a command that prints to stdout as one of the tree
// does with or without --quiet.
func printingCommand(stdout *bytes.Buffer, quiet bool) *cobra.Command {
	cmd := &cobra.Command{}
	cmd.SetOut(stdout)
	cmd.SetContext(context.WithValue(context.Background(), contextKey{}, &globalOptions{quiet: quiet}))

	return cmd
}

func TestRuntimeFailuresExitOneAndNameTheCause(t *testing.T) {
	isolateCLI(t)

	missing := filepath.Join(t.TempDir(), "missing")
	source := "local:" + missing
	noRegistry := fmt.Sprintf("Error: read template registry %q: %s not found; check the source path and expected manifest name\n",
		source, filepath.Join(missing, "galaxio-registry.yaml"))
	noPack := fmt.Sprintf("Error: read template pack %q: %s not found; check the source path and expected manifest name\n",
		source, filepath.Join(missing, "galaxio-pack.yaml"))
	noInput := "input: open " + missing + ": no such file or directory\n"

	checkAll(t, []invocation{
		{name: "doctor", args: []string{"doctor", "--registry", source}, code: exitRuntime, stderr: noRegistry},
		{name: "template list", args: []string{"template", "list", "--registry", source}, code: exitRuntime, stderr: noRegistry},
		{name: "template validate", args: []string{"template", "validate", source}, code: exitRuntime, stderr: noPack},
		{name: "generate swagger", args: []string{"generate", "swagger", "--from", missing}, code: exitRuntime, stderr: "Error: read swagger " + noInput},
		{name: "generate har", args: []string{"generate", "har", "--from", missing}, code: exitRuntime, stderr: "Error: read har " + noInput},
		{name: "generate postman", args: []string{"generate", "postman", "--from", missing}, code: exitRuntime, stderr: "Error: read postman " + noInput},
	})
}

func TestUsageErrorsFoundByTheCommandExitTwo(t *testing.T) {
	isolateCLI(t)

	registryRoot, _ := writeRenderableTemplateCatalogFixture(t)
	registry := "local:" + registryRoot
	missing := filepath.Join(t.TempDir(), "missing.yaml")

	const badSet = `--set must use Key=Value, got "bad"` + "\n"
	badValues := fmt.Sprintf("read values file %q: open %s: no such file or directory\n", missing, missing)
	noFrom := "Error: required flag(s) \"from\" not set\n"

	initTemplate := func(flags ...string) []string {
		return append([]string{"template", "init", "examples/service", "--registry", registry, "-d", t.TempDir()}, flags...)
	}
	generateInit := func(flags ...string) []string {
		return append([]string{"generate", "swagger", "--init", "--from", swaggerInput, "--dest", t.TempDir()}, flags...)
	}

	checkAll(t, []invocation{
		{
			name:   "unknown template",
			args:   []string{"template", "init", "examples/missing", "--registry", registry},
			code:   exitUsage,
			stderr: "Error: template not found: examples/missing\n",
		},
		{name: "template init --set", args: initTemplate("--set", "bad"), code: exitUsage, stderr: "Error: " + badSet},
		{name: "template init --values", args: initTemplate("--values", missing), code: exitUsage, stderr: "Error: " + badValues},
		{name: "generate --init --set", args: generateInit("--set", "bad"), code: exitUsage, stderr: "Error: write generated files: " + badSet},
		{name: "generate --init --values", args: generateInit("--values", missing), code: exitUsage, stderr: "Error: write generated files: " + badValues},
		{name: "generate swagger without --from", args: []string{"generate", "swagger"}, code: exitUsage, stderr: noFrom},
		{name: "generate har without --from", args: []string{"generate", "har"}, code: exitUsage, stderr: noFrom},
		{name: "generate postman without --from", args: []string{"generate", "postman"}, code: exitUsage, stderr: noFrom},
	})
}

func TestExtraArgumentsAreUsageErrors(t *testing.T) {
	isolateCLI(t)

	for _, command := range []string{
		"version", "doctor", "update",
		"template", "template list", "template configure", "template clear-cache",
		"generate", "generate swagger", "generate har", "generate postman",
	} {
		t.Run(command, invocation{
			args:   append(strings.Fields(command), "extra"),
			code:   exitUsage,
			stderr: fmt.Sprintf("Error: unknown command \"extra\" for \"galaxio %s\"\n", command),
		}.check)
	}
}

func TestTemplateCommandsTakeOneArgument(t *testing.T) {
	isolateCLI(t)

	for _, command := range []string{"init", "validate"} {
		for _, args := range [][]string{nil, {"a", "b"}} {
			t.Run(fmt.Sprintf("%s with %d", command, len(args)), invocation{
				args:   append([]string{"template", command}, args...),
				code:   exitUsage,
				stderr: fmt.Sprintf("Error: accepts 1 arg(s), received %d\n", len(args)),
			}.check)
		}
	}
}

func TestHelpOutranksAnExtraArgument(t *testing.T) {
	_, help, _ := runCLI("version", "--help")
	if !strings.HasPrefix(help, "Print version, commit, and build date information") {
		t.Fatalf("version --help printed %q", help)
	}

	invocation{args: []string{"version", "extra", "--help"}, stdout: help}.check(t)
}

func checkWriteFailure(t *testing.T, args ...string) {
	t.Helper()

	var stderr bytes.Buffer

	code := executeContext(context.Background(), args, &failingWriter{}, &stderr)
	if code != exitRuntime {
		t.Errorf("%q exited %d, want %d", args, code, exitRuntime)
	}
	if want := "Error: " + errPipeClosed.Error() + "\n"; stderr.String() != want {
		t.Errorf("%q reported %q, want %q", args, stderr.String(), want)
	}
}

func TestTemplateInitReportsAWriteFailure(t *testing.T) {
	isolateCLI(t)

	registryRoot, _ := writeRenderableTemplateCatalogFixture(t)
	for _, format := range []string{outputText, outputJSON} {
		t.Run(format, func(t *testing.T) {
			checkWriteFailure(t, "template", "init", "examples/service", "--registry", "local:"+registryRoot, "-d", t.TempDir(), "-o", format)
		})
	}
}

func TestCommandsReportAWriteFailure(t *testing.T) {
	isolateCLI(t)

	registryRoot, _ := writeRenderableTemplateCatalogFixture(t)
	for _, args := range [][]string{
		{"version"},
		{"template", "list", "--registry", "local:" + registryRoot},
		{"doctor", "--registry", "local:" + registryRoot},
	} {
		for _, format := range []string{outputText, outputJSON} {
			t.Run(args[0]+" "+format, func(t *testing.T) {
				checkWriteFailure(t, append(args, "-o", format)...)
			})
		}
	}
}

// reportCommand is the one command whose -o names products instead of a format.
const reportCommand = "report"

// commandsWithOutput walks the tree and returns every command that has -o of
// its own, so that a command added later is checked without being named here.
func commandsWithOutput(t *testing.T) []string {
	t.Helper()

	const known = 10

	var found []string
	var walk func(*cobra.Command)
	walk = func(cmd *cobra.Command) {
		if cmd.Flags().Lookup("output") != nil {
			found = append(found, strings.TrimPrefix(cmd.CommandPath(), "galaxio "))
		}
		for _, sub := range cmd.Commands() {
			walk(sub)
		}
	}
	walk(newRootCommand())

	if len(found) < known {
		t.Fatalf("found %d commands with -o (%v), want at least %d", len(found), found, known)
	}

	return found
}

// validOutput returns a value that -o of command accepts.
func validOutput(command string) string {
	if command == reportCommand {
		return "stats"
	}

	return outputJSON
}

func TestHelpIsTheSameWithAValidOutput(t *testing.T) {
	isolateCLI(t)

	for _, command := range commandsWithOutput(t) {
		t.Run(command, func(t *testing.T) {
			words := strings.Fields(command)

			code, help, stderr := runCLI(append(words, "--help")...)
			if code != exitOK || stderr != "" || !strings.Contains(help, "Usage:\n  galaxio "+command) {
				t.Fatalf("%s --help exited %d, printed %q and reported %q", command, code, help, stderr)
			}

			invocation{args: append(words, "-o", validOutput(command), "--help"), stdout: help}.check(t)
		})
	}
}

func TestOutputIsNeitherEmptyNorInAnotherCase(t *testing.T) {
	isolateCLI(t)

	for _, value := range []string{"", "JSON"} {
		t.Run(fmt.Sprintf("%q", value), func(t *testing.T) {
			code, stdout, stderr := runCLI("version", "-o", value)
			if code != exitUsage {
				t.Errorf("exited %d, want %d", code, exitUsage)
			}
			if stdout != "" {
				t.Errorf("printed %q, want nothing", stdout)
			}
			if want := fmt.Sprintf("unsupported output format %q\n", value); !strings.HasSuffix(stderr, want) {
				t.Errorf("reported %q, want it to end with %q", stderr, want)
			}
		})
	}
}

func TestHelpOfFormatCommandsDescribesOutput(t *testing.T) {
	isolateCLI(t)

	for _, command := range commandsWithOutput(t) {
		if command == reportCommand {
			continue
		}
		t.Run(command, func(t *testing.T) {
			_, help, _ := runCLI(append(strings.Fields(command), "--help")...)

			var described string
			for line := range strings.Lines(help) {
				if strings.Contains(line, "-o, --output string") {
					described = line
				}
			}
			if !strings.HasSuffix(described, ` output format: text or json (default "text")`+"\n") {
				t.Errorf("--help describes -o as %q in %q", described, help)
			}
		})
	}
}

// checkRefusedOutput runs an invocation that holds -o bogus and checks that
// the CLI names the flag and the value and does nothing else.
func checkRefusedOutput(t *testing.T, args ...string) {
	t.Helper()

	network := isolateCLI(t)

	code, stdout, stderr := runCLI(args...)
	if code != exitUsage {
		t.Errorf("%q exited %d, want %d", args, code, exitUsage)
	}
	if stdout != "" {
		t.Errorf("%q printed %q, want nothing", args, stdout)
	}
	if want := `Error: invalid argument "bogus" for "-o, --output" flag: `; !strings.HasPrefix(stderr, want) {
		t.Errorf("%q reported %q, want it to start with %q", args, stderr, want)
	}
	if network.requests != 0 {
		t.Errorf("%q made %d network requests, want none", args, network.requests)
	}
}

func TestInvalidOutputOutranksHelp(t *testing.T) {
	for _, command := range commandsWithOutput(t) {
		words := strings.Fields(command)
		for _, flags := range [][]string{{"-o", "bogus", "--help"}, {"--help", "-o", "bogus"}} {
			t.Run(command+" "+strings.Join(flags, " "), func(t *testing.T) {
				checkRefusedOutput(t, append(words, flags...)...)
			})
		}
	}
}

func TestInvalidOutputStopsTheCommandBeforeItStarts(t *testing.T) {
	for _, command := range commandsWithOutput(t) {
		t.Run(command, func(t *testing.T) {
			checkRefusedOutput(t, append(strings.Fields(command), "-o", "bogus")...)
		})
	}

	t.Run("template init creates no destination", func(t *testing.T) {
		registryRoot, _ := writeRenderableTemplateCatalogFixture(t)
		destination := filepath.Join(t.TempDir(), "project")

		checkRefusedOutput(t, "template", "init", "examples/service", "--registry", "local:"+registryRoot, "-d", destination, "-o", "bogus")

		if _, err := os.Stat(destination); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("stat of the destination gave %v, want it not to exist", err)
		}
	})

	t.Run("doctor does not look for the registry", func(t *testing.T) {
		checkRefusedOutput(t, "doctor", "--registry", "local:"+filepath.Join(t.TempDir(), "missing"), "-o", "bogus")
	})
}

func TestInvalidOutputIsNotForgivenByAValidOne(t *testing.T) {
	for _, command := range commandsWithOutput(t) {
		t.Run(command, func(t *testing.T) {
			checkRefusedOutput(t, append(strings.Fields(command), "-o", "bogus", "--help", "-o", validOutput(command))...)
		})
	}

	t.Run("version without --help", func(t *testing.T) {
		checkRefusedOutput(t, "version", "-o", "bogus", "-o", "json")
	})
}

func TestInvalidOutputMessageOfAFormatCommand(t *testing.T) {
	invocation{
		args:   []string{"version", "-o", "bogus"},
		code:   exitUsage,
		stderr: `Error: invalid argument "bogus" for "-o, --output" flag: unsupported output format "bogus"` + "\n",
	}.check(t)
}

func TestInvalidOutputOutranksAnExtraArgument(t *testing.T) {
	checkRefusedOutput(t, "version", "extra", "-o", "bogus")
}

func TestInvalidOutputOutranksQuietWithVerbose(t *testing.T) {
	checkRefusedOutput(t, "--quiet", "--verbose", "version", "-o", "bogus")
}

func TestInvalidOutputIsNamedBeforeALaterBadFlag(t *testing.T) {
	checkRefusedOutput(t, "version", "-o", "bogus", "--badflag")
}

func TestBoundaryTypesAnUntypedError(t *testing.T) {
	isolateCLI(t)

	registryRoot, _ := writeRenderableTemplateCatalogFixture(t)
	args := []string{"template", "init", "examples/service", "--registry", "local:" + registryRoot, "-d", t.TempDir()}

	err := runCommand(context.Background(), args, &failingWriter{}, &bytes.Buffer{})

	var runtimeErr RuntimeError
	if !errors.As(err, &runtimeErr) {
		t.Errorf("runCommand returned %T (%v), want a RuntimeError in its chain", err, err)
	}
	if !errors.Is(err, errPipeClosed) {
		t.Errorf("runCommand returned %v, want it to wrap %v", err, errPipeClosed)
	}

	checkWriteFailure(t, args...)
}

func TestBoundaryKeepsANestedUsageError(t *testing.T) {
	isolateCLI(t)

	args := []string{"generate", "swagger", "--init", "--set", "bad", "--from", swaggerInput, "--dest", t.TempDir()}

	err := runCommand(context.Background(), args, &bytes.Buffer{}, &bytes.Buffer{})

	var usageErr UsageError
	if !errors.As(err, &usageErr) {
		t.Errorf("runCommand returned %T (%v), want a UsageError in its chain", err, err)
	}
	var runtimeErr RuntimeError
	if errors.As(err, &runtimeErr) {
		t.Errorf("runCommand returned %T (%v), want no RuntimeError in its chain", err, err)
	}

	invocation{
		args:   args,
		code:   exitUsage,
		stderr: `Error: write generated files: --set must use Key=Value, got "bad"` + "\n",
	}.check(t)
}
