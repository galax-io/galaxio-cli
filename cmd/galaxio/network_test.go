package main

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const (
	releaseMetadata  = "api.github.com/repos/galax-io/galaxio-cli/releases/latest"
	releaseArchive   = "github.com/download/archive"
	releaseChecksums = "github.com/download/checksums.txt"
)

// trouble answers as next does, except for the one address it keeps silent
// about, or declares to be longer than a command reads. A silent address
// answers with an error of its own after an hour, so that a command without a
// limit fails its test instead of blocking it.
type trouble struct {
	next    http.RoundTripper
	silent  string
	tooLong string
}

func (tr trouble) RoundTrip(req *http.Request) (*http.Response, error) {
	target := req.URL.Host + req.URL.Path
	switch target {
	case tr.silent:
		select {
		case <-req.Context().Done():
			return nil, req.Context().Err()
		case <-time.After(time.Hour):
			return nil, errors.New("silent server gave up after an hour")
		}
	case tr.tooLong:
		response := respond(req, http.StatusOK, []byte("x"))
		response.ContentLength = 256<<20 + 1
		return response, nil
	case releaseMetadata:
		name := "galaxio_99.0.0_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz"
		if runtime.GOOS == "windows" {
			name = strings.TrimSuffix(name, ".tar.gz") + ".zip"
		}
		return respond(req, http.StatusOK, []byte(`{"tag_name":"v99.0.0","assets":[{"name":"`+name+
			`","browser_download_url":"https://`+releaseArchive+`"},{"name":"checksums.txt","browser_download_url":"https://`+releaseChecksums+`"}]}`)), nil
	case releaseArchive:
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(bytes.NewReader([]byte("x"))), ContentLength: 1, Request: req}, nil
	default:
		return tr.next.RoundTrip(req)
	}
}

// networkCase is one command and the address that gives it trouble.
type networkCase struct {
	name   string
	source string
	args   []string
	target string
	limit  time.Duration
}

const (
	rootPack     = rawHost + "/o/r/main/galaxio-pack.yaml"
	rootTemplate = rawHost + "/o/r/v1.0.0/tpl/galaxio-template.yaml"
	rootArchive  = codeHost + "/o/r/zip/refs/tags/v1.0.0"
)

func networkCases() []networkCase {
	list := []string{"template", "list", "--registry"}
	initialize := []string{"template", "init", "p/t", "--registry"}

	return []networkCase{
		{name: "list", source: "github:o/r", args: list, target: rootPack, limit: 2 * time.Minute},
		{name: "init", source: "github:o/r", args: initialize, target: rootTemplate, limit: 2 * time.Minute},
		{name: "validate", args: []string{"template", "validate", "github:o/r"}, target: rootPack, limit: 2 * time.Minute},
		{name: "doctor", source: "github:o/r", args: []string{"doctor", "--registry"}, target: rootPack, limit: 2 * time.Minute},
		{name: "archive of a version", source: "github:o/r", args: initialize, target: rootArchive, limit: 30 * time.Minute},
		{name: "archive of a ref", source: "github:o/r#dev", args: initialize, target: codeHost + "/o/r/zip/dev", limit: 30 * time.Minute},
		{name: "release metadata", args: []string{"update", "--dry-run"}, target: releaseMetadata, limit: 2 * time.Minute},
		{name: "release archive", args: []string{"update"}, target: releaseArchive, limit: 30 * time.Minute},
		{name: "release checksums", args: []string{"update"}, target: releaseChecksums, limit: 2 * time.Minute},
	}
}

// prepare gives the arguments of the case and the destination that must stay
// empty.
func (c networkCase) prepare(t *testing.T) ([]string, string) {
	t.Helper()

	args, destination := c.args, t.TempDir()
	if c.source != "" {
		args = append(append([]string{}, args...), registryOf(t, c.source))
	}
	if len(args) > 1 && args[1] == "init" {
		args = append(args, "-d", destination)
	}

	return args, destination
}

func assertNoResult(t *testing.T, code int, stdout string, stderr string, destination string, want string) {
	t.Helper()

	if code != exitRuntime || stdout != "" || !strings.Contains(stderr, want) {
		t.Errorf("exit %d, stdout %q, stderr %q, want exit %d and %q", code, stdout, stderr, exitRuntime, want)
	}
	if entries, err := os.ReadDir(destination); err != nil || len(entries) != 0 {
		t.Errorf("destination holds %d entries, %v", len(entries), err)
	}
}

func TestCommandsGiveUpOnASilentServer(t *testing.T) {
	for _, test := range networkCases() {
		t.Run(test.name, func(t *testing.T) {
			github := useFakeGitHub(t)
			github.pack("o/r", "main", "", "from main")
			github.pack("o/r", "dev", "", "from dev")
			github.pack("o/r", "v1.0.0", "", "from v1.0.0")
			http.DefaultTransport = trouble{next: github, silent: test.target}
			args, destination := test.prepare(t)

			synctest.Test(t, func(t *testing.T) {
				start := time.Now()

				code, stdout, stderr := runCLI(args...)

				if elapsed := time.Since(start); elapsed != test.limit {
					t.Errorf("command ran %s, want %s", elapsed, test.limit)
				}
				assertNoResult(t, code, stdout, stderr, destination, "GET https://"+test.target+": no complete response within "+test.limit.String())
			})
		})
	}
}

func TestCommandsRefuseAResponseOverTheLimit(t *testing.T) {
	for _, test := range networkCases() {
		t.Run(test.name, func(t *testing.T) {
			github := useFakeGitHub(t)
			github.pack("o/r", "main", "", "from main")
			github.pack("o/r", "dev", "", "from dev")
			github.pack("o/r", "v1.0.0", "", "from v1.0.0")
			http.DefaultTransport = trouble{next: github, tooLong: test.target}
			args, destination := test.prepare(t)

			code, stdout, stderr := runCLI(args...)

			assertNoResult(t, code, stdout, stderr, destination, "GET https://"+test.target+": response is larger than 256 MiB")
		})
	}
}
