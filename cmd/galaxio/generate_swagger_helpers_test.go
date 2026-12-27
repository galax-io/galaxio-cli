package main

import (
	"path/filepath"
	"testing"
)

func TestResolveGenerateTemplateValuesDerivesNameWord(t *testing.T) {
	values, err := resolveGenerateTemplateValues(generateOptions{
		dest: filepath.Join(t.TempDir(), "Orders API"),
		pkg:  "org.example.perf",
	})
	if err != nil {
		t.Fatalf("resolveGenerateTemplateValues() error = %v", err)
	}

	if values["NameWord"] != "ordersapi" {
		t.Fatalf("expected ordersapi, got %q", values["NameWord"])
	}
	if values["PackagePath"] != "org/example/perf" {
		t.Fatalf("expected package path org/example/perf, got %q", values["PackagePath"])
	}
}
