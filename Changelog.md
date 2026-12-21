# 0.5.0 / 2026-12-21

- add: `Expand` and `(*Value).Expand` to expand environment variables inside JSON string literals (both object keys and values) with JSON escaping while leaving comments and formatting untouched

  ```go
  expanded, err := jsonc.Expand(data, os.Getenv)
  err = jsonc.Unmarshal(expanded, &cfg)
  ```

- **BREAKING:** `PatchExpanded` now takes `expander func(key string) string` instead of `reverts *Patches`, and `UnmarshalExpanded` has been removed. Unchanged expanded fields (including `encoding.TextUnmarshaler` fields) preserve their placeholders automatically.
- fix: expanded values containing quotes, backslashes, newlines, or control characters no longer break JSON parsing or `//` comments

# 0.4.0 / 2026-11-29

- add: `Value.ApplyPatches` to apply patches you diffed against your own baseline, like one with defaults, with the same missing-field handling as `Patch`

  ```go
  patches, _ := jsonpatch.CreateJSONPatch(next, old)
  value.ApplyPatches(patches)
  ```

- fix: objects `Patch` adds for missing parents are formatted across lines like the rest of the file, instead of on one line

# 0.3.5 / 2026-11-29

- fix: `Patch` and `WriteFile` no longer fail with `value not found` when the file leaves out a field or parent object the struct sets. Missing or `null` parents are created as `{}`, like `mkdir -p`.

# 0.3.4 / 2026-05-30

- switch to passing in schema to allow for defaults to be provided upfront

# 0.3.3 / 2026-05-30

- return pointers for convenience

# 0.3.2 / 2026-05-30

- reverts no longer overwrite manual changes

# 0.3.1 / 2026-02-01

- add an alias

# 0.3.0 / 2026-02-01

- add `UnmarshalExpanded` and `PatchExpanded`. These allow you to preserve dynamic
  variables, while making other changes to the schema (see test for an example).

# 0.2.0 / 2026-02-01

- add higher-level patching functions
- fix some linting and modernize syntax

# 0.1.0 / 2024-11-28

- remove `hujsonfmt` command
- rename hujson => jsonc
- remove object alignment
- switch to using two spaces instead of tabs
- remove trailing comma from format to be compatible with vscode's jsonc
- Fork from https://github.com/tailscale/hujson
