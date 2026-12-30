package main

import (
	"os"
	"path/filepath"
	"runtime"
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

func TestTemplateConfigureLetsOnlyTheOwnerReadTheConfig(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no owner-only file mode")
	}
	tests := []struct {
		name     string
		existing os.FileMode
		kept     os.FileMode
	}{
		{name: "new file", kept: 0o600},
		{name: "readable by all", existing: 0o644, kept: 0o600},
		{name: "readable by the group", existing: 0o640, kept: 0o600},
		{name: "writable by all", existing: 0o666, kept: 0o600},
		{name: "closed to others already", existing: 0o700, kept: 0o700},
	}
	expected := "template:\n    registry: local:/r\n"

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			configFile := filepath.Join(t.TempDir(), "home", "config.yaml")
			t.Setenv(configEnv, configFile)
			if tt.existing != 0 {
				writeConfigWithMode(t, configFile, tt.existing)
			}

			code, _, stderr := runCLI("template", "configure", "--registry", "local:/r")

			saved, err := os.ReadFile(configFile)
			if code != exitOK || err != nil || string(saved) != expected {
				t.Fatalf("exit %d, stderr %q, saved %q, error %v", code, stderr, saved, err)
			}
			if mode := modeOf(t, configFile); mode != tt.kept {
				t.Errorf("mode %v, want %v", mode, tt.kept)
			}
		})
	}
}

func TestTemplateConfigureShowLeavesTheConfigAsItIs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no owner-only file mode")
	}
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv(configEnv, configFile)
	writeConfigWithMode(t, configFile, 0o644)

	code, _, stderr := runCLI("template", "configure", "--show")

	if code != exitOK || modeOf(t, configFile) != 0o644 {
		t.Errorf("exit %d, stderr %q, mode %v; want the mode kept", code, stderr, modeOf(t, configFile))
	}
}

func TestTemplateConfigureWritesThroughALinkToTheConfig(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a symbolic link needs a privilege on Windows")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "dotfiles.yaml")
	link := filepath.Join(dir, "config.yaml")
	writeConfigWithMode(t, target, 0o644)
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	t.Setenv(configEnv, link)

	code, _, stderr := runCLI("template", "configure", "--registry", "local:/r")

	info, err := os.Lstat(link)
	if code != exitOK || err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("exit %d, stderr %q, error %v; want the link kept", code, stderr, err)
	}
	saved, err := os.ReadFile(target)
	if err != nil || !strings.Contains(string(saved), "local:/r") || modeOf(t, target) != 0o600 {
		t.Errorf("target %q, mode %v, error %v", saved, modeOf(t, target), err)
	}
}

func writeConfigWithMode(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("make config directory: %v", err)
	}
	old := "template:\n    registry: local:/a/registry/with/a/much/longer/path/than/the/new/one\n"
	if err := os.WriteFile(path, []byte(old), mode); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatalf("chmod config: %v", err)
	}
}

func modeOf(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}

	return info.Mode().Perm()
}

func TestTemplateConfigureReportsAConfigItCannotOpen(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a symbolic link needs a privilege on Windows")
	}
	link := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.Symlink(filepath.Join(t.TempDir(), "missing", "config.yaml"), link); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	t.Setenv(configEnv, link)

	code, _, stderr := runCLI("template", "configure", "--registry", "local:/r")

	if code != exitRuntime || !strings.Contains(stderr, "config.yaml") {
		t.Errorf("exit %d, stderr %q; want the failed write", code, stderr)
	}
}
