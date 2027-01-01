//go:build unix

package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestTemplateConfigureKeepsTheModeOfWhatIsNoRegularFile holds that a setting
// written to a pipe arrives and leaves the mode of the pipe alone.
//
// The feeder must not come and go before the command reads: on macOS a command
// reading a pipe whose writer had opened it, written nothing and closed it has
// been seen to wait in read for an end of file that never came. So the feeder
// sends more comment lines than a pipe buffers, and cannot finish until the
// command is reading. The test holds a reading end from the start, so the
// command never waits to write, and what it wrote stays in the pipe until read.
func TestTemplateConfigureKeepsTheModeOfWhatIsNoRegularFile(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "config.yaml")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	if err := os.Chmod(pipe, 0o644); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Setenv(configEnv, pipe)
	reader, err := os.OpenFile(pipe, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatalf("open the reading end: %v", err)
	}
	defer func() { _ = reader.Close() }()
	fed := make(chan error, 1)
	go func() { fed <- os.WriteFile(pipe, bytes.Repeat([]byte("#\n"), 1<<17), 0) }()

	code, _, stderr := runCLI("template", "configure", "--registry", "local:/r")

	if code != exitOK {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	select {
	case err := <-fed:
		if err != nil {
			t.Fatalf("feed the pipe: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the command did not read the pipe")
	}
	saved, err := io.ReadAll(reader)
	if err != nil || !strings.Contains(string(saved), "local:/r") {
		t.Errorf("the pipe received %q, error %v", saved, err)
	}
	if mode := modeOf(t, pipe); mode != 0o644 {
		t.Errorf("mode %v, want the mode kept", mode)
	}
}
