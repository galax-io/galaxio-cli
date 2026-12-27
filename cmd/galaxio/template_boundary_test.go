package main

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// writeBoundaryCatalog writes, under root, a registry and the pack it names,
// with one template that has the given entries of files and one source file,
// files/a.txt. It returns the registry source and the template directory.
func writeBoundaryCatalog(t *testing.T, root string, pack string, name string, entries ...string) (string, string) {
	t.Helper()

	writeTestFile(t, root, "registry/galaxio-registry.yaml",
		"apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: "+pack+"\n    source: local:"+filepath.Join(root, "pack")+"\n")
	writeTestFile(t, root, "pack/galaxio-pack.yaml",
		"apiVersion: galaxio.io/v1\nkind: TemplatePack\nname: "+pack+"\nversion: 0.1.0\ntemplates:\n  - name: "+name+"\n    path: "+name+"\n")
	template := filepath.Join(root, "pack", name)
	writeBoundaryManifest(t, template, "app", entries...)
	writeTestFile(t, template, "files/a.txt", "a\n")

	return "local:" + filepath.Join(root, "registry"), template
}

func writeBoundaryManifest(t *testing.T, template string, nameDefault string, entries ...string) {
	t.Helper()

	writeTestFile(t, template, "galaxio-template.yaml",
		"apiVersion: galaxio.io/v1\nkind: Template\nname: tpl\nengine: go-template\ninputs:\n  Name:\n    default: '"+nameDefault+"'\nfiles:\n"+strings.Join(entries, ""))
}

func filesEntry(from string, to string) string {
	return "  - from: '" + from + "'\n    to: '" + to + "'\n"
}

func writeTestLink(t *testing.T, target string, path string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create dir: %v", err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatalf("create link: %v", err)
	}
}

func TestTemplateInitFollowsLinksThatStayInTheTemplate(t *testing.T) {
	for _, tt := range []struct {
		name   string
		target func(template string) string
	}{
		{name: "relative", target: func(string) string { return filepath.Join("..", "shared.txt") }},
		{name: "absolute", target: func(template string) string { return filepath.Join(template, "shared.txt") }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			registry, template := writeBoundaryCatalog(t, root, "pack", "tpl", filesEntry("files", "."))
			writeTestFile(t, template, "shared.txt", "shared\n")
			writeTestLink(t, tt.target(template), filepath.Join(template, "files", "link.txt"))
			destination := filepath.Join(root, "work", "dest")

			code, _, stderr := runCLI("template", "init", "pack/tpl", "--registry", registry, "-d", destination)

			if code != exitOK || stderr != "" {
				t.Fatalf("exit code = %d, stderr %q", code, stderr)
			}
			assertFile(t, filepath.Join(destination, "link.txt"), "shared\n")
		})
	}
}

func TestTemplateInitGivesALinkedFileThePermissionsOfItsTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no executable bit")
	}

	root := t.TempDir()
	registry, template := writeBoundaryCatalog(t, root, "pack", "tpl", filesEntry("files", "."))
	writeTestFile(t, template, "files/run.sh", "#!/bin/sh\n")
	if err := os.Chmod(filepath.Join(template, "files", "run.sh"), 0o755); err != nil {
		t.Fatalf("make the template file executable: %v", err)
	}
	writeTestLink(t, "a.txt", filepath.Join(template, "files", "link.txt"))
	writeTestLink(t, "run.sh", filepath.Join(template, "files", "link.sh"))
	destination := filepath.Join(root, "work", "dest")

	code, _, stderr := runCLI("template", "init", "pack/tpl", "--registry", registry, "-d", destination)

	if code != exitOK || stderr != "" {
		t.Fatalf("exit code = %d, stderr %q", code, stderr)
	}
	for link, target := range map[string]string{"link.txt": "a.txt", "link.sh": "run.sh"} {
		got, want := permissions(t, filepath.Join(destination, link)), permissions(t, filepath.Join(destination, target))
		if got != want {
			t.Errorf("permissions of %s = %v, want %v as %s has", link, got, want, target)
		}
	}
}

func TestTemplateInitRendersAPackReachedThroughALink(t *testing.T) {
	root := t.TempDir()
	registry, template := writeBoundaryCatalog(t, root, "pack", "tpl", filesEntry("files", "."))
	writeTestFile(t, template, "shared.txt", "shared\n")
	writeTestLink(t, filepath.Join("..", "shared.txt"), filepath.Join(template, "files", "link.txt"))
	writeTestLink(t, filepath.Join(root, "pack"), filepath.Join(root, "alias"))
	writeTestFile(t, root, "registry/galaxio-registry.yaml",
		"apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: pack\n    source: local:"+filepath.Join(root, "alias")+"\n")
	destination := filepath.Join(root, "work", "dest")

	code, _, stderr := runCLI("template", "init", "pack/tpl", "--registry", registry, "-d", destination)

	if code != exitOK || stderr != "" {
		t.Fatalf("exit code = %d, stderr %q", code, stderr)
	}
	assertFile(t, filepath.Join(destination, "a.txt"), "a\n")
	assertFile(t, filepath.Join(destination, "link.txt"), "shared\n")
}

func TestTemplateInitKeepsTheExampleTemplate(t *testing.T) {
	t.Chdir(filepath.Join("..", ".."))
	template := filepath.Join("examples", "templates", "packs", "basic", "service")
	defaults := strings.NewReplacer(
		"{{ .Name }}", "myservice",
		"{{ .Module }}", "github.com/acme/myservice",
		"{{ .Owner }}", "Platform Team",
	)
	base := map[string]string{
		"README.md":             "files/README.md",
		"go.mod":                "files/go.mod",
		"cmd/myservice/main.go": "files/cmd/{{ .Name }}/main.go",
	}
	withMetrics := maps.Clone(base)
	withMetrics["metrics.go"] = "plugins/metrics/metrics.go"

	for enabled, sources := range map[string]map[string]string{"false": base, "true": withMetrics} {
		t.Run("MetricsEnabled="+enabled, func(t *testing.T) {
			destination := t.TempDir()

			code, _, stderr := runCLI("template", "init", "examples/service",
				"--registry", "local:examples/templates/registry", "-d", destination, "--set", "MetricsEnabled="+enabled)

			if code != exitOK || stderr != "" {
				t.Fatalf("exit code = %d, stderr %q", code, stderr)
			}
			want := map[string]string{}
			for file, source := range sources {
				path := filepath.Join(template, filepath.FromSlash(source))
				payload, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("read %s: %v", path, err)
				}
				info, err := os.Stat(path)
				if err != nil {
					t.Fatalf("stat %s: %v", path, err)
				}
				want[file] = fmt.Sprintf("%v %s", info.Mode().Perm()&0o700, defaults.Replace(string(payload)))
			}
			if got := renderedProject(t, destination); !maps.Equal(got, want) {
				t.Fatalf("project = %q, want %q", got, want)
			}
		})
	}
}

// renderedProject returns, by the slash-separated path of every file under
// root, its owner permissions and content.
func renderedProject(t *testing.T, root string) map[string]string {
	t.Helper()

	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		payload, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		files[filepath.ToSlash(relative)] = fmt.Sprintf("%v %s", info.Mode().Perm()&0o700, payload)
		return err
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}

	return files
}

// snapshotTree lists every entry under root with its type, permissions and
// content; a symbolic link is listed with its target.
func snapshotTree(t *testing.T, root string) []string {
	t.Helper()

	var entries []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		var content string
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			content, err = os.Readlink(path)
		case info.Mode().IsRegular():
			var payload []byte
			payload, err = os.ReadFile(path)
			content = string(payload)
		}
		entries = append(entries, fmt.Sprintf("%s %v %q", path, info.Mode(), content))
		return err
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}

	return entries
}

// assertRefused runs args and checks that the command failed at run time with
// exactly message, printed no result and changed nothing under root.
func assertRefused(t *testing.T, root string, message string, args ...string) {
	t.Helper()

	before := snapshotTree(t, root)

	code, stdout, stderr := runCLI(args...)

	if code != exitRuntime {
		t.Errorf("exit code = %d, want %d", code, exitRuntime)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want none", stdout)
	}
	if want := "Error: " + message + "\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if after := snapshotTree(t, root); !slices.Equal(before, after) {
		t.Errorf("tree changed:\n%s\nwant:\n%s", strings.Join(after, "\n"), strings.Join(before, "\n"))
	}
}

func TestTemplateInitRejectsAToThatLeavesTheDestination(t *testing.T) {
	for _, tt := range []struct {
		name        string
		entries     []string
		nameDefault string
		values      string
		inTheWay    string
		flags       []string
		to          string
	}{
		{name: "literal", entries: []string{filesEntry("files", "../../escaped")}, to: "../../escaped"},
		{name: "named as written", entries: []string{filesEntry("files", "sub/../../escaped")}, to: "sub/../../escaped"},
		{name: "JSON output", entries: []string{filesEntry("files", "../../escaped")}, flags: []string{"-o", "json"}, to: "../../escaped"},
		{name: "value of --set", entries: []string{filesEntry("files", "{{ .Name }}")}, flags: []string{"--set", "Name=../sib"}, to: "../sib"},
		{name: "value of --values", entries: []string{filesEntry("files", "{{ .Name }}")}, values: "Name: ../sib\n", to: "../sib"},
		{name: "default of the manifest", entries: []string{filesEntry("files", "{{ .Name }}")}, nameDefault: "../sib", to: "../sib"},
		{name: "second entry", entries: []string{filesEntry("files", "."), filesEntry("files", "../escaped")}, to: "../escaped"},
		{name: "files in the way", entries: []string{filesEntry("files", "../../escaped")}, inTheWay: "escaped/a.txt", to: "../../escaped"},
		{name: "files in the way with --overwrite", entries: []string{filesEntry("files", "../../escaped")}, inTheWay: "escaped/a.txt", flags: []string{"--overwrite"}, to: "../../escaped"},
		{name: "neighbour whose name begins with the destination's", entries: []string{filesEntry("files", "../dest-x")}, to: "../dest-x"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			registry, template := writeBoundaryCatalog(t, root, "pack", "tpl", tt.entries...)
			if tt.nameDefault != "" {
				writeBoundaryManifest(t, template, tt.nameDefault, tt.entries...)
			}
			if tt.inTheWay != "" {
				writeTestFile(t, root, tt.inTheWay, "kept\n")
			}
			args := []string{"template", "init", "pack/tpl", "--registry", registry, "-d", filepath.Join(root, "work", "dest")}
			if tt.values != "" {
				writeTestFile(t, root, "values.yaml", tt.values)
				args = append(args, "--values", filepath.Join(root, "values.yaml"))
			}

			assertRefused(t, root, "files[].to escapes destination: "+tt.to, append(args, tt.flags...)...)
		})
	}
}

func TestTemplateInitRejectsAFromThatLeavesTheTemplate(t *testing.T) {
	for _, tt := range []struct {
		name    string
		entries []string
		from    string
	}{
		{name: "literal", entries: []string{filesEntry("../../outside", ".")}, from: "../../outside"},
		{name: "another template of the pack", entries: []string{filesEntry("../other/files", ".")}, from: "../other/files"},
		{name: "absent", entries: []string{filesEntry("../../absent", ".")}, from: "../../absent"},
		{name: "parent of the template directory", entries: []string{filesEntry("..", ".")}, from: ".."},
		{name: "named as written", entries: []string{filesEntry("files/../../outside", ".")}, from: "files/../../outside"},
		{name: "from before to", entries: []string{filesEntry("../../outside", "../../escaped")}, from: "../../outside"},
		{name: "second entry", entries: []string{filesEntry("files", "."), filesEntry("../../outside", ".")}, from: "../../outside"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			registry, _ := writeBoundaryCatalog(t, root, "pack", "tpl", tt.entries...)
			writeTestFile(t, root, "pack/other/files/b.txt", "b\n")
			writeTestFile(t, root, "outside/marker.txt", "marker\n")

			assertRefused(t, root, "files[].from escapes template directory: "+tt.from,
				"template", "init", "pack/tpl", "--registry", registry, "-d", filepath.Join(root, "work", "dest"))
		})
	}
}

func TestTemplateInitRejectsALinkThatLeavesTheTemplate(t *testing.T) {
	marker := filepath.Join("..", "..", "..", "outside", "marker.txt")
	for _, tt := range []struct {
		name  string
		from  string
		to    string
		links func(root string) map[string]string
		file  string
	}{
		{name: "relative link to a file", from: "files", to: ".", file: "files/link.txt", links: func(string) map[string]string {
			return map[string]string{"files/link.txt": marker}
		}},
		{name: "absolute link to a file", from: "files", to: ".", file: "files/link.txt", links: func(root string) map[string]string {
			return map[string]string{"files/link.txt": filepath.Join(root, "outside", "marker.txt")}
		}},
		{name: "link to a file of the pack", from: "files", to: ".", file: "files/link.txt", links: func(string) map[string]string {
			return map[string]string{"files/link.txt": filepath.Join("..", "..", "shared.txt")}
		}},
		{name: "chain of links", from: "files", to: ".", file: "files/link.txt", links: func(string) map[string]string {
			return map[string]string{
				"files/link.txt": filepath.Join("..", "alias.txt"),
				"alias.txt":      filepath.Join("..", "..", "outside", "marker.txt"),
			}
		}},
		{name: "link to a directory inside from", from: "files", to: ".", file: "files/linked", links: func(string) map[string]string {
			return map[string]string{"files/linked": filepath.Join("..", "..", "..", "outside")}
		}},
		{name: "from below a link to a directory", from: "link/outside", to: ".", file: "link/outside", links: func(string) map[string]string {
			return map[string]string{"link": filepath.Join("..", "..")}
		}},
		{name: "from that links to a directory", from: "linked", to: ".", file: "linked", links: func(string) map[string]string {
			return map[string]string{"linked": filepath.Join("..", "..", "outside")}
		}},
		{name: "from that links to a file", from: "single", to: "single.txt", file: "single", links: func(string) map[string]string {
			return map[string]string{"single": filepath.Join("..", "..", "outside", "marker.txt")}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			registry, template := writeBoundaryCatalog(t, root, "pack", "tpl", filesEntry(tt.from, tt.to))
			writeTestFile(t, root, "pack/shared.txt", "shared\n")
			writeTestFile(t, root, "outside/marker.txt", "marker\n")
			for path, target := range tt.links(root) {
				writeTestLink(t, target, filepath.Join(template, path))
			}

			assertRefused(t, root, "template file escapes template directory: "+tt.file,
				"template", "init", "pack/tpl", "--registry", registry, "-d", filepath.Join(root, "work", "dest"))
		})
	}
}

func TestGenerateInitRejectsATemplateThatLeavesItsDirectories(t *testing.T) {
	commands := []struct {
		name  string
		input string
	}{
		{name: "swagger", input: "petstore-swagger2.yaml"},
		{name: "har", input: "har-application-json.json"},
		{name: "postman", input: "sample-collection.json"},
	}
	refusals := []struct {
		name    string
		entry   string
		link    string
		message string
	}{
		{name: "to", entry: filesEntry("files", "../gen-escaped"), message: "files[].to escapes destination: ../gen-escaped"},
		{name: "from", entry: filesEntry("../../outside", "."), message: "files[].from escapes template directory: ../../outside"},
		{name: "link", entry: filesEntry("files", "."), link: "files/link.txt", message: "template file escapes template directory: files/link.txt"},
	}

	for _, command := range commands {
		for _, refusal := range refusals {
			t.Run(command.name+" "+refusal.name, func(t *testing.T) {
				root := t.TempDir()
				registry, template := writeBoundaryCatalog(t, root, "gatling", "scala-sbt", refusal.entry)
				writeTestFile(t, root, "outside/marker.txt", "marker\n")
				if refusal.link != "" {
					writeTestLink(t, filepath.Join(root, "outside", "marker.txt"), filepath.Join(template, refusal.link))
				}
				destination := filepath.Join(root, "work", "dest")
				temporary := t.TempDir()
				t.Setenv("TMPDIR", temporary)

				assertRefused(t, root, "write generated files: "+refusal.message,
					"generate", command.name, "--init",
					"--from", filepath.Join("..", "..", "internal", "codegen", "testdata", command.input),
					"--registry", registry, "--dest", destination)

				if _, err := os.Stat(destination); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("destination exists: %v", err)
				}
				if entries, err := os.ReadDir(temporary); err != nil || len(entries) != 0 {
					t.Errorf("temporary directory = %v, %v, want it empty", entries, err)
				}
			})
		}
	}
}
