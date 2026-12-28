package codegen

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestValidateIfExistsStrategy(t *testing.T) {
	t.Parallel()

	for _, strategy := range []string{IfExistsSuffix, IfExistsMerge, IfExistsSkip, IfExistsOverwrite} {
		if err := ValidateIfExistsStrategy(strategy); err != nil {
			t.Fatalf("ValidateIfExistsStrategy(%q) error = %v", strategy, err)
		}
	}

	if err := ValidateIfExistsStrategy("bad"); err == nil {
		t.Fatal("expected invalid strategy to fail")
	}
}

func TestWriteFileWithStrategyWritesNewFile(t *testing.T) {
	t.Parallel()

	target := filepath.Join(t.TempDir(), "cases", "PetsActions.scala")
	result, err := WriteFileWithStrategy(target, []byte("generated"), 0o644, IfExistsSuffix)
	if err != nil {
		t.Fatalf("WriteFileWithStrategy() error = %v", err)
	}
	if result.Status != ConflictStatusWritten {
		t.Fatalf("expected written status, got %#v", result)
	}
	assertFileEquals(t, target, "generated")
}

func TestWriteFileWithStrategySuffixCreatesGeneratedSibling(t *testing.T) {
	t.Parallel()

	target := filepath.Join(t.TempDir(), "cases", "PetsActions.scala")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(target, []byte("existing"), 0o644); err != nil {
		t.Fatalf("WriteFile(existing) error = %v", err)
	}

	result, err := WriteFileWithStrategy(target, []byte("generated"), 0o644, IfExistsSuffix)
	if err != nil {
		t.Fatalf("WriteFileWithStrategy() error = %v", err)
	}
	if result.WrittenPath != filepath.Join(filepath.Dir(target), "PetsActions.scala.generated") {
		t.Fatalf("unexpected written path %#v", result)
	}
	assertFileEquals(t, target, "existing")
	assertFileEquals(t, result.WrittenPath, "generated")
}

func TestWriteFileWithStrategyMergeWritesConflictMarkers(t *testing.T) {
	t.Parallel()

	target := filepath.Join(t.TempDir(), "cases", "PetsActions.scala")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(target, []byte("existing"), 0o644); err != nil {
		t.Fatalf("WriteFile(existing) error = %v", err)
	}

	result, err := WriteFileWithStrategy(target, []byte("generated"), 0o644, IfExistsMerge)
	if err != nil {
		t.Fatalf("WriteFileWithStrategy() error = %v", err)
	}
	if result.Status != ConflictStatusConflict {
		t.Fatalf("expected conflict status, got %#v", result)
	}

	payload, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	for _, want := range []string{"<<<< generated", "generated", "====", "existing", ">>>> existing"} {
		if !strings.Contains(string(payload), want) {
			t.Fatalf("expected merged content to contain %q, got %q", want, payload)
		}
	}
}

func TestWriteFileWithStrategySkipLeavesOriginalUntouched(t *testing.T) {
	t.Parallel()

	target := filepath.Join(t.TempDir(), "cases", "PetsActions.scala")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(target, []byte("existing"), 0o644); err != nil {
		t.Fatalf("WriteFile(existing) error = %v", err)
	}

	result, err := WriteFileWithStrategy(target, []byte("generated"), 0o644, IfExistsSkip)
	if err != nil {
		t.Fatalf("WriteFileWithStrategy() error = %v", err)
	}
	if result.Status != ConflictStatusSkipped {
		t.Fatalf("expected skipped status, got %#v", result)
	}
	assertFileEquals(t, target, "existing")
}

func TestWriteFileWithStrategyOverwriteReplacesExistingFile(t *testing.T) {
	t.Parallel()

	target := filepath.Join(t.TempDir(), "cases", "PetsActions.scala")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(target, []byte("existing"), 0o644); err != nil {
		t.Fatalf("WriteFile(existing) error = %v", err)
	}

	result, err := WriteFileWithStrategy(target, []byte("generated"), 0o644, IfExistsOverwrite)
	if err != nil {
		t.Fatalf("WriteFileWithStrategy() error = %v", err)
	}
	if result.Status != ConflictStatusOverwritten {
		t.Fatalf("expected overwritten status, got %#v", result)
	}
	assertFileEquals(t, target, "generated")
}

func TestWriteFileWithStrategyOverwriteSkipsIdenticalContent(t *testing.T) {
	t.Parallel()

	target := filepath.Join(t.TempDir(), "cases", "PetsActions.scala")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	if err := os.WriteFile(target, []byte("same"), 0o644); err != nil {
		t.Fatalf("WriteFile(existing) error = %v", err)
	}

	result, err := WriteFileWithStrategy(target, []byte("same"), 0o644, IfExistsOverwrite)
	if err != nil {
		t.Fatalf("WriteFileWithStrategy() error = %v", err)
	}
	if result.Status != ConflictStatusSkipped {
		t.Fatalf("expected skipped status for identical overwrite, got %#v", result)
	}
	assertFileEquals(t, target, "same")
}

func TestWriteFileWithStrategyTreatsAFinalNewlineAsAChange(t *testing.T) {
	t.Parallel()

	for strategy, want := range map[string]ConflictStatus{
		IfExistsSuffix: ConflictStatusWritten,
		IfExistsMerge:  ConflictStatusConflict,
	} {
		t.Run(strategy, func(t *testing.T) {
			t.Parallel()

			target := writeExistingFile(t, "same")
			result, err := WriteFileWithStrategy(target, []byte("same\n"), 0o644, strategy)
			if err != nil {
				t.Fatalf("WriteFileWithStrategy() error = %v", err)
			}
			if result.Status != want {
				t.Fatalf("status = %q, want %q", result.Status, want)
			}
		})
	}
}

func TestWriteFileWithStrategySkipReportsIdenticalContentAsSkipped(t *testing.T) {
	t.Parallel()

	target := writeExistingFile(t, "same")
	result, err := WriteFileWithStrategy(target, []byte("same"), 0o644, IfExistsSkip)
	if err != nil {
		t.Fatalf("WriteFileWithStrategy() error = %v", err)
	}
	if result.Status != ConflictStatusSkipped {
		t.Fatalf("status = %q, want %q", result.Status, ConflictStatusSkipped)
	}
}

func TestWriteFileWithStrategyKeepsThePermissionsOfAnExistingFile(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("Windows has no executable bit")
	}

	for _, strategy := range []string{IfExistsMerge, IfExistsOverwrite} {
		t.Run(strategy, func(t *testing.T) {
			t.Parallel()

			target := writeExistingFile(t, "existing")
			if err := os.Chmod(target, 0o755); err != nil {
				t.Fatalf("Chmod() error = %v", err)
			}
			if _, err := WriteFileWithStrategy(target, []byte("generated"), 0o644, strategy); err != nil {
				t.Fatalf("WriteFileWithStrategy() error = %v", err)
			}
			assertPermissions(t, target, 0o755)
		})
	}
}

func TestWriteFileWithStrategyLeavesIdenticalContentUntouched(t *testing.T) {
	t.Parallel()

	for _, strategy := range []string{IfExistsSuffix, IfExistsMerge} {
		t.Run(strategy, func(t *testing.T) {
			t.Parallel()

			target := writeExistingFile(t, "same")
			written := backdate(t, target)

			result, err := WriteFileWithStrategy(target, []byte("same"), 0o644, strategy)
			if err != nil {
				t.Fatalf("WriteFileWithStrategy() error = %v", err)
			}
			if result.Status != ConflictStatusSkipped {
				t.Errorf("status = %q, want %q", result.Status, ConflictStatusSkipped)
			}
			assertFileEquals(t, target, "same")
			assertNotRewritten(t, target, written)
			if _, err := os.Stat(generatedSiblingPath(target)); !os.IsNotExist(err) {
				t.Errorf("stat of the generated sibling gave %v, want it not to exist", err)
			}
		})
	}
}

func TestWriteFileWithStrategySuffixLeavesAnIdenticalSiblingUntouched(t *testing.T) {
	t.Parallel()

	target := writeExistingFile(t, "existing")
	sibling := generatedSiblingPath(target)
	if err := os.WriteFile(sibling, []byte("generated"), 0o644); err != nil {
		t.Fatalf("WriteFile(sibling) error = %v", err)
	}
	targetWritten, siblingWritten := backdate(t, target), backdate(t, sibling)

	result, err := WriteFileWithStrategy(target, []byte("generated"), 0o644, IfExistsSuffix)
	if err != nil {
		t.Fatalf("WriteFileWithStrategy() error = %v", err)
	}
	if result.Status != ConflictStatusSkipped {
		t.Errorf("status = %q, want %q", result.Status, ConflictStatusSkipped)
	}
	assertFileEquals(t, target, "existing")
	assertFileEquals(t, sibling, "generated")
	assertNotRewritten(t, target, targetWritten)
	assertNotRewritten(t, sibling, siblingWritten)
}

func TestWriteFileWithStrategySuffixUpdatesAnOutdatedSibling(t *testing.T) {
	t.Parallel()

	target := writeExistingFile(t, "existing")
	sibling := generatedSiblingPath(target)
	if err := os.WriteFile(sibling, []byte("outdated"), 0o644); err != nil {
		t.Fatalf("WriteFile(sibling) error = %v", err)
	}

	result, err := WriteFileWithStrategy(target, []byte("generated"), 0o644, IfExistsSuffix)
	if err != nil {
		t.Fatalf("WriteFileWithStrategy() error = %v", err)
	}
	if result.Status != ConflictStatusWritten {
		t.Errorf("status = %q, want %q", result.Status, ConflictStatusWritten)
	}
	assertFileEquals(t, target, "existing")
	assertFileEquals(t, sibling, "generated")
}

// backdate gives the file at path a modification time in the past, so that a
// later write shows, and returns that time.
func backdate(t *testing.T, path string) time.Time {
	t.Helper()

	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatalf("Chtimes(%q) error = %v", path, err)
	}

	return past
}

func assertNotRewritten(t *testing.T, path string, written time.Time) {
	t.Helper()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat(%q) error = %v", path, err)
	}
	if !info.ModTime().Equal(written) {
		t.Errorf("%q was modified at %v, want %v", path, info.ModTime(), written)
	}
}

func TestWriteFileWithStrategyCreatesFilesWithTheGivenPermissions(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("Windows has no executable bit")
	}

	for _, mode := range []os.FileMode{0o644, 0o755} {
		t.Run(mode.String(), func(t *testing.T) {
			t.Parallel()

			reference := filepath.Join(t.TempDir(), "reference")
			if err := os.WriteFile(reference, nil, mode); err != nil {
				t.Fatalf("WriteFile(reference) error = %v", err)
			}
			want := permissions(t, reference)
			created := filepath.Join(t.TempDir(), "run.sh")
			edited := writeExistingFile(t, "existing")
			for _, target := range []string{created, edited} {
				if _, err := WriteFileWithStrategy(target, []byte("generated"), mode, IfExistsSuffix); err != nil {
					t.Fatalf("WriteFileWithStrategy() error = %v", err)
				}
			}

			assertPermissions(t, created, want)
			assertPermissions(t, generatedSiblingPath(edited), want)
		})
	}
}

// writeExistingFile writes content to a file of its own directory and returns
// its path.
func writeExistingFile(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "PetsActions.scala")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(%q) error = %v", path, err)
	}

	return path
}

func assertPermissions(t *testing.T, path string, want os.FileMode) {
	t.Helper()

	if got := permissions(t, path); got != want {
		t.Errorf("permissions of %q = %v, want %v", path, got, want)
	}
}

func permissions(t *testing.T, path string) os.FileMode {
	t.Helper()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat(%q) error = %v", path, err)
	}

	return info.Mode().Perm()
}

func assertFileEquals(t *testing.T, path string, want string) {
	t.Helper()

	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%q) error = %v", path, err)
	}
	if string(payload) != want {
		t.Fatalf("expected %q, got %q", want, payload)
	}
}

func TestGeneratedSiblingPathKeepsScalaCopiesOutOfTheBuild(t *testing.T) {
	t.Parallel()

	for path, want := range map[string]string{
		"cases/PetsActions.scala":      "cases/PetsActions.scala.generated",
		"resources/bodies/create.json": "resources/bodies/create.generated.json",
		"build.sbt":                    "build.generated.sbt",
		"LICENSE":                      "LICENSE.generated",
	} {
		if got := generatedSiblingPath(path); got != want {
			t.Errorf("generatedSiblingPath(%q) = %q, want %q", path, got, want)
		}
	}
}
