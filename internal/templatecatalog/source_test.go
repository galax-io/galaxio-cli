package templatecatalog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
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
