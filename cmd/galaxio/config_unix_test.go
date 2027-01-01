//go:build unix

package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestTemplateConfigureKeepsTheModeOfWhatIsNoRegularFile holds that a
// configuration kept in a device leaves the mode of the device alone.
//
// The device is the null device, so no end of the command waits for another
// program. Run as root a regression would change the mode of that device, so
// the test puts it back.
func TestTemplateConfigureKeepsTheModeOfWhatIsNoRegularFile(t *testing.T) {
	before := modeOf(t, os.DevNull)
	t.Cleanup(func() {
		if modeOf(t, os.DevNull) == before {
			return
		}
		if err := os.Chmod(os.DevNull, before); err != nil {
			t.Errorf("put the mode of %s back: %v", os.DevNull, err)
		}
	})
	t.Setenv(configEnv, os.DevNull)

	code, _, stderr := runCLI("template", "configure", "--registry", "local:/r")

	if code != exitOK {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if mode := modeOf(t, os.DevNull); mode != before {
		t.Errorf("mode %v, want %v", mode, before)
	}
}

// TestWritePrivateKeepsTheModeOfWhatIsNoRegularFile holds that what is written
// to a pipe arrives and leaves the mode of the pipe alone.
//
// It calls writePrivate itself, with the reading end open beforehand and read
// afterwards, so that no open waits for another and no read runs while a writer
// closes. On macOS a command reading its settings from a pipe has been seen to
// wait for an end of file that never came, after a writer that had sent nothing
// and after one that had sent 256 KiB.
//
// A writer that never closes fails the test instead of hanging it: on Linux by
// the deadline of the read, and on macOS, which gives a pipe no deadline,
// because the read does not block.
func TestWritePrivateKeepsTheModeOfWhatIsNoRegularFile(t *testing.T) {
	t.Parallel()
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
	if err := reader.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil && !errors.Is(err, os.ErrNoDeadline) {
		t.Fatalf("set the deadline of the read: %v", err)
	}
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
