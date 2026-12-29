package templatecatalog

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/template"
)

func templateData(manifest Template, overrides map[string]string) map[string]any {
	data := make(map[string]any, len(manifest.Inputs))
	for name, input := range manifest.Inputs {
		data[name] = input.Default
	}
	for name, value := range overrides {
		data[name] = value
	}
	return data
}

// renderedFile is one file of a rendered template that is not written yet.
type renderedFile struct {
	path string
	body []byte
	mode os.FileMode
}

func renderTemplateFiles(templateRoot string, destination string, manifest Template, data map[string]any) ([]renderedFile, error) {
	var rendered []renderedFile
	for _, mapping := range manifest.Files {
		ok, err := shouldRenderMapping(mapping, data)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		sourceRoot := filepath.Join(templateRoot, filepath.FromSlash(mapping.From))
		if !within(templateRoot, sourceRoot) {
			return nil, fmt.Errorf("files[].from escapes template directory: %s", mapping.From)
		}
		renderedTo, err := renderString("mapping to", mapping.To, data)
		if err != nil {
			return nil, err
		}
		targetRoot := filepath.Join(destination, filepath.FromSlash(renderedTo))
		if !within(destination, targetRoot) {
			return nil, fmt.Errorf("files[].to escapes destination: %s", renderedTo)
		}
		files, err := renderTree(templateRoot, sourceRoot, targetRoot, data)
		if err != nil {
			return nil, err
		}
		rendered = append(rendered, files...)
	}
	return rendered, nil
}

func renderTree(templateRoot string, sourceRoot string, targetRoot string, data map[string]any) ([]renderedFile, error) {
	var rendered []renderedFile
	err := filepath.WalkDir(sourceRoot, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := checkLinks(templateRoot, path); err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}

		relative, err := filepath.Rel(sourceRoot, path)
		if err != nil {
			return err
		}
		targetRelative, err := renderString("path", filepath.ToSlash(relative), data)
		if err != nil {
			return err
		}
		target, err := safeJoin(targetRoot, filepath.FromSlash(targetRelative))
		if err != nil {
			return err
		}

		payload, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		body, err := renderString(relative, string(payload), data)
		if err != nil {
			return err
		}
		rendered = append(rendered, renderedFile{path: target, body: []byte(body), mode: info.Mode().Perm()})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rendered, nil
}

// checkLinks refuses path, a file or directory of the template in templateRoot,
// when a symbolic link below templateRoot leads it out of the template. A path
// that passes no such link is not resolved.
func checkLinks(templateRoot string, path string) error {
	relative, err := filepath.Rel(templateRoot, path)
	if err != nil {
		return err
	}
	linked := false
	for part := relative; part != "." && !linked; part = filepath.Dir(part) {
		info, err := os.Lstat(filepath.Join(templateRoot, part))
		if err != nil {
			return err
		}
		linked = info.Mode()&os.ModeSymlink != 0
	}
	if !linked {
		return nil
	}
	if _, err := os.Stat(path); err != nil {
		return err
	}
	root, err := filepath.EvalSymlinks(templateRoot)
	if err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	if !within(root, resolved) {
		return fmt.Errorf("template file escapes template directory: %s", filepath.ToSlash(relative))
	}
	return nil
}

// changedFiles names, relative to destination, the files that exist with other
// content than the template leaves there. A template may render one path more
// than once, and the last one stays.
func changedFiles(destination string, files []renderedFile) ([]string, error) {
	final := make(map[string][]byte, len(files))
	for _, file := range files {
		final[file.path] = file.body
	}

	var changed []string
	for path, body := range final {
		existing, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if bytes.Equal(existing, body) {
			continue
		}
		relative, err := filepath.Rel(destination, path)
		if err != nil {
			return nil, err
		}
		changed = append(changed, filepath.ToSlash(relative))
	}
	slices.Sort(changed)
	return changed, nil
}

func writeFiles(files []renderedFile) error {
	for _, file := range files {
		if err := os.MkdirAll(filepath.Dir(file.path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file.path, file.body, file.mode); err != nil {
			return err
		}
	}
	return nil
}

func renderString(name string, value string, data map[string]any) (string, error) {
	tmpl, err := template.New(name).Option("missingkey=error").Parse(value)
	if err != nil {
		return "", err
	}
	var output strings.Builder
	if err := tmpl.Execute(&output, data); err != nil {
		return "", err
	}
	return output.String(), nil
}

func shouldRenderMapping(mapping TemplateFile, data map[string]any) (bool, error) {
	if strings.TrimSpace(mapping.If) == "" {
		return true, nil
	}
	value, err := renderString("mapping if", mapping.If, data)
	if err != nil {
		return false, err
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "0", "false", "no", "off":
		return false, nil
	default:
		return true, nil
	}
}

// within reports whether path, read as text, is root or lies below it.
func within(root string, path string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(os.PathSeparator))
}

func safeJoin(root string, relative string) (string, error) {
	target := filepath.Join(root, relative)
	if !within(root, target) {
		return "", fmt.Errorf("template path escapes destination: %s", relative)
	}
	return target, nil
}
