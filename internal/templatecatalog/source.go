package templatecatalog

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/galax-io/galaxio-cli/internal/fetch"
)

// source is where the manifests and files of a registry or a pack come from. A
// source string is parsed into one once, by parseSource.
type source interface {
	// manifest reads the registry or pack manifest of the source.
	manifest(ctx context.Context, name string) ([]byte, error)
	// template reads the manifest of the template in dir.
	template(ctx context.Context, dir string) ([]byte, error)
	// open gives the manifest of the template in dir with the files it
	// belongs to.
	open(ctx context.Context, dir string) (openedTemplate, error)
	// at gives the source of the files of the pack version. A source that
	// names its own ref stays as it is.
	at(version string) source
	// describe names the template in dir in messages.
	describe(dir string) string
}

// openedTemplate is the manifest of a template and the directory that holds the
// files of its source. release removes what was made for this use only, the
// directory unpacked among it, which is set for such a use.
type openedTemplate struct {
	manifest []byte
	root     string
	unpacked string
	release  func()
}

// explain keeps a directory that release removes out of an error about the
// files below it.
func (o openedTemplate) explain(name string, err error) error {
	if o.unpacked == "" {
		return err
	}

	return SourceError{Source: name, What: "render template", Err: hiddenDirError{dir: o.unpacked, err: err}}
}

// hiddenDirError writes <archive> for dir, the top of an unpacked archive.
type hiddenDirError struct {
	dir string
	err error
}

func (e hiddenDirError) Error() string {
	return strings.ReplaceAll(e.err.Error(), e.dir, "<archive>")
}

func (e hiddenDirError) Unwrap() error { return e.err }

func (f SourceFetcher) parseSource(raw string) (source, error) {
	lower := strings.ToLower(raw)
	switch {
	case !fetch.IsShown(raw):
		return nil, errors.New("not a valid address: " + fetch.HowToWriteAnAddress)
	case strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://"):
		return urlSource{fetcher: f, url: raw}, nil
	case strings.HasPrefix(raw, "github:"):
		parsed, err := parseGitHubSource(strings.TrimPrefix(raw, "github:"))
		if err != nil {
			return nil, err
		}
		parsed.fetcher = f
		return parsed, nil
	case strings.HasPrefix(raw, "local:"):
		return localSource{prefix: "local:", dir: strings.TrimPrefix(raw, "local:")}, nil
	default:
		return localSource{dir: raw}, nil
	}
}

// localSource is a directory, written with "local:" or as a bare path.
type localSource struct {
	prefix string
	dir    string
}

func (s localSource) manifest(_ context.Context, name string) ([]byte, error) {
	return readLocalManifest(s.dir, name)
}

func (s localSource) template(_ context.Context, dir string) ([]byte, error) {
	return readLocalManifest(filepath.Join(s.dir, strings.Trim(dir, "/")), templateFileName)
}

func (s localSource) open(ctx context.Context, dir string) (openedTemplate, error) {
	payload, err := s.template(ctx, dir)
	if err != nil {
		return openedTemplate{}, SourceError{Source: s.describe(dir), What: "read template manifest", Err: err}
	}

	return openedTemplate{manifest: payload, root: s.dir, release: func() {}}, nil
}

func (s localSource) at(string) source { return s }

func (s localSource) describe(dir string) string {
	return s.prefix + filepath.Join(s.dir, strings.Trim(dir, "/"))
}

// urlSource reads manifests over HTTP. It holds no files to render.
type urlSource struct {
	fetcher SourceFetcher
	url     string
}

func (s urlSource) manifest(ctx context.Context, _ string) ([]byte, error) {
	return s.fetcher.readManifestURL(ctx, s.url)
}

func (s urlSource) template(ctx context.Context, dir string) ([]byte, error) {
	return s.fetcher.readManifestURL(ctx, s.describe(dir))
}

func (s urlSource) open(context.Context, string) (openedTemplate, error) {
	return openedTemplate{}, errors.New("rendering from URL sources is not supported yet")
}

func (s urlSource) at(string) source { return s }

func (s urlSource) describe(dir string) string {
	return strings.TrimRight(s.url, "/") + "/" + strings.Trim(dir, "/") + "/" + templateFileName
}

// githubSource is "github:owner/repo[/sub][#ref]". Without a ref, manifests
// come from main and the files of a pack version from its tag.
type githubSource struct {
	fetcher SourceFetcher
	written string
	owner   string
	repo    string
	sub     string
	ref     string
	tag     string
}

func parseGitHubSource(written string) (githubSource, error) {
	location, ref, _ := strings.Cut(written, "#")
	decoded := unescaped(location)
	named := unescaped(ref)
	segments := strings.FieldsFunc(decoded+"/"+named, func(r rune) bool { return r == '/' || r == '\\' })
	if _, query, _ := strings.Cut(decoded+named, "?"); strings.Contains(query, "=") {
		return githubSource{}, errors.New("github source takes no query string")
	}
	if slices.Contains(segments, ".") || slices.Contains(segments, "..") {
		return githubSource{}, fmt.Errorf(`github source must not contain "." or ".." segments, got %q`, "github:"+written)
	}

	parts := strings.Split(strings.Trim(decoded, "/"), "/")
	if len(parts) < 2 {
		return githubSource{}, fmt.Errorf("github source must be owner/repo, got %q", location)
	}
	if parts[1] == "" {
		return githubSource{}, fmt.Errorf("github source must include repository name, got %q", location)
	}

	return githubSource{
		written: location,
		owner:   parts[0],
		repo:    parts[1],
		sub:     strings.Trim(strings.Join(parts[2:], "/"), "/"),
		ref:     named,
	}, nil
}

// unescaped reads a part of a source written percent-encoded, as GitHub reads
// the address made from it. A "%" that starts no code stands for itself.
func unescaped(part string) string {
	decoded, err := url.PathUnescape(part)
	if err != nil {
		return part
	}

	return decoded
}

func (s githubSource) manifest(ctx context.Context, name string) ([]byte, error) {
	return s.fetcher.readManifestURL(ctx, s.rawURL(name))
}

func (s githubSource) template(ctx context.Context, dir string) ([]byte, error) {
	return s.fetcher.readManifestURL(ctx, s.rawURL(dir, templateFileName))
}

// open reads the manifest of a named ref from the same archive as the files, so
// that the two agree; a pack version has both fixed by its tag.
func (s githubSource) open(ctx context.Context, dir string) (openedTemplate, error) {
	if s.ref != "" {
		return s.openRef(ctx, dir)
	}

	payload, err := s.template(ctx, dir)
	if err != nil {
		return openedTemplate{}, SourceError{Source: s.describe(dir), What: "read template manifest", Err: err}
	}
	root, err := s.cachedTree(ctx)
	if err != nil {
		return openedTemplate{}, err
	}

	return openedTemplate{manifest: payload, root: root, release: func() {}}, nil
}

func (s githubSource) openRef(ctx context.Context, dir string) (openedTemplate, error) {
	parent, err := archivesDir()
	if err != nil {
		return openedTemplate{}, err
	}
	temp, top, err := s.download(ctx, parent)
	if err != nil {
		return openedTemplate{}, err
	}
	release := func() { _ = os.RemoveAll(temp) }

	root := filepath.Join(top, filepath.FromSlash(s.sub))
	payload, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(dir), templateFileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = fmt.Errorf("%s not found in the archive of %s", templateFileName, s.archiveURL())
		} else {
			err = hiddenDirError{dir: top, err: err}
		}
		release()
		return openedTemplate{}, SourceError{Source: s.describe(dir), What: "read template manifest", Err: err}
	}

	return openedTemplate{manifest: payload, root: root, unpacked: top, release: release}, nil
}

func (s githubSource) at(version string) source {
	if s.ref == "" && version != "" {
		s.tag = "v" + strings.TrimPrefix(version, "v")
	}

	return s
}

func (s githubSource) describe(dir string) string {
	named := "github:" + strings.TrimRight(s.written, "/") + "/" + strings.Trim(dir, "/")
	if ref := s.named(); ref != "" {
		named += "#" + ref
	}

	return named
}

// named is the ref of the source, or else the tag it was put at.
func (s githubSource) named() string {
	if s.ref != "" {
		return s.ref
	}

	return s.tag
}

func (s githubSource) rawURL(elements ...string) string {
	ref := s.named()
	if ref == "" {
		ref = "main"
	}

	return (&url.URL{
		Scheme: "https",
		Host:   "raw.githubusercontent.com",
		Path:   "/" + path.Join(append([]string{s.owner, s.repo, ref, s.sub}, elements...)...),
	}).String()
}

// archiveURL leaves a ref of the source for GitHub to resolve: a branch, a tag
// and a commit are all served by their name.
func (s githubSource) archiveURL() string {
	ref := s.ref
	if ref == "" {
		ref = "refs/tags/" + s.tag
	}

	return (&url.URL{
		Scheme: "https",
		Host:   "codeload.github.com",
		Path:   "/" + s.owner + "/" + s.repo + "/zip/" + ref,
	}).String()
}

// cachedTree returns the files of a pack version, downloading them once.
func (s githubSource) cachedTree(ctx context.Context) (string, error) {
	cacheDir, err := templateCacheArchiveDir(s.written + "#" + s.tag)
	if err != nil {
		return "", err
	}
	tree := filepath.Join(cacheDir, filepath.FromSlash(s.sub))
	markerPath := filepath.Join(cacheDir, ".ready")
	if ready, err := cacheReady(cacheDir, markerPath); err == nil && ready {
		return tree, nil
	}

	temp, top, err := s.download(ctx, filepath.Dir(cacheDir))
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(temp) }()

	if err := os.RemoveAll(cacheDir); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := os.Rename(top, cacheDir); err != nil {
		return "", err
	}
	if err := os.WriteFile(markerPath, []byte("ok\n"), 0o644); err != nil {
		_ = os.RemoveAll(cacheDir)
		return "", err
	}

	return tree, nil
}

// download unpacks the archive of the source into a new directory under parent.
// It returns that directory, which the caller removes, and the one directory
// the archive holds.
func (s githubSource) download(ctx context.Context, parent string) (string, string, error) {
	payload, err := fetch.Get(ctx, s.fetcher.HTTPClient, fetch.Request{URL: s.archiveURL(), Timeout: fetch.ArchiveTimeout})
	if err != nil {
		return "", "", err
	}
	reader, err := zip.NewReader(bytes.NewReader(payload), int64(len(payload)))
	if err != nil {
		return "", "", SourceError{Source: s.archiveURL(), What: "unpack archive", Err: err}
	}

	temp, err := os.MkdirTemp(parent, "template-extract-*")
	if err != nil {
		return "", "", err
	}
	top, err := s.unpack(reader, temp)
	if err != nil {
		_ = os.RemoveAll(temp)
		return "", "", SourceError{Source: s.archiveURL(), What: "unpack archive", Err: hiddenDirError{dir: temp, err: err}}
	}

	return temp, top, nil
}

func (s githubSource) unpack(reader *zip.Reader, destination string) (string, error) {
	if err := extractZip(reader, destination); err != nil {
		return "", err
	}
	entries, err := os.ReadDir(destination)
	if err != nil {
		return "", err
	}
	if len(entries) != 1 || !entries[0].IsDir() {
		return "", fmt.Errorf("unexpected GitHub archive layout for %q", s.written)
	}

	return filepath.Join(destination, entries[0].Name()), nil
}

// readManifestURL reads a manifest within its time limit.
func (f SourceFetcher) readManifestURL(ctx context.Context, address string) ([]byte, error) {
	return fetch.Get(ctx, f.HTTPClient, fetch.Request{URL: address, Timeout: fetch.ManifestTimeout})
}

func readLocalManifest(root string, manifest string) ([]byte, error) {
	if root == "" {
		return nil, errors.New("local source path is required")
	}

	file := filepath.Join(root, manifest)
	payload, err := os.ReadFile(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%s not found; check the source path and expected manifest name", file)
		}
		return nil, err
	}

	return payload, nil
}

func sourceOrDefault(raw string) string {
	if raw == "" {
		return DefaultRegistrySource
	}
	return raw
}
