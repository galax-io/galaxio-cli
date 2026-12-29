package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTemplateConfigNamesTheFileItCannotDecode(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv(configEnv, configFile)
	if err := os.WriteFile(configFile, []byte("template: ["), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	code, _, stderr := runCLI("template", "list")

	if code != exitRuntime || !strings.Contains(stderr, configFile) {
		t.Errorf("exit %d, stderr %q; want the config file named", code, stderr)
	}
}
