package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTemplateInitDownloadsTheArchiveOfAPackVersionOnce(t *testing.T) {
	github := useFakeGitHub(t)
	github.pack("o/r", "main", "", "from main")
	github.pack("o/r", "v1.0.0", "", "from v1.0.0")
	registry := registryOf(t, "github:o/r")

	for range 2 {
		if code, stderr, content := initTemplate(t, registry); code != exitOK || content != "from v1.0.0" {
			t.Fatalf("template init exited %d with %q and wrote %q", code, stderr, content)
		}
	}

	if got := github.requested(codeHost + "/o/r/zip/refs/tags/v1.0.0"); got != 1 {
		t.Errorf("archive requested %d times, want 1: %q", got, github.log())
	}
}

func TestTemplateInitNamesTheAddressOfARefThatDoesNotExist(t *testing.T) {
	github := useFakeGitHub(t)
	github.pack("o/r", "main", "", "from main")

	code, stderr, content := initTemplate(t, registryOf(t, "github:o/r#nope"))

	if code != exitRuntime || content != "" {
		t.Fatalf("template init exited %d and wrote %q", code, content)
	}
	if want := "https://" + rawHost + "/o/r/nope/galaxio-pack.yaml returned 404"; !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want %q in it", stderr, want)
	}
}

func TestTemplateListKeepsTheRefOfARegistryToItself(t *testing.T) {
	github := useFakeGitHub(t)
	github.write("o/reg", "r1", "galaxio-registry.yaml", "apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: p\n    source: github:o/r\n")
	github.pack("o/r", "main", "", "from main")

	code, _, stderr := runCLI("template", "list", "--registry", "github:o/reg#r1")

	if code != exitOK {
		t.Fatalf("template list exited %d with %q", code, stderr)
	}
	if got := github.requested(rawHost + "/o/r/main/galaxio-pack.yaml"); got != 1 {
		t.Errorf("pack of main requested %d times, want 1: %q", got, github.log())
	}
}

func TestTemplateInitRendersAPackOfASubdirectory(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{name: "tag of the pack version", source: "github:o/mono/packs/sub", want: "from v1.0.0"},
		{name: "explicit ref", source: "github:o/mono/packs/sub#dev", want: "from dev"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			github := useFakeGitHub(t)
			for _, ref := range []string{"main", "dev", "v1.0.0"} {
				github.pack("o/mono", ref, "packs/sub/", "from "+ref)
			}

			code, stderr, content := initTemplate(t, registryOf(t, test.source))

			if code != exitOK || content != test.want {
				t.Fatalf("template init exited %d with %q and wrote %q, want %q; requests %q", code, stderr, content, test.want, github.log())
			}
		})
	}
}

func TestTemplateValidateReadsASubdirectoryAtARef(t *testing.T) {
	github := useFakeGitHub(t)
	github.pack("o/mono", "dev", "packs/sub/", "from dev")

	code, stdout, stderr := runCLI("template", "validate", "github:o/mono/packs/sub#dev")

	if code != exitOK || !strings.Contains(stdout, "is valid") {
		t.Fatalf("template validate exited %d with %q and %q; requests %q", code, stdout, stderr, github.log())
	}
}

func TestTemplateCommandsReadAnExplicitRef(t *testing.T) {
	github := useFakeGitHub(t)
	github.pack("o/r", "main", "", "from main")
	github.pack("o/r", "dev", "", "from dev")
	github.write("o/r", "dev", "galaxio-pack.yaml", "apiVersion: galaxio.io/v1\nkind: TemplatePack\nname: p\nversion: 1.0.0\ntemplates:\n  - name: t\n    path: tpl\n  - name: only-on-dev\n")
	registry := registryOf(t, "github:o/r#dev")

	code, listed, stderr := runCLI("template", "list", "--registry", registry)
	if code != exitOK || !strings.Contains(listed, "only-on-dev") {
		t.Fatalf("template list exited %d with %q and %q, want the templates of dev", code, listed, stderr)
	}
	code, stderr, content := initTemplate(t, registry)

	if code != exitOK || content != "from dev" {
		t.Fatalf("template init exited %d with %q and wrote %q; requests %q", code, stderr, content, github.log())
	}
	if got := github.requested(rawHost + "/o/r/dev/tpl/galaxio-template.yaml"); got != 0 {
		t.Errorf("template manifest requested from raw %d times, want it read from the archive", got)
	}
}

func TestTemplateInitPassesAnyKindOfRefAsItIs(t *testing.T) {
	refs := map[string]string{
		"branch":                  "dev",
		"tag":                     "v9.0.0",
		"commit":                  "007a777119a16211803382dda51d5b164f507d91",
		"branch with a slash":     "feature/x",
		"branch starting with v":  "vnext",
		"branch named after main": "main",
	}

	for name, ref := range refs {
		t.Run(name, func(t *testing.T) {
			github := useFakeGitHub(t)
			github.pack("o/r", ref, "", "from "+ref)

			code, stderr, content := initTemplate(t, registryOf(t, "github:o/r#"+ref))

			if code != exitOK || content != "from "+ref {
				t.Fatalf("template init exited %d with %q and wrote %q; requests %q", code, stderr, content, github.log())
			}
			if got := github.requested(codeHost + "/o/r/zip/" + ref); got != 1 {
				t.Errorf("zip/%s requested %d times, want 1: %q", ref, got, github.log())
			}
		})
	}
}

func TestTemplateInitTakesWhatTheBranchHoldsNow(t *testing.T) {
	github := useFakeGitHub(t)
	github.pack("o/r", "dev", "", "first")
	registry := registryOf(t, "github:o/r#dev")
	cache := filepath.Join(os.Getenv("GALAXIO_CACHE_DIR"), "templates", "sources")
	if code, stderr, content := initTemplate(t, registry); code != exitOK || content != "first" {
		t.Fatalf("template init exited %d with %q and wrote %q", code, stderr, content)
	}

	github.archived["o/r@dev"] = map[string]string{
		"tpl/galaxio-template.yaml": templateManifest("files2"),
		"tpl/files2/from.txt":       "second",
	}
	code, stderr, content := initTemplate(t, registry)

	if code != exitOK || content != "second" {
		t.Fatalf("second template init exited %d with %q and wrote %q, want %q", code, stderr, content, "second")
	}
	entries, err := os.ReadDir(cache)
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("read cache: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("cache holds %d entries after a ref, want none", len(entries))
	}
}

func TestGenerateInitReadsAnExplicitRef(t *testing.T) {
	github := useFakeGitHub(t)
	for _, ref := range []string{"main", "dev", "v1.0.0"} {
		github.pack("o/r", ref, "", "from "+ref)
		github.write("o/r", ref, "galaxio-pack.yaml", "apiVersion: galaxio.io/v1\nkind: TemplatePack\nname: gatling\nversion: 1.0.0\ntemplates:\n  - name: scala-sbt\n    path: tpl\n")
		github.write("o/r", ref, "tpl/galaxio-template.yaml", "apiVersion: galaxio.io/v1\nkind: Template\nname: t\nengine: go-template\ninputs:\n  Name:\n    default: shop\n  NameWord:\n    default: shop\n  Package:\n    default: org.example\n  PackagePath:\n    default: org/example\nfiles:\n  - from: files\n    to: .\n")
	}
	destination := t.TempDir()

	code, _, stderr := runCLI("generate", "swagger", "--from", writeSpec(t, "  /health:\n    get:\n      responses:\n        '200': {description: ok}\n"),
		"--dest", destination, "--init", "--registry", registryOf(t, "github:o/r#dev"), "--set", "Name=shop")

	if code != exitOK {
		t.Fatalf("generate exited %d with %q; requests %q", code, stderr, github.log())
	}
	payload, err := os.ReadFile(filepath.Join(destination, "from.txt"))
	if err != nil || string(payload) != "from dev" {
		t.Errorf("from.txt = %q, %v, want %q", payload, err, "from dev")
	}
}

func TestTemplateCommandsRefuseDotSegmentsInAGitHubSource(t *testing.T) {
	sources := []string{"github:o/r/..", "github:o/r/../..", "github:o/r/sub/./x", "github:../r", "github:o/r/..#dev", "github:o/r#../../evil/pack/main"}

	for _, source := range sources {
		t.Run(source, func(t *testing.T) {
			github := useFakeGitHub(t)
			registry := registryOf(t, source)
			destination := t.TempDir()

			commands := map[string][]string{
				"validate": {"template", "validate", source},
				"list":     {"template", "list", "--registry", registry},
				"init":     {"template", "init", "p/t", "--registry", registry, "-d", destination},
			}
			for name, args := range commands {
				code, stdout, stderr := runCLI(args...)

				if code != exitRuntime || stdout != "" {
					t.Errorf("template %s exited %d with stdout %q", name, code, stdout)
				}
				for _, want := range []string{`"." or ".." segments`, source} {
					if !strings.Contains(stderr, want) {
						t.Errorf("template %s stderr = %q, want %q in it", name, stderr, want)
					}
				}
			}
			if entries, err := os.ReadDir(destination); err != nil || len(entries) != 0 {
				t.Errorf("destination holds %d entries, %v", len(entries), err)
			}
			if requests := github.log(); len(requests) != 0 {
				t.Errorf("requests = %q, want none", requests)
			}
		})
	}
}

func TestTemplateInitReadsTheRegistryAndEveryPackOnce(t *testing.T) {
	github := useFakeGitHub(t)
	github.write("o/reg", "main", "galaxio-registry.yaml", "apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: p\n    source: github:o/one\n  - name: p2\n    source: github:o/two\n")
	for _, repo := range []string{"o/one", "o/two"} {
		github.pack(repo, "main", "", "main of "+repo)
		github.pack(repo, "v1.0.0", "", "v1.0.0 of "+repo)
	}
	github.write("o/two", "main", "galaxio-pack.yaml", "apiVersion: galaxio.io/v1\nkind: TemplatePack\nname: p2\nversion: 1.0.0\ntemplates:\n  - name: t\n    path: tpl\n")

	code, stderr, from := initTemplate(t, "github:o/reg")

	if code != exitOK || from != "v1.0.0 of o/one" {
		t.Fatalf("exit %d, rendered %q, stderr %q", code, from, stderr)
	}
	for _, target := range []string{
		rawHost + "/o/reg/main/galaxio-registry.yaml",
		rawHost + "/o/one/main/galaxio-pack.yaml",
		rawHost + "/o/two/main/galaxio-pack.yaml",
	} {
		if count := github.requested(target); count != 1 {
			t.Errorf("%s requested %d times, want 1; all: %q", target, count, github.log())
		}
	}
}
