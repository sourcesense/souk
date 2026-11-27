package cli

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// A registry with a plugin of two skills, one of them also ungrouped
// elsewhere, and one skill already declared.
func pickerFixture() *picker {
	shared := func() *pickNode { return &pickNode{label: "shared", source: "default", path: "skills/shared"} }
	return newPicker("Skills", []*pickNode{{label: "default", open: true, children: []*pickNode{
		{label: "tools", children: []*pickNode{
			{label: "lint", source: "default", path: "skills/lint"},
			shared(),
		}},
		{label: "more", children: []*pickNode{
			shared(),
			{label: "old", source: "default", path: "skills/old", installed: true},
		}},
	}}})
}

func press(m *picker, keys ...string) {
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "up":
			msg = tea.KeyMsg{Type: tea.KeyUp}
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "left":
			msg = tea.KeyMsg{Type: tea.KeyLeft}
		case "right":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "ctrl+a":
			msg = tea.KeyMsg{Type: tea.KeyCtrlA}
		case " ":
			msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		m.Update(msg)
	}
}

func pickedPaths(m *picker) []string {
	var out []string
	for _, n := range m.picked() {
		out = append(out, n.path)
	}
	return out
}

func labels(m *picker) []string {
	var out []string
	for _, r := range m.rows() {
		out = append(out, r.node.label)
	}
	return out
}

func TestPluginsStartFoldedAndTheArrowsOpenAndCloseThem(t *testing.T) {
	m := pickerFixture()
	if got := labels(m); !slices.Equal(got, []string{"default", "tools", "more"}) {
		t.Fatalf("rows = %v", got)
	}
	press(m, "down", "right")
	if got := labels(m); !slices.Equal(got, []string{"default", "tools", "lint", "shared", "more"}) {
		t.Fatalf("rows after opening tools = %v", got)
	}
	press(m, "down", "left") // on lint: up to tools
	press(m, "left")         // on tools: fold it
	if got := labels(m); !slices.Equal(got, []string{"default", "tools", "more"}) {
		t.Fatalf("rows after folding = %v", got)
	}
}

// Picking a plugin picks its skills; a skill two plugins hold is one pick, so
// the other plugin shows it picked too.
func TestPickingAPluginPicksItsSkillsOnce(t *testing.T) {
	m := pickerFixture()
	press(m, "down", " ")
	more := m.rows()[2]
	if got := m.row(more, false); !strings.Contains(got, "[x]") {
		t.Fatalf("the other plugin does not show the shared skill picked: %q", got)
	}
	press(m, "enter")
	if got := pickedPaths(m); !slices.Equal(got, []string{"skills/lint", "skills/shared"}) {
		t.Fatalf("picked = %v", got)
	}
}

// A declared skill is shown but never picked, even by a whole registry.
func TestADeclaredSkillIsNeverPicked(t *testing.T) {
	m := pickerFixture()
	press(m, " ", "enter")
	if got := pickedPaths(m); !slices.Equal(got, []string{"skills/lint", "skills/shared"}) {
		t.Fatalf("picked = %v", got)
	}
}

func TestSpaceOnAFullyPickedGroupUnpicksIt(t *testing.T) {
	m := pickerFixture()
	press(m, " ", " ", "enter")
	if got := pickedPaths(m); len(got) != 0 {
		t.Fatalf("picked = %v", got)
	}
}

func TestTheFilterOpensWhatMatchesAndLandsOnIt(t *testing.T) {
	m := pickerFixture()
	press(m, "/", "l", "i", "n", "enter")
	if got := labels(m); !slices.Equal(got, []string{"default", "tools", "lint"}) {
		t.Fatalf("filtered rows = %v", got)
	}
	press(m, " ", "enter")
	if got := pickedPaths(m); !slices.Equal(got, []string{"skills/lint"}) {
		t.Fatalf("picked = %v", got)
	}
}

func TestEscCancelsWhateverWasPicked(t *testing.T) {
	m := pickerFixture()
	press(m, " ", "esc")
	if got := m.picked(); len(got) != 0 {
		t.Fatalf("picked = %v", got)
	}
}

// A filter that matches nothing leaves an empty tree the keys must not trip on.
func TestAFilterMatchingNothingLeavesKeysHarmless(t *testing.T) {
	m := pickerFixture()
	press(m, "/", "z", "z", "enter", "down", "right", "left", " ", "ctrl+a", "enter")
	if got := m.picked(); len(got) != 0 {
		t.Fatalf("picked = %v", got)
	}
}

// ctrl+a picks what is shown, the skills of folded plugins too.
func TestCtrlAPicksEverythingShown(t *testing.T) {
	m := pickerFixture()
	press(m, "ctrl+a", "enter")
	if got := pickedPaths(m); !slices.Equal(got, []string{"skills/lint", "skills/shared"}) {
		t.Fatalf("picked = %v", got)
	}
}

func TestEscWhileFilteringCancels(t *testing.T) {
	m := pickerFixture()
	press(m, " ", "/", "l", "esc")
	if got := m.picked(); len(got) != 0 {
		t.Fatalf("picked = %v", got)
	}
}

// Typed fast, `/` and the filter arrive as one burst and still filter.
func TestAFilterTypedInOneBurstStillFilters(t *testing.T) {
	m := pickerFixture()
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/lin")})
	press(m, "enter", " ", "enter")
	if got := pickedPaths(m); !slices.Equal(got, []string{"skills/lint"}) {
		t.Fatalf("picked = %v", got)
	}
}

// registryPicker is the picker `add` would open on pluginProject's registry.
func registryPicker(t *testing.T, typ string) *picker {
	t.Helper()
	dir := pluginProject(t, localDefault)
	d, err := LoadDescriptor(dir)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := scanRegistry(filepath.Join(dir, "local-registry"), "./local-registry")
	if err != nil {
		t.Fatal(err)
	}
	return newPicker(pickTitle(typ), []*pickNode{pickTree(d, typ, DefaultAlias, reg, reg.paths[typ])})
}

// The skills picker files a registry's skills under the plugin that loads
// them, read from its plugin.json, and the rest under `altre`; picking the
// heading picks its skills one by one.
func TestTheSkillsPickerGroupsSkillsUnderThePluginThatLoadsThem(t *testing.T) {
	m := registryPicker(t, TypeSkill)
	if got := labels(m); !slices.Equal(got, []string{"default", "polaris-quality", ungroupedPlugin}) {
		t.Fatalf("rows = %v", got)
	}
	press(m, "down", "right")
	if got := labels(m); !slices.Equal(got, []string{"default", "polaris-quality", "gate", "review", ungroupedPlugin}) {
		t.Fatalf("rows after opening the plugin = %v", got)
	}
	press(m, " ", "enter")
	if got := pickedPaths(m); !slices.Equal(got, []string{"plugins/quality/skills/gate", "plugins/quality/more/review"}) {
		t.Fatalf("picked = %v", got)
	}
}

// The plugins picker is flat: one row per plugin, named and described by its
// plugin.json, and a pick is the whole plugin.
func TestThePluginsPickerIsAFlatListOfPlugins(t *testing.T) {
	m := registryPicker(t, TypePlugin)
	rows := m.rows()
	if got := labels(m); !slices.Equal(got, []string{"default", "polaris-quality"}) {
		t.Fatalf("rows = %v", got)
	}
	if !rows[1].node.leaf() || rows[1].node.desc != "runs the quality gate before a commit" {
		t.Fatalf("plugin row = %+v", rows[1].node)
	}
	press(m, "down", " ", "enter")
	if got := pickedPaths(m); !slices.Equal(got, []string{"plugins/quality"}) {
		t.Fatalf("picked = %v", got)
	}
}
