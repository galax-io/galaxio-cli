package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTwoFileTemplate returns a registry whose examples/service renders a.txt
// and docs/b.txt.
func writeTwoFileTemplate(t *testing.T) string {
	t.Helper()

	registryRoot, packRoot := writeRenderableTemplateCatalogFixture(t)
	if err := os.RemoveAll(filepath.Join(packRoot, "service", "files")); err != nil {
		t.Fatalf("remove fixture files: %v", err)
	}
	writeTestFile(t, packRoot, "service/files/a.txt", "a of {{ .Name }}\n")
	writeTestFile(t, packRoot, "service/files/docs/b.txt", "b of {{ .Name }}\n")

	return registryRoot
}

func initService(registryRoot string, destination string, flags ...string) (int, string, string) {
	return runCLI(append([]string{
		"template", "init", "examples/service", "--registry", "local:" + registryRoot, "-d", destination,
	}, flags...)...)
}

func assertFile(t *testing.T, path string, want string) {
	t.Helper()

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(got) != want {
		t.Fatalf("%s = %q, want %q", path, got, want)
	}
}

func TestTemplateInitRefusesToOverwriteChangedFiles(t *testing.T) {
	registryRoot := writeTwoFileTemplate(t)
	for _, output := range []string{outputText, outputJSON} {
		t.Run(output, func(t *testing.T) {
			destination := t.TempDir()
			writeTestFile(t, destination, "docs/b.txt", "my edit\n")

			code, stdout, stderr := initService(registryRoot, destination, "-o", output)

			if code != exitRuntime {
				t.Fatalf("exit code = %d, want %d, stderr %q", code, exitRuntime, stderr)
			}
			if stdout != "" {
				t.Fatalf("stdout = %q, want none", stdout)
			}
			for _, want := range []string{destination, "docs/b.txt", "nothing was written", "--overwrite"} {
				if !strings.Contains(stderr, want) {
					t.Fatalf("stderr %q does not name %q", stderr, want)
				}
			}
			if strings.Contains(stderr, "a.txt") {
				t.Fatalf("stderr %q names a file that is not in the way", stderr)
			}
			assertFile(t, filepath.Join(destination, "docs", "b.txt"), "my edit\n")
			if _, err := os.Stat(filepath.Join(destination, "a.txt")); !os.IsNotExist(err) {
				t.Fatalf("a.txt was written before the refusal: %v", err)
			}
		})
	}
}

func TestTemplateInitOverwriteReplacesChangedFiles(t *testing.T) {
	registryRoot := writeTwoFileTemplate(t)
	destination := t.TempDir()
	writeTestFile(t, destination, "docs/b.txt", "my edit\n")

	code, stdout, stderr := initService(registryRoot, destination, "--overwrite")

	if code != exitOK || stderr != "" {
		t.Fatalf("exit code = %d, stderr %q", code, stderr)
	}
	if !strings.Contains(stdout, "(2 files)") {
		t.Fatalf("stdout = %q, want two rendered files", stdout)
	}
	assertFile(t, filepath.Join(destination, "a.txt"), "a of default\n")
	assertFile(t, filepath.Join(destination, "docs", "b.txt"), "b of default\n")
}

func TestTemplateInitRendersBesideOtherAndUnchangedFiles(t *testing.T) {
	registryRoot := writeTwoFileTemplate(t)
	destination := t.TempDir()
	writeTestFile(t, destination, ".git/HEAD", "ref: refs/heads/main\n")
	writeTestFile(t, destination, "mine.txt", "mine\n")

	for _, run := range []string{"first", "repeated"} {
		if code, _, stderr := initService(registryRoot, destination); code != exitOK || stderr != "" {
			t.Fatalf("%s run: exit code = %d, stderr %q", run, code, stderr)
		}
	}
	assertFile(t, filepath.Join(destination, "mine.txt"), "mine\n")
	assertFile(t, filepath.Join(destination, "a.txt"), "a of default\n")
}

func TestConfirmOverwrite(t *testing.T) {
	for _, tc := range []struct {
		answer string
		want   bool
	}{
		{"y\n", true},
		{"Y\n", true},
		{" yes \r\n", true},
		{"y", true},
		{"n\n", false},
		{"\n", false},
		{"", false},
		{"yep\n", false},
	} {
		t.Run(strings.TrimSpace(tc.answer), func(t *testing.T) {
			var out bytes.Buffer

			got := confirmOverwrite(context.Background(), strings.NewReader(tc.answer), &out, []string{"a.txt", "docs/b.txt"})

			if got != tc.want {
				t.Fatalf("confirmOverwrite(%q) = %v, want %v", tc.answer, got, tc.want)
			}
			for _, want := range []string{"  a.txt\n", "  docs/b.txt\n", "[y/N]"} {
				if !strings.Contains(out.String(), want) {
					t.Fatalf("question %q does not contain %q", out.String(), want)
				}
			}
		})
	}
}

func TestConfirmOverwriteStopsOnInterrupt(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	in, answer := io.Pipe()
	defer func() { _ = answer.Close() }()

	if confirmOverwrite(ctx, in, io.Discard, []string{"a.txt"}) {
		t.Fatal("an interrupted question was taken for a yes")
	}
}
