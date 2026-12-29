package templatecatalog

import (
	"fmt"
	"strings"
)

// Registry is the root index of available template packs.
type Registry struct {
	APIVersion string         `yaml:"apiVersion"`
	Kind       string         `yaml:"kind"`
	Version    string         `yaml:"version,omitempty"`
	Packs      []RegistryPack `yaml:"packs"`
}

// RegistryPack describes one template pack source.
type RegistryPack struct {
	Name        string `yaml:"name"`
	Source      string `yaml:"source"`
	Description string `yaml:"description"`
}

// Pack describes templates available in one template pack repository.
type Pack struct {
	APIVersion  string         `yaml:"apiVersion"`
	Kind        string         `yaml:"kind"`
	Name        string         `yaml:"name"`
	Version     string         `yaml:"version"`
	Description string         `yaml:"description"`
	Templates   []PackTemplate `yaml:"templates"`
}

// PackTemplate points to one template manifest inside a pack.
type PackTemplate struct {
	Name        string `yaml:"name"`
	Version     string `yaml:"version"`
	Path        string `yaml:"path"`
	Description string `yaml:"description"`
}

// TemplateInput describes one configurable template input.
type TemplateInput struct {
	Type        string `yaml:"type"`
	Default     any    `yaml:"default"`
	Description string `yaml:"description"`
}

// Template describes one renderable template.
type Template struct {
	APIVersion  string                   `yaml:"apiVersion"`
	Kind        string                   `yaml:"kind"`
	Name        string                   `yaml:"name"`
	DisplayName string                   `yaml:"displayName"`
	Description string                   `yaml:"description"`
	Engine      string                   `yaml:"engine"`
	Tags        []string                 `yaml:"tags"`
	Inputs      map[string]TemplateInput `yaml:"inputs"`
	Files       []TemplateFile           `yaml:"files"`
}

// TemplateFile describes one file mapping in a template.
type TemplateFile struct {
	From string `yaml:"from"`
	To   string `yaml:"to"`
	If   string `yaml:"if"`
}

// ValidateRegistry validates registry-level invariants.
func ValidateRegistry(registry Registry) error {
	if registry.APIVersion != "galaxio.io/v1" {
		return fmt.Errorf("registry apiVersion must be galaxio.io/v1")
	}
	if registry.Kind != "TemplateRegistry" {
		return fmt.Errorf("registry kind must be TemplateRegistry")
	}
	if len(registry.Packs) == 0 {
		return fmt.Errorf("registry must contain at least one pack")
	}

	for _, pack := range registry.Packs {
		if pack.Name == "" {
			return fmt.Errorf("registry pack name is required")
		}
		if pack.Source == "" {
			return fmt.Errorf("registry pack %q source is required", pack.Name)
		}
	}

	return nil
}

// ValidatePack validates pack-level invariants.
func ValidatePack(pack Pack) error {
	if pack.APIVersion != "galaxio.io/v1" {
		return fmt.Errorf("pack apiVersion must be galaxio.io/v1")
	}
	if pack.Kind != "TemplatePack" {
		return fmt.Errorf("pack kind must be TemplatePack")
	}
	if pack.Name == "" {
		return fmt.Errorf("pack name is required")
	}
	if pack.Version == "" {
		return fmt.Errorf("pack version is required")
	}
	for _, template := range pack.Templates {
		if template.Name == "" {
			return fmt.Errorf("template name is required")
		}
		if template.Path == "" {
			continue
		}
		if strings.Contains(template.Path, "..") {
			return fmt.Errorf("template %q path must not contain '..'", template.Name)
		}
	}

	return nil
}

// ValidateTemplate validates template-level invariants.
func ValidateTemplate(template Template) error {
	if template.APIVersion != "galaxio.io/v1" {
		return fmt.Errorf("template apiVersion must be galaxio.io/v1")
	}
	if template.Kind != "Template" {
		return fmt.Errorf("template kind must be Template")
	}
	if template.Name == "" {
		return fmt.Errorf("template name is required")
	}
	if template.Engine != "go-template" {
		return fmt.Errorf("template engine must be go-template")
	}
	if len(template.Inputs) == 0 {
		return fmt.Errorf("template inputs are required")
	}
	if len(template.Files) == 0 {
		return fmt.Errorf("template files are required")
	}

	return nil
}
