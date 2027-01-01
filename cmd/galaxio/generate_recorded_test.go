package main

import (
	"path/filepath"
	"strings"
	"testing"
)

const (
	harFormInput      = samples + "har-form.json"
	postmanFormsInput = samples + "postman-forms.json"
)

func TestGenerateHARSendsTheRecordedValues(t *testing.T) {
	isolateCLI(t)

	files, stderr := generateSources(t, "har", harFormInput)

	assertContains(t, "actions", files["cases/ShopExampleComActions.scala"],
		`  val getAnythingOrders = http("GET /anything/orders")
    .get("/anything/orders")
    .queryParam("status", "#{status}")
    .queryParam("limit", "#{limit}")
    .queryParam("tag", "#{tag}")
    .queryParam("tag", "#{getAnythingOrdersTag}")
    .header("Accept", "#{accept}")
    .header("Authorization", "Bearer #{token}")
    .header("Cookie", "sessionid=#{sessionid}; theme=#{theme}")
    .check(status is 200)
`,
		`    .formParam("user", "#{user}")
    .formParam("password", "#{password}")
    .formParam("csrftoken", "#{csrftoken}")
    .formParam("note", "#{note}")
    .asFormUrlEncoded
    .disableFollowRedirect
    .check(status is 302)
`,
		"    .formParam(\"title\", \"#{title}\")\n    .formUpload(\"photo\", \"#{photo}\")\n    .asMultipartForm\n",
		"    .header(\"Content-Type\", \"text/plain\")\n    .body(ElFileBody(\"bodies/postAnythingNotes.txt\"))\n    .check(status is 200)\n",
		"    .check(status is 404)\n")
	assertContains(t, "values", files["feeders/ShopExampleComFeeder.scala"],
		"      // GET /anything/orders, query \"status\": recorded in the HAR\n      \"status\" -> \"new one\",\n",
		"      \"tag\" -> \"a&b\",\n", "      \"getAnythingOrdersTag\" -> \"c\",\n",
		"      // GET /anything/search, query \"q\": recorded in the HAR\n      \"q\" -> \"café\",\n",
		"      // POST /status/302/login, form \"note\": recorded in the HAR\n      \"note\" -> \"a b&c=d\",\n",
		"      // TODO GET /anything/orders, cookie \"sessionid\": a secret, put your own\n      // \"sessionid\" -> \"\",\n",
		"      // POST /status/302/login, header \"X-Request\": recorded in the HAR\n      \"xRequest\" -> \"login #{1}\",\n")
	want := "warning: GET /anything/ping: recorded on auth.example.com, will be sent to baseUrl\n" + settingsWarning("token = ${?TOKEN}")
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestGenerateHARKeepsARecordedBodyButItsSecrets(t *testing.T) {
	isolateCLI(t)

	files, _ := generateSources(t, "har", harFormInput)

	const accounts = `{
  "item": "say \"#{expressionStart}hi}\"",
  "total": 10.5,
  "account": {
    "password": #{accountPassword.jsonStringify()},
    "name": "anna",
    "pin": null
  }
}
`
	if got := files["resources/bodies/postAnythingAccounts.json"]; got != accounts {
		t.Errorf("body = %q, want %q", got, accounts)
	}
	if got, want := files["resources/bodies/postAnythingNotes.txt"], "remember #{expressionStart}this} and ${that}\n"; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
}

func TestGeneratePostmanSendsTheValuesOfTheCollection(t *testing.T) {
	isolateCLI(t)

	files, stderr := generateSources(t, "postman", postmanFormsInput)

	assertContains(t, "actions", files["cases/ShopActions.scala"],
		`  val getOrder = http("GET /anything/orders/{orderId}/items/{itemId}")
    .get("/anything/orders/#{orderId}/items/#{itemId}")
`,
		"    .queryParam(\"page\", \"#{page}\")\n    .queryParam(\"cursor\", \"#{cursor}\")\n    .header(\"X-Trace\", \"trace-#{traceId}\")\n    .header(\"Authorization\", \"Bearer #{jwt}\")\n",
		"  val aBc = http(\"POST /anything/login\")\n    .post(\"/anything/login\")\n    .header(\"Authorization\", \"Bearer #{jwt}\")\n    .formParam(\"user\", \"#{customer}\")\n    .formParam(\"password\", \"#{password}\")\n    .asFormUrlEncoded\n",
		"    .formParam(\"title\", \"#{title}\")\n    .formUpload(\"photo\", \"#{photo}\")\n    .formUpload(\"scan\", \"#{scan}\")\n    .asMultipartForm\n",
		"    .get(\"http://localhost:8080/anything/full/#{id}\")\n    .queryParam(\"api_key\", \"#{apiKey}\")\n",
		"    .queryParam(\"X-Custom\", \"#{xCustom}\")\n",
		"    .basicAuth(\"#{basicUsername}\", \"#{basicPassword}\")\n")
	assertContains(t, "values", files["feeders/ShopFeeder.scala"],
		"      // GET /anything/orders, query \"status\": value from the collection\n      \"status\" -> \"new\",\n",
		"      // GET /anything/orders, query \"page\": value from the collection\n      \"page\" -> \"2\",\n",
		"      // TODO GET /anything/orders, query \"cursor\": the specification has no value\n      // \"cursor\" -> \"\",\n",
		"      // GET /anything/orders, header \"X-Trace\": value from the collection\n      \"traceId\" -> \"t-1\",\n",
		"      // GET /anything/orders/{orderId}/items/{itemId}, path \"orderId\": value from the collection\n      \"orderId\" -> \"42\",\n",
		"      // POST /anything/orders, body \"note\": value from the collection\n      \"expressionStart\" -> \"#{\",\n")
	if got, want := files["resources/bodies/createOrder.json"], `{
  "sku": #{sku.jsonStringify()},
  "quantity": #{quantity},
  "note": "for #{customer} #{expressionStart}x}",
  "password": #{password.jsonStringify()},
  "copy": #{jwt.jsonStringify()}
}
`; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
	assertContains(t, "AuthActions", files[authActions],
		`getStringParam("jwt")`, `getStringParam("basicUsername")`, `getStringParam("basicPassword")`, `getStringParam("xCustom")`)
	warnings := `warning: POST /anything/graphql: the graphql body is not generated
warning: POST /anything/import: the file body is not generated
warning: GET /anything/digest: the digest authorization is not generated
` + settingsWarning("jwt = ${?JWT}", "basicUsername = ${?BASIC_USERNAME}", "basicPassword = ${?BASIC_PASSWORD}", "xCustom = ${?X_CUSTOM}")
	if stderr != warnings {
		t.Errorf("stderr = %q, want %q", stderr, warnings)
	}
}

func TestGenerateRepeatsNoRecordedSecret(t *testing.T) {
	isolateCLI(t)

	for _, tt := range []struct {
		format  string
		input   string
		secrets []string
	}{
		{format: "har", input: harFormInput, secrets: []string{
			"har-bearer-value", "har-session-value", "har-theme-value", "har-api-key-value", "har-password-value", "har-csrf-value", "har-body-password",
		}},
		{format: "postman", input: postmanFormsInput, secrets: []string{
			"postman-jwt-value", "postman-body-password", "postman-form-password", "<password>", "postman-api-key-value",
			"postman-basic-password", "postman-cookie-value", "postman-theme-value", "postman-custom-key",
		}},
	} {
		t.Run(tt.format, func(t *testing.T) {
			files, stderr := generateSources(t, tt.format, tt.input)

			for _, secret := range tt.secrets {
				for path, content := range files {
					if strings.Contains(content, secret) {
						t.Errorf("%s has the secret %s", path, secret)
					}
				}
				if strings.Contains(stderr, secret) {
					t.Errorf("stderr has the secret %s", secret)
				}
			}
		})
	}
}

func TestGenerateRepeatsNoSecretOfARecordedArray(t *testing.T) {
	isolateCLI(t)

	input := writeInput(t, "array.har", `{"log": {"version": "1.2", "creator": {"name": "x", "version": "1"}, "entries": [{
  "request": {"method": "POST", "url": "http://localhost/accounts", "headers": [{"name": "Content-Type", "value": "application/json"}],
    "queryString": [], "postData": {"mimeType": "application/json", "text": "[{\"password\": \"har-array-password\"}]"}},
  "response": {"status": 200}}]}}`)

	files, stderr := generateSources(t, "har", input)

	for path, content := range files {
		if strings.Contains(content, "har-array-password") {
			t.Errorf("%s has the secret of the array", path)
		}
	}
	if strings.Contains(stderr, "har-array-password") {
		t.Error("stderr has the secret of the array")
	}
}

// TestGenerateRepeatsNoSecretBehindAVariable covers a variable of a collection
// that stands in a secret place only through a body or through another variable.
func TestGenerateRepeatsNoSecretBehindAVariable(t *testing.T) {
	isolateCLI(t)

	for _, tt := range []struct {
		name       string
		collection string
		secret     string
	}{
		{name: "a field of a JSON body", secret: "hidden-user-value", collection: `{
  "info": {"name": "shop", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
  "variable": [{"key": "userValue", "value": "hidden-user-value"}],
  "item": [{"name": "login", "request": {"method": "POST",
    "header": [{"key": "Content-Type", "value": "application/json"}],
    "body": {"mode": "raw", "raw": "{\"password\": \"{{userValue}}\"}"},
    "url": {"raw": "http://localhost/login?q={{userValue}}", "protocol": "http", "host": ["localhost"], "path": ["login"],
      "query": [{"key": "q", "value": "{{userValue}}"}]}}}]
}`},
		{name: "a variable inside a secret one", secret: "hidden-inner-value", collection: `{
  "info": {"name": "shop", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
  "variable": [{"key": "authHeader", "value": "Bearer {{inner}}"}, {"key": "inner", "value": "hidden-inner-value"}],
  "item": [{"name": "search", "request": {"method": "GET",
    "header": [{"key": "Authorization", "value": "{{authHeader}}"}],
    "url": {"raw": "http://localhost/search?q={{inner}}", "protocol": "http", "host": ["localhost"], "path": ["search"],
      "query": [{"key": "q", "value": "{{inner}}"}]}}}]
}`},
		{name: "the secret of a token that cannot be signed", secret: "hidden-user-value", collection: `{
  "info": {"name": "shop", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
  "variable": [{"key": "userValue", "value": "hidden-user-value"}],
  "item": [{"name": "login", "request": {"method": "GET", "header": [], "url": {"raw": "http://localhost/login?q={{userValue}}", "protocol": "http", "host": ["localhost"], "path": ["login"], "query": [{"key": "q", "value": "{{userValue}}"}]}, "auth": {"type": "jwt", "jwt": [{"key": "algorithm", "value": "PS256"}, {"key": "secret", "value": "{{userValue}}"}]}}}]
}`},
		{name: "a header with a secret name", secret: "hidden-user-value", collection: `{
  "info": {"name": "shop", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
  "variable": [{"key": "userValue", "value": "hidden-user-value"}],
  "item": [{"name": "login", "request": {"method": "POST", "header": [{"key": "X-API-Key", "value": "{{userValue}}"}], "url": {"raw": "http://localhost/login?q={{userValue}}", "protocol": "http", "host": ["localhost"], "path": ["login"], "query": [{"key": "q", "value": "{{userValue}}"}]}}}]
}`},
		{name: "a form field with a secret name", secret: "hidden-user-value", collection: `{
  "info": {"name": "shop", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
  "variable": [{"key": "userValue", "value": "hidden-user-value"}],
  "item": [{"name": "login", "request": {"method": "POST", "header": [], "url": {"raw": "http://localhost/login?q={{userValue}}", "protocol": "http", "host": ["localhost"], "path": ["login"], "query": [{"key": "q", "value": "{{userValue}}"}]}, "body": {"mode": "urlencoded", "urlencoded": [{"key": "password", "value": "{{userValue}}"}]}}}]
}`},
		{name: "an API key of the query with its own name", secret: "hidden-user-value", collection: `{
  "info": {"name": "shop", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
  "variable": [{"key": "userValue", "value": "hidden-user-value"}],
  "item": [{"name": "login", "request": {"method": "POST", "header": [], "url": {"raw": "http://localhost/login?q={{userValue}}", "protocol": "http", "host": ["localhost"], "path": ["login"], "query": [{"key": "q", "value": "{{userValue}}"}]}, "auth": {"type": "apikey", "apikey": [{"key": "key", "value": "mystery"}, {"key": "value", "value": "{{userValue}}"}, {"key": "in", "value": "query"}]}}}]
}`},
		{name: "a part of a secret field of a JSON body", secret: "hidden-user-value", collection: `{
  "info": {"name": "shop", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
  "variable": [{"key": "userValue", "value": "hidden-user-value"}],
  "item": [{"name": "login", "request": {"method": "POST", "header": [{"key": "Content-Type", "value": "application/json"}], "url": {"raw": "http://localhost/login?q={{userValue}}", "protocol": "http", "host": ["localhost"], "path": ["login"], "query": [{"key": "q", "value": "{{userValue}}"}]}, "body": {"mode": "raw", "raw": "{\"password\": \"prefix-{{userValue}}\"}"}}}]
}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			directory := t.TempDir()
			writeGenerateFile(t, directory, "collection.json", tt.collection)

			files, stderr := generateSources(t, "postman", filepath.Join(directory, "collection.json"))

			for path, content := range files {
				if strings.Contains(content, tt.secret) {
					t.Errorf("%s has the secret %s", path, tt.secret)
				}
			}
			if strings.Contains(stderr, tt.secret) {
				t.Errorf("stderr has the secret %s", tt.secret)
			}
		})
	}
}
