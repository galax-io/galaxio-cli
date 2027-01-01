//go:build integration

package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// acceptanceSimulation runs every generated request once and fails on any that
// is refused.
const acceptanceSimulation = `package com.example.perf.live

import io.gatling.core.Predef._
import org.galaxio.gatling.config.SimulationConfig._
import com.example.perf.live.scenarios._

class Acceptance extends Simulation {
  setUp(
    AllScenario().inject(atOnceUsers(1)),
  ).protocols(httpProtocol)
    .maxDuration(testDuration)
    .assertions(global.failedRequests.count.is(0), global.successfulRequests.count.is(4))
}
`

// TestGeneratedProjectSendsTheAuthorizationOfTheRun generates a project from a
// collection with four kinds of authorization over the published template, and
// runs it with Gatling against a service that accepts only the values of the
// run. Without one of them the run stops before its first request.
//
// It runs only with GALAXIO_LIVE_GATLING=1, because it needs a JDK, sbt and the
// network.
func TestGeneratedProjectSendsTheAuthorizationOfTheRun(t *testing.T) {
	if os.Getenv("GALAXIO_LIVE_GATLING") != "1" {
		t.Skip("set GALAXIO_LIVE_GATLING=1 to run Gatling; it needs a JDK, sbt and the network")
	}
	for _, tool := range []string{"java", "sbt"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on the path: %v", tool, err)
		}
	}

	settings := map[string]string{
		"TOKEN":             "live-token",
		"ADMIN_NAME":        "anna",
		"ADMIN_PASS":        "live-pass",
		"X_API_KEY":         "live-key",
		"SIGNING_SECRET":    "live-signing-secret",
		"USER_ID":           "anna",
		"JWT_CLAIM_TEAM":    "live-team",
		"JWT_CLAIM_PIN":     "1234",
		"JWT_CLAIM_PROFILE": `{"name":"anna"}`,
	}
	var mu sync.Mutex
	var accepted []string
	var received int
	seen := func() ([]string, int) {
		mu.Lock()
		defer mu.Unlock()
		return slices.Sorted(slices.Values(accepted)), received
	}
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		received++
		if !authorized(r, settings) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		accepted = append(accepted, r.URL.Path)
	}))
	t.Cleanup(service.Close)

	bin := buildGalaxio(t)
	work := t.TempDir()
	project := filepath.Join(work, "project")
	folder := `{"name": "admin", "item": [` +
		postmanGet("basic", `"auth": `+postmanAuthOf("basic", "username", "{{adminName}}", "password", "{{adminPass}}")) + `, ` +
		postmanGet("key", `"auth": `+postmanAuthOf("apikey", "key", "X-API-Key", "value", "placeholder")) + `]}`
	onBaseURL := strings.NewReplacer(`"http://localhost/`, `"{{baseUrl}}/`,
		`"info":`, `"variable": [{"key": "baseUrl", "value": "http://localhost"}], "info":`)
	collection := writeInput(t, "live.json", onBaseURL.Replace(postmanCollectionOf(postmanAuthOf("bearer", "token", "placeholder"),
		postmanGet("bearer"),
		postmanGet("jwt", `"auth": `+postmanAuthOf("jwt", "algorithm", "HS256", "secret", "{{signingSecret}}", "payload",
			`{"sub": "{{userId}}", "team": "team-of-collection", "pin": 4921, "profile": {"name": "name-of-collection"}}`)),
		folder,
	)))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	t.Cleanup(cancel)

	generate := exec.CommandContext(ctx, bin, "generate", "postman", "--from", collection, "--dest", project, "--init",
		"--set", "Name=live", "--set", "NameWord=live", "--set", "BaseUrl="+service.URL)
	generate.Env = append(os.Environ(), "GALAXIO_CONFIG="+filepath.Join(work, "config.yaml"), "GALAXIO_CACHE_DIR="+filepath.Join(work, "cache"))
	if out, err := generate.CombinedOutput(); err != nil {
		t.Fatalf("galaxio generate: %v\n%s", err, out)
	}
	written, err := os.ReadFile(filepath.Join(project, "src/test/scala/com/example/perf/live/cases/AuthActions.scala"))
	if err != nil {
		t.Fatalf("read AuthActions: %v", err)
	}
	for _, literal := range []string{"team-of-collection", "4921", "name-of-collection"} {
		if strings.Contains(string(written), literal) {
			t.Errorf("AuthActions holds the claim value %q of the collection", literal)
		}
	}
	writeGenerateFile(t, project, "src/test/scala/com/example/perf/live/Acceptance.scala", acceptanceSimulation)

	console, err := runAcceptance(ctx, project, settings)
	if err != nil {
		t.Fatalf("sbt: %v\n%s", err, console)
	}
	got, before := seen()
	if want := []string{"/basic", "/bearer", "/jwt", "/key"}; !slices.Equal(got, want) {
		t.Errorf("accepted requests = %v, want %v\n%s", got, want, console)
	}

	delete(settings, "TOKEN")
	console, err = runAcceptance(ctx, project, settings)
	if err == nil || !strings.Contains(console, "Missing required simulation config value: token") {
		t.Errorf("sbt without TOKEN = %v, want the missing value named\n%s", err, console)
	}
	if _, after := seen(); after != before {
		t.Errorf("requests without TOKEN = %d, want none", after-before)
	}
}

// runAcceptance runs acceptanceSimulation of the project with sbt, with the
// settings and no other values of them in its environment.
func runAcceptance(ctx context.Context, project string, settings map[string]string) (string, error) {
	sbt := exec.CommandContext(ctx, "sbt", "-batch", "Gatling/testOnly com.example.perf.live.Acceptance")
	sbt.Dir = project
	sbt.Env = slices.DeleteFunc(os.Environ(), func(variable string) bool {
		name, _, _ := strings.Cut(variable, "=")
		return name == "TOKEN"
	})
	for name, value := range settings {
		sbt.Env = append(sbt.Env, name+"="+value)
	}
	console, err := sbt.CombinedOutput()

	return string(console), err
}

// authorized reports whether the request carries the authorization its path
// asks for, with the values of the run.
func authorized(r *http.Request, settings map[string]string) bool {
	switch r.URL.Path {
	case "/bearer":
		return r.Header.Get("Authorization") == "Bearer "+settings["TOKEN"]
	case "/basic":
		user, password, ok := r.BasicAuth()
		return ok && user == settings["ADMIN_NAME"] && password == settings["ADMIN_PASS"]
	case "/key":
		return r.Header.Get("X-API-Key") == settings["X_API_KEY"]
	case "/jwt":
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		return ok && signedFor(token, settings)
	default:
		return false
	}
}

// signedFor reports whether the token is an HS256 JWT signed with the secret of
// the run that carries the claims of the run.
func signedFor(token string, settings map[string]string) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return false
	}
	mac := hmac.New(sha256.New, []byte(settings["SIGNING_SECRET"]))
	mac.Write([]byte(parts[0] + "." + parts[1]))
	if parts[2] != base64.RawURLEncoding.EncodeToString(mac.Sum(nil)) {
		return false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	var claims struct {
		Subject string `json:"sub"`
		Team    string `json:"team"`
		Pin     int    `json:"pin"`
		Profile struct {
			Name string `json:"name"`
		} `json:"profile"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return false
	}

	return claims.Subject == settings["USER_ID"] && claims.Team == settings["JWT_CLAIM_TEAM"] &&
		strconv.Itoa(claims.Pin) == settings["JWT_CLAIM_PIN"] && claims.Profile.Name == "anna"
}
