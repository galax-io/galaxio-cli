//go:build unix

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestASecondInterruptEndsWorkThatIgnoresTheFirst(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "galaxio")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	fifo := filepath.Join(t.TempDir(), "spec.yaml")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatalf("make fifo: %v", err)
	}
	command := exec.Command(binary, "generate", "swagger", "--from", fifo, "--dest", t.TempDir())
	if err := command.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	ended := make(chan error, 1)
	go func() { ended <- command.Wait() }()
	opened := make(chan *os.File, 1)
	go func() {
		if writer, err := os.OpenFile(fifo, os.O_WRONLY, 0); err == nil {
			opened <- writer
		}
	}()
	select {
	case writer := <-opened:
		defer func() { _ = writer.Close() }()
	case err := <-ended:
		t.Fatalf("the command ended before it read its input: %v", err)
	case <-time.After(10 * time.Second):
		_ = command.Process.Kill()
		t.Fatal("the command never read its input")
	}

	deadline := time.After(10 * time.Second)
	for {
		_ = command.Process.Signal(os.Interrupt)
		select {
		case err := <-ended:
			t.Logf("the command ended: %v", err)
			return
		case <-time.After(100 * time.Millisecond):
		case <-deadline:
			_ = command.Process.Kill()
			t.Fatalf("the command still runs after repeated interrupts: %v", <-ended)
		}
	}
}
