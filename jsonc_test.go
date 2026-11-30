package jsonc_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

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

	var schema Schema
	patches, err := jsonc.UnmarshalExpanded([]byte(expandedInput), &schema, func(key string) string {
		switch key {
		case "APP_NAME":
			return "MyApp"
		case "BASE_URL":
			return "base.example.com"
		default:
			return ""
		}
	})
	is.NoErr(err)

	is.Equal(schema.Name, "MyApp")
	is.Equal(len(schema.Urls), 2)
	is.Equal(schema.Urls[0], "hello.example.com")
	is.Equal(schema.Urls[1], "base.example.com")
	schema.Urls = append(schema.Urls, "new.example.com")

	actual, err := jsonc.PatchExpanded([]byte(expandedInput), schema, patches)
	is.NoErr(err)

	diff.TestString(t, strings.TrimSuffix(string(actual), "\n"), expandedExpect)
}

func TestExpandedModifiedValue(t *testing.T) {
	is := is.New(t)

	var schema Schema
	patches, err := jsonc.UnmarshalExpanded([]byte(expandedInput), &schema, func(key string) string {
		switch key {
		case "APP_NAME":
			return "MyApp"
		case "BASE_URL":
			return "base.example.com"
		default:
			return ""
		}
	})
	is.NoErr(err)

	is.Equal(schema.Name, "MyApp")
	is.Equal(len(schema.Urls), 2)
	is.Equal(schema.Urls[0], "hello.example.com")
	is.Equal(schema.Urls[1], "base.example.com")
	schema.Urls[1] = "modified.example.com"
	schema.Urls = append(schema.Urls, "new.example.com")

	actual, err := jsonc.PatchExpanded([]byte(expandedInput), schema, patches)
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
