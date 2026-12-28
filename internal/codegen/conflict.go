package codegen

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// IfExistsSuffix writes a sibling *.generated.* or *.scala.generated file when the target already exists.
	IfExistsSuffix = "suffix"
	// IfExistsMerge writes conflict markers into the existing target file.
	IfExistsMerge = "merge"
	// IfExistsSkip leaves the existing target untouched.
	IfExistsSkip = "skip"
	// IfExistsOverwrite replaces the existing target file completely.
	IfExistsOverwrite = "overwrite"
)

type ConflictStatus string

const (
	ConflictStatusWritten     ConflictStatus = "written"
	ConflictStatusSkipped     ConflictStatus = "skipped"
	ConflictStatusConflict    ConflictStatus = "conflict"
	ConflictStatusOverwritten ConflictStatus = "overwritten"
)

// ConflictResult reports how one file write was resolved.
type ConflictResult struct {
	Path        string
	WrittenPath string
	Status      ConflictStatus
}

// ValidateIfExistsStrategy validates supported conflict strategies.
func ValidateIfExistsStrategy(strategy string) error {
	switch strings.TrimSpace(strategy) {
	case IfExistsSuffix, IfExistsMerge, IfExistsSkip, IfExistsOverwrite:
		return nil
	default:
		return fmt.Errorf("unknown if-exists strategy %q", strategy)
	}
}

// WriteFileWithStrategy writes content to targetPath honoring the selected
// conflict strategy. A file that already holds content is skipped, and so is a
// *.generated sibling that does. A file it creates gets the permissions of mode;
// an existing file keeps its own.
func WriteFileWithStrategy(targetPath string, content []byte, mode os.FileMode, strategy string) (ConflictResult, error) {
	if err := ValidateIfExistsStrategy(strategy); err != nil {
		return ConflictResult{}, err
	}

	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return ConflictResult{}, err
	}

	existing, err := os.ReadFile(targetPath)
	if err != nil {
		if !os.IsNotExist(err) {
			return ConflictResult{}, err
		}
		if err := os.WriteFile(targetPath, content, mode); err != nil {
			return ConflictResult{}, err
		}
		return ConflictResult{Path: targetPath, WrittenPath: targetPath, Status: ConflictStatusWritten}, nil
	}

	skipped := ConflictResult{Path: targetPath, WrittenPath: targetPath, Status: ConflictStatusSkipped}
	if bytes.Equal(existing, content) {
		return skipped, nil
	}

	switch strategy {
	case IfExistsSuffix:
		return WriteSibling(targetPath, content, mode)
	case IfExistsMerge:
		merged := mergeConflictContent(content, existing)
		if err := os.WriteFile(targetPath, merged, mode); err != nil {
			return ConflictResult{}, err
		}
		return ConflictResult{Path: targetPath, WrittenPath: targetPath, Status: ConflictStatusConflict}, nil
	case IfExistsSkip:
		return skipped, nil
	case IfExistsOverwrite:
		if err := os.WriteFile(targetPath, content, mode); err != nil {
			return ConflictResult{}, err
		}
		return ConflictResult{Path: targetPath, WrittenPath: targetPath, Status: ConflictStatusOverwritten}, nil
	default:
		return ConflictResult{}, fmt.Errorf("unknown if-exists strategy %q", strategy)
	}
}

// WriteSibling writes content to the copy of targetPath and leaves targetPath as
// it is. A copy that already holds content is skipped.
func WriteSibling(targetPath string, content []byte, mode os.FileMode) (ConflictResult, error) {
	generatedPath := generatedSiblingPath(targetPath)
	if sibling, err := os.ReadFile(generatedPath); err == nil && bytes.Equal(sibling, content) {
		return ConflictResult{Path: targetPath, WrittenPath: targetPath, Status: ConflictStatusSkipped}, nil
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return ConflictResult{}, err
	}
	if err := os.WriteFile(generatedPath, content, mode); err != nil {
		return ConflictResult{}, err
	}

	return ConflictResult{Path: targetPath, WrittenPath: generatedPath, Status: ConflictStatusWritten}, nil
}

// generatedSiblingPath returns the path of the copy of a file. The copy of a
// Scala file is no Scala file: the project would have the same class twice.
func generatedSiblingPath(targetPath string) string {
	ext := filepath.Ext(targetPath)
	base := strings.TrimSuffix(targetPath, ext)
	if ext == "" || ext == ".scala" {
		return targetPath + ".generated"
	}
	return base + ".generated" + ext
}

func mergeConflictContent(generated []byte, existing []byte) []byte {
	var builder strings.Builder
	builder.WriteString("<<<< generated\n")
	builder.Write(generated)
	if len(generated) == 0 || generated[len(generated)-1] != '\n' {
		builder.WriteByte('\n')
	}
	builder.WriteString("====\n")
	builder.Write(existing)
	if len(existing) == 0 || existing[len(existing)-1] != '\n' {
		builder.WriteByte('\n')
	}
	builder.WriteString(">>>> existing\n")
	return []byte(builder.String())
}
