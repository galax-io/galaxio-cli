package main

import (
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
