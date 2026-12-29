package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNoErrorOrVerboseLineNamesThePasswordOfASource(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	host := strings.TrimPrefix(server.URL, "http://")

	sources := map[string]string{
		"not found":          "http://ci:s3cret@" + host + "/galaxio-registry.yaml",
		"percent sign":       "http://ci:s3c%et@" + host + "/galaxio-registry.yaml",
		"slash":              "http://ci:s3c/ret@" + host + "/galaxio-registry.yaml",
		"hash":               "http://ci:s3c#ret@" + host + "/galaxio-registry.yaml",
		"question mark":      "http://ci:s3c?ret@" + host + "/galaxio-registry.yaml",
		"space":              "http://ci:s3c ret@" + host + "/galaxio-registry.yaml",
		"upper case":         "HTTP://ci:s3cret@" + host + "/galaxio-registry.yaml",
		"starts with hash":   "http://ci:#s3c@" + host + "/galaxio-registry.yaml",
		"starts with slash":  "http://ci:/s3c@" + host + "/galaxio-registry.yaml",
		"starts with query":  "http://ci:?s3c@" + host + "/galaxio-registry.yaml",
		"leading space":      " http://ci:s3cret@" + host + "/galaxio-registry.yaml",
		"bracket":            "http://ci:a]s3c/x@" + host + "/galaxio-registry.yaml",
		"at sign then hash":  "http://ci:P@s3c#x@" + host + "/galaxio-registry.yaml",
		"upper case path":    "HTTP://ci:s3cret@" + host + "//repo@main/galaxio-registry.yaml",
		"space and a path":   " http://ci:s3cret@" + host + "/a/../repo@main/galaxio-registry.yaml",
		"slashes in a path":  "HTTP://ci:s3c://ret@" + host + "/galaxio-registry.yaml",
		"local prefix":       "local:http://ci:s3c/ret@" + host + "/galaxio-registry.yaml",
		"space in scheme":    "http ://ci:s3cret@" + host + "/galaxio-registry.yaml",
		"at sign then slash": "http://ci:p@s3c.invalid/x@" + host + "/galaxio-registry.yaml",
		"at sign in path":    "http://ci:s3cret@" + host + "/org/repo@main/galaxio-registry.yaml",
	}
	commands := map[string]func(string) []string{
		"doctor":   func(source string) []string { return []string{"doctor", "--registry", source} },
		"list":     func(source string) []string { return []string{"template", "list", "--registry", source} },
		"init":     func(source string) []string { return []string{"template", "init", "a/b", "--registry", source} },
		"validate": func(source string) []string { return []string{"template", "validate", source} },
	}
	for name, source := range sources {
		for command, args := range commands {
			t.Run(name+"/"+command, func(t *testing.T) {
				code, stdout, stderr := runCLI(append(args(source), "--verbose")...)

				if code == exitOK || !strings.Contains(stderr, "[verbose]") {
					t.Errorf("exit %d, stderr %q; want a verbose line and an error", code, stderr)
				}
				if strings.Contains(stdout+stderr, "s3c") {
					t.Errorf("stdout %q, stderr %q; want no password", stdout, stderr)
				}
			})
		}
	}
}

func TestAnErrorKeepsAnAtSignOfTheAddressPath(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	address := server.URL + "/org/repo@main/galaxio-registry.yaml"

	_, _, stderr := runCLI("doctor", "--registry", address)

	if !strings.Contains(stderr, address) {
		t.Errorf("stderr %q; want the whole address %q", stderr, address)
	}
}

func TestTemplateListReadsARegistryWithAPasswordAndAnAtSignInItsPath(t *testing.T) {
	registryRoot, _ := writeRenderableTemplateCatalogFixture(t)
	files := http.StripPrefix("/org/repo@main/", http.FileServer(http.Dir(registryRoot)))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, password, ok := r.BasicAuth(); !ok || user != "ci" || password != "s3cret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		files.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	address := strings.Replace(server.URL, "http://", "http://ci:s3cret@", 1) + "/org/repo@main/galaxio-registry.yaml"

	code, _, stderr := runCLI("template", "list", "--registry", address, "--verbose")

	if code != exitOK {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if !strings.Contains(stderr, "***@main/galaxio-registry.yaml") || strings.Contains(stderr, "s3cret") {
		t.Errorf("stderr %q; want the password masked", stderr)
	}
}

func TestAnErrorKeepsAnAtSignOfAnAddressThatDoesNotParse(t *testing.T) {
	address := "http://127.0.0.1:8080/100%/repo@main/galaxio-registry.yaml"

	_, _, stderr := runCLI("doctor", "--registry", address)

	if !strings.Contains(stderr, address) {
		t.Errorf("stderr %q; want the whole address %q", stderr, address)
	}
}

func TestTemplateInitNeverNamesThePasswordOfAPackSource(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		manifest := "apiVersion: galaxio.io/v1\nkind: TemplatePack\nname: soon\nversion: \"1.0.0\"\ntemplates:\n  - name: service\n"
		if r.URL.Path == "/galaxio-registry.yaml" {
			source := strings.Replace(server.URL, "http://", "http://ci:s3cret@", 1) + "/galaxio-pack.yaml"
			manifest = "apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: soon\n    source: " + source + "\n"
		}
		_, _ = io.WriteString(w, manifest)
	}))
	t.Cleanup(server.Close)

	code, stdout, stderr := runCLI("template", "init", "soon/service", "--registry", server.URL+"/galaxio-registry.yaml", "--verbose")

	if code != exitOK || !strings.Contains(stderr, "found template") {
		t.Errorf("exit %d, stderr %q; want the found template", code, stderr)
	}
	if strings.Contains(stdout+stderr, "s3cret") {
		t.Errorf("stdout %q, stderr %q; want no password", stdout, stderr)
	}
}

func TestTemplateInitDropsTheSpecialBitsOfATemplateFile(t *testing.T) {
	registryRoot, packRoot := writeRenderableTemplateCatalogFixture(t)
	writeTestFile(t, packRoot, "service/files/run.sh", "")
	source := filepath.Join(packRoot, "service", "files", "run.sh")
	if err := os.Chmod(source, 0o755|os.ModeSetuid|os.ModeSetgid); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	destination := t.TempDir()

	code, _, stderr := runCLI("template", "init", "examples/service", "--registry", "local:"+registryRoot, "--destination", destination)

	info, err := os.Stat(filepath.Join(destination, "run.sh"))
	if code != exitOK || err != nil {
		t.Fatalf("exit %d, stderr %q, stat error %v", code, stderr, err)
	}
	if info.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0 {
		t.Errorf("mode %v; want no special bits", info.Mode())
	}
}
