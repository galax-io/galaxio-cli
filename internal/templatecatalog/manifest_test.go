package templatecatalog

import (
	"context"
	"strings"
	"testing"
)

const (
	validRegistry = "apiVersion: galaxio.io/v1\nkind: TemplateRegistry\npacks:\n  - name: p\n    source: local:pack\n"
	validPack     = "apiVersion: galaxio.io/v1\nkind: TemplatePack\nname: p\nversion: 1.0.0\ntemplates:\n  - name: t\n    path: tpl\n"
)

func TestLoadRegistryRefusesAManifestThatIsNotOne(t *testing.T) {
	tests := []struct {
		name     string
		manifest string
		want     string
	}{
		{name: "no file", want: "read template registry"},
		{name: "not yaml", manifest: "{", want: "decode template registry"},
		{name: "another apiVersion", manifest: strings.Replace(validRegistry, "/v1", "/v2", 1), want: "registry apiVersion must be galaxio.io/v1"},
		{name: "another kind", manifest: strings.Replace(validRegistry, "TemplateRegistry", "TemplatePack", 1), want: "registry kind must be TemplateRegistry"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			if test.manifest != "" {
				writeFile(t, root, registryFileName, test.manifest)
			}

			_, err := (SourceFetcher{}).LoadRegistry(context.Background(), root)

			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("LoadRegistry() error = %v, want %q in it", err, test.want)
			}
		})
	}
}

func TestLoadPackRefusesAManifestThatIsNotOne(t *testing.T) {
	tests := []struct {
		name     string
		manifest string
		want     string
	}{
		{name: "not yaml", manifest: "{", want: "decode template pack"},
		{name: "another apiVersion", manifest: strings.Replace(validPack, "/v1", "/v2", 1), want: "pack apiVersion must be galaxio.io/v1"},
		{name: "another kind", manifest: strings.Replace(validPack, "TemplatePack", "Template", 1), want: "pack kind must be TemplatePack"},
		{name: "no name", manifest: strings.Replace(validPack, "name: p\n", "", 1), want: "pack name is required"},
		{name: "no version", manifest: strings.Replace(validPack, "version: 1.0.0\n", "", 1), want: "pack version is required"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, root, packFileName, test.manifest)

			_, err := (SourceFetcher{}).LoadPack(context.Background(), root)

			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("LoadPack() error = %v, want %q in it", err, test.want)
			}
		})
	}
}

func TestLoadTemplateRefusesAManifestThatIsNotOne(t *testing.T) {
	tests := []struct {
		name     string
		manifest string
		want     string
	}{
		{name: "no file", want: "read template manifest"},
		{name: "not yaml", manifest: "{", want: "decode template manifest"},
		{name: "another kind", manifest: strings.Replace(sourceTemplate, "kind: Template", "kind: TemplatePack", 1), want: "template kind must be Template"},
		{name: "no name", manifest: strings.Replace(sourceTemplate, "name: t\n", "", 1), want: "template name is required"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			if test.manifest != "" {
				writeFile(t, root, "tpl/"+templateFileName, test.manifest)
			}

			_, err := (SourceFetcher{}).LoadTemplate(context.Background(), root, "tpl")

			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("LoadTemplate() error = %v, want %q in it", err, test.want)
			}
		})
	}
}
