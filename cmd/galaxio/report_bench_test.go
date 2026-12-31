package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/galax-io/galaxio-cli/internal/report/reporttest"
)

// The logs BenchmarkReport reads: about 8 MiB of the recorded text run replayed,
// and a binary log of this many rounds.
const (
	speedTextSize     = 8 << 20
	speedBinaryRounds = 20_000
	speedRecording    = "../../internal/report/testdata/corpus/gatling/3.12.0/simulation.log"
)

// BenchmarkReport measures the report command from a log on disk to its output,
// printed and exported, in both log formats.
//
// scripts/check-speed.sh builds this file with the sources of the base of a
// change and of the last release, so it uses only execute, the reporttest package
// and the recording, which the script takes from the change.
func BenchmarkReport(b *testing.B) {
	logs := []struct {
		name string
		log  []byte
	}{
		{name: "text", log: speedTextLog(b)},
		{name: "binary", log: reporttest.BinaryLog(speedBinaryRounds)},
	}

	outputs := []struct {
		name string
		args []string
	}{
		{name: "print"},
		{name: "export", args: []string{"-o", "stats,global_stats", "--overwrite"}},
	}

	for _, log := range logs {
		dir := b.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "simulation.log"), log.log, 0o600); err != nil {
			b.Fatalf("write the %s log: %v", log.name, err)
		}

		for _, output := range outputs {
			args := append([]string{"report", "gatling", dir}, output.args...)

			b.Run(log.name+"-"+output.name, func(b *testing.B) {
				var stderr bytes.Buffer

				b.ReportAllocs()
				b.SetBytes(int64(len(log.log)))

				for b.Loop() {
					stderr.Reset()

					if code := execute(args, io.Discard, &stderr); code != 0 {
						b.Fatalf("exit code %d: %s", code, &stderr)
					}
				}
			})
		}
	}
}

func speedTextLog(b *testing.B) []byte {
	b.Helper()

	recording, err := os.ReadFile(speedRecording)
	if err != nil {
		b.Fatalf("read the recording: %v", err)
	}

	header, body, err := reporttest.Split(recording)
	if err != nil {
		b.Fatalf("split the recording: %v", err)
	}

	log, err := io.ReadAll(reporttest.Replay(header, body, speedTextSize/len(body)))
	if err != nil {
		b.Fatalf("replay the recording: %v", err)
	}

	return log
}
