package jsonc_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/matryer/is"
	"github.com/matthewmueller/diff"
	"github.com/matthewmueller/jsonc"
	"github.com/snorwin/jsonpatch"
)

const input = `// This is a schema file. It defines the server configuration for your project.
{
  // Application name
  "name": "",
  // Urls for the app (leave empty for local development)
  "urls": [
    "hello.example.com"
  ]
  // More fields
}`

const expect = `// This is a schema file. It defines the server configuration for your project.
{
  // Application name
  "name": "modified",
  // Urls for the app (leave empty for local development)
  "urls": [
    "hello.example.com",
    "new.example.com"
  ]
  // More fields
}`

type Schema struct {
	Name  string   `json:"name"`
	Urls  []string `json:"urls"`
	Https bool     `json:"https"`
}

func TestReadWrite(t *testing.T) {
	is := is.New(t)

	var schema Schema
	is.NoErr(jsonc.Unmarshal([]byte(input), &schema))
	is.Equal(schema.Name, "")
	is.Equal(schema.Https, false)
	is.Equal(len(schema.Urls), 1)

	schema.Name = "modified"
	schema.Urls = append(schema.Urls, "new.example.com")

	actual, err := jsonc.Patch([]byte(input), schema)
	is.NoErr(err)

	diff.TestString(t, strings.TrimSuffix(string(actual), "\n"), expect)
}

func TestDefault(t *testing.T) {
	is := is.New(t)

	schema := Schema{
		Https: true,
	}
	is.NoErr(jsonc.Unmarshal([]byte(input), &schema))
	is.Equal(schema.Https, true)
}

func TestWrite(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	schema := Schema{
		Name: "MyApp",
		Urls: []string{"app.example.com"},
	}
	expect, err := json.MarshalIndent(schema, "", "  ")
	is.NoErr(err)

	is.NoErr(jsonc.WriteFile(filepath.Join(dir, "schema.jsonc"), schema))
	actual, err := os.ReadFile(filepath.Join(dir, "schema.jsonc"))
	is.NoErr(err)

	diff.TestString(t, string(actual), string(expect))
}

const expandedInput = `// This is a schema file. It defines the server configuration for your project.
{
  // Application name
  "name": "${APP_NAME}",
  // Urls for the app (leave empty for local development)
  "urls": [
    "hello.example.com",
		"${BASE_URL}"
  ]
  // More fields
}`

const expandedExpect = `// This is a schema file. It defines the server configuration for your project.
{
  // Application name
  "name": "${APP_NAME}",
  // Urls for the app (leave empty for local development)
  "urls": [
    "hello.example.com",
    "${BASE_URL}",
    "new.example.com"
  ]
  // More fields
}`

const expandedModifiedExpect = `// This is a schema file. It defines the server configuration for your project.
{
  // Application name
  "name": "${APP_NAME}",
  // Urls for the app (leave empty for local development)
  "urls": [
    "hello.example.com",
    "modified.example.com",
    "new.example.com"
  ]
  // More fields
}`

func TestExpanded(t *testing.T) {
	is := is.New(t)
	expander := func(key string) string {
		switch key {
		case "APP_NAME":
			return "MyApp"
		case "BASE_URL":
			return "base.example.com"
		default:
			return ""
		}
	}

	expanded, err := jsonc.Expand([]byte(expandedInput), expander)
	is.NoErr(err)
	var schema Schema
	is.NoErr(jsonc.Unmarshal(expanded, &schema))

	is.Equal(schema.Name, "MyApp")
	is.Equal(len(schema.Urls), 2)
	is.Equal(schema.Urls[0], "hello.example.com")
	is.Equal(schema.Urls[1], "base.example.com")
	schema.Urls = append(schema.Urls, "new.example.com")

	actual, err := jsonc.PatchExpanded([]byte(expandedInput), schema, expander)
	is.NoErr(err)

	diff.TestString(t, strings.TrimSuffix(string(actual), "\n"), expandedExpect)
}

func TestExpandedModifiedValue(t *testing.T) {
	is := is.New(t)
	expander := func(key string) string {
		switch key {
		case "APP_NAME":
			return "MyApp"
		case "BASE_URL":
			return "base.example.com"
		default:
			return ""
		}
	}

	expanded, err := jsonc.Expand([]byte(expandedInput), expander)
	is.NoErr(err)
	var schema Schema
	is.NoErr(jsonc.Unmarshal(expanded, &schema))

	is.Equal(schema.Name, "MyApp")
	is.Equal(len(schema.Urls), 2)
	is.Equal(schema.Urls[0], "hello.example.com")
	is.Equal(schema.Urls[1], "base.example.com")
	schema.Urls[1] = "modified.example.com"
	schema.Urls = append(schema.Urls, "new.example.com")

	actual, err := jsonc.PatchExpanded([]byte(expandedInput), schema, expander)
	is.NoErr(err)

	diff.TestString(t, strings.TrimSuffix(string(actual), "\n"), expandedModifiedExpect)
}

type Preview struct {
	SSH struct {
		Keys []string `json:"keys,omitempty"`
		Port int      `json:"port,omitempty"`
	} `json:"ssh"`
}

type PreviewSchema struct {
	Name    string  `json:"name"`
	Https   bool    `json:"https,omitempty"`
	Preview Preview `json:"preview"`
}

func TestPatchMissingParents(t *testing.T) {
	is := is.New(t)
	inputs := []string{
		"{\n  // Application name\n  \"name\": \"app\"\n}",
		"{\n  // Application name\n  \"name\": \"app\",\n  \"preview\": null\n}",
	}
	for _, input := range inputs {
		var schema PreviewSchema
		is.NoErr(jsonc.Unmarshal([]byte(input), &schema))
		schema.Https = true
		schema.Preview.SSH.Keys = []string{"ssh-ed25519 AAAA"}
		schema.Preview.SSH.Port = 22
		actual, err := jsonc.Patch([]byte(input), schema)
		is.NoErr(err)
		var result PreviewSchema
		is.NoErr(jsonc.Unmarshal(actual, &result))
		is.Equal(result, schema)
		is.True(strings.Contains(string(actual), "// Application name"))
	}
}

// ApplyPatches lets callers diff against their own baseline, like one with
// defaults the file leaves out, so the defaults aren't written to the file.
func TestApplyPatchesBaseline(t *testing.T) {
	is := is.New(t)
	input := "{\n  // Application name\n  \"name\": \"app\"\n}"
	old := PreviewSchema{Name: "app"}
	old.Preview.SSH.Port = 22 // default
	next := old
	next.Preview.SSH.Keys = []string{"ssh-ed25519 AAAA"}
	patches, err := jsonpatch.CreateJSONPatch(next, old)
	is.NoErr(err)
	value, err := jsonc.Parse([]byte(input))
	is.NoErr(err)
	is.NoErr(value.ApplyPatches(patches))
	value.Format()
	diff.TestString(t, strings.TrimSuffix(value.String(), "\n"), `{
  // Application name
  "name": "app",
  "preview": {
    "ssh": {
      "keys": [
        "ssh-ed25519 AAAA"
      ]
    }
  }
}`)
}

type textDuration time.Duration

func (d *textDuration) UnmarshalText(b []byte) error {
	parsed, err := time.ParseDuration(string(b))
	if err != nil {
		return err
	}
	*d = textDuration(parsed)
	return nil
}

func TestExpand(t *testing.T) {
	is := is.New(t)

	raw := `// Keep ${SECRET} untouched even with newlines
{
  /* Also keep $SECRET in block comments */
  "secret": "${SECRET}",
  "multiline": "first\n${LINE2}",
  "timeout": "${TIMEOUT}",
  "urls": {
    "${DOMAIN}": "https://${HOST}?a=1&b=${QUERY}"
  },
  "items": ["$ITEM", "plain"],
  "unset": "${UNSET}",
  "keep": "$KEEP"
}`
	orig := []byte(raw)
	snapshot := string(orig)

	env := map[string]string{
		"SECRET":  "say \"hi\"\nline2\r\tpath\\to\\file\x00end",
		"LINE2":   "second\"line",
		"TIMEOUT": "30s",
		"DOMAIN":  "app.example.com",
		"HOST":    "api.example.com",
		"QUERY":   "<ok>&yes",
		"ITEM":    "val\\1",
	}
	expanded, err := jsonc.Expand(orig, func(key string) string {
		if key == "KEEP" {
			return "$KEEP"
		}
		return env[key]
	})
	is.NoErr(err)
	// Input slice must not be mutated.
	is.Equal(string(orig), snapshot)

	diff.TestString(t, string(expanded), `// Keep ${SECRET} untouched even with newlines
{
  /* Also keep $SECRET in block comments */
  "secret": "say \"hi\"\nline2\r\tpath\\to\\file\u0000end",
  "multiline": "first\nsecond\"line",
  "timeout": "30s",
  "urls": {
    "app.example.com": "https://api.example.com?a=1&b=<ok>&yes"
  },
  "items": ["val\\1", "plain"],
  "unset": "",
  "keep": "$KEEP"
}`)

	var cfg struct {
		Secret    string            `json:"secret"`
		Multiline string            `json:"multiline"`
		Timeout   textDuration      `json:"timeout"`
		Urls      map[string]string `json:"urls"`
		Items     []string          `json:"items"`
		Unset     string            `json:"unset"`
		Keep      string            `json:"keep"`
	}
	is.NoErr(jsonc.Unmarshal(expanded, &cfg))
	is.Equal(cfg.Secret, env["SECRET"])
	is.Equal(cfg.Multiline, "first\nsecond\"line")
	is.Equal(cfg.Timeout, textDuration(30*time.Second))
	is.Equal(cfg.Urls, map[string]string{"app.example.com": "https://api.example.com?a=1&b=<ok>&yes"})
	is.Equal(cfg.Items, []string{"val\\1", "plain"})
	is.Equal(cfg.Unset, "")
	is.Equal(cfg.Keep, "$KEEP")
}

func TestExpandInjection(t *testing.T) {
	is := is.New(t)

	raw := `{"name": "${NAME}", "https": false}`
	injected := `evil", "https": true, "x": "`
	expanded, err := jsonc.Expand([]byte(raw), func(key string) string {
		if key == "NAME" {
			return injected
		}
		return ""
	})
	is.NoErr(err)

	var schema Schema
	is.NoErr(jsonc.Unmarshal(expanded, &schema))
	is.Equal(schema.Name, injected)
	is.Equal(schema.Https, false)
}

func TestExpandInvalid(t *testing.T) {
	is := is.New(t)

	_, err := jsonc.Expand([]byte(`{"name": `), func(string) string { return "" })
	is.True(err != nil)
}

func TestValueExpand(t *testing.T) {
	is := is.New(t)

	v, err := jsonc.Parse([]byte(`{"a": "${A}", "b": "tail"}`))
	is.NoErr(err)
	v.Expand(func(key string) string {
		if key == "A" {
			return "longer-value"
		}
		return ""
	})
	packed := v.Pack()
	is.Equal(string(packed), `{"a": "longer-value", "b": "tail"}`)
	b := v.Find("/b")
	is.True(b != nil)
	is.Equal(string(packed[b.StartOffset:b.EndOffset]), `"tail"`)
}

func TestPatchExpandedTextUnmarshaler(t *testing.T) {
	is := is.New(t)

	type Config struct {
		Name    string       `json:"name"`
		Timeout textDuration `json:"timeout"`
		At      time.Time    `json:"at"`
	}
	raw := `{
  "name": "${APP_NAME}",
  "timeout": "${TIMEOUT}",
  "at": "${AT}"
}`
	expander := func(key string) string {
		switch key {
		case "APP_NAME":
			return "pulse"
		case "TIMEOUT":
			return "30s"
		case "AT":
			return "2026-01-02T03:04:05Z"
		default:
			return ""
		}
	}

	expanded, err := jsonc.Expand([]byte(raw), expander)
	is.NoErr(err)
	var cfg Config
	is.NoErr(jsonc.Unmarshal(expanded, &cfg))
	is.Equal(cfg.Name, "pulse")
	is.Equal(cfg.Timeout, textDuration(30*time.Second))
	is.Equal(cfg.At, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))

	// Changing Name leaves both TextUnmarshaler placeholders intact.
	cfg.Name = "pulse-prod"
	actual, err := jsonc.PatchExpanded([]byte(raw), cfg, expander)
	is.NoErr(err)
	diff.TestString(t, strings.TrimSuffix(string(actual), "\n"), `{
  "name": "pulse-prod",
  "timeout": "${TIMEOUT}",
  "at": "${AT}"
}`)

	// Changing At overwrites its placeholder while leaving Timeout intact.
	cfg.At = time.Date(2026, 6, 7, 8, 9, 10, 0, time.UTC)
	actual, err = jsonc.PatchExpanded([]byte(raw), cfg, expander)
	is.NoErr(err)
	diff.TestString(t, strings.TrimSuffix(string(actual), "\n"), `{
  "name": "pulse-prod",
  "timeout": "${TIMEOUT}",
  "at": "2026-06-07T08:09:10Z"
}`)
}

func TestExpandedEscapingAndComments(t *testing.T) {
	is := is.New(t)

	raw := `// Configure ${APP_NAME} via env
{
  // Application name: ${APP_NAME}
  "name": "${APP_NAME}",
  "urls": [
    "hello.example.com"
  ]
}`
	secret := "my \"app\"\nline2\\end\t!"
	expander := func(key string) string {
		if key == "APP_NAME" {
			return secret
		}
		return ""
	}

	expanded, err := jsonc.Expand([]byte(raw), expander)
	is.NoErr(err)
	var schema Schema
	is.NoErr(jsonc.Unmarshal(expanded, &schema))
	is.Equal(schema.Name, secret)

	// Unmodified secret stays ${APP_NAME}; other edits persist.
	schema.Urls = append(schema.Urls, "new.example.com")
	actual, err := jsonc.PatchExpanded([]byte(raw), schema, expander)
	is.NoErr(err)
	diff.TestString(t, strings.TrimSuffix(string(actual), "\n"), `// Configure ${APP_NAME} via env
{
  // Application name: ${APP_NAME}
  "name": "${APP_NAME}",
  "urls": [
    "hello.example.com",
    "new.example.com"
  ]
}`)

	// Modifying the expanded field writes the new literal value.
	schema.Name = "override\"value"
	actual, err = jsonc.PatchExpanded([]byte(raw), schema, expander)
	is.NoErr(err)
	diff.TestString(t, strings.TrimSuffix(string(actual), "\n"), `// Configure ${APP_NAME} via env
{
  // Application name: ${APP_NAME}
  "name": "override\"value",
  "urls": [
    "hello.example.com",
    "new.example.com"
  ]
}`)
}
