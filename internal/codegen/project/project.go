// Package project writes the files generated from an API description to disk,
// on their own or over a project template.
package project

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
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
	// Source names the API description in the generated files.
	Source string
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

// The inputs of a template that tell its simulations what to run.
const (
	inputScenario = "ScenarioObject"
	inputRequests = "DebugRequests"
	inputExample  = "HttpExampleEnabled"
)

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
	// held keeps the file out of the path the build reads.
	held bool
}

// Write renders spec and writes the project opts describe. It renders everything
// before it writes the first file.
func Write(ctx context.Context, spec *codegen.Spec, opts Options) (Summary, error) {
	output, err := renderer.NewRenderer().Render(spec, renderer.RenderOptions{
		Package:  opts.codePackage(),
		Source:   opts.Source,
		Scaffold: opts.Scaffold != nil,
	})
	if err != nil {
		return Summary{}, fmt.Errorf("render generated files: %w", err)
	}

	warnings := output.Warnings
	var template []file
	if opts.Scaffold != nil {
		scaffold := opts.Scaffold.running(output)
		rendered, inputs, err := scaffold.render(ctx)
		if err != nil {
			return Summary{}, fmt.Errorf("write generated files: %w", err)
		}
		template = rendered
		warnings = append(warnings, scaffold.missingInputs(inputs, output)...)
	}
	warnings = append(warnings, addSettings(template, output.Settings)...)
	stale, err := staleAuthActions(output, opts)
	if err != nil {
		return Summary{}, fmt.Errorf("write generated files: %w", err)
	}
	warnings = append(warnings, stale...)
	stale, err = staleConfiguration(template, output, opts)
	if err != nil {
		return Summary{}, fmt.Errorf("write generated files: %w", err)
	}
	warnings = append(warnings, stale...)

	files := layOut(template, output.Files, opts.Scaffold)
	held, err := holdAllScenario(files, output, opts)
	if err != nil {
		return Summary{}, fmt.Errorf("write generated files: %w", err)
	}
	warnings = append(warnings, held...)

	summary, err := writeFiles(opts.Destination, files, opts.IfExists)
	if err != nil {
		return Summary{}, fmt.Errorf("write generated files: %w", err)
	}

	summary.Destination, err = filepath.Abs(opts.Destination)
	if err != nil {
		return Summary{}, fmt.Errorf("resolve destination: %w", err)
	}
	summary.Warnings = append(warnings, summary.Warnings...)
	summary.count(output.Files)

	return summary, nil
}

// running returns the scaffold with the inputs that make its simulations run the
// generated scenario. An input the user gave stays; a scenario the user gave can
// be the example of the template, so the example stays with it.
func (s *Scaffold) running(output renderer.Output) *Scaffold {
	if output.Requests == 0 {
		return s
	}

	inputs := map[string]string{inputScenario: output.Scenario, inputRequests: strconv.Itoa(output.Requests), inputExample: "false"}
	if _, given := s.Values[inputScenario]; given {
		delete(inputs, inputExample)
	}
	maps.Copy(inputs, s.Values)

	return &Scaffold{Registry: s.Registry, Template: s.Template, Values: inputs}
}

// missingInputs warns when the template does not declare the inputs that make
// its simulations run the generated scenario.
func (s *Scaffold) missingInputs(declared []string, output renderer.Output) []string {
	if output.Requests == 0 {
		return nil
	}

	missing := slices.DeleteFunc([]string{inputScenario, inputRequests, inputExample}, func(input string) bool {
		return slices.Contains(declared, input)
	})
	if len(missing) == 0 {
		return nil
	}

	return []string{fmt.Sprintf("template %s has no inputs %s: its simulations do not run the generated %s",
		s.Template, strings.Join(missing, ", "), output.Scenario)}
}

const (
	// configurationFile is where a template keeps the settings of a run.
	configurationFile = "src/test/resources/simulation.conf"
	// authorizeDeclaration is what a scenario needs AuthActions to declare.
	authorizeDeclaration = "val authorize"
)

// addSettings adds the settings of the authorization to the configuration of
// the template, each read from the environment. Without a configuration to add
// them to it returns the warning that names them.
func addSettings(template []file, settings []string) []string {
	if len(settings) == 0 {
		return nil
	}

	lines := settingLines(settings)
	index := slices.IndexFunc(template, func(candidate file) bool { return candidate.path == configurationFile })
	if index < 0 {
		return []string{"the authorization needs gatling-picatinny and these lines in simulation.conf: " + strings.Join(lines, "; ")}
	}
	kept := slices.Clip(bytes.TrimRight(template[index].content, "\n"))
	template[index].content = fmt.Appendf(kept, "\n\n%s\n", strings.Join(lines, "\n"))

	return nil
}

// settingLines returns the lines of simulation.conf that give the settings their
// values, and the one that keeps the values out of the log of a run: picatinny
// masks only the names it knows.
func settingLines(settings []string) []string {
	lines := make([]string, 0, len(settings)+1)
	names := make([]string, 0, len(settings))
	for _, setting := range settings {
		lines = append(lines, setting+" = ${?"+codegen.EnvName(setting)+"}")
		names = append(names, strconv.Quote(setting))
	}
	const masked = "picatinny.redaction.additionalSensitiveKeys"

	return append(lines, masked+" = ${?"+masked+"} ["+strings.Join(names, ", ")+"]")
}

// staleConfiguration warns when the simulation.conf on disk stays and lacks a
// line of the settings, so that a run would miss a value or log one.
func staleConfiguration(template []file, output renderer.Output, opts Options) ([]string, error) {
	kept := opts.IfExists == codegen.IfExistsSuffix || opts.IfExists == codegen.IfExistsSkip
	templated := slices.ContainsFunc(template, func(candidate file) bool { return candidate.path == configurationFile })
	if len(output.Settings) == 0 || !kept || !templated {
		return nil, nil
	}

	existing, err := os.ReadFile(filepath.Join(opts.Destination, configurationFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	lines := settingLines(output.Settings)
	active := uncommented(string(existing))
	missing := slices.DeleteFunc(slices.Clone(lines), func(line string) bool { return strings.Contains(active, line) })
	if len(missing) == 0 {
		return nil, nil
	}

	name := path.Base(configurationFile)
	remedy := "add " + strings.Join(missing, "; ")
	if opts.IfExists == codegen.IfExistsSuffix {
		remedy = "take them from " + path.Base(codegen.GeneratedSiblingPath(configurationFile))
	}

	return []string{fmt.Sprintf("%s is kept and lacks settings of the authorization: %s", name, remedy)}, nil
}

// uncommented returns the lines of a configuration that are no comment.
func uncommented(configuration string) string {
	lines := slices.DeleteFunc(strings.Split(configuration, "\n"), func(line string) bool {
		start := strings.TrimSpace(line)
		return strings.HasPrefix(start, "#") || strings.HasPrefix(start, "//")
	})

	return strings.Join(lines, "\n")
}

// staleAuthActions warns when the AuthActions on disk stays and declares no
// authorize for the scenarios, as one an earlier galaxio generated.
func staleAuthActions(output renderer.Output, opts Options) ([]string, error) {
	if len(output.Settings) == 0 || opts.IfExists != codegen.IfExistsSuffix && opts.IfExists != codegen.IfExistsSkip {
		return nil, nil
	}
	index := slices.IndexFunc(output.Files, func(generated renderer.OutputFile) bool { return generated.Path == renderer.AuthActionsPath })
	if index < 0 {
		return nil, nil
	}

	existing, err := os.ReadFile(filepath.Join(opts.Destination, opts.Scaffold.place(output.Files[index])))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if strings.Contains(string(existing), authorizeDeclaration) {
		return nil, nil
	}

	name := path.Base(renderer.AuthActionsPath)
	remedy := "generate it with --if-exists " + codegen.IfExistsSuffix
	if opts.IfExists == codegen.IfExistsSuffix {
		remedy = "take it from " + path.Base(codegen.GeneratedSiblingPath(renderer.AuthActionsPath))
	}

	return []string{fmt.Sprintf("%s is kept and has no authorize: %s", name, remedy)}, nil
}

// chainDeclaration is what the scenario of all groups needs a scenario of a
// group to declare.
const chainDeclaration = "val chain"

// holdAllScenario keeps a new scenario of all groups out of the build when a
// scenario of a group that stays on disk declares no chain for it, as one an
// earlier galaxio generated: with suffix it is written as a copy, with skip not
// at all. It marks the file in files and returns the warning.
func holdAllScenario(files []file, output renderer.Output, opts Options) ([]string, error) {
	if opts.IfExists != codegen.IfExistsSuffix && opts.IfExists != codegen.IfExistsSkip {
		return nil, nil
	}

	all := -1
	var groups []string
	for _, generated := range output.Files {
		current := opts.Scaffold.place(generated)
		switch {
		case generated.Kind == renderer.KindScenario:
			groups = append(groups, current)
		case generated.Path == path.Join("scenarios", output.Scenario+".scala"):
			all = slices.IndexFunc(files, func(candidate file) bool { return candidate.path == current })
		}
	}
	if all < 0 {
		return nil, nil
	}
	if _, err := os.Stat(filepath.Join(opts.Destination, files[all].path)); !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	for _, group := range groups {
		existing, err := os.ReadFile(filepath.Join(opts.Destination, group))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if strings.Contains(string(existing), chainDeclaration) {
			continue
		}
		name := path.Base(files[all].path)
		files[all].held = true
		outcome := "is not written"
		if opts.IfExists == codegen.IfExistsSuffix {
			outcome = "is written as " + name + ".generated"
		}

		return []string{fmt.Sprintf("%s %s: %s has no chain for it", name, outcome, path.Base(group))}, nil
	}

	return nil, nil
}

// writeFile writes one file of a project, a held one only beside its path.
func writeFile(target string, current file, strategy string) (codegen.ConflictResult, error) {
	switch {
	case !current.held:
		return codegen.WriteFileWithStrategy(target, current.content, current.mode, strategy)
	case strategy == codegen.IfExistsSuffix:
		return codegen.WriteSibling(target, current.content, current.mode)
	default:
		return codegen.ConflictResult{Path: target, WrittenPath: target, Status: codegen.ConflictStatusSkipped}, nil
	}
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
func layOut(template []file, generated []renderer.OutputFile, scaffold *Scaffold) []file {
	files := slices.Clone(template)
	for _, output := range generated {
		files = append(files, file{path: scaffold.place(output), content: output.Content, mode: generatedMode})
	}
	slices.SortStableFunc(files, func(a, b file) int { return strings.Compare(a.path, b.path) })

	return files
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

// render returns the files of the template and the inputs it declares.
func (s *Scaffold) render(ctx context.Context) ([]file, []string, error) {
	directory, err := os.MkdirTemp("", "galaxio-generate-init-*")
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = os.RemoveAll(directory) }()

	result, err := (templatecatalog.SourceFetcher{}).Render(ctx, templatecatalog.RenderOptions{
		RegistrySource: s.Registry,
		TemplateName:   s.Template,
		Destination:    directory,
		Values:         s.Values,
	})
	if err != nil {
		return nil, nil, err
	}
	files, err := readFiles(directory)

	return files, result.Inputs, err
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
		result, err := writeFile(filepath.Join(destination, current.path), current, strategy)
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
