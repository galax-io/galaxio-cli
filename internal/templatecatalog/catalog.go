// Package templatecatalog reads and validates Galaxio template registries and
// packs.
package templatecatalog

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/galax-io/galaxio-cli/internal/fetch"
)

const (
	DefaultRegistrySource = "github:galax-io/galaxio-template-registry"
	registryFileName      = "galaxio-registry.yaml"
	packFileName          = "galaxio-pack.yaml"
	templateFileName      = "galaxio-template.yaml"
	cacheEnv              = "GALAXIO_CACHE_DIR"
)

// ErrTemplateNotFound is returned when a registry does not contain a requested
// template reference.
var ErrTemplateNotFound = errors.New("template not found")

// TemplateRef is a resolved template available to users.
type TemplateRef struct {
	Name        string `json:"name"`
	Pack        string `json:"pack"`
	PackVersion string `json:"packVersion"`
	Version     string `json:"version,omitempty"`
	Path        string `json:"-"`
	Source      string `json:"source"`
	Description string `json:"description,omitempty"`
	Templates   int    `json:"templates"`
	Placeholder bool   `json:"placeholder"`
	// origin is the parsed Source.
	origin source
}

// RenderOptions configures template rendering.
type RenderOptions struct {
	RegistrySource string
	TemplateName   string
	// Template is what FindTemplate returned for TemplateName, when the caller
	// has already called it. Without it Render reads the registry.
	Template    *TemplateRef
	Destination string
	Values      map[string]string
	// Overwrite decides whether the named files of the destination, whose
	// content differs from the template's, are replaced. Without it, or when it
	// says no, Render writes nothing and returns ExistingFilesError.
	Overwrite func(files []string) bool
}

// ExistingFilesError reports files of the destination that rendering would
// have changed. Nothing was written.
type ExistingFilesError struct {
	Destination string
	Files       []string
}

func (e ExistingFilesError) Error() string {
	return fmt.Sprintf("%s has files that differ from the template: %s; nothing was written",
		e.Destination, strings.Join(e.Files, ", "))
}

// RenderResult describes rendered template output.
type RenderResult struct {
	Template    string `json:"template"`
	Version     string `json:"version,omitempty"`
	PackVersion string `json:"packVersion"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Files       int    `json:"files"`
	Status      string `json:"status"`
	// Inputs are the names of the inputs the template declares, sorted.
	Inputs []string `json:"-"`
}

// SourceFetcher loads manifest files from local paths or remote sources.
type SourceFetcher struct {
	HTTPClient *http.Client
}

// SourceError adds user-facing context to source loading failures.
type SourceError struct {
	Source string
	What   string
	Err    error
}

func (e SourceError) Error() string {
	return fmt.Sprintf("%s %q: %s", e.What, fetch.WithoutCredentials(e.Source), fetch.Redact(e.Err.Error(), e.Source))
}

func (e SourceError) Unwrap() error {
	return e.Err
}

// LoadRegistry loads and validates a registry manifest from source.
func (f SourceFetcher) LoadRegistry(ctx context.Context, raw string) (Registry, error) {
	raw = sourceOrDefault(raw)

	parsed, err := f.parseSource(raw)
	if err != nil {
		return Registry{}, SourceError{Source: raw, What: "read template registry", Err: err}
	}
	payload, err := parsed.manifest(ctx, registryFileName)
	if err != nil {
		return Registry{}, SourceError{Source: raw, What: "read template registry", Err: err}
	}

	var registry Registry
	if err := decode(payload, &registry); err != nil {
		return Registry{}, SourceError{Source: raw, What: "decode template registry", Err: err}
	}

	if err := ValidateRegistry(registry); err != nil {
		return Registry{}, SourceError{Source: raw, What: "validate template registry", Err: err}
	}

	return registry, nil
}

// LoadPack loads and validates a template pack from source.
func (f SourceFetcher) LoadPack(ctx context.Context, raw string) (Pack, error) {
	pack, _, err := f.loadPack(ctx, raw)

	return pack, err
}

// loadPack is LoadPack with the parsed source of the pack.
func (f SourceFetcher) loadPack(ctx context.Context, raw string) (Pack, source, error) {
	parsed, err := f.parseSource(raw)
	if err != nil {
		return Pack{}, nil, SourceError{Source: raw, What: "read template pack", Err: err}
	}
	payload, err := parsed.manifest(ctx, packFileName)
	if err != nil {
		return Pack{}, nil, SourceError{Source: raw, What: "read template pack", Err: err}
	}

	var pack Pack
	if err := decode(payload, &pack); err != nil {
		return Pack{}, nil, SourceError{Source: raw, What: "decode template pack", Err: err}
	}

	if err := ValidatePack(pack); err != nil {
		return Pack{}, nil, SourceError{Source: raw, What: "validate template pack", Err: err}
	}

	return pack, parsed, nil
}

// LoadTemplate loads and validates a template manifest from a pack source.
func (f SourceFetcher) LoadTemplate(ctx context.Context, packSource string, templatePath string) (Template, error) {
	parsed, err := f.parseSource(packSource)
	if err != nil {
		return Template{}, SourceError{Source: packSource, What: "read template manifest", Err: err}
	}

	return loadTemplate(ctx, parsed, templatePath)
}

func loadTemplate(ctx context.Context, from source, dir string) (Template, error) {
	payload, err := from.template(ctx, dir)
	if err != nil {
		return Template{}, SourceError{Source: from.describe(dir), What: "read template manifest", Err: err}
	}

	return decodeTemplate(from.describe(dir), payload)
}

func decodeTemplate(name string, payload []byte) (Template, error) {
	var template Template
	if err := decode(payload, &template); err != nil {
		return Template{}, SourceError{Source: name, What: "decode template manifest", Err: err}
	}

	if err := ValidateTemplate(template); err != nil {
		return Template{}, SourceError{Source: name, What: "validate template manifest", Err: err}
	}

	return template, nil
}

// ListTemplates reads the registry and resolves templates from referenced packs.
func (f SourceFetcher) ListTemplates(ctx context.Context, registrySource string) ([]TemplateRef, error) {
	registry, err := f.LoadRegistry(ctx, registrySource)
	if err != nil {
		return nil, err
	}

	result := []TemplateRef{}
	for _, registryPack := range registry.Packs {
		pack, origin, err := f.loadPack(ctx, registryPack.Source)
		if err != nil {
			return nil, fmt.Errorf("load pack %q: %w", registryPack.Name, err)
		}
		for _, template := range pack.Templates {
			result = append(result, TemplateRef{
				Name:        pack.Name + "/" + template.Name,
				Pack:        pack.Name,
				PackVersion: pack.Version,
				Version:     template.Version,
				Path:        template.Path,
				Source:      registryPack.Source,
				Description: template.Description,
				Templates:   len(pack.Templates),
				Placeholder: template.Path == "",
				origin:      origin,
			})
		}
	}

	return result, nil
}

// Render resolves a template from a registry and renders it into a destination.
func (f SourceFetcher) Render(ctx context.Context, opts RenderOptions) (RenderResult, error) {
	ref := opts.Template
	if ref == nil {
		found, err := f.FindTemplate(ctx, opts.RegistrySource, opts.TemplateName)
		if err != nil {
			return RenderResult{}, err
		}
		ref = &found
	}
	if ref.Path == "" {
		return RenderResult{}, fmt.Errorf("template %q is coming soon", ref.Name)
	}

	from := ref.origin.at(ref.PackVersion)
	opened, err := from.open(ctx, ref.Path)
	if err != nil {
		return RenderResult{}, err
	}
	defer opened.release()
	manifest, err := decodeTemplate(from.describe(ref.Path), opened.manifest)
	if err != nil {
		return RenderResult{}, err
	}

	destination := opts.Destination
	if destination == "" {
		destination = "."
	}
	absDestination, err := filepath.Abs(destination)
	if err != nil {
		return RenderResult{}, err
	}

	templateRoot, err := filepath.Abs(filepath.Join(opened.root, filepath.FromSlash(ref.Path)))
	if err != nil {
		return RenderResult{}, err
	}

	data := templateData(manifest, opts.Values)
	files, err := renderTemplateFiles(templateRoot, absDestination, manifest, data)
	if err != nil {
		return RenderResult{}, opened.explain(from.describe(ref.Path), err)
	}
	changed, err := changedFiles(absDestination, files)
	if err != nil {
		return RenderResult{}, err
	}
	if len(changed) > 0 && (opts.Overwrite == nil || !opts.Overwrite(changed)) {
		return RenderResult{}, ExistingFilesError{Destination: absDestination, Files: changed}
	}
	if err := writeFiles(files); err != nil {
		return RenderResult{}, err
	}

	return RenderResult{
		Template:    ref.Name,
		Version:     ref.Version,
		PackVersion: ref.PackVersion,
		Source:      ref.Source,
		Destination: absDestination,
		Files:       len(files),
		Status:      "rendered",
		Inputs:      slices.Sorted(maps.Keys(manifest.Inputs)),
	}, nil
}

// FindTemplate resolves a template reference from a registry.
func (f SourceFetcher) FindTemplate(ctx context.Context, registrySource string, name string) (TemplateRef, error) {
	templates, err := f.ListTemplates(ctx, registrySource)
	if err != nil {
		return TemplateRef{}, err
	}

	for _, template := range templates {
		if template.Name == name {
			return template, nil
		}
	}

	return TemplateRef{}, fmt.Errorf("%w: %s", ErrTemplateNotFound, name)
}

// ValidateSource validates a template pack source and its template manifests.
func (f SourceFetcher) ValidateSource(ctx context.Context, raw string) error {
	pack, parsed, err := f.loadPack(ctx, raw)
	if err != nil {
		return err
	}

	for _, template := range pack.Templates {
		if template.Path == "" {
			continue
		}
		if _, err := loadTemplate(ctx, parsed, template.Path); err != nil {
			return fmt.Errorf("validate template %q: %w", template.Name, err)
		}
	}

	return nil
}

// errorLine is where an error of the YAML parser says the mistake is. It comes
// before anything the error quotes of the document.
var errorLine = regexp.MustCompile(`line [0-9]+`)

// decode reads a manifest. The error of one that may hold a password says only
// the line, as the parser quotes values and keys.
func decode(payload []byte, into any) error {
	err := yaml.Unmarshal(payload, into)
	if err == nil || !fetch.MayHoldPassword(payload) {
		return err
	}

	return fmt.Errorf("not a valid manifest at %s; its text is not shown, as it may hold a password",
		cmp.Or(errorLine.FindString(err.Error()), "an unknown line"))
}
