package main

import (
	"cmp"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/galax-io/galaxio-cli/internal/fetch"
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
		"github":             "github:owner/repo?access_token=" + querySecret,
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

				expected := "[verbose]"
				switch {
				case fetch.IsShown(source):
				case command == "validate":
					expected = "the source is not an http(s) address"
				default:
					expected = "--registry is not an http(s) address"
				}
				if code == exitOK || !strings.Contains(stderr, expected) {
					t.Errorf("exit %d, stderr %q; want %q and an error", code, stderr, expected)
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

func TestARegistryWithAPasswordTakesAnAtSignInItsPathOnlyEncoded(t *testing.T) {
	registryRoot, _ := writeRenderableTemplateCatalogFixture(t)
	files := http.FileServer(http.Dir(registryRoot))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, password, ok := r.BasicAuth(); !ok || user != "ci" || password != "s3cret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		r.URL.Path, r.URL.RawPath = strings.TrimPrefix(r.URL.Path, "/org/repo@main"), ""
		files.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	address := strings.Replace(server.URL, "http://", "http://ci:s3cret@", 1) + "/org/repo@main/galaxio-registry.yaml"

	code, _, stderr := runCLI("template", "list", "--registry", address, "--verbose")

	if code != exitUsage || !strings.Contains(stderr, fetch.HowToWriteAnAddress) || strings.Contains(stderr, "s3cret") {
		t.Errorf("exit %d, stderr %q; want the address refused with the way to write it", code, stderr)
	}

	code, _, stderr = runCLI("template", "list", "--registry", strings.Replace(address, "repo@main", "repo%40main", 1), "--verbose")

	if code != exitOK || strings.Contains(stderr, "s3cret") {
		t.Errorf("exit %d, stderr %q; want the registry read and the password not shown", code, stderr)
	}
}

func TestAnAddressThatDoesNotParseIsNotRepeatedWithAnAtSign(t *testing.T) {
	address := "http://127.0.0.1:8080/100%/repo@main/galaxio-registry.yaml"

	code, _, stderr := runCLI("doctor", "--registry", address)

	if code != exitUsage || !strings.Contains(stderr, fetch.HowToWriteAnAddress) || strings.Contains(stderr, address) {
		t.Errorf("exit %d, stderr %q; want the address refused unrepeated", code, stderr)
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

// protectedRegistry serves a registry and its pack behind a password and gives
// their addresses with it, and the host they are on.
func protectedRegistry(t *testing.T) (registry string, pack string, host string) {
	t.Helper()
	server := httptest.NewUnstartedServer(nil)
	host = server.Listener.Addr().String()
	registry = "http://ci:s3cret@" + host + "/galaxio-registry.yaml"
	pack = "http://ci:s3cret@" + host + "/galaxio-pack.yaml"
	manifests := map[string]string{
		"/galaxio-registry.yaml": "apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: soon\n    source: " + pack + "\n",
		"/galaxio-pack.yaml":     "apiVersion: galaxio.io/v1\nkind: TemplatePack\nname: soon\nversion: \"1.0.0\"\ntemplates:\n  - name: service\n",
	}
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, password, ok := r.BasicAuth(); !ok || user != "ci" || password != "s3cret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, manifests[r.URL.Path])
	})
	server.Start()
	t.Cleanup(server.Close)

	return registry, pack, host
}

func TestASuccessfulCommandMasksThePasswordOfASource(t *testing.T) {
	registry, pack, host := protectedRegistry(t)
	maskedRegistry := "http://***@" + host + "/galaxio-registry.yaml"
	maskedPack := "http://***@" + host + "/galaxio-pack.yaml"
	tests := []struct {
		name  string
		args  []string
		shown string
	}{
		{name: "doctor", args: []string{"doctor", "--registry", registry}, shown: "OK template registry: " + maskedRegistry + "\n"},
		{name: "doctor json", args: []string{"doctor", "--registry", registry, "-o", "json"}, shown: `"registry":"` + maskedRegistry + `"`},
		{name: "configure", args: []string{"template", "configure", "--registry", registry}, shown: "registry: " + maskedRegistry + "\n"},
		{name: "list", args: []string{"template", "list", "--registry", registry}, shown: "Source: " + maskedPack + "\n"},
		{name: "list json", args: []string{"template", "list", "--registry", registry, "-o", "json"}, shown: `"source":"` + maskedPack + `"`},
		{name: "init json", args: []string{"template", "init", "soon/service", "--registry", registry, "-o", "json"}, shown: `"source":"` + maskedPack + `"`},
		{name: "validate", args: []string{"template", "validate", pack}, shown: "Template pack " + maskedPack + " is valid\n"},
		{name: "validate json", args: []string{"template", "validate", pack, "-o", "json"}, shown: `"source":"` + maskedPack + `"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(configEnv, filepath.Join(t.TempDir(), "config.yaml"))

			code, stdout, stderr := runCLI(append(tt.args, "--verbose")...)

			if code != exitOK || !strings.Contains(stdout, tt.shown) {
				t.Errorf("exit %d, stdout %q, stderr %q; want %q", code, stdout, stderr, tt.shown)
			}
			if strings.Contains(stdout+stderr, "s3cret") || strings.Contains(stdout+stderr, "ci:") {
				t.Errorf("stdout %q, stderr %q; want no name and no password", stdout, stderr)
			}
		})
	}
}

func TestTemplateConfigureKeepsTheWholeAddressAndShowsItMasked(t *testing.T) {
	registry, _, host := protectedRegistry(t)
	masked := "http://***@" + host + "/galaxio-registry.yaml"
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv(configEnv, configFile)

	if code, _, stderr := runCLI("template", "configure", "--registry", registry); code != exitOK {
		t.Fatalf("configure: exit %d, stderr %q", code, stderr)
	}
	saved, err := os.ReadFile(configFile)
	if err != nil || !strings.Contains(string(saved), registry) {
		t.Fatalf("saved %q, error %v; want the whole address", saved, err)
	}
	for _, args := range [][]string{{"template", "configure", "--show"}, {"doctor"}} {
		code, stdout, stderr := runCLI(args...)

		if code != exitOK || !strings.Contains(stdout, masked) || strings.Contains(stdout+stderr, "s3cret") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q; want %q and no password", args, code, stdout, stderr, masked)
		}
	}
}

func TestAnAddressWithAPasswordWhereNoneIsTakenIsRefusedUnrepeated(t *testing.T) {
	address := "http://ci:s3cret@host/galaxio-registry.yaml"
	broken := "http://ci:s3c=ret@host/r.yaml"
	tests := []struct {
		name string
		args []string
		says string
	}{
		{name: "as a command", args: []string{address}},
		{name: "after doctor", args: []string{"doctor", address}},
		{name: "after list", args: []string{"template", "list", address}},
		{name: "after configure", args: []string{"template", "configure", address}},
		{name: "as a template", args: []string{"template", "init", address}},
		{name: "as a help topic", args: []string{"help", address}},
		{name: "as an output format", args: []string{"doctor", "-o", address}},
		{name: "as a flag with its value", args: []string{"doctor", "--output=" + address}},
		{name: "with a quote in the password", args: []string{"doctor", `http://ci:s3c"ret@host/r.yaml`}},
		{name: "glued to a short flag", args: []string{"doctor", "-o" + broken}},
		{name: "glued to a dash", args: []string{"doctor", "-" + broken}},
		{name: "as an unknown flag", args: []string{"doctor", "--" + broken}},
		{name: "after the end of flags", args: []string{"doctor", "--", "-o" + broken}},
		{name: "as formats with a comma", args: []string{"report", "gatling", "-o", "http://ci:s3c,ret@host/r.yaml"}},
		{name: "second in a list", args: []string{"report", "gatling", "-o", "http://a/b,http://ci:s3cret@host/r"}},
		{name: "as percentile ranks", args: []string{"report", "gatling", "--percentiles", "http://a/b,http://ci:s3cret@host/r"}},
		{name: "as bounds", args: []string{"report", "gatling", "--bounds", address}},
		{name: "as a run", args: []string{"report", "gatling", "http://ci:s3c//ret@host/run"}},
		{name: "as a run with parent segments", args: []string{"report", "gatling", "http://ci:s3c/../../s3cret/x@host/.."}},
		{name: "percent-encoded", args: []string{"report", "gatling", "http%3A%2F%2Fci:s3cret@host"}},
		{name: "as a destination", args: []string{"template", "init", "a/b", "-dhttp://ci:s3c//ret@host/out"}},
		{name: "as a repository", args: []string{"update", "--repo", "http://ci:s3c ret@host", "--dry-run"}, says: `--repo takes no "@"`},
		{name: "as a token in front of a repository", args: []string{"update", "--repo", "s3cToken@owner/repo", "--dry-run"}, says: `--repo takes no "@"`},
		{name: "as a file address of a repository", args: []string{"update", "--repo", "file://ci/ci:s3cret@host", "--dry-run"}, says: `--repo takes no "@"`},
		{name: "as a token in front of a github source", args: []string{"template", "configure", "--registry", "github:s3cToken@owner/repo"}, says: "--registry is not an http(s) address"},
		{name: "as a password after a slash in github", args: []string{"doctor", "--registry", "github:/owner/ci:s3cret@host"}, says: "--registry is not an http(s) address"},
		{name: "as a version", args: []string{"update", "--version", "http://ci:s3c ret@host", "--dry-run"}, says: `--version takes no "@"`},
		{name: "as a setting without a key", args: []string{"template", "init", "a/b", "--set", address}, says: "--set must use Key=Value"},
		{name: "as the registry of a command without one", args: []string{"report", "gatling", "-o", "--registry", "http://ci:s3c//ret@host/run"}},
		{name: "as a registry after the end of flags", args: []string{"report", "gatling", "--", "--registry=http://ci:s3c//ret@host/run"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(configEnv, filepath.Join(t.TempDir(), "config.yaml"))

			code, stdout, stderr := runCLI(tt.args...)

			says := cmp.Or(tt.says, "holds an address with a password")
			if code != exitUsage || !strings.Contains(stderr, says) {
				t.Errorf("exit %d, stderr %q; want the argument refused", code, stderr)
			}
			for _, piece := range []string{"s3c", "ret@", "ci:"} {
				if strings.Contains(stdout+stderr, piece) {
					t.Errorf("stdout %q, stderr %q; want no %q", stdout, stderr, piece)
				}
			}
		})
	}
}

func TestAnAddressWithAPasswordIsReadWhereOneIsTaken(t *testing.T) {
	address := "http://ci:s3cret@127.0.0.1:1/galaxio-registry.yaml"
	spec := filepath.Join(t.TempDir(), "openapi.yaml")
	writeTestFile(t, filepath.Dir(spec), "openapi.yaml", "openapi: 3.0.0\ninfo:\n  title: t\n  version: \"1\"\npaths:\n  /a:\n    get:\n      responses:\n        \"200\":\n          description: ok\n")
	tests := []struct {
		name string
		args []string
	}{
		{name: "registry", args: []string{"doctor", "--registry", address}},
		{name: "registry with an equals sign", args: []string{"doctor", "--registry=" + address}},
		{name: "registry of generate", args: []string{"generate", "swagger", "--from", spec, "--dest", filepath.Join(t.TempDir(), "out"), "--init", "--registry", address}},
		{name: "pack to validate", args: []string{"--verbose", "template", "validate", address}},
		{name: "setting", args: []string{"template", "init", "a/b", "--registry", address, "--set", "BaseUrl=" + address}},
		{name: "setting with an equals sign", args: []string{"template", "init", "a/b", "--registry", address, "--set=BaseUrl=" + address}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(configEnv, filepath.Join(t.TempDir(), "config.yaml"))

			code, stdout, stderr := runCLI(tt.args...)

			if code == exitOK || strings.Contains(stderr, "holds an address with a password") {
				t.Errorf("exit %d, stderr %q; want the address taken", code, stderr)
			}
			if !strings.Contains(stderr, "127.0.0.1:1") {
				t.Errorf("stderr %q; want the address reached", stderr)
			}
			if strings.Contains(stdout+stderr, "s3cret") {
				t.Errorf("stdout %q, stderr %q; want no password", stdout, stderr)
			}
		})
	}
}

func TestTemplateListKeepsApartPacksWhoseMaskedAddressesAreAlike(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, _, _ := r.BasicAuth()
		source := func(name string) string {
			return strings.Replace(server.URL, "http://", "http://"+name+":s3cret@", 1) + "/pack.yaml"
		}
		if r.URL.Path == "/galaxio-registry.yaml" {
			_, _ = io.WriteString(w, "apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: a\n    source: "+
				source("first")+"\n  - name: b\n    source: "+source("second")+"\n")
			return
		}
		_, _ = io.WriteString(w, "apiVersion: galaxio.io/v1\nkind: TemplatePack\nname: soon\nversion: \"1.0.0\"\n"+
			"templates:\n  - name: "+user+"\n")
	}))
	t.Cleanup(server.Close)

	code, stdout, stderr := runCLI("template", "list", "--registry", server.URL+"/galaxio-registry.yaml")

	if code != exitOK || strings.Count(stdout, "Pack: soon\n") != 2 || strings.Contains(stdout, "s3cret") {
		t.Errorf("exit %d, stdout %q, stderr %q; want two packs and no password", code, stdout, stderr)
	}
}

func TestShellCompletionOfALineWithAPasswordStillAnswers(t *testing.T) {
	code, stdout, stderr := runCLI("__complete", "doctor", "--registry", "http://ci:s3cret@host/r.yaml", "--")

	if code != exitOK || !strings.Contains(stdout, "--output") || strings.Contains(stdout+stderr, "s3cret") {
		t.Errorf("exit %d, stdout %q, stderr %q; want completions and no password", code, stdout, stderr)
	}
}

func TestShellCompletionOfALineItCannotParseRepeatsNoPassword(t *testing.T) {
	lines := map[string][]string{
		"__complete":       {"__complete", "doctor", "--registry", "http://ci:s3cret@host/r.yaml", "--unknown", ""},
		"__completeNoDesc": {"__completeNoDesc", "doctor", "--registry", "http://ci:s3cret@host/r.yaml", "--unknown", ""},
		"repository":       {"__complete", "update", "--repo", "s3cToken@owner/repo", "--unknown", ""},
	}
	for name, args := range lines {
		t.Run(name, func(t *testing.T) {
			debug := filepath.Join(t.TempDir(), "completion.log")
			t.Setenv("BASH_COMP_DEBUG_FILE", debug)

			code, stdout, stderr := runCLI(args...)

			written, err := os.ReadFile(debug)
			if err != nil {
				t.Fatal(err)
			}
			if code != exitOK || !strings.Contains(string(written), "unknown flag") {
				t.Errorf("exit %d, log %q; want the line refused by the flag parser", code, written)
			}
			if strings.Contains(stdout+stderr+string(written), "s3c") {
				t.Errorf("stdout %q, stderr %q, log %q; want no password", stdout, stderr, written)
			}
		})
	}
}

func TestTemplateConfigureMasksAnAddressNothingIsRequestedFrom(t *testing.T) {
	tests := []struct {
		name    string
		address string
		shown   string
	}{
		{name: "a token alone", address: "http://s3cretToken@host/r.yaml", shown: "http://***@host/r.yaml"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(configEnv, filepath.Join(t.TempDir(), "config.yaml"))

			code, stdout, stderr := runCLI("template", "configure", "--registry", tt.address)

			if code != exitOK || !strings.Contains(stdout, "registry: "+tt.shown+"\n") || strings.Contains(stdout+stderr, "s3cret") {
				t.Errorf("exit %d, stdout %q, stderr %q; want %q", code, stdout, stderr, tt.shown)
			}
		})
	}
}

func TestTemplateValidateNeverNamesThePasswordBesideATemplatePath(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/galaxio-pack.yaml" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, "apiVersion: galaxio.io/v1\nkind: TemplatePack\nname: p\nversion: \"1.0.0\"\ntemplates:\n  - name: t\n    path: tpl\n")
	}))
	t.Cleanup(server.Close)
	address := strings.Replace(server.URL, "http://", "http://ci:s3cret@", 1) + "/galaxio-pack.yaml"

	code, stdout, stderr := runCLI("template", "validate", address, "--verbose")

	if code == exitOK || !strings.Contains(stderr, "tpl") {
		t.Errorf("exit %d, stderr %q; want an error about the template", code, stderr)
	}
	if strings.Contains(stdout+stderr, "s3cret") || strings.Contains(stdout+stderr, "ci:") {
		t.Errorf("stdout %q, stderr %q; want no name and no password", stdout, stderr)
	}
}

func TestGenerateInitNeverNamesThePasswordOfARegistry(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	address := strings.Replace(server.URL, "http://", "http://ci:s3cret@", 1) + "/galaxio-registry.yaml"
	dir := t.TempDir()
	writeTestFile(t, dir, "openapi.yaml", "openapi: 3.0.0\ninfo:\n  title: t\n  version: \"1\"\npaths:\n  /a:\n    get:\n      responses:\n        \"200\":\n          description: ok\n")

	code, stdout, stderr := runCLI("generate", "swagger", "--from", filepath.Join(dir, "openapi.yaml"), "--dest", filepath.Join(dir, "out"), "--init", "--registry", address)

	if code == exitOK || !strings.Contains(stderr, "galaxio-registry.yaml") {
		t.Errorf("exit %d, stderr %q; want an error about the registry", code, stderr)
	}
	if strings.Contains(stdout+stderr, "s3cret") || strings.Contains(stdout+stderr, "ci:") {
		t.Errorf("stdout %q, stderr %q; want no name and no password", stdout, stderr)
	}
}

func TestAnArgumentThatIsNeitherAnAddressNorAFileIsRefusedUnrepeated(t *testing.T) {
	tests := [][]string{
		{"help", "ci:s3cret@host"},
		{"report", "gatling", "ci:s3cret@host"},
		{"template", "init", "ci:s3cret@host"},
		{"template", "validate", "git@s3cret:org/repo"},
	}

	for _, args := range tests {
		t.Run(strings.Join(args[:len(args)-1], " "), func(t *testing.T) {
			code, stdout, stderr := runCLI(args...)

			if code != exitUsage || strings.Contains(stdout+stderr, "s3cret") {
				t.Errorf("exit %d, stdout %q, stderr %q; want the argument refused unrepeated", code, stdout, stderr)
			}
		})
	}
}

func TestAValueWithAnAtSignThatIsNoAddressStaysUsable(t *testing.T) {
	existing := filepath.Join(t.TempDir(), "run@nightly")
	if err := os.Mkdir(existing, 0o700); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		args []string
	}{
		{name: "new directory", args: []string{"template", "init", "a/b", "--destination", "./team@corp", "--registry", "missing"}},
		{name: "setting", args: []string{"template", "init", "a/b", "--set", "Email=user@example.com", "--registry", "missing"}},
		{name: "existing path as an argument", args: []string{"report", "gatling", existing}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(configEnv, filepath.Join(t.TempDir(), "config.yaml"))

			_, _, stderr := runCLI(tt.args...)

			if strings.Contains(stderr, "holds an address with a password") || strings.Contains(stderr, "(not shown)") {
				t.Errorf("stderr %q; want the value taken", stderr)
			}
		})
	}
}

func TestAnErrorOfTheCommandLineSurvivesAFlagValueWithAnAtSign(t *testing.T) {
	code, _, stderr := runCLI("template", "init", "--registry=github:owner/repo#pkg@1.0")

	if code != exitUsage || !strings.Contains(stderr, "arg(s)") {
		t.Errorf("exit %d, stderr %q; want the error of the missing argument", code, stderr)
	}
}

func TestAValueGluedToAShortFlagIsNotRepeatedByAnError(t *testing.T) {
	got := redactArgs("mkdir afile/ci:s3cret@host: not a directory", []string{"-dafile/ci:s3cret@host"})

	if expected := "mkdir (not shown): not a directory"; got != expected {
		t.Errorf("redactArgs() = %q, want %q", got, expected)
	}
}

func TestTemplateValidateSaysWhatItsSourceIs(t *testing.T) {
	code, _, stderr := runCLI("template", "validate", "./missing@pack")

	if code != exitUsage || !strings.Contains(stderr, "the source is not an http(s) address") {
		t.Errorf("exit %d, stderr %q; want the source refused by what it has to be", code, stderr)
	}
}

func TestShellCompletionTakesAFlagValueWithAnAtSign(t *testing.T) {
	code, stdout, stderr := runCLI("__complete", "template", "init", "--registry=github:owner/repo#pkg@1.0", "--")

	if code != exitOK || !strings.Contains(stdout, "--set") {
		t.Errorf("exit %d, stdout %q, stderr %q; want completions", code, stdout, stderr)
	}
}

func TestAnErrorKeepsTheQueryOfAnAddressGivenWithAFlag(t *testing.T) {
	message := `GET "http://host/raw?ref=pkg@1.0": connection refused`

	for _, args := range [][]string{
		{"--registry=http://host/raw?ref=pkg@1.0"},
		{"--set=BaseUrl=http://host/raw?ref=pkg@1.0"},
	} {
		if got := redactArgs(message, args); got != message {
			t.Errorf("redactArgs(%q) = %q, want the message as it is", args, got)
		}
	}
}

const querySecret = "Zq9xQuery"

// tokenRegistry serves a registry and its pack to requests that carry the token
// and gives their addresses with it, and the host they are on.
func tokenRegistry(t *testing.T) (registry string, pack string, host string) {
	t.Helper()
	server := httptest.NewUnstartedServer(nil)
	host = server.Listener.Addr().String()
	registry = "http://" + host + "/galaxio-registry.yaml?access_token=" + querySecret
	pack = "http://" + host + "/galaxio-pack.yaml?access_token=" + querySecret
	manifests := map[string]string{
		"/galaxio-registry.yaml": "apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: soon\n    source: " + pack + "\n",
		"/galaxio-pack.yaml":     "apiVersion: galaxio.io/v1\nkind: TemplatePack\nname: soon\nversion: \"1.0.0\"\ntemplates:\n  - name: service\n",
	}
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("access_token") != querySecret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, manifests[r.URL.Path])
	})
	server.Start()
	t.Cleanup(server.Close)

	return registry, pack, host
}

func TestASuccessfulCommandMasksTheTokenOfASource(t *testing.T) {
	registry, pack, host := tokenRegistry(t)
	maskedRegistry := "http://" + host + "/galaxio-registry.yaml?access_token=[FILTERED]"
	maskedPack := "http://" + host + "/galaxio-pack.yaml?access_token=[FILTERED]"
	tests := []struct {
		name  string
		args  []string
		shown string
	}{
		{name: "doctor", args: []string{"doctor", "--registry", registry}, shown: "OK template registry: " + maskedRegistry + "\n"},
		{name: "doctor json", args: []string{"doctor", "--registry", registry, "-o", "json"}, shown: `"registry":"` + maskedRegistry + `"`},
		{name: "configure", args: []string{"template", "configure", "--registry", registry}, shown: "registry: " + maskedRegistry + "\n"},
		{name: "list", args: []string{"template", "list", "--registry", registry}, shown: "Source: " + maskedPack + "\n"},
		{name: "list json", args: []string{"template", "list", "--registry", registry, "-o", "json"}, shown: `"source":"` + maskedPack + `"`},
		{name: "init json", args: []string{"template", "init", "soon/service", "--registry", registry, "-o", "json"}, shown: `"source":"` + maskedPack + `"`},
		{name: "validate", args: []string{"template", "validate", pack}, shown: "Template pack " + maskedPack + " is valid\n"},
		{name: "validate json", args: []string{"template", "validate", pack, "-o", "json"}, shown: `"source":"` + maskedPack + `"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(configEnv, filepath.Join(t.TempDir(), "config.yaml"))

			code, stdout, stderr := runCLI(append(tt.args, "--verbose")...)

			if code != exitOK || !strings.Contains(stdout, tt.shown) {
				t.Errorf("exit %d, stdout %q, stderr %q; want %q", code, stdout, stderr, tt.shown)
			}
			if strings.Contains(stdout+stderr, querySecret) {
				t.Errorf("stdout %q, stderr %q; want no token", stdout, stderr)
			}
		})
	}
}

func TestTemplateConfigureKeepsTheTokenAndShowsItMasked(t *testing.T) {
	registry, _, host := tokenRegistry(t)
	masked := "http://" + host + "/galaxio-registry.yaml?access_token=[FILTERED]"
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv(configEnv, configFile)

	if code, _, stderr := runCLI("template", "configure", "--registry", registry); code != exitOK {
		t.Fatalf("configure: exit %d, stderr %q", code, stderr)
	}
	saved, err := os.ReadFile(configFile)
	if err != nil || !strings.Contains(string(saved), registry) {
		t.Fatalf("saved %q, error %v; want the whole address", saved, err)
	}
	for _, args := range [][]string{{"template", "configure", "--show"}, {"doctor"}} {
		code, stdout, stderr := runCLI(args...)

		if code != exitOK || !strings.Contains(stdout, masked) || strings.Contains(stdout+stderr, querySecret) {
			t.Errorf("%v: exit %d, stdout %q, stderr %q; want %q and no token", args, code, stdout, stderr, masked)
		}
	}
}

func TestNoFailedCommandNamesTheTokenOfASource(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)
	base := server.URL + "/galaxio-registry.yaml"
	sources := map[string]string{
		"not found":        base + "?access_token=" + querySecret,
		"second parameter": base + "?ref=main&token=" + querySecret,
		"fragment":         base + "?token=" + querySecret + "#main",
		"signed link":      base + "?sv=2024&sig=" + querySecret,
		"upper case":       base + "?Token=" + querySecret,
		"quote and slash":  base + `?token=a"` + querySecret + `\b`,
		"space":            base + "?token=a " + querySecret,
		"leading space":    " " + base + "?token=" + querySecret,
		"local prefix":     "local:" + base + "?token=" + querySecret,
		"github":           "github:owner/repo?access_token=" + querySecret,
		"does not parse":   "http://127.0.0.1:x/r.yaml?token=" + querySecret,
		"nothing listens":  "http://127.0.0.1:1/r.yaml?token=" + querySecret + "#main",
	}
	commands := map[string]func(string) []string{
		"doctor":          func(source string) []string { return []string{"doctor", "--registry", source} },
		"list":            func(source string) []string { return []string{"template", "list", "--registry=" + source} },
		"list json":       func(source string) []string { return []string{"template", "list", "--registry", source, "-o", "json"} },
		"init":            func(source string) []string { return []string{"template", "init", "a/b", "--registry", source} },
		"validate":        func(source string) []string { return []string{"template", "validate", source} },
		"unknown command": func(source string) []string { return []string{"template", "lst", "--registry", source} },
		"unknown flag":    func(source string) []string { return []string{"template", "list", "--registry", source, "--nope"} },
		"as an argument":  func(source string) []string { return []string{"doctor", source} },
		"as the command":  func(source string) []string { return []string{source} },
		"as a format":     func(source string) []string { return []string{"doctor", "-o", source} },
		"completion": func(source string) []string {
			return []string{cobra.ShellCompRequestCmd, "template", "list", "--registry", source, "--nope", ""}
		},
		"generate": func(source string) []string {
			return []string{"generate", "swagger", "--from", "openapi.yaml", "--dest", "out", "--init", "--registry", source}
		},
	}

	for name, source := range sources {
		for command, args := range commands {
			t.Run(name+"/"+command, func(t *testing.T) {
				dir := t.TempDir()
				t.Chdir(dir)
				t.Setenv(configEnv, filepath.Join(dir, "config.yaml"))
				writeTestFile(t, dir, "openapi.yaml", minimalSpec)
				debug := filepath.Join(dir, "completion.log")
				t.Setenv("BASH_COMP_DEBUG_FILE", debug)

				line := args(source)
				if line[0] != cobra.ShellCompRequestCmd {
					line = append([]string{"--verbose"}, line...)
				}

				_, stdout, stderr := runCLI(line...)

				written, err := os.ReadFile(debug)
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				if output := stdout + stderr + string(written); strings.Contains(output, querySecret) {
					t.Errorf("output %q; want no token", output)
				}
			})
		}
	}
}

func TestNoStoredOrListedAddressNamesItsToken(t *testing.T) {
	commands := [][]string{
		{"doctor"},
		{"doctor", "-o", "json"},
		{"template", "list"},
		{"template", "list", "-o", "json"},
		{"template", "init", "a/b"},
		{"template", "configure", "--show"},
		{"generate", "swagger", "--from", "openapi.yaml", "--dest", "out", "--init"},
	}
	address := "http://127.0.0.1:1/r.yaml?token=" + querySecret
	configs := map[string]string{
		"configured registry": "template:\n  registry: " + address + "\n",
		"pack source":         "template:\n  registry: registry\n",
	}

	for place, content := range configs {
		t.Run(place, func(t *testing.T) {
			dir := t.TempDir()
			t.Chdir(dir)
			t.Setenv(configEnv, filepath.Join(dir, "config.yaml"))
			writeTestFile(t, dir, "config.yaml", content)
			writeTestFile(t, dir, "openapi.yaml", minimalSpec)
			writeTestFile(t, dir, "registry/galaxio-registry.yaml",
				"apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: a\n    source: "+address+"\n")

			for _, command := range commands {
				_, stdout, stderr := runCLI(append(command, "--verbose")...)
				if output := stdout + stderr; strings.Contains(output, querySecret) {
					t.Errorf("galaxio %q shows the token:\n%s", command, output)
				}
			}
		})
	}
}

func TestATokenOfAnAddressRefusesNoCommandLine(t *testing.T) {
	address := "http://127.0.0.1:1/r.yaml?token=" + querySecret
	tests := []struct {
		name string
		args []string
		says string
	}{
		{name: "as an argument", args: []string{"template", "configure", address}, says: "token=[FILTERED]"},
		{name: "as a flag", args: []string{"doctor", "-o", address}, says: "token=[FILTERED]"},
		{name: "unknown command", args: []string{"template", "lst", address}, says: `unknown command "lst"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, _, stderr := runCLI(tt.args...)

			if code != exitUsage || !strings.Contains(stderr, tt.says) {
				t.Errorf("exit %d, stderr %q; want %q", code, stderr, tt.says)
			}
			if strings.Contains(stderr, "password") || strings.Contains(stderr, querySecret) {
				t.Errorf("stderr %q; want the line repeated without the token", stderr)
			}
		})
	}
}
