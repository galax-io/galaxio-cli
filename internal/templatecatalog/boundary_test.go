package templatecatalog

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// boundaryTemplate is a local registry, a pack with the one template
// gatling/tpl and a destination, side by side under root.
type boundaryTemplate struct {
	root        string
	template    string
	destination string
}

// newBoundaryTemplate writes a template with the given entries of files and one
// source file, files/a.txt.
func newBoundaryTemplate(t *testing.T, entries ...string) boundaryTemplate {
	t.Helper()

	root := t.TempDir()
	fixture := boundaryTemplate{
		root:        root,
		template:    filepath.Join(root, "pack", "tpl"),
		destination: filepath.Join(root, "work", "dest"),
	}
	writeFile(t, root, "registry/"+registryFileName,
		"apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: gatling\n    source: local:"+filepath.Join(root, "pack")+"\n")
	writeFile(t, root, "pack/"+packFileName,
		"apiVersion: galaxio.io/v1\nkind: TemplatePack\nname: gatling\nversion: 0.1.0\ntemplates:\n  - name: tpl\n    path: tpl\n")
	writeFile(t, fixture.template, templateFileName,
		"apiVersion: galaxio.io/v1\nkind: Template\nname: tpl\nengine: go-template\ninputs:\n  Name:\n    default: app\nfiles:\n"+strings.Join(entries, ""))
	writeFile(t, fixture.template, "files/a.txt", "a\n")

	return fixture
}

func (f boundaryTemplate) options() RenderOptions {
	return RenderOptions{
		RegistrySource: filepath.Join(f.root, "registry"),
		TemplateName:   "gatling/tpl",
		Destination:    f.destination,
	}
}

func filesEntry(from string, to string) string {
	return "  - from: '" + from + "'\n    to: '" + to + "'\n"
}

func writeLink(t *testing.T, target string, path string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create dir: %v", err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatalf("create link: %v", err)
	}
}

// treeFiles returns the content of every file under root by its slash-separated
// path. A root that does not exist has no files.
func treeFiles(t *testing.T, root string) map[string]string {
	t.Helper()

	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		payload, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		files[filepath.ToSlash(relative)] = string(payload)
		return err
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("walk %s: %v", root, err)
	}

	return files
}

func readText(t *testing.T, path string) string {
	t.Helper()

	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	return string(payload)
}

func assertTreeFiles(t *testing.T, root string, want map[string]string) {
	t.Helper()

	if got := treeFiles(t, root); !maps.Equal(got, want) {
		t.Fatalf("files under %s = %q, want %q", root, got, want)
	}
}

func TestRenderKeepsPathsThatStayInside(t *testing.T) {
	tests := []struct {
		name  string
		from  string
		to    string
		files []string
	}{
		{name: "to whose name begins with two dots", from: "files", to: "..data", files: []string{"dest/..data/a.txt"}},
		{name: "to that returns to the destination", from: "files", to: "sub/..", files: []string{"dest/a.txt"}},
		{name: "to that leaves the destination and returns", from: "files", to: "../dest/y", files: []string{"dest/y/a.txt"}},
		{name: "from that returns to the template directory", from: "plugins/../files", to: ".", files: []string{"dest/a.txt"}},
		{name: "absolute to", from: "files", to: "/abs", files: []string{"dest/abs/a.txt"}},
		{name: "absolute from", from: "/files", to: ".", files: []string{"dest/a.txt"}},
		{name: "dot to", from: "files", to: ".", files: []string{"dest/a.txt"}},
		{name: "empty to", from: "files", to: "", files: []string{"dest/a.txt"}},
		{name: "dot from", from: ".", to: ".", files: []string{"dest/files/a.txt", "dest/" + templateFileName}},
		{name: "empty from", from: "", to: ".", files: []string{"dest/files/a.txt", "dest/" + templateFileName}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := newBoundaryTemplate(t, filesEntry(tt.from, tt.to))
			want := map[string]string{}
			for _, file := range tt.files {
				if strings.HasSuffix(file, templateFileName) {
					want[file] = readText(t, filepath.Join(fixture.template, templateFileName))
					continue
				}
				want[file] = "a\n"
			}

			if _, err := (SourceFetcher{}).Render(context.Background(), fixture.options()); err != nil {
				t.Fatalf("Render() error = %v", err)
			}

			assertTreeFiles(t, filepath.Join(fixture.root, "work"), want)
		})
	}
}

func TestRenderDoesNotCheckASkippedEntry(t *testing.T) {
	skipped := "    if: 'false'\n"
	fixture := newBoundaryTemplate(t,
		filesEntry("files", "."),
		filesEntry("../../outside", "../escaped")+skipped,
		filesEntry("link", "../../escaped")+skipped,
	)
	writeFile(t, fixture.root, "outside/marker.txt", "marker\n")
	writeLink(t, filepath.Join("..", "..", "outside"), filepath.Join(fixture.template, "link"))

	if _, err := (SourceFetcher{}).Render(context.Background(), fixture.options()); err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertTreeFiles(t, filepath.Join(fixture.root, "work"), map[string]string{"dest/a.txt": "a\n"})
}

func TestRenderRejectsAFileNameThatLeavesItsDirectory(t *testing.T) {
	fixture := newBoundaryTemplate(t, filesEntry("files", "sub"))
	writeFile(t, fixture.template, "files/{{ .Name }}", "b\n")
	opts := fixture.options()
	opts.Values = map[string]string{"Name": "../b"}

	_, err := (SourceFetcher{}).Render(context.Background(), opts)

	if want := "template path escapes destination: ../b"; err == nil || err.Error() != want {
		t.Fatalf("Render() error = %v, want %q", err, want)
	}
	assertTreeFiles(t, filepath.Join(fixture.root, "work"), map[string]string{})
}

func TestRenderFollowsALinkAlreadyInTheDestination(t *testing.T) {
	fixture := newBoundaryTemplate(t, filesEntry("files", "linked"))
	other := filepath.Join(fixture.root, "work", "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatalf("create dir: %v", err)
	}
	writeLink(t, other, filepath.Join(fixture.destination, "linked"))

	if _, err := (SourceFetcher{}).Render(context.Background(), fixture.options()); err != nil {
		t.Fatalf("Render() error = %v", err)
	}

	assertTreeFiles(t, other, map[string]string{"a.txt": "a\n"})
}

func TestRenderFollowsLinksThatStayInTheTemplate(t *testing.T) {
	t.Run("from through a link to a directory", func(t *testing.T) {
		fixture := newBoundaryTemplate(t, filesEntry("alias/nested", "."))
		writeFile(t, fixture.template, "shared/nested/b.txt", "b\n")
		writeLink(t, "shared", filepath.Join(fixture.template, "alias"))

		if _, err := (SourceFetcher{}).Render(context.Background(), fixture.options()); err != nil {
			t.Fatalf("Render() error = %v", err)
		}

		assertTreeFiles(t, fixture.destination, map[string]string{"b.txt": "b\n"})
	})

	t.Run("absolute link with a relative local source", func(t *testing.T) {
		fixture := newBoundaryTemplate(t, filesEntry("files", "."))
		writeLink(t, filepath.Join(fixture.template, "files", "a.txt"), filepath.Join(fixture.template, "files", "link.txt"))
		writeFile(t, fixture.root, "registry/"+registryFileName,
			"apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: gatling\n    source: local:pack\n")
		t.Chdir(fixture.root)
		opts := fixture.options()
		opts.RegistrySource = "local:registry"

		if _, err := (SourceFetcher{}).Render(context.Background(), opts); err != nil {
			t.Fatalf("Render() error = %v", err)
		}

		assertTreeFiles(t, fixture.destination, map[string]string{"a.txt": "a\n", "link.txt": "a\n"})
	})
}

func TestRenderKeepsTheErrorOfALinkThatCannotBeRead(t *testing.T) {
	absent := []struct {
		name   string
		target string
	}{
		{name: "link to an absent file of the template", target: "absent.txt"},
		{name: "link to an absent file elsewhere", target: filepath.Join("..", "..", "..", "absent.txt")},
	}

	for _, tt := range absent {
		t.Run(tt.name, func(t *testing.T) {
			fixture := newBoundaryTemplate(t, filesEntry("files", "."))
			link := filepath.Join(fixture.template, "files", "link.txt")
			writeLink(t, tt.target, link)

			_, err := (SourceFetcher{}).Render(context.Background(), fixture.options())

			var pathErr *fs.PathError
			if !errors.As(err, &pathErr) || !errors.Is(err, os.ErrNotExist) || pathErr.Path != link {
				t.Fatalf("Render() error = %v, want %v for %s", err, os.ErrNotExist, link)
			}
			assertTreeFiles(t, filepath.Join(fixture.root, "work"), map[string]string{})
		})
	}

	t.Run("link to a directory of the template", func(t *testing.T) {
		fixture := newBoundaryTemplate(t, filesEntry("files", "."))
		writeFile(t, fixture.template, "shared/b.txt", "b\n")
		writeLink(t, filepath.Join("..", "shared"), filepath.Join(fixture.template, "files", "linked"))

		_, err := (SourceFetcher{}).Render(context.Background(), fixture.options())

		if err == nil || !strings.Contains(err.Error(), "is a directory") {
			t.Fatalf("Render() error = %v, want one that says %q", err, "is a directory")
		}
		assertTreeFiles(t, filepath.Join(fixture.root, "work"), map[string]string{})
	})
}

func TestRenderKeepsTheExampleTemplate(t *testing.T) {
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

			_, err := (SourceFetcher{}).Render(context.Background(), RenderOptions{
				RegistrySource: "local:examples/templates/registry",
				TemplateName:   "examples/service",
				Destination:    destination,
				Values:         map[string]string{"MetricsEnabled": enabled},
			})
			if err != nil {
				t.Fatalf("Render() error = %v", err)
			}

			got := treeFiles(t, destination)
			if files, want := slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(sources)); !slices.Equal(files, want) {
				t.Fatalf("files = %q, want %q", files, want)
			}
			for file, source := range sources {
				path := filepath.Join(template, filepath.FromSlash(source))
				if want := defaults.Replace(readText(t, path)); got[file] != want {
					t.Fatalf("%s = %q, want %q", file, got[file], want)
				}
				if rendered, want := ownerPerm(t, filepath.Join(destination, filepath.FromSlash(file))), ownerPerm(t, path); rendered != want {
					t.Fatalf("owner permissions of %s = %v, want %v", file, rendered, want)
				}
			}
		})
	}
}

func ownerPerm(t *testing.T, path string) fs.FileMode {
	t.Helper()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}

	return info.Mode().Perm() & 0o700
}

// assertRefused renders opts and checks that it failed with exactly want and
// left nothing under the work directory of the fixture.
func (f boundaryTemplate) assertRefused(t *testing.T, opts RenderOptions, want string) {
	t.Helper()

	_, err := (SourceFetcher{}).Render(context.Background(), opts)

	if err == nil || err.Error() != want {
		t.Errorf("Render() error = %v, want %q", err, want)
	}
	assertTreeFiles(t, filepath.Join(f.root, "work"), map[string]string{})
}

func TestRenderRejectsAToThatNamesTheParentOfTheDestination(t *testing.T) {
	fixture := newBoundaryTemplate(t, filesEntry("files", ".."))

	fixture.assertRefused(t, fixture.options(), "files[].to escapes destination: ..")
}

func TestRenderRejectsAToBeforeItAsksToOverwrite(t *testing.T) {
	fixture := newBoundaryTemplate(t, filesEntry("files", "../../escaped"))
	writeFile(t, fixture.root, "escaped/a.txt", "kept\n")
	opts := fixture.options()
	asked := false
	opts.Overwrite = func([]string) bool {
		asked = true
		return true
	}

	fixture.assertRefused(t, opts, "files[].to escapes destination: ../../escaped")

	if asked {
		t.Error("Render() asked to overwrite")
	}
	assertTreeFiles(t, filepath.Join(fixture.root, "escaped"), map[string]string{"a.txt": "kept\n"})
}

func TestRenderNamesTheFirstEntryItRejects(t *testing.T) {
	fixture := newBoundaryTemplate(t, filesEntry("files", "../first"), filesEntry("../../outside", "."))

	fixture.assertRefused(t, fixture.options(), "files[].to escapes destination: ../first")
}

func TestRenderRejectsAFromThatLeavesTheTemplateDirectory(t *testing.T) {
	fixture := newBoundaryTemplate(t, filesEntry("../../outside", "."))
	writeFile(t, fixture.root, "outside/marker.txt", "marker\n")

	fixture.assertRefused(t, fixture.options(), "files[].from escapes template directory: ../../outside")
}

func TestRenderRejectsALinkThatLeavesTheTemplateDirectory(t *testing.T) {
	fixture := newBoundaryTemplate(t, filesEntry("files", "."))
	writeFile(t, fixture.root, "outside/marker.txt", "marker\n")
	writeLink(t, filepath.Join(fixture.root, "outside", "marker.txt"), filepath.Join(fixture.template, "files", "link.txt"))

	fixture.assertRefused(t, fixture.options(), "template file escapes template directory: files/link.txt")
}

func TestCheckLinksReturnsTheErrorOfAPathItCannotInspect(t *testing.T) {
	root := t.TempDir()

	err := checkLinks(root, filepath.Join(root, "absent"))

	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("checkLinks() error = %v, want %v", err, os.ErrNotExist)
	}
}

func TestSafeJoinAcceptsAPathUnderTheFileSystemRoot(t *testing.T) {
	root := string(os.PathSeparator)

	got, err := safeJoin(root, "README.md")

	if want := filepath.Join(root, "README.md"); err != nil || got != want {
		t.Fatalf("safeJoin() = %q, %v, want %q", got, err, want)
	}
}
