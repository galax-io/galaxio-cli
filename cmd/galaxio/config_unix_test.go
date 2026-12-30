//go:build unix

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestTemplateConfigureKeepsTheModeOfWhatIsNoRegularFile(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "config.yaml")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	if err := os.Chmod(pipe, 0o644); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Setenv(configEnv, pipe)
	type read struct {
		payload string
		err     error
	}
	received := make(chan read, 1)
	go func() {
		opened := os.WriteFile(pipe, nil, 0)
		payload, err := os.ReadFile(pipe)
		received <- read{payload: string(payload), err: errors.Join(opened, err)}
	}()

	code, _, stderr := runCLI("template", "configure", "--registry", "local:/r")

	if code != exitOK {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	select {
	case saved := <-received:
		if saved.err != nil || !strings.Contains(saved.payload, "local:/r") {
			t.Errorf("the pipe received %q, error %v", saved.payload, saved.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("nothing came through the pipe")
	}
	if mode := modeOf(t, pipe); mode != 0o644 {
		t.Errorf("mode %v, want the mode kept", mode)
	}
}
