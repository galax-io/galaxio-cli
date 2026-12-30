package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const matrixSecret = "Zq9xSecret"

// passwordForms are the ways an address with a password can be written on a
// command line.
var passwordForms = map[string]string{
	"plain":            "http://ci:" + matrixSecret + "@127.0.0.1:1/r.yaml",
	"token only":       "http://" + matrixSecret + "@127.0.0.1:1",
	"encoded":          "http%3A%2F%2Fci:" + matrixSecret + "@127.0.0.1:1",
	"encoded at":       "http://ci:" + matrixSecret + "%40127.0.0.1:1",
	"in github":        "github:o/r/http://ci:" + matrixSecret + "@127.0.0.1:1",
	"encoded in local": "local:x%2Fhttp%3A%2F%2Fci:" + matrixSecret + "@127.0.0.1:1",
	"second address":   "http://127.0.0.1:1/a,http://ci:" + matrixSecret + "@127.0.0.1:1",
	"no scheme":        "ci:" + matrixSecret + "@127.0.0.1:1",
	"one slash":        "http:/ci:" + matrixSecret + "@127.0.0.1:1",
	"no slash":         "http:ci:" + matrixSecret + "@127.0.0.1:1",
	"broken brackets":  "http://[::1]" + matrixSecret + "/x/@127.0.0.1:1",
	"quote and slash":  `http://ci:a"` + matrixSecret + `\/b@127.0.0.1:1`,

	"encoded slash in a token":     "http://" + matrixSecret + "%2Fx@127.0.0.1:1",
	"encoded slash in a user":      "http://" + matrixSecret + "%2Fx:pw@127.0.0.1:1",
	"encoded slash in github":      "github:o/r/http://" + matrixSecret + "%2Fx@127.0.0.1:1",
	"no scheme, slash in password": "ci:ab/" + matrixSecret + "@127.0.0.1:1",

	"scheme without its colon": "http//ci:" + matrixSecret + "@127.0.0.1:1",
	"one slash too many":       "http:///ci:" + matrixSecret + "@127.0.0.1:1",
	"empty password":           matrixSecret + ":@127.0.0.1:1",
	"leading space":            " ci:" + matrixSecret + "@127.0.0.1:1",
	"after a comma":            "http://127.0.0.1:1/a,ci:" + matrixSecret + "@127.0.0.1:1",
	"at sign and slash":        "http://ci:P@127.0.0.1:1/" + matrixSecret + "@127.0.0.1:1",
	"backslash in github":      `github:\ci:` + matrixSecret + "@127.0.0.1:1",
	"encoded scheme and slash": "github:o/r/http%3A%2F%2F" + matrixSecret + "%2Fx@127.0.0.1:1",
}

// commandLines are the places of command the value can be typed in: an
// argument, the value of every flag, a flag whose value was forgotten and a
// flag nobody knows, each also verbose and asked to be completed.
func commandLines(command *cobra.Command, value string) [][]string {
	path := strings.Fields(command.CommandPath())[1:]
	lines := [][]string{
		{value},
		{"a/b", value},
		{"a/b", "--registry", value},
		{"a/b", "--destination", value},
		{"--", value},
		{"--nope=" + value},
		{"--nope", value},
		{"--registry=" + value},
		{"--registry", "--registry", value},
		{"--set", "=" + value},
		{"--set", value + "=x"},
		{"--set", "Name=" + value},
	}

	add := func(flag *pflag.Flag) {
		long := "--" + flag.Name
		lines = append(lines,
			[]string{long, value},
			[]string{long + "=" + value},
			[]string{long, "--registry=" + value},
		)
		if flag.Shorthand != "" {
			lines = append(lines,
				[]string{"-" + flag.Shorthand, value},
				[]string{"-" + flag.Shorthand + value},
				[]string{"-" + flag.Shorthand, "--registry=" + value},
			)
		}
	}
	command.InitDefaultHelpFlag()
	command.InitDefaultVersionFlag()
	command.LocalFlags().VisitAll(add)
	command.InheritedFlags().VisitAll(add)

	full := make([][]string, 0, 4*len(lines))
	for _, line := range lines {
		base := append(append([]string{}, path...), line...)
		full = append(full, base,
			append([]string{"--verbose"}, base...),
			append([]string{cobra.ShellCompRequestCmd}, base...),
			append(append([]string{cobra.ShellCompRequestCmd}, base...), ""),
		)
	}

	return full
}

func everyCommand(command *cobra.Command) []*cobra.Command {
	all := []*cobra.Command{command}
	for _, sub := range command.Commands() {
		all = append(all, everyCommand(sub)...)
	}

	return all
}

func TestNoCommandLineShowsAPassword(t *testing.T) {
	for name, value := range passwordForms {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Chdir(dir)
			t.Setenv("HOME", dir)
			t.Setenv(configEnv, filepath.Join(dir, "config.yaml"))
			debug := filepath.Join(dir, "completion.log")
			t.Setenv("BASH_COMP_DEBUG_FILE", debug)
			leaks := 0

			for _, command := range everyCommand(newRootCommand()) {
				for _, args := range commandLines(command, value) {
					_, stdout, stderr := runCLI(args...)
					if output := stdout + stderr; strings.Contains(output, matrixSecret) && leaks < 10 {
						leaks++
						t.Errorf("galaxio %q shows the password:\n%s", args, output)
					}
				}
			}

			written, err := os.ReadFile(debug)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(written), matrixSecret) {
				t.Error("the completion log shows the password")
			}

			err = filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
				if strings.Contains(path, matrixSecret) {
					t.Errorf("a file name holds the password: %s", path)
				}
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestNoStoredOrListedAddressShowsAPassword covers the addresses that do not
// come from the command line: the configured registry and the source of a pack.
func TestNoStoredOrListedAddressShowsAPassword(t *testing.T) {
	commands := [][]string{
		{"doctor"},
		{"doctor", "-o", "json"},
		{"template", "list"},
		{"template", "list", "-o", "json"},
		{"template", "init", "a/b"},
		{"template", "configure", "--show"},
		{"generate", "swagger", "--from", "openapi.yaml", "--dest", "out", "--init"},
	}
	spec := "openapi: 3.0.0\ninfo:\n  title: t\n  version: \"1\"\npaths:\n  /a:\n    get:\n      responses:\n        \"200\":\n          description: ok\n"

	for name, value := range passwordForms {
		quoted := strconv.Quote(value)
		configs := map[string]string{
			"configured registry": "template:\n  registry: " + quoted + "\n",
			"configured text":     "template: " + quoted + "\n",
			"pack source":         "template:\n  registry: registry\n",
		}
		for place, content := range configs {
			t.Run(name+"/"+place, func(t *testing.T) {
				dir := t.TempDir()
				t.Chdir(dir)
				t.Setenv(configEnv, filepath.Join(dir, "config.yaml"))
				writeTestFile(t, dir, "config.yaml", content)
				writeTestFile(t, dir, "openapi.yaml", spec)
				writeTestFile(t, dir, "registry/galaxio-registry.yaml",
					"apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: a\n    source: "+quoted+"\n")

				for _, command := range commands {
					_, stdout, stderr := runCLI(append(command, "--verbose")...)
					if output := stdout + stderr; strings.Contains(output, matrixSecret[:4]) {
						t.Errorf("galaxio %q shows a piece of the password:\n%s", command, output)
					}
				}
			})
		}
	}
}
