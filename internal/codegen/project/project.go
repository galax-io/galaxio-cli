// Package project writes the files generated from an API description to disk,
// on their own or over a project template.
package project

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/galax-io/galaxio-cli/internal/codegen"
	"github.com/galax-io/galaxio-cli/internal/codegen/renderer"
	"github.com/galax-io/galaxio-cli/internal/templatecatalog"
)

// Options configures where a project is written and what it is made of.
type Options struct {
	// Destination is the directory the files are written to.
	Destination string
	// Package is the base package of the generated code. With a Scaffold the
	// code goes to the subpackage its NameWord names.
	Package string
	// IfExists is the strategy for a file that exists with other content.
	IfExists string
	// Scaffold is the project template the files are laid over, or nil to
	// write the generated files alone.
	Scaffold *Scaffold
}

// Scaffold names a project template and the values it is rendered with.
type Scaffold struct {
	// Registry is the source of the template registry.
	Registry string
	// Template is the full name of the template.
	Template string
	// Values are the inputs of the template. NameWord and PackagePath also
	// name the directory of the generated sources.
	Values map[string]string
}

// Summary reports what Write did.
type Summary struct {
	// Destination is the absolute path of the project.
	Destination string

	Actions   int
	Scenarios int
	BodyFiles int

	Written     int
	Skipped     int
	Conflicted  int
	Overwritten int

	Warnings []string
}

const (
	// generatedMode is the permissions of the files the renderer makes.
	generatedMode fs.FileMode = 0o644
	// executableBits are the permissions a file of the template adds to them.
	executableBits fs.FileMode = 0o111
)

// file is one file of a project that is not written yet.
type file struct {
	path    string
	content []byte
	mode    fs.FileMode
}

// Write renders spec and writes the project opts describe. It renders everything
// before it writes the first file.
func Write(ctx context.Context, spec *codegen.Spec, opts Options) (Summary, error) {
	generated, err := renderer.NewRenderer().Render(spec, renderer.RenderOptions{Package: opts.codePackage()})
	if err != nil {
		return Summary{}, fmt.Errorf("render generated files: %w", err)
	}

	files, err := layOut(ctx, generated, opts.Scaffold)
	if err != nil {
		return Summary{}, fmt.Errorf("write generated files: %w", err)
	}

	summary, err := writeFiles(opts.Destination, files, opts.IfExists)
	if err != nil {
		return Summary{}, fmt.Errorf("write generated files: %w", err)
	}

	summary.Destination, err = filepath.Abs(opts.Destination)
	if err != nil {
		return Summary{}, fmt.Errorf("resolve destination: %w", err)
	}
	summary.count(generated)

	return summary, nil
}

// codePackage returns the package of the generated code.
func (o Options) codePackage() string {
	if o.Scaffold == nil {
		return o.Package
	}

	return o.Package + "." + strings.TrimSpace(o.Scaffold.Values["NameWord"])
}

// count adds the generated files up by kind.
func (s *Summary) count(generated []renderer.OutputFile) {
	for _, output := range generated {
		switch output.Kind {
		case renderer.KindActions:
			s.Actions++
		case renderer.KindScenario:
			s.Scenarios++
		case renderer.KindBody:
			s.BodyFiles++
		}
	}
}

// layOut returns the files of the project in the order of their paths. Where
// the template and the generated code share a path, the template comes first.
func layOut(ctx context.Context, generated []renderer.OutputFile, scaffold *Scaffold) ([]file, error) {
	var files []file
	if scaffold != nil {
		template, err := scaffold.render(ctx)
		if err != nil {
			return nil, err
		}
		files = template
	}

	for _, output := range generated {
		files = append(files, file{path: scaffold.place(output), content: output.Content, mode: generatedMode})
	}
	slices.SortStableFunc(files, func(a, b file) int { return strings.Compare(a.path, b.path) })

	return files, nil
}

// place returns the path of a generated file in the project. Without a template
// it is the path the renderer gave.
func (s *Scaffold) place(output renderer.OutputFile) string {
	switch {
	case s == nil:
		return output.Path
	case output.Kind == renderer.KindBody:
		return path.Join("src", "test", output.Path)
	default:
		return path.Join("src", "test", "scala", s.Values["PackagePath"], s.Values["NameWord"], output.Path)
	}
}

// render returns the files of the template.
func (s *Scaffold) render(ctx context.Context) ([]file, error) {
	directory, err := os.MkdirTemp("", "galaxio-generate-init-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(directory) }()

	if _, err := (templatecatalog.SourceFetcher{}).Render(ctx, templatecatalog.RenderOptions{
		RegistrySource: s.Registry,
		TemplateName:   s.Template,
		Destination:    directory,
		Values:         s.Values,
	}); err != nil {
		return nil, err
	}

	return readFiles(directory)
}

// readFiles returns every file under root with its slash-separated path. An
// executable file stays executable; its other permissions are those of a
// generated file, so that a later run can write it again.
func readFiles(root string) ([]file, error) {
	var files []file
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, name)
		files = append(files, file{path: filepath.ToSlash(relative), content: content, mode: generatedMode | info.Mode()&executableBits})
		return err
	})

	return files, err
}

// writeFiles writes files under destination and counts what became of each.
func writeFiles(destination string, files []file, strategy string) (Summary, error) {
	var summary Summary
	for _, current := range files {
		result, err := codegen.WriteFileWithStrategy(filepath.Join(destination, current.path), current.content, current.mode, strategy)
		if err != nil {
			return Summary{}, err
		}
		switch result.Status {
		case codegen.ConflictStatusWritten:
			summary.Written++
		case codegen.ConflictStatusSkipped:
			summary.Skipped++
			if strategy == codegen.IfExistsSkip {
				summary.Warnings = append(summary.Warnings, fmt.Sprintf("warning: skipped existing file %s", result.Path))
			}
		case codegen.ConflictStatusConflict:
			summary.Conflicted++
		case codegen.ConflictStatusOverwritten:
			summary.Overwritten++
		}
	}

	return summary, nil
}
