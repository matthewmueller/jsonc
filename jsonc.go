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

// UnmarshalExpanded JSONC data into the given structure, expanding
// any environment variables using the provided expander function. It also
// returns conditional JSON patches that can revert expanded values back to their
// original placeholders when PatchExpanded writes the data back.
func UnmarshalExpanded[JSON any](data []byte, out JSON, expander func(key string) string) (reverts *Patches, err error) {
	var unexpanded JSON
	if err := Unmarshal(data, &unexpanded); err != nil {
		return nil, err
	}
	expanded := os.Expand(string(data), expander)
	if err := Unmarshal([]byte(expanded), &out); err != nil {
		return nil, fmt.Errorf("jsonc: failed to unmarshal expanded data: %w", err)
	}
	patches, err := jsonpatch.CreateJSONPatch(unexpanded, out, jsonpatch.WithHandler(maybeRevertHandler{}))
	if err != nil {
		return nil, err
	}
	return &patches, nil
}

// Patch modifies the original jsonc data with the changes, preserving comments
// and formatting.
func Patch[JSON any](prev []byte, next JSON) ([]byte, error) {
	// Parse the original JSONC file
	huValue, err := Parse(prev)
	if err != nil {
		return nil, err
	}

	// Unmarshal jsonc into json
	var old JSON
	if err := Unmarshal(prev, &old); err != nil {
		return nil, err
	}

	// Create the JSON patch between the old and new schema
	patches, err := jsonpatch.CreateJSONPatch(next, old)
	if err != nil {
		return nil, err
	}

	// Patch the original JSON with the new JSON
	if err := huValue.ApplyPatches(patches); err != nil {
		return nil, err
	}

	// Format the patched JSONC value
	huValue.Format()

	// Return the modified JSONC as bytes
	return []byte(huValue.String()), nil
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
		if err := applyPatch(v, patch); err != nil {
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

// PatchExpanded modifies the original expanded jsonc data with the changes,
// reverting any expansions made previously, and preserving comments and
// formatting.
func PatchExpanded[JSON any](prev []byte, next JSON, reverts *Patches) ([]byte, error) {
	// Apply the original patches to bring the schema back to the unexpanded state
	if reverts.Len() > 0 {
		nextData, err := json.Marshal(next)
		if err != nil {
			return nil, err
		}
		nextValue, err := Parse(nextData)
		if err != nil {
			return nil, err
		}
		if err := patchConditionalReverts(&nextValue, reverts); err != nil {
			return nil, err
		}
		// Unmarshal the patched JSON back into the next
		if err := json.Unmarshal([]byte(nextValue.String()), &next); err != nil {
			return nil, err
		}
	}
	return Patch(prev, next)
}

func patchConditionalReverts(nextValue *Value, reverts *Patches) error {
	patches := reverts.List()
	for i := 0; i < len(patches); i++ {
		patch := patches[i]
		if patch.Operation == "test" {
			// A failed test means the caller changed the expanded value, so
			// skip the following revert and leave the caller's value intact.
			ok, err := testPatch(nextValue, patch)
			if err != nil {
				return err
			}
			i++
			if ok {
				if err := applyPatch(nextValue, patches[i]); err != nil {
					return err
				}
			}
			continue
		}
		if err := applyPatch(nextValue, patch); err != nil {
			return err
		}
	}
	return nil
}

func testPatch(value *Value, patch jsonpatch.JSONPatch) (bool, error) {
	patchData, err := marshalPatch(patch)
	if err != nil {
		return false, err
	}
	if err := value.Patch(patchData); err != nil {
		return false, nil
	}
	return true, nil
}

func applyPatch(value *Value, patch jsonpatch.JSONPatch) error {
	patchData, err := marshalPatch(patch)
	if err != nil {
		return err
	}
	return value.Patch(patchData)
}

func marshalPatch(patch jsonpatch.JSONPatch) ([]byte, error) {
	return json.MarshalIndent([]jsonpatch.JSONPatch{patch}, "", "  ")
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

type maybeRevertHandler struct{}

func (maybeRevertHandler) Add(pointer jsonpatch.JSONPointer, value any) []jsonpatch.JSONPatch {
	return []jsonpatch.JSONPatch{
		{Operation: "add", Path: pointer.String(), Value: value},
	}
}

func (maybeRevertHandler) Remove(pointer jsonpatch.JSONPointer, current any) []jsonpatch.JSONPatch {
	// Only remove the value if it still matches the original expanded value.
	// If the caller changed it after expansion, PatchExpanded skips this pair.
	return []jsonpatch.JSONPatch{
		{Operation: "test", Path: pointer.String(), Value: current},
		{Operation: "remove", Path: pointer.String()},
	}
}

func (maybeRevertHandler) Replace(pointer jsonpatch.JSONPointer, modified, current any) []jsonpatch.JSONPatch {
	// Only replace the value if it still matches the original expanded value.
	// If the caller changed it after expansion, PatchExpanded skips this pair.
	return []jsonpatch.JSONPatch{
		{Operation: "test", Path: pointer.String(), Value: current},
		{Operation: "replace", Path: pointer.String(), Value: modified},
	}
}
