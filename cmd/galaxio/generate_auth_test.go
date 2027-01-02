package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const authActions = "cases/AuthActions.scala"

// httpbinRecording is a HAR that Chromium 159 recorded, through the recordHar
// of Playwright 1.63.0, against httpbin 0.10.4 (PyPI, MIT or ISC), the demo
// service with its schema at /spec.json. The tokens and the password in it are
// made up.
const httpbinRecording = generateData + "httpbin.har"

// vendorCollections holds Postman collections that their vendors publish, byte
// for byte. Its README.md names the source, the commit and the licence of each.
const vendorCollections = "testdata/collections/"

var spaces = regexp.MustCompile(` +`)

// squash collapses the spaces that align the generated code.
func squash(content string) string {
	return spaces.ReplaceAllString(content, " ")
}

// postmanCollectionOf returns a collection v2.1 with the given items and the
// given authorization of the collection, none when it is empty.
func postmanCollectionOf(auth string, items ...string) string {
	if auth != "" {
		auth = `"auth": ` + auth + `, `
	}

	return `{"info": {"name": "shop", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"}, ` +
		auth + `"item": [` + strings.Join(items, ", ") + `]}`
}

// postmanGet returns a request of a collection for the path of its name, with
// the given fields of the request.
func postmanGet(name string, fields ...string) string {
	request := append([]string{`"method": "GET"`, `"url": "http://localhost/` + name + `"`}, fields...)

	return `{"name": ` + strconv.Quote(name) + `, "request": {` + strings.Join(request, ", ") + `}}`
}

// postmanAuthOf returns the authorization of the given type with the values of
// its attributes, in pairs of a key and a value.
func postmanAuthOf(kind string, attributes ...string) string {
	var list []string
	for i := 0; i+1 < len(attributes); i += 2 {
		list = append(list, `{"key": `+strconv.Quote(attributes[i])+`, "value": `+strconv.Quote(attributes[i+1])+`}`)
	}

	return `{"type": ` + strconv.Quote(kind) + `, ` + strconv.Quote(kind) + `: [` + strings.Join(list, ", ") + `]}`
}

func generatePostman(t *testing.T, collection string) (map[string]string, string) {
	t.Helper()

	return generateSources(t, "postman", writeInput(t, "shop.json", collection))
}

func assertLacks(t *testing.T, name string, content string, unwanted ...string) {
	t.Helper()

	for _, current := range unwanted {
		if strings.Contains(content, current) {
			t.Errorf("%s = %q, want no %q in it", name, content, current)
		}
	}
}

func settingsWarning(lines ...string) string {
	names := make([]string, 0, len(lines))
	for _, line := range lines {
		name, _, _ := strings.Cut(line, " = ")
		names = append(names, name)
	}
	all := append(slices.Clone(lines), maskingLine(names...))

	return "warning: the authorization needs gatling-picatinny and these lines in simulation.conf: " + strings.Join(all, "; ") + "\n"
}

// maskingLine is the line that keeps the values of settings out of the log.
func maskingLine(settings ...string) string {
	quoted := make([]string, 0, len(settings))
	for _, setting := range settings {
		quoted = append(quoted, strconv.Quote(setting))
	}
	const key = "picatinny.redaction.additionalSensitiveKeys"

	return key + " = ${?" + key + "} [" + strings.Join(quoted, ", ") + "]"
}

func TestGeneratePostmanLeavesAPlaceForABearerToken(t *testing.T) {
	isolateCLI(t)

	files, stderr := generatePostman(t, postmanCollectionOf(
		postmanAuthOf("bearer", "token", "literal-bearer-value"), postmanGet("orders")))

	assertContains(t, "actions", files["cases/DefaultActions.scala"], `.header("Authorization", "Bearer #{token}")`)
	assertContains(t, "AuthActions", squash(files[authActions]),
		"import org.galaxio.gatling.config.SimulationConfig.getStringParam\n",
		` private val token = getStringParam("token")`+"\n",
		" // Put your own way of getting a token here.\n val authorize = exec(\n",
		` "token" -> token,`+"\n")
	assertContains(t, "scenario", files["scenarios/DefaultScenario.scala"],
		"    .exec(AuthActions.authorize)\n    .exec(chain)\n")
	assertNoFile(t, files, "feeders/")
	if want := settingsWarning("token = ${?TOKEN}"); stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestGeneratePostmanNamesASettingAfterItsVariable(t *testing.T) {
	isolateCLI(t)

	files, stderr := generatePostman(t, postmanCollectionOf(
		postmanAuthOf("bearer", "token", "{{service_user_PAT}}"), postmanGet("orders")))

	assertContains(t, "actions", files["cases/DefaultActions.scala"], `.header("Authorization", "Bearer #{serviceUserPat}")`)
	assertContains(t, "AuthActions", squash(files[authActions]), `getStringParam("serviceUserPat")`)
	if want := settingsWarning("serviceUserPat = ${?SERVICE_USER_PAT}"); stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestGeneratePostmanSendsEveryKindOfAuthorization(t *testing.T) {
	isolateCLI(t)

	for _, tt := range []struct {
		name     string
		auth     string
		want     string
		settings []string
	}{
		{
			name:     "basic",
			auth:     postmanAuthOf("basic", "username", "anna", "password", "literal-password"),
			want:     `.basicAuth("#{basicUsername}", "#{basicPassword}")`,
			settings: []string{"basicUsername = ${?BASIC_USERNAME}", "basicPassword = ${?BASIC_PASSWORD}"},
		},
		{
			name:     "basic with variables",
			auth:     postmanAuthOf("basic", "username", "{{adminName}}", "password", "{{adminPass}}"),
			want:     `.basicAuth("#{adminName}", "#{adminPass}")`,
			settings: []string{"adminName = ${?ADMIN_NAME}", "adminPass = ${?ADMIN_PASS}"},
		},
		{
			name:     "an API key in a header",
			auth:     postmanAuthOf("apikey", "key", "X-API-Key", "value", "literal-key"),
			want:     `.header("X-API-Key", "#{xApiKey}")`,
			settings: []string{"xApiKey = ${?X_API_KEY}"},
		},
		{
			name:     "an API key in the query",
			auth:     postmanAuthOf("apikey", "key", "api_key", "value", "{{serviceKey}}", "in", "query"),
			want:     `.queryParam("api_key", "#{serviceKey}")`,
			settings: []string{"serviceKey = ${?SERVICE_KEY}"},
		},
		{
			name:     "OAuth 2.0",
			auth:     postmanAuthOf("oauth2", "accessToken", "literal-access-token"),
			want:     `.header("Authorization", "Bearer #{token}")`,
			settings: []string{"token = ${?TOKEN}"},
		},
		{
			name:     "OAuth 2.0 without a prefix",
			auth:     postmanAuthOf("oauth2", "headerPrefix", ""),
			want:     `.header("Authorization", "#{token}")`,
			settings: []string{"token = ${?TOKEN}"},
		},
		{
			name:     "OAuth 2.0 with a prefix of its own",
			auth:     postmanAuthOf("oauth2", "headerPrefix", "Token "),
			want:     `.header("Authorization", "Token #{token}")`,
			settings: []string{"token = ${?TOKEN}"},
		},
		{
			name:     "OAuth 2.0 in the query",
			auth:     postmanAuthOf("oauth2", "addTokenTo", "queryParams"),
			want:     `.queryParam("access_token", "#{token}")`,
			settings: []string{"token = ${?TOKEN}"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			files, stderr := generatePostman(t, postmanCollectionOf(tt.auth, postmanGet("orders")))

			assertContains(t, "actions", files["cases/DefaultActions.scala"], tt.want)
			if want := settingsWarning(tt.settings...); stderr != want {
				t.Errorf("stderr = %q, want %q", stderr, want)
			}
		})
	}
}

func TestGeneratePostmanInheritsAndCancelsAuthorization(t *testing.T) {
	isolateCLI(t)

	folder := `{"name": "admin", "auth": ` + postmanAuthOf("basic") + `, "item": [` + postmanGet("users") + `]}`
	files, _ := generatePostman(t, postmanCollectionOf(postmanAuthOf("bearer", "token", "abc"),
		postmanGet("orders"),
		postmanGet("open", `"auth": {"type": "noauth"}`),
		postmanGet("twice", `"header": [{"key": "authorization", "value": "Token literal-manual-value"}]`),
		folder,
	))

	root := files["cases/DefaultActions.scala"]
	assertContains(t, "actions", root, `.header("Authorization", "Bearer #{token}")`)
	assertLacks(t, "actions", root, "Token ", `"authorization"`)
	if got := strings.Count(root, `"Authorization"`); got != 2 {
		t.Errorf("the requests with a token = %d, want 2 of 3", got)
	}
	assertContains(t, "admin", files["cases/AdminActions.scala"], `.basicAuth("#{basicUsername}", "#{basicPassword}")`)
	assertContains(t, "all", files["scenarios/AllScenario.scala"],
		"import com.example.perf.cases._\n", "    .exec(AuthActions.authorize)\n    .exec(new ")
	if got := strings.Count(files["scenarios/AllScenario.scala"], "authorize"); got != 1 {
		t.Errorf("authorize in AllScenario = %d, want once", got)
	}
	for _, scenario := range []string{"scenarios/DefaultScenario.scala", "scenarios/AdminScenario.scala"} {
		assertContains(t, scenario, files[scenario], "    .exec(AuthActions.authorize)\n    .exec(chain)\n")
		assertLacks(t, scenario, files[scenario], "chain: ChainBuilder = exec(AuthActions")
	}
}

func TestGeneratePostmanKeepsTheNamesOfTheSettingsApart(t *testing.T) {
	isolateCLI(t)

	files, _ := generatePostman(t, postmanCollectionOf(postmanAuthOf("bearer"),
		`{"name": "login", "request": {"method": "POST", "url": "http://localhost/login?next={{accessToken}}",
  "header": [{"key": "Content-Type", "value": "application/x-www-form-urlencoded"}],
  "body": {"mode": "urlencoded", "urlencoded": [{"key": "token", "value": "literal-form-value"}]}}}`,
		postmanGet("orders", `"auth": `+postmanAuthOf("bearer", "token", "{{accessToken}}")),
	))

	actions := files["cases/DefaultActions.scala"]
	assertContains(t, "actions", actions,
		`.queryParam("next", "#{accessToken}")`, `.formParam("token", "#{loginToken}")`)
	values := files["feeders/DefaultFeeder.scala"]
	assertContains(t, "values", values, `"loginToken"`)
	assertLacks(t, "values", values, `"accessToken"`, `"token" ->`)
}

func TestGenerateAuthActionsCompilesWithAnyVariable(t *testing.T) {
	isolateCLI(t)

	files, _ := generatePostman(t, postmanCollectionOf("",
		postmanGet("a", `"auth": `+postmanAuthOf("basic", "username", "{{jwt}}", "password", "{{exec}}")),
		postmanGet("b", `"auth": `+postmanAuthOf("bearer", "token", "{{authorize}}")),
		postmanGet("c", `"auth": `+postmanAuthOf("apikey", "key", "X-Type", "value", "{{type}}")),
	))

	actions := squash(files[authActions])
	for _, setting := range []string{"jwt", "exec", "authorize", "type"} {
		assertContains(t, "AuthActions", actions,
			"private val "+setting+`Value = getStringParam("`+setting+`")`, `"`+setting+`" -> `+setting+"Value,")
	}
}

func TestGenerateHARLeavesAPlaceForTheAuthorization(t *testing.T) {
	isolateCLI(t)

	entry := func(path string, name string, value string) string {
		return `{"request": {"method": "GET", "url": "http://localhost/` + path + `", "headers": [{"name": ` + strconv.Quote(name) +
			`, "value": ` + strconv.Quote(value) + `}]}, "response": {"status": 200}}`
	}
	input := writeInput(t, "shop.har", `{"log": {"version": "1.2", "entries": [`+strings.Join([]string{
		entry("bearer", "Authorization", "Bearer literal-har-bearer"),
		entry("basic", "Authorization", "Basic bGl0ZXJhbC1oYXItYmFzaWM="),
		entry("token", "authorization", "Token literal-har-token"),
		entry("digest", "Authorization", `Digest username="literal-har-user"`),
	}, ", ")+`]}}`)

	files, stderr := generateSources(t, "har", input)

	assertContains(t, "actions", files["cases/LocalhostActions.scala"],
		`.header("Authorization", "Bearer #{token}")`,
		`.basicAuth("#{basicUsername}", "#{basicPassword}")`,
		`.header("authorization", "Token #{token}")`)
	assertContains(t, "AuthActions", squash(files[authActions]), `getStringParam("token")`, `getStringParam("basicPassword")`)
	assertContains(t, "scenario", files["scenarios/LocalhostScenario.scala"], "    .exec(AuthActions.authorize)\n")
	want := "warning: GET /token: another credential than before takes the setting token\n" +
		"warning: GET /digest: the digest authorization is not generated\n" +
		settingsWarning("token = ${?TOKEN}", "basicUsername = ${?BASIC_USERNAME}", "basicPassword = ${?BASIC_PASSWORD}")
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestGenerateHARLeavesAPlaceForTheAuthorizationOfARecording(t *testing.T) {
	isolateCLI(t)

	files, stderr := generateSources(t, "har", httpbinRecording)

	actions := files["cases/Request127001Actions.scala"]
	assertContains(t, "actions", actions,
		`.header("Authorization", "Bearer #{token}")`,
		`.basicAuth("#{basicUsername}", "#{basicPassword}")`,
		`.header("Authorization", "Token #{token}")`)
	assertContains(t, "AuthActions", squash(files[authActions]),
		`getStringParam("token")`, `getStringParam("basicUsername")`, `getStringParam("basicPassword")`)
	assertLacks(t, "values", files["feeders/Request127001Feeder.scala"], `"authorization"`)
	basic := base64.StdEncoding.EncodeToString([]byte("anna:demo-pass"))
	for path, content := range files {
		assertLacks(t, path, content, "demo-token", basic)
	}
	want := settingsWarning("token = ${?TOKEN}", "basicUsername = ${?BASIC_USERNAME}", "basicPassword = ${?BASIC_PASSWORD}")
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestGeneratePostmanLeavesAPlaceForTheAuthorizationOfAVendorCollection(t *testing.T) {
	isolateCLI(t)

	for _, tt := range []struct {
		name       string
		collection string
		authorize  []string
		requests   map[string]int
		settings   []string
		literal    string
		unsigned   bool
	}{
		{
			name:       "a bearer token",
			collection: "sailpoint/sailpoint-api-nerm-v2025.json",
			authorize:  []string{`private val accessToken = getStringParam("accessToken")`},
			requests:   map[string]int{`.header("Authorization", "Bearer #{accessToken}")`: 5},
			settings:   []string{"accessToken = ${?ACCESS_TOKEN}"},
		},
		{
			name:       "an API key",
			collection: "adyen/BalanceControlService-v2.json",
			authorize:  []string{`private val xApiKey = getStringParam("xApiKey")`},
			requests:   map[string]int{`.header("X-API-Key", "#{xApiKey}")`: 3},
			settings:   []string{"xApiKey = ${?X_API_KEY}"},
		},
		{
			name:       "OAuth 2.0, and basic on one request",
			collection: "docusign/monitor-collection.json",
			authorize: []string{
				`private val token = getStringParam("token")`,
				`private val integrationKey = getStringParam("integrationKey")`,
				`private val clientSecret = getStringParam("clientSecret")`,
			},
			requests: map[string]int{
				`.header("Authorization", "Bearer #{token}")`:        4,
				`.basicAuth("#{integrationKey}", "#{clientSecret}")`: 1,
			},
			settings: []string{"token = ${?TOKEN}", "integrationKey = ${?INTEGRATION_KEY}", "clientSecret = ${?CLIENT_SECRET}"},
		},
		{
			name:       "a JWT signed in a header",
			collection: "codyfight/codyfight_bots.postman_collection.json",
			authorize: []string{
				`private val jwtToken = jwt("HS256", getStringParam("secret")).defaultHeader`,
				`.payload("{}")`,
				`val authorize = exec(_.setJwt(jwtToken, "jwt"))`,
			},
			requests: map[string]int{`.header("Authorization", "Bearer #{jwt}")`: 9},
			settings: []string{"secret = ${?SECRET}"},
		},
		{
			name:       "basic with a user name written out, and a JWT in the query",
			collection: "shopgate/collection.json",
			authorize: []string{
				`private val basicUsername = getStringParam("basicUsername")`,
				`private val swApiKey = getStringParam("swApiKey")`,
				`private val jwtToken = jwt("HS256", getStringParam("sgApiKey")).defaultHeader`,
				`.payload("{\"customer_id\":\"#{genCustomer1Num}\"}")`,
			},
			requests: map[string]int{
				`.basicAuth("#{basicUsername}", "#{swApiKey}")`: 32,
				`.queryParam("token", "#{jwt}")`:                2,
			},
			settings: []string{
				"basicUsername = ${?BASIC_USERNAME}", "swApiKey = ${?SW_API_KEY}",
				"genCustomer1Num = ${?GEN_CUSTOMER1_NUM}", "sgApiKey = ${?SG_API_KEY}",
			},
			literal: "demo",
		},
		{
			name:       "a JWT block without a secret beside a header",
			collection: "medplum/medplum.postman_collection.json",
			authorize:  []string{`private val authorization = getStringParam("authorization")`},
			requests:   map[string]int{`.header("Authorization", "#{authorization}")`: 18},
			settings:   []string{"authorization = ${?AUTHORIZATION}"},
			unsigned:   true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input := vendorCollections + tt.collection
			destination := t.TempDir()

			code, stdout, stderr := runCLI("generate", "postman", "--from", input, "--dest", destination)

			if code != exitOK {
				t.Fatalf("generate exited %d and reported %q", code, stderr)
			}
			texts := map[string]string{"stdout": strings.ReplaceAll(stdout, destination, ""), "stderr": stderr}
			var actions strings.Builder
			for path := range renderedProject(t, destination) {
				texts[path] = readGenerated(t, destination, path)
				if strings.HasPrefix(path, "cases/") {
					actions.WriteString(texts[path])
				}
			}
			assertContains(t, "AuthActions", squash(texts[authActions]), tt.authorize...)
			for line, want := range tt.requests {
				if got := strings.Count(actions.String(), line); got != want {
					t.Errorf("requests with %s = %d, want %d", line, got, want)
				}
			}
			if want := settingsWarning(tt.settings...); stderr != want {
				t.Errorf("stderr = %q, want %q", stderr, want)
			}
			if tt.literal != "" {
				source, err := os.ReadFile(input)
				if err != nil {
					t.Fatalf("read the collection: %v", err)
				}
				assertContains(t, "collection", string(source), strconv.Quote(tt.literal))
				for name, text := range texts {
					assertLacks(t, name, text, tt.literal)
				}
			}
			if tt.unsigned {
				for name, text := range texts {
					assertLacks(t, name, text, "jwt(", "setJwt", "#{jwt")
				}
			}
		})
	}
}

func TestGeneratePostmanSignsAJWTBearerToken(t *testing.T) {
	isolateCLI(t)

	for _, tt := range []struct {
		name     string
		auth     string
		request  string
		code     []string
		settings []string
	}{
		{
			name:    "HMAC with a variable among the claims",
			auth:    postmanAuthOf("jwt", "algorithm", "HS256", "secret", "literal-jwt-secret", "payload", `{"sub": "{{userId}}"}`),
			request: `.header("Authorization", "Bearer #{jwt}")`,
			code: []string{
				`private val jwtToken = jwt("HS256", getStringParam("jwtSecret")).defaultHeader`,
				`.payload("{\"sub\":\"#{userId}\"}")`,
				`.exec(_.setJwt(jwtToken, "jwt"))`,
				`private val userId = getStringParam("userId")`,
			},
			settings: []string{"userId = ${?USER_ID}", "jwtSecret = ${?JWT_SECRET}"},
		},
		{
			name:     "a header of its own, in the query",
			auth:     postmanAuthOf("jwt", "algorithm", "HS512", "secret", "{{signingKey}}", "header", `{"kid": "k1"}`, "addTokenTo", "queryParam"),
			request:  `.queryParam("token", "#{jwt}")`,
			code:     []string{`jwt("HS512", getStringParam("signingKey"))`, `.header("{\"alg\":\"HS512\",\"kid\":\"k1\"}")`, `.payload("{}")`},
			settings: []string{"signingKey = ${?SIGNING_KEY}"},
		},
		{
			name:     "no prefix",
			auth:     postmanAuthOf("jwt", "secret", "literal-jwt-secret", "headerPrefix", ""),
			request:  `.header("Authorization", "#{jwt}")`,
			code:     []string{`jwt("HS256", getStringParam("jwtSecret"))`},
			settings: []string{"jwtSecret = ${?JWT_SECRET}"},
		},
		{
			name:     "RSA",
			auth:     postmanAuthOf("jwt", "algorithm", "RS256", "privateKey", "-----BEGIN PRIVATE KEY-----literal-rsa-key"),
			request:  `.header("Authorization", "Bearer #{jwt}")`,
			code:     []string{`jwt("RS256", JwtKeys.rsaPrivateKeyFromFile(getStringParam("jwtPrivateKeyFile")))`},
			settings: []string{"jwtPrivateKeyFile = ${?JWT_PRIVATE_KEY_FILE}"},
		},
		{
			name:    "a claim that is not registered",
			auth:    postmanAuthOf("jwt", "secret", "{{signingKey}}", "payload", `{"sub": "load", "pin": 4921, "team": "qa"}`),
			request: `.header("Authorization", "Bearer #{jwt}")`,
			code:    []string{`.payload("{\"sub\":\"load\",\"pin\":#{jwtClaimPin},\"team\":\"#{jwtClaimTeam}\"}")`},
			settings: []string{
				"jwtClaimPin = ${?JWT_CLAIM_PIN}", "jwtClaimTeam = ${?JWT_CLAIM_TEAM}", "signingKey = ${?SIGNING_KEY}",
			},
		},
		{
			name:     "elliptic curves",
			auth:     postmanAuthOf("jwt", "algorithm", "ES384", "privateKey", "literal-ec-key"),
			request:  `.header("Authorization", "Bearer #{jwt}")`,
			code:     []string{`jwt("ES384", JwtKeys.ecPrivateKeyFromFile(getStringParam("jwtPrivateKeyFile")))`},
			settings: []string{"jwtPrivateKeyFile = ${?JWT_PRIVATE_KEY_FILE}"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			files, stderr := generatePostman(t, postmanCollectionOf(tt.auth, postmanGet("orders")))

			assertContains(t, "actions", files["cases/DefaultActions.scala"], tt.request)
			assertContains(t, "AuthActions", squash(files[authActions]),
				append([]string{"import org.galaxio.gatling.utils.jwt._\n"}, tt.code...)...)
			if want := settingsWarning(tt.settings...); stderr != want {
				t.Errorf("stderr = %q, want %q", stderr, want)
			}
		})
	}
}

func TestGeneratePostmanSignsEachTokenOnce(t *testing.T) {
	isolateCLI(t)

	files, _ := generatePostman(t, postmanCollectionOf(postmanAuthOf("jwt", "secret", "{{key}}"),
		postmanGet("a"), postmanGet("b"),
		postmanGet("c", `"auth": `+postmanAuthOf("jwt", "secret", "{{key}}", "payload", `{"sub": "admin"}`)),
	))

	assertContains(t, "actions", files["cases/DefaultActions.scala"], `"Bearer #{jwt}"`, `"Bearer #{jwt2}"`)
	assertContains(t, "AuthActions", squash(files[authActions]), `val authorize = exec(_.setJwt(jwtToken, "jwt")).exec(_.setJwt(jwt2Token, "jwt2"))`)
	if got := strings.Count(files[authActions], "setJwt"); got != 2 {
		t.Errorf("signed tokens = %d, want 2", got)
	}
}

func TestGeneratePostmanWarnsAboutWhatItLeavesOut(t *testing.T) {
	isolateCLI(t)

	_, stderr := generatePostman(t, postmanCollectionOf("",
		postmanGet("a", `"auth": {"type": "digest", "digest": []}`),
		postmanGet("b", `"auth": {"type": "hawk", "hawk": []}`),
		postmanGet("c", `"auth": `+postmanAuthOf("oauth2", "tokenType", "MAC")),
		postmanGet("d", `"auth": `+postmanAuthOf("bearer", "token", "literal-one")),
		postmanGet("e", `"auth": `+postmanAuthOf("bearer", "token", "literal-two")),
		postmanGet("f", `"auth": `+postmanAuthOf("bearer", "token", "literal-two")),
	))

	want := "warning: GET http://localhost/a: the digest authorization is not generated\n" +
		"warning: GET http://localhost/b: the hawk authorization is not generated\n" +
		"warning: GET http://localhost/c: the oauth2 mac authorization is not generated\n" +
		"warning: GET http://localhost/e: another credential than before takes the setting token\n" +
		settingsWarning("token = ${?TOKEN}")
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestGenerateRepeatsNoSecretOfAnAuthorization(t *testing.T) {
	isolateCLI(t)

	collection := postmanCollectionOf(postmanAuthOf("bearer", "token", "secret-bearer"),
		postmanGet("a"),
		postmanGet("b", `"auth": `+postmanAuthOf("basic", "username", "secret-user", "password", "secret-password")),
		postmanGet("c", `"auth": `+postmanAuthOf("apikey", "key", "X-Key", "value", "secret-api-key")),
		postmanGet("d", `"auth": `+postmanAuthOf("oauth2", "accessToken", "secret-access", "clientSecret", "secret-client",
			"refreshToken", "secret-refresh", "password", "secret-grant-password", "username", "secret-grant-user")),
		postmanGet("e", `"auth": `+postmanAuthOf("jwt", "secret", "secret-jwt", "privateKey", "secret-private-key")),
		postmanGet("f", `"auth": `+postmanAuthOf("jwt", "secret", "s", "payload", `{"password": "secret-claim"}`)),
		postmanGet("g", `"header": [{"key": "Authorization", "value": "Basic secret-manual"}]`, `"auth": {"type": "noauth"}`),
	)
	secrets := []string{
		"secret-bearer", "secret-user", "secret-password", "secret-api-key", "secret-access", "secret-client",
		"secret-refresh", "secret-grant", "secret-jwt", "secret-private-key", "secret-claim", "secret-manual",
	}
	input := writeInput(t, "secrets.json", collection)

	for _, output := range []string{"text", "json"} {
		destination := t.TempDir()
		code, stdout, stderr := runCLI("generate", "postman", "--from", input, "--dest", destination, "-o", output)
		if code != exitOK {
			t.Fatalf("generate exited %d and reported %q", code, stderr)
		}
		texts := map[string]string{"stdout": stdout, "stderr": stderr}
		for path := range renderedProject(t, destination) {
			texts[path] = readGenerated(t, destination, path)
		}
		for name, text := range texts {
			assertLacks(t, name, text, secrets...)
		}
	}
}

func TestGenerateInitWritesTheSettingsIntoTheConfiguration(t *testing.T) {
	isolateCLI(t)

	registry, packRoot := writeGenerateInitTemplateCatalogFixture(t)
	writeGenerateFile(t, packRoot, "scala-sbt/files/src/test/resources/simulation.conf", "baseUrl = \"http://localhost\"\n")
	input := writeInput(t, "shop.json", postmanCollectionOf(postmanAuthOf("bearer"), postmanGet("orders")))
	destination := t.TempDir()

	code, stdout, stderr := runCLI("generate", "postman", "--from", input, "--dest", destination,
		"--init", "--registry", "local:"+registry, "--set", "Name=shop", "-o", "json")

	if code != exitOK {
		t.Fatalf("generate exited %d and reported %q", code, stderr)
	}
	if got, want := readGenerated(t, destination, "src/test/resources/simulation.conf"),
		"baseUrl = \"http://localhost\"\n\ntoken = ${?TOKEN}\n"+maskingLine("token")+"\n"; got != want {
		t.Errorf("simulation.conf = %q, want %q", got, want)
	}
	assertLacks(t, "stderr", stderr, "simulation.conf")
	var result generateOutput
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatalf("stdout = %q: %v", stdout, err)
	}
}

func TestGenerateInitWarnsWithoutAConfigurationInTheTemplate(t *testing.T) {
	isolateCLI(t)

	registry, _ := writeGenerateInitTemplateCatalogFixture(t)
	input := writeInput(t, "shop.json", postmanCollectionOf(postmanAuthOf("bearer"), postmanGet("orders")))
	destination := t.TempDir()

	code, _, stderr := runCLI("generate", "postman", "--from", input, "--dest", destination,
		"--init", "--registry", "local:"+registry, "--set", "Name=shop")

	if code != exitOK {
		t.Fatalf("generate exited %d and reported %q", code, stderr)
	}
	assertContains(t, "stderr", stderr, settingsWarning("token = ${?TOKEN}"))
	if _, err := os.Stat(filepath.Join(destination, "src", "test", "resources", "simulation.conf")); !os.IsNotExist(err) {
		t.Errorf("simulation.conf: %v, want none", err)
	}
}

func TestGenerateWarnsAboutAnAuthActionsThatStays(t *testing.T) {
	isolateCLI(t)

	input := writeInput(t, "shop.json", postmanCollectionOf(postmanAuthOf("bearer"), postmanGet("orders")))
	for _, tt := range []struct {
		strategy string
		want     string
	}{
		{strategy: "suffix", want: "warning: AuthActions.scala is kept and has no authorize: take it from AuthActions.scala.generated\n"},
		{strategy: "skip", want: "warning: AuthActions.scala is kept and has no authorize: generate it with --if-exists suffix\n"},
		{strategy: "overwrite"},
	} {
		t.Run(tt.strategy, func(t *testing.T) {
			destination := t.TempDir()
			writeGenerateFile(t, destination, authActions, "package com.example.perf.cases\n\nobject AuthActions {}\n")

			code, _, stderr := runCLI("generate", "postman", "--from", input, "--dest", destination, "--if-exists", tt.strategy)

			if code != exitOK {
				t.Fatalf("generate exited %d and reported %q", code, stderr)
			}
			if tt.want == "" {
				assertLacks(t, "stderr", stderr, "has no authorize")
				return
			}
			assertContains(t, "stderr", stderr, tt.want)
		})
	}
}
