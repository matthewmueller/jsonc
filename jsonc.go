package jsonc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/snorwin/jsonpatch"
)

// Patches represents a list of JSON patches.
type Patches = jsonpatch.JSONPatchList

// Unmarshal JSONC data into the given structure.
func Unmarshal(data []byte, out any) error {
	// Don't modify the original data
	copied := make([]byte, len(data))
	copy(copied, data)

	// Standardize the JSONC data to JSON
	data, err := Standardize(copied)
	if err != nil {
		return err
	}

	// Create a decoder and disallow unknown fields
	decoder := json.NewDecoder(bytes.NewReader(data))
	// Disallow unknown fields
	decoder.DisallowUnknownFields()

	// Unmarshal the JSON into the schema
	if err := decoder.Decode(&out); err != nil {
		return fmt.Errorf("jsonc: failed to unmarshal data: %w", err)
	}

	return nil
}

// Expand expands environment variables inside JSON string literals (both object
// keys and values) using expander, escaping expanded values so the result stays
// valid JSONC. Comments, formatting, and non-string values are preserved.
func Expand(data []byte, expander func(key string) string) ([]byte, error) {
	ast, err := Parse(data)
	if err != nil {
		return nil, err
	}
	ast.Expand(expander)
	return ast.Pack(), nil
}

// Expand expands environment variables inside JSON string literals (both object
// keys and values) in place using expander, escaping expanded values so they
// remain valid JSON.
func (v *Value) Expand(expander func(key string) string) {
	v.expand(expander)
	v.UpdateOffsets()
}

func (v *Value) expand(expander func(key string) string) {
	switch val := v.Value.(type) {
	case Literal:
		if val.Kind() != '"' || bytes.IndexByte(val, '$') < 0 {
			return
		}
		s := val.String()
		if expanded := os.Expand(s, expander); expanded != s {
			v.Value = String(expanded)
		}
	case composite:
		for child := range val.allValues() {
			child.expand(expander)
		}
	}
}

// Patch modifies the original jsonc data with the changes, preserving comments
// and formatting.
func Patch[JSON any](prev []byte, next JSON) ([]byte, error) {
	return patch(prev, prev, next)
}

// PatchExpanded modifies the original jsonc data with changes from an expanded
// struct, preserving placeholders for unchanged fields along with comments and
// formatting.
func PatchExpanded[JSON any](prev []byte, next JSON, expander func(key string) string) ([]byte, error) {
	expanded, err := Expand(prev, expander)
	if err != nil {
		return nil, err
	}
	return patch(prev, expanded, next)
}

func patch[JSON any](prev, baseline []byte, next JSON) ([]byte, error) {
	huValue, err := Parse(prev)
	if err != nil {
		return nil, err
	}
	var old JSON
	if err := Unmarshal(baseline, &old); err != nil {
		return nil, err
	}
	patches, err := jsonpatch.CreateJSONPatch(next, old)
	if err != nil {
		return nil, err
	}
	if err := huValue.ApplyPatches(patches); err != nil {
		return nil, err
	}
	huValue.Format()
	return huValue.Pack(), nil
}

// ApplyPatches applies patches made by diffing structs, like with
// jsonpatch.CreateJSONPatch. Structs have every field but the file may leave
// some out, so unlike Patch, it adds the parent objects the file leaves out or
// sets to null, and adds the fields that a replace expects.
func (v *Value) ApplyPatches(patches Patches) error {
	for _, patch := range patches.List() {
		if patch.Operation == "add" || patch.Operation == "replace" {
			patch = nest(v, patch)
			if patch.Operation == "replace" && v.Find(patch.Path) == nil {
				patch.Operation = "add"
			}
		}
		patchData, err := json.MarshalIndent([]jsonpatch.JSONPatch{patch}, "", "  ")
		if err != nil {
			return err
		}
		if err := v.Patch(patchData); err != nil {
			return err
		}
	}
	return nil
}

// unescaper unescapes a JSON pointer segment (see RFC 6901)
var unescaper = strings.NewReplacer("~1", "/", "~0", "~")

// nest turns a patch inside objects that are missing or null into one that
// adds the outermost of them, with the patch value nested inside, so the
// object is formatted like the rest of the file
func nest(v *Value, patch jsonpatch.JSONPatch) jsonpatch.JSONPatch {
	for patch.Path != "" {
		i := strings.LastIndexByte(patch.Path, '/')
		parent := patch.Path[:i]
		if value := v.Find(parent); value != nil && value.Value.Kind() != 'n' {
			break
		}
		name := unescaper.Replace(patch.Path[i+1:])
		patch = jsonpatch.JSONPatch{Operation: "add", Path: parent, Value: map[string]any{name: patch.Value}}
	}
	return patch
}

// WriteFile writes the JSONC representation of data to the given path,
// preserving comments and formatting if the file already exists.
func WriteFile[JSON any](path string, data JSON) error {
	old, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			data, err := json.MarshalIndent(data, "", "  ")
			if err != nil {
				return err
			}
			return os.WriteFile(path, data, 0644)
		}
		return err
	}
	patched, err := Patch(old, data)
	if err != nil {
		return err
	}
	return os.WriteFile(path, patched, 0644)
}
