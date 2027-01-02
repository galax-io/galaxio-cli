package templatecatalog

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	sourcePack     = "apiVersion: galaxio.io/v1\nkind: TemplatePack\nname: p\nversion: %s\ntemplates:\n  - name: t\n    path: tpl\n"
	sourceTemplate = "apiVersion: galaxio.io/v1\nkind: Template\nname: t\nengine: go-template\ninputs:\n  Name:\n    default: app\nfiles:\n  - from: files\n    to: .\n"
)

// servingClient answers every request with the manifest its file name asks
// for, or with archive, and records the requested addresses.
func servingClient(version string, archive []byte, requests *[]string) *http.Client {
	return &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		*requests = append(*requests, req.URL.String())
		body := archive
		switch {
		case strings.HasSuffix(req.URL.Path, packFileName):
			body = []byte(strings.Replace(sourcePack, "%s", version, 1))
		case strings.HasSuffix(req.URL.Path, templateFileName):
			body = []byte(sourceTemplate)
		}

		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(bytes.NewReader(body)), Request: req}, nil
	})}
}

func TestLocalAndURLSourcesReadTheSameFilesAndAddresses(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, packFileName, strings.Replace(sourcePack, "%s", "1.0.0", 1))
	writeFile(t, root, "tpl/"+templateFileName, sourceTemplate)

	for name, source := range map[string]string{"local": "local:" + root, "path": root} {
		t.Run(name, func(t *testing.T) {
			if err := (SourceFetcher{}).ValidateSource(context.Background(), source); err != nil {
				t.Fatalf("ValidateSource(%q) error = %v", source, err)
			}
		})
	}

	t.Run("url", func(t *testing.T) {
		var requests []string
		fetcher := SourceFetcher{HTTPClient: servingClient("1.0.0", nil, &requests)}

		if err := fetcher.ValidateSource(context.Background(), "https://example.com/packs/galaxio-pack.yaml"); err != nil {
			t.Fatalf("ValidateSource() error = %v", err)
		}
		want := []string{
			"https://example.com/packs/galaxio-pack.yaml",
			"https://example.com/packs/galaxio-pack.yaml/tpl/" + templateFileName,
		}
		if !slices.Equal(requests, want) {
			t.Errorf("requests = %q, want %q", requests, want)
		}
	})
}

func TestRenderCachesAPackVersionUnderTheSameDirectoryAsBefore(t *testing.T) {
	tests := []struct {
		name    string
		source  string
		version string
		cached  string
	}{
		{name: "plain", source: "github:o/r", version: "1.0.0", cached: "o/r#v1.0.0"},
		{name: "version with v", source: "github:o/r", version: "v1.0.0", cached: "o/r#v1.0.0"},
		{name: "trailing slash", source: "github:o/r/", version: "1.0.0", cached: "o/r/#v1.0.0"},
		{name: "percent-encoded", source: "github:o/%72", version: "1.0.0", cached: "o/%72#v1.0.0"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cache, registry := t.TempDir(), t.TempDir()
			t.Setenv(cacheEnv, cache)
			writeFile(t, registry, registryFileName, "apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: p\n    source: "+test.source+"\n")
			var requests []string
			fetcher := SourceFetcher{HTTPClient: servingClient(test.version, zipSource(t, "r-1.0.0/tpl/files/a.txt"), &requests)}

			if _, err := fetcher.Render(context.Background(), RenderOptions{RegistrySource: registry, TemplateName: "p/t", Destination: t.TempDir()}); err != nil {
				t.Fatalf("Render() error = %v", err)
			}

			sum := sha256.Sum256([]byte(test.cached))
			if _, err := os.Stat(filepath.Join(cache, "templates", "sources", hex.EncodeToString(sum[:]), ".ready")); err != nil {
				t.Errorf("cache of %q: %v", test.cached, err)
			}
		})
	}
}

func TestLoadPackEscapesTheRefAndTheSubdirectory(t *testing.T) {
	var requests []string
	fetcher := SourceFetcher{HTTPClient: servingClient("1.0.0", nil, &requests)}

	if _, err := fetcher.LoadPack(context.Background(), "github:o/r/a b#x?y"); err != nil {
		t.Fatalf("LoadPack() error = %v", err)
	}

	want := []string{"https://raw.githubusercontent.com/o/r/x%3Fy/a%20b/" + packFileName}
	if !slices.Equal(requests, want) {
		t.Errorf("requests = %q, want %q", requests, want)
	}
}

func TestLoadPackRefusesDotSegmentsOnly(t *testing.T) {
	tests := []struct {
		source  string
		refused bool
	}{
		{source: "github:o/r/..", refused: true},
		{source: "github:o/r/./x", refused: true},
		{source: "github:o/..", refused: true},
		{source: "github:./r", refused: true},
		{source: `github:o/r/a\..\b`, refused: true},
		{source: "github:o/r/..data"},
		{source: "github:o/r/v1..2"},
		{source: "github:o/.github"},
		{source: "github:o/r#../../x/y/main", refused: true},
		{source: "github:o/r#main/..", refused: true},
		{source: "github:o/r#./main", refused: true},
		{source: "github:o/r#%2E%2E/x", refused: true},
		{source: `github:o/r#a\..\b`, refused: true},
		{source: "github:o/r#release/1.0"},
	}

	for _, test := range tests {
		t.Run(test.source, func(t *testing.T) {
			var requests []string
			fetcher := SourceFetcher{HTTPClient: servingClient("1.0.0", nil, &requests)}

			_, err := fetcher.LoadPack(context.Background(), test.source)

			if !test.refused {
				if err != nil || len(requests) != 1 {
					t.Fatalf("LoadPack() error = %v after %q", err, requests)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), `"." or ".." segments`) || len(requests) != 0 {
				t.Fatalf("LoadPack() error = %v after %q", err, requests)
			}
		})
	}
}

func TestRenderWithAnEmptyRefTakesTheTagOfThePackVersion(t *testing.T) {
	t.Setenv(cacheEnv, t.TempDir())
	registry := t.TempDir()
	writeFile(t, registry, registryFileName, "apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: p\n    source: github:o/r#\n")
	var requests []string
	fetcher := SourceFetcher{HTTPClient: servingClient("1.0.0", zipSource(t, "r-1.0.0/tpl/files/a.txt"), &requests)}

	_, err := fetcher.Render(context.Background(), RenderOptions{RegistrySource: registry, TemplateName: "p/t", Destination: t.TempDir()})

	if err != nil {
		t.Fatalf("Render() error = %v after %q", err, requests)
	}
	if want := "https://codeload.github.com/o/r/zip/refs/tags/v1.0.0"; !slices.Contains(requests, want) {
		t.Errorf("requests = %q, want %q among them", requests, want)
	}
}

// zipOf is an archive of the named files with their contents.
func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()

	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, content := range files {
		file, err := writer.Create(name)
		if err != nil {
			t.Fatalf("create zip entry: %v", err)
		}
		if _, err := file.Write([]byte(content)); err != nil {
			t.Fatalf("write zip entry: %v", err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}

	return buffer.Bytes()
}

func TestRenderEscapesTheRefInTheArchiveAddress(t *testing.T) {
	t.Setenv(cacheEnv, t.TempDir())
	registry := t.TempDir()
	writeFile(t, registry, registryFileName, "apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: p\n    source: 'github:o/r#fix#12'\n")
	var requests []string
	archive := zipOf(t, map[string]string{"r-fix-12/tpl/" + templateFileName: sourceTemplate, "r-fix-12/tpl/files/a.txt": "a"})
	fetcher := SourceFetcher{HTTPClient: servingClient("1.0.0", archive, &requests)}

	if _, err := fetcher.Render(context.Background(), RenderOptions{RegistrySource: registry, TemplateName: "p/t", Destination: t.TempDir()}); err != nil {
		t.Fatalf("Render() error = %v after %q", err, requests)
	}

	if want := "https://codeload.github.com/o/r/zip/fix%2312"; !slices.Contains(requests, want) {
		t.Errorf("requests = %q, want %q among them", requests, want)
	}
}

func TestRenderOfARefLeavesNothingBehindAFailure(t *testing.T) {
	tests := []struct {
		name    string
		archive []byte
		want    string
	}{
		{name: "not an archive", archive: []byte("not a zip"), want: `unpack archive "https://codeload.github.com/o/r/zip/dev": zip: not a valid zip file`},
		{
			name:    "no template manifest",
			archive: zipSource(t, "r-dev/tpl/files/a.txt"),
			want:    `read template manifest "github:o/r/tpl#dev": ` + templateFileName + " not found in the archive of https://codeload.github.com/o/r/zip/dev",
		},
		{
			name:    "two top directories",
			archive: zipOf(t, map[string]string{"a/x.txt": "a", "b/x.txt": "b"}),
			want:    "unexpected GitHub archive layout",
		},
		{
			name:    "entries that cannot be unpacked",
			archive: zipOf(t, map[string]string{"r-dev/tpl": "x", "r-dev/tpl/a.txt": "a"}),
			want:    `unpack archive "https://codeload.github.com/o/r/zip/dev": `,
		},
		{
			name:    "invalid template manifest",
			archive: zipOf(t, map[string]string{"r-dev/tpl/" + templateFileName: "kind: Wrong\n"}),
			want:    `"github:o/r/tpl#dev"`,
		},
		{
			name:    "files missing from the archive",
			archive: zipOf(t, map[string]string{"r-dev/tpl/" + templateFileName: sourceTemplate}),
			want:    `render template "github:o/r/tpl#dev": lstat <archive>/tpl/files`,
		},
		{
			name:    "template path is a file",
			archive: zipOf(t, map[string]string{"r-dev/tpl": "x"}),
			want:    "<archive>/tpl/" + templateFileName,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cache, registry := t.TempDir(), t.TempDir()
			t.Setenv(cacheEnv, cache)
			writeFile(t, registry, registryFileName, "apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: p\n    source: github:o/r#dev\n")
			var requests []string
			fetcher := SourceFetcher{HTTPClient: servingClient("1.0.0", test.archive, &requests)}

			_, err := fetcher.Render(context.Background(), RenderOptions{RegistrySource: registry, TemplateName: "p/t", Destination: t.TempDir()})

			if err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), cache) {
				t.Fatalf("Render() error = %v after %q, want %q in it", err, requests, test.want)
			}
			entries, err := os.ReadDir(filepath.Join(cache, "templates", "sources"))
			if err != nil && !os.IsNotExist(err) {
				t.Fatalf("read cache: %v", err)
			}
			if len(entries) != 0 {
				t.Errorf("cache holds %d entries after a failed ref, want none", len(entries))
			}
		})
	}
}

func TestRenderDoesNotReadTheRegistryForAFoundTemplate(t *testing.T) {
	pack := t.TempDir()
	writeFile(t, pack, packFileName, strings.Replace(sourcePack, "%s", "1.0.0", 1))
	writeFile(t, pack, "tpl/"+templateFileName, sourceTemplate)
	writeFile(t, pack, "tpl/files/from.txt", "from the pack")
	registry := t.TempDir()
	writeFile(t, registry, registryFileName, "apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: p\n    source: 'local:"+pack+"'\n")

	found, err := (SourceFetcher{}).FindTemplate(context.Background(), registry, "p/t")
	if err != nil {
		t.Fatalf("FindTemplate() error = %v", err)
	}
	for _, name := range []string{filepath.Join(registry, registryFileName), filepath.Join(pack, packFileName)} {
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	destination := t.TempDir()

	result, err := (SourceFetcher{}).Render(context.Background(), RenderOptions{
		RegistrySource: registry,
		TemplateName:   "p/t",
		Template:       &found,
		Destination:    destination,
	})

	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}
	if result.Template != "p/t" || result.PackVersion != "1.0.0" || result.Files != 1 {
		t.Errorf("Render() = %+v", result)
	}
}

func TestLoadPackTakesAPercentEncodedSourceAsEncoded(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{source: "github:o/r#chore%2Fformatters", want: "https://raw.githubusercontent.com/o/r/chore/formatters/"},
		{source: "github:o/r#%6dain", want: "https://raw.githubusercontent.com/o/r/main/"},
		{source: "github:o/r/a%20b#fix%2312", want: "https://raw.githubusercontent.com/o/r/fix%2312/a%20b/"},
		{source: "github:o/r/100%#dev", want: "https://raw.githubusercontent.com/o/r/dev/100%25/"},
		{source: "github:o/r/a%2520b#a%2520b", want: "https://raw.githubusercontent.com/o/r/a%2520b/a%2520b/"},
		{source: "github:o/r#c++", want: "https://raw.githubusercontent.com/o/r/c++/"},
		{source: "github:o/r/%2e%2e"},
	}

	for _, test := range tests {
		t.Run(test.source, func(t *testing.T) {
			var requests []string
			fetcher := SourceFetcher{HTTPClient: servingClient("1.0.0", nil, &requests)}

			_, err := fetcher.LoadPack(context.Background(), test.source)

			if test.want == "" {
				if err == nil || !strings.Contains(err.Error(), `"." or ".." segments`) || len(requests) != 0 {
					t.Errorf("LoadPack() error = %v after %q", err, requests)
				}
				return
			}
			if want := []string{test.want + packFileName}; err != nil || !slices.Equal(requests, want) {
				t.Errorf("LoadPack() error = %v after %q, want %q", err, requests, want)
			}
		})
	}
}

func TestSourcesThatCannotBeRenderedSayWhy(t *testing.T) {
	tests := []struct {
		name string
		pack string
		want string
	}{
		{name: "url", pack: "https://example.com/galaxio-pack.yaml", want: "rendering from URL sources is not supported yet"},
		{name: "local template without a manifest", pack: "local:PACK", want: "read template manifest"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pack, registry := t.TempDir(), t.TempDir()
			writeFile(t, pack, packFileName, strings.Replace(sourcePack, "%s", "1.0.0", 1))
			writeFile(t, registry, registryFileName, "apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: p\n    source: '"+strings.Replace(test.pack, "PACK", pack, 1)+"'\n")
			var requests []string
			fetcher := SourceFetcher{HTTPClient: servingClient("1.0.0", nil, &requests)}

			_, err := fetcher.Render(context.Background(), RenderOptions{RegistrySource: registry, TemplateName: "p/t", Destination: t.TempDir()})

			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("Render() error = %v, want %q in it", err, test.want)
			}
		})
	}
}

func TestLoadPackNamesWhatASourceLacks(t *testing.T) {
	for source, want := range map[string]string{
		"github:o/":   "github source must be owner/repo",
		"github:o//":  "github source must be owner/repo",
		"github:o//x": "github source must include repository name",
		"local:":      "local source path is required",
	} {
		t.Run(source, func(t *testing.T) {
			var requests []string
			fetcher := SourceFetcher{HTTPClient: servingClient("1.0.0", nil, &requests)}

			_, err := fetcher.LoadPack(context.Background(), source)

			if err == nil || !strings.Contains(err.Error(), want) || len(requests) != 0 {
				t.Errorf("LoadPack(%q) error = %v after %q, want %q", source, err, requests, want)
			}
		})
	}
}

func TestSourceErrorsNeverNameTheCredentialsOfAnAddress(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "not found", status: http.StatusNotFound},
		{name: "not a manifest", status: http.StatusOK, body: "kind: ["},
		{name: "not a registry", status: http.StatusOK, body: "kind: Other"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fetcher := SourceFetcher{HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tt.status, Status: http.StatusText(tt.status), Body: io.NopCloser(strings.NewReader(tt.body)), Request: req}, nil
			})}}

			_, err := fetcher.LoadRegistry(context.Background(), "https://t0ken:s3cret@example.com/galaxio-registry.yaml")

			if err == nil || !strings.Contains(err.Error(), "example.com/galaxio-registry.yaml") {
				t.Fatalf("LoadRegistry() error = %v, want the address in it", err)
			}
			if strings.Contains(err.Error(), "t0ken") || strings.Contains(err.Error(), "s3cret") {
				t.Errorf("LoadRegistry() error names the credentials: %v", err)
			}
		})
	}
}

func TestExtractZipDropsTheSpecialBitsOfAnEntry(t *testing.T) {
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	header := &zip.FileHeader{Name: "run.sh"}
	header.SetMode(0o755 | os.ModeSetuid | os.ModeSetgid | os.ModeSticky)
	if _, err := writer.CreateHeader(header); err != nil {
		t.Fatalf("create zip entry: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	reader, err := zip.NewReader(bytes.NewReader(buffer.Bytes()), int64(buffer.Len()))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	destination := t.TempDir()

	if err := extractZip(reader, destination); err != nil {
		t.Fatalf("extractZip() error = %v", err)
	}

	info, err := os.Stat(filepath.Join(destination, "run.sh"))
	if err != nil {
		t.Fatalf("stat extracted file: %v", err)
	}
	if special := info.Mode() & (os.ModeSetuid | os.ModeSetgid | os.ModeSticky); special != 0 || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("mode = %v, want an executable file without special bits", info.Mode())
	}
}

func TestLoadRegistryRefusesAGitHubSourceWithAQueryWithoutSendingIt(t *testing.T) {
	t.Parallel()
	sources := map[string]string{
		"after the repository": "github:owner/repo?access_token=s3c",
		"after the ref":        "github:owner/repo#main?access_token=s3c",
	}

	for name, source := range sources {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fetcher := SourceFetcher{HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				t.Errorf("sent %s; want no request", r.URL)
				return nil, errors.New("no request expected")
			})}}

			_, err := fetcher.LoadRegistry(t.Context(), source)

			if err == nil || !strings.Contains(err.Error(), "takes no query string") || strings.Contains(err.Error(), "s3c") {
				t.Errorf("error %v; want the source refused without its secret", err)
			}
		})
	}
}

func TestLoadRegistryRefusesAnAddressWithAPasswordInsteadOfReadingItAsAPath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		source string
	}{
		{name: "upper case scheme", source: "HTTP://ci:s3c/ret@host"},
		{name: "leading space", source: " http://ci:s3c/ret@host/p"},
		{name: "local prefix", source: "local:http://ci:s3c/ret@host/p"},
		{name: "space before the separator", source: "http ://ci:s3c/ret@host/p"},
		{name: "tab before the separator", source: "https\t://ci:s3c/ret@host/p"},
		{name: "one letter user", source: "HTTPS://c:s3c/ret@host/p"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := SourceFetcher{}.LoadRegistry(context.Background(), tt.source)

			if err == nil || !strings.Contains(err.Error(), "not a valid address") {
				t.Fatalf("LoadRegistry() error = %v, want the address refused", err)
			}
			if strings.Contains(err.Error(), "s3c") || strings.Contains(err.Error(), "ret") {
				t.Errorf("LoadRegistry() error names the password: %v", err)
			}
		})
	}
}

func TestParseSourceRefusesAPasswordBehindAGitHubPrefix(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		"github:http://ci:s3cret@host/owner/repo",
		"github:https://ci:s3c ret@host/owner/repo",
		"github:http://s3ctoken@host/owner/repo#main",
		"github:owner/repo/http://a/b#http://ci:s3c%41ret@host",
		"github:owner/repo/http%3A%2F%2Fci:s3cret@host",
		"local:/x/http://a/b/http://ci:s3cret@host",
	} {
		_, err := (SourceFetcher{}).parseSource(raw)

		if err == nil || strings.Contains(err.Error(), "s3c") {
			t.Errorf("parseSource(%q) error = %v; want a refusal without the password", raw, err)
		}
	}
}

func TestASourceThatIsNotRepeatedIsNotRequested(t *testing.T) {
	t.Parallel()
	for _, source := range []string{"github:s3cToken@owner/repo", "http://ci:s3c@host/repo@main", "git@s3c:org/repo"} {
		t.Run(source, func(t *testing.T) {
			t.Parallel()
			requests := 0
			fetcher := SourceFetcher{HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				requests++
				return nil, errors.New("no request is expected")
			})}}

			_, err := fetcher.LoadRegistry(context.Background(), source)

			if requests != 0 || err == nil || !strings.Contains(err.Error(), "(not shown)") || strings.Contains(err.Error(), "s3c") {
				t.Errorf("%d requests, error %v; want the source refused unrepeated", requests, err)
			}
		})
	}
}

func TestAnAddressWithAnUpperCaseSchemeIsReadOverHTTP(t *testing.T) {
	t.Parallel()
	var requested string
	fetcher := SourceFetcher{HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		requested = req.URL.Host
		return nil, errors.New("connection refused")
	})}}

	_, err := fetcher.LoadRegistry(context.Background(), "HTTP://ci:s3cret@host/galaxio-registry.yaml")

	if requested != "host" || err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("requested %q, error %v; want a request and no password", requested, err)
	}
}
