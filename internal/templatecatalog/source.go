package templatecatalog

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func (f SourceFetcher) readManifest(ctx context.Context, source string, manifest string) ([]byte, error) {
	switch {
	case strings.HasPrefix(source, "github:"):
		return f.readURL(ctx, githubRawURL(strings.TrimPrefix(source, "github:"), manifest))
	case strings.HasPrefix(source, "local:"):
		return readLocalManifest(strings.TrimPrefix(source, "local:"), manifest)
	case strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://"):
		return f.readURL(ctx, source)
	default:
		return readLocalManifest(source, manifest)
	}
}

func (f SourceFetcher) readURL(ctx context.Context, url string) ([]byte, error) {
	client := f.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "galaxio-cli")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("GET %s returned %s", url, resp.Status)
	}

	return io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
}

func (f SourceFetcher) materializeSource(ctx context.Context, source string) (string, func(), error) {
	switch {
	case strings.HasPrefix(source, "local:"):
		return strings.TrimPrefix(source, "local:"), func() {}, nil
	case strings.HasPrefix(source, "github:"):
		return f.materializeGitHubSource(ctx, strings.TrimPrefix(source, "github:"))
	case strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://"):
		return "", nil, fmt.Errorf("rendering from URL sources is not supported yet")
	default:
		return source, func() {}, nil
	}
}

func (f SourceFetcher) materializeGitHubSource(ctx context.Context, repo string) (string, func(), error) {
	ref, err := parseGitHubSource(repo, "main")
	if err != nil {
		return "", nil, err
	}
	cacheDir, err := templateCacheArchiveDir(repo)
	if err != nil {
		return "", nil, err
	}
	markerPath := filepath.Join(cacheDir, ".ready")
	if ready, err := cacheReady(cacheDir, markerPath); err == nil && ready {
		return filepath.Join(cacheDir, filepath.FromSlash(ref.Subpath)), func() {}, nil
	}

	payload, err := f.readURL(ctx, ref.archiveURL())
	if err != nil {
		return "", nil, err
	}

	reader, err := zip.NewReader(bytes.NewReader(payload), int64(len(payload)))
	if err != nil {
		return "", nil, err
	}

	tempDir, err := os.MkdirTemp(filepath.Dir(cacheDir), "template-extract-*")
	if err != nil {
		return "", nil, err
	}
	cleanupTemp := func() {
		_ = os.RemoveAll(tempDir)
	}
	if err := extractZip(reader, tempDir); err != nil {
		cleanupTemp()
		return "", nil, err
	}

	entries, err := os.ReadDir(tempDir)
	if err != nil {
		cleanupTemp()
		return "", nil, err
	}
	if len(entries) != 1 || !entries[0].IsDir() {
		cleanupTemp()
		return "", nil, fmt.Errorf("unexpected GitHub archive layout for %q", repo)
	}

	if err := os.RemoveAll(cacheDir); err != nil && !errors.Is(err, os.ErrNotExist) {
		cleanupTemp()
		return "", nil, err
	}
	if err := os.Rename(filepath.Join(tempDir, entries[0].Name()), cacheDir); err != nil {
		cleanupTemp()
		return "", nil, err
	}
	if err := os.WriteFile(markerPath, []byte("ok\n"), 0o644); err != nil {
		_ = os.RemoveAll(cacheDir)
		return "", nil, err
	}
	cleanupTemp()

	return filepath.Join(cacheDir, filepath.FromSlash(ref.Subpath)), func() {}, nil
}

func readLocalManifest(root string, manifest string) ([]byte, error) {
	if root == "" {
		return nil, errors.New("local source path is required")
	}

	path := filepath.Join(root, manifest)
	payload, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%s not found; check the source path and expected manifest name", path)
		}
		return nil, err
	}

	return payload, nil
}

func githubRawURL(repo string, manifest string) string {
	ref, err := parseGitHubSource(repo, "main")
	if err != nil {
		return "https://raw.githubusercontent.com/" + strings.Trim(repo, "/") + "/main/" + manifest
	}

	path := ""
	if ref.Subpath != "" {
		path = strings.Trim(ref.Subpath, "/") + "/"
	}

	return fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s/%s%s", ref.Owner, ref.Repo, ref.Ref, path, manifest)
}

type githubSource struct {
	Owner   string
	Repo    string
	Ref     string
	Subpath string
}

func parseGitHubSource(repo string, fallbackRef string) (githubSource, error) {
	repo, ref, hasRef := strings.Cut(repo, "#")
	if !hasRef || ref == "" {
		ref = fallbackRef
	}

	parts := strings.Split(strings.Trim(repo, "/"), "/")
	if len(parts) < 2 {
		return githubSource{}, fmt.Errorf("github source must be owner/repo, got %q", repo)
	}
	if parts[1] == "" {
		return githubSource{}, fmt.Errorf("github source must include repository name, got %q", repo)
	}

	subpath := ""
	if len(parts) > 2 {
		subpath = strings.Join(parts[2:], "/")
	}
	return githubSource{
		Owner:   parts[0],
		Repo:    parts[1],
		Ref:     ref,
		Subpath: subpath,
	}, nil
}

func (s githubSource) archiveURL() string {
	refPath := s.Ref
	if s.Ref == "main" || s.Ref == "master" {
		refPath = "refs/heads/" + s.Ref
	} else if strings.HasPrefix(s.Ref, "v") {
		refPath = "refs/tags/" + s.Ref
	}
	return fmt.Sprintf("https://codeload.github.com/%s/%s/zip/%s", s.Owner, s.Repo, refPath)
}

func (r TemplateRef) renderSource() string {
	if !strings.HasPrefix(r.Source, "github:") {
		return r.Source
	}
	if r.PackVersion == "" {
		return r.Source
	}
	return r.Source + "#v" + strings.TrimPrefix(r.PackVersion, "v")
}

func joinSource(source string, child string) string {
	child = strings.Trim(child, "/")
	switch {
	case strings.HasPrefix(source, "github:"):
		return strings.TrimRight(source, "/") + "/" + child
	case strings.HasPrefix(source, "local:"):
		return "local:" + filepath.Join(strings.TrimPrefix(source, "local:"), child)
	case strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://"):
		return strings.TrimRight(source, "/") + "/" + child + "/" + templateFileName
	default:
		return filepath.Join(source, child)
	}
}

func sourceOrDefault(source string) string {
	if source == "" {
		return DefaultRegistrySource
	}
	return source
}
