package cli

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// The published souk.schema.json is editor documentation, hand-written and
// committed at the repo root; souk validates the descriptor itself and never
// reads it (SPEC section 4). These tests only keep it honest about the keys the
// model knows and about what the parser rejects.

func schemaProperties(t *testing.T) map[string]any {
	t.Helper()
	b, err := os.ReadFile("../../souk.schema.json")
	if err != nil {
		t.Fatalf("souk.schema.json must live at the repo root: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("souk.schema.json is not valid JSON: %v", err)
	}
	props, _ := doc["properties"].(map[string]any)
	if props == nil {
		t.Fatal("souk.schema.json has no top-level properties")
	}
	return props
}

func TestSchemaCoversEveryKeyTheModelKnows(t *testing.T) {
	props := schemaProperties(t)
	items := func(list any) map[string]any {
		p, _ := list.(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)
		return p
	}
	for what, pair := range map[string][2]any{
		"descriptor":   {props, descriptorKeys},
		"entry":        {items(props["skills"]), entryKeys},
		"plugin entry": {items(props["plugins"]), pluginEntryKeys},
		"bundle entry": {items(props["bundles"]), bundleKeys},
	} {
		got, want := pair[0].(map[string]any), pair[1].([]string)
		for _, k := range want {
			if _, ok := got[k]; !ok {
				t.Errorf("souk.schema.json is missing the %s key %q", what, k)
			}
		}
		for k := range got {
			if !slices.Contains(want, k) {
				t.Errorf("souk.schema.json declares the unknown %s key %q", what, k)
			}
		}
	}
}

func TestTheModelRejectsWhatTheSchemaForbids(t *testing.T) {
	bad := map[string]string{
		"unknown top-level key":  minimal + "presets:\n  - go-service\n",
		"unknown entry key":      minimal + "skills:\n  - source: default\n    includes: [skills/a]\n",
		"retired scaffolds key":  minimal + "scaffolds:\n  - discovery\n",
		"unknown bundle key":     minimal + "bundles:\n  - name: release\n    source: default\n    vars: {a: 1}\n",
		"retired vars key":       minimal + "vars:\n  a: 1\n",
		"retired skills_dir key": minimal + "skills_dir: .agents/skills\n",
		"retired rules_dir key":  minimal + "rules_dir: .agents/rules\n",
		"wrong version":          "version: 2\n",
		"custom commit harness":  minimal + "commit_harnesses: [custom]\n",
		"unknown commit harness": minimal + "commit_harnesses: [kiro]\n",
		"short-form entry":       minimal + "rules:\n  - golang\n",
		"as on a plugin entry":   minimal + "plugins:\n  - source: default\n    include: [plugins/q]\n    as: q\n",
	}
	for name, body := range bad {
		if _, err := ParseDescriptor([]byte(body), t.TempDir()); err == nil {
			t.Fatalf("%s should not parse", name)
		}
	}
}

// `as` renames a bundle, and the schema says so with the same name pattern the
// parser enforces: an installed name is a name, whichever key wrote it.
func TestSchemaCarriesTheBundleAsRule(t *testing.T) {
	bundles, _ := schemaProperties(t)["bundles"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)
	as, _ := bundles["as"].(map[string]any)
	name, _ := bundles["name"].(map[string]any)
	if as["pattern"] != name["pattern"] {
		t.Errorf("as pattern = %v, name pattern = %v", as["pattern"], name["pattern"])
	}
}

// Managed resources stay out of git unless the descriptor says `commit: true`.
func TestSchemaDocumentsCommitFalseByDefault(t *testing.T) {
	commit, _ := schemaProperties(t)["commit"].(map[string]any)
	if commit["default"] != false {
		t.Fatalf("commit default = %v, want false", commit["default"])
	}
}

// commit_harnesses takes the names of the harness table, and the schema lists
// exactly those.
func TestSchemaListsTheHarnessTableForCommitHarnesses(t *testing.T) {
	ch, _ := schemaProperties(t)["commit_harnesses"].(map[string]any)
	enum, _ := ch["items"].(map[string]any)["enum"].([]any)
	var got []string
	for _, v := range enum {
		got = append(got, v.(string))
	}
	if !slices.Equal(got, harnessNames()) {
		t.Fatalf("schema commit_harnesses = %v, table = %v", got, harnessNames())
	}
}
