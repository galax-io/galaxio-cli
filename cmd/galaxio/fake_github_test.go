package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

const (
	rawHost  = "raw.githubusercontent.com"
	codeHost = "codeload.github.com"
)

// fakeGitHub answers as raw.githubusercontent.com and codeload.github.com do
// for the repositories written to it and records every request. A repository is
// keyed by "owner/repo@ref". Files in archived replace those of the same key in
// the archive only, as when raw still serves what a branch held before.
type fakeGitHub struct {
	mu       sync.Mutex
	repos    map[string]map[string]string
	archived map[string]map[string]string
	requests []string
}

// useFakeGitHub makes every request of the test go to a new fake, with an empty
// configuration and cache.
func useFakeGitHub(t *testing.T) *fakeGitHub {
	t.Helper()

	isolateCLI(t)
	github := &fakeGitHub{repos: map[string]map[string]string{}, archived: map[string]map[string]string{}}
	http.DefaultTransport = github

	return github
}

// pack writes into the directory dir of repo at ref a pack "p" 1.0.0 whose one
// template "t" renders from.txt holding marker.
func (g *fakeGitHub) pack(repo string, ref string, dir string, marker string) {
	g.write(repo, ref, dir+"galaxio-pack.yaml", "apiVersion: galaxio.io/v1\nkind: TemplatePack\nname: p\nversion: 1.0.0\ntemplates:\n  - name: t\n    path: tpl\n")
	g.write(repo, ref, dir+"tpl/galaxio-template.yaml", templateManifest("files"))
	g.write(repo, ref, dir+"tpl/files/from.txt", marker)
}

func templateManifest(from string) string {
	return "apiVersion: galaxio.io/v1\nkind: Template\nname: t\nengine: go-template\ninputs:\n  Name:\n    default: app\nfiles:\n  - from: " + from + "\n    to: .\n"
}

func (g *fakeGitHub) write(repo string, ref string, name string, content string) {
	g.mu.Lock()
	defer g.mu.Unlock()

	key := repo + "@" + ref
	if g.repos[key] == nil {
		g.repos[key] = map[string]string{}
	}
	g.repos[key][name] = content
}

// requested returns how many requests went to target, "host/path".
func (g *fakeGitHub) requested(target string) int {
	g.mu.Lock()
	defer g.mu.Unlock()

	count := 0
	for _, request := range g.requests {
		if request == target {
			count++
		}
	}

	return count
}

func (g *fakeGitHub) log() []string {
	g.mu.Lock()
	defer g.mu.Unlock()

	return slices.Clone(g.requests)
}

func (g *fakeGitHub) RoundTrip(req *http.Request) (*http.Response, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.requests = append(g.requests, req.URL.Host+req.URL.Path)
	switch req.URL.Host {
	case rawHost:
		for key, files := range g.repos {
			repo, ref, _ := strings.Cut(key, "@")
			name, found := strings.CutPrefix(req.URL.Path, "/"+repo+"/"+ref+"/")
			if content, ok := files[name]; found && ok {
				return respond(req, http.StatusOK, []byte(content)), nil
			}
		}
	case codeHost:
		repo, ref, _ := strings.Cut(strings.TrimPrefix(req.URL.Path, "/"), "/zip/")
		ref = strings.TrimPrefix(strings.TrimPrefix(ref, "refs/tags/"), "refs/heads/")
		if files, ok := g.repos[repo+"@"+ref]; ok {
			payload, err := zipFiles(filepath.Base(repo)+"-"+strings.ReplaceAll(ref, "/", "-"), files, g.archived[repo+"@"+ref])
			if err != nil {
				return nil, err
			}
			return respond(req, http.StatusOK, payload), nil
		}
	}

	return respond(req, http.StatusNotFound, nil), nil
}

func respond(req *http.Request, status int, body []byte) *http.Response {
	return &http.Response{
		StatusCode:    status,
		Status:        fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header:        http.Header{},
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
		Request:       req,
	}
}

func zipFiles(top string, files map[string]string, replaced map[string]string) ([]byte, error) {
	merged := map[string]string{}
	for name, content := range files {
		merged[name] = content
	}
	for name, content := range replaced {
		merged[name] = content
	}

	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, content := range merged {
		file, err := writer.Create(top + "/" + name)
		if err != nil {
			return nil, err
		}
		if _, err := file.Write([]byte(content)); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}

	return buffer.Bytes(), nil
}

// registryOf writes a local registry whose packs have the given sources, named
// p, p2, p3 and so on, and returns its directory.
func registryOf(t *testing.T, sources ...string) string {
	t.Helper()

	manifest := "apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n"
	for i, source := range sources {
		name := "p"
		if i > 0 {
			name = fmt.Sprintf("p%d", i+1)
		}
		manifest += "  - name: " + name + "\n    source: '" + source + "'\n"
	}
	root := t.TempDir()
	writeTestFile(t, root, "galaxio-registry.yaml", manifest)

	return root
}

// initTemplate runs template init of p/t and returns the exit code, stderr and
// the content of from.txt of the destination, empty when it was not written.
func initTemplate(t *testing.T, registry string) (int, string, string) {
	t.Helper()

	destination := t.TempDir()
	code, _, stderr := runCLI("template", "init", "p/t", "--registry", registry, "-d", destination)
	payload, err := os.ReadFile(filepath.Join(destination, "from.txt"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("read rendered file: %v", err)
	}

	return code, stderr, string(payload)
}
