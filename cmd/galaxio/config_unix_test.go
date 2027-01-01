//go:build unix

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// TestTemplateConfigureKeepsTheModeOfWhatIsNoRegularFile holds that a
// configuration kept in a device leaves the permission bits of the device alone.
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

// TestSaveConfigKeepsTheModeOfWhatIsNoRegularFile holds that settings saved
// into a pipe arrive and leave the permission bits of the pipe alone.
//
// It calls saveConfig, with the reading end open beforehand and read
// afterwards, so that no open waits for another and no read runs while a writer
// closes. On macOS a command reading its settings from a pipe has been seen to
// wait for an end of file that never came, after a writer that had sent nothing
// and after one that had sent 256 KiB.
//
// The pipe is read through its descriptor, without blocking. A writer left open
// then gives an error at once instead of the end of the file, before a garbage
// collection can close the forgotten file.
func TestSaveConfigKeepsTheModeOfWhatIsNoRegularFile(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "config.yaml")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	if err := os.Chmod(pipe, 0o644); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	reader, err := syscall.Open(pipe, syscall.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatalf("open the reading end: %v", err)
	}
	defer func() { _ = syscall.Close(reader) }()
	t.Setenv(configEnv, pipe)

	if err := saveConfig(config{Template: templateConfig{Registry: "local:/r"}}); err != nil {
		t.Fatalf("save: %v", err)
	}

	received := make([]byte, 128)
	length, err := syscall.Read(reader, received)
	if err != nil {
		t.Fatalf("read the pipe: %v", err)
	}
	if got, want := string(received[:length]), "template:\n    registry: local:/r\n"; got != want {
		t.Errorf("the pipe received %q, want %q", got, want)
	}
	if length, err := syscall.Read(reader, received); length != 0 || err != nil {
		t.Errorf("after the settings: %d bytes, error %v, want the end of the file", length, err)
	}
	if mode := modeOf(t, pipe); mode != 0o644 {
		t.Errorf("mode %v, want the mode kept", mode)
	}
}
