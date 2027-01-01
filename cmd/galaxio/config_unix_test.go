//go:build unix

package main

import (
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// TestWritePrivateKeepsTheModeOfWhatIsNoRegularFile holds that what is written
// to a pipe arrives and leaves the mode of the pipe alone.
//
// It calls writePrivate itself, with the reading end open beforehand and read
// afterwards, so that no open waits for another and no read runs while a writer
// closes. On macOS a command reading its settings from a pipe has been seen to
// wait for an end of file that never came, after a writer that had sent nothing
// and after one that had sent 256 KiB.
func TestWritePrivateKeepsTheModeOfWhatIsNoRegularFile(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "config.yaml")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	if err := os.Chmod(pipe, 0o644); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	reader, err := os.OpenFile(pipe, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatalf("open the reading end: %v", err)
	}
	defer func() { _ = reader.Close() }()
	const payload = "registry: local:/r\n"

	if err := writePrivate(pipe, []byte(payload)); err != nil {
		t.Fatalf("write: %v", err)
	}

	received, err := io.ReadAll(reader)
	if err != nil || string(received) != payload {
		t.Errorf("the pipe received %q, error %v", received, err)
	}
	if mode := modeOf(t, pipe); mode != 0o644 {
		t.Errorf("mode %v, want the mode kept", mode)
	}
}
