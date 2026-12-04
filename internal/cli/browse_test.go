package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// `souk` alone on a terminal opens the browser instead of the help, and
// quitting it leaves the project as it was: the descriptor byte for byte, and
// no lock written.
func TestBareSoukOnATerminalOpensTheBrowserAndTouchesNothing(t *testing.T) {
	dir := twoRegistries(t)
	before := descriptorOf(t, dir)
	tty(t, keyQuit)
	code, out, errOut := run(t, "-C", dir)
	if code != ExitOK {
		t.Fatalf("exit = %d (%q %q)", code, out, errOut)
	}
	if strings.Contains(errOut, "Usage:") || out != "" {
		t.Fatalf("the browser printed something:\n%s\n%s", out, errOut)
	}
	if got := descriptorOf(t, dir); got != before {
		t.Fatalf("descriptor changed:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "souk.lock")); err == nil {
		t.Fatal("the browser wrote a lock")
	}
}

func TestBareSoukOffATerminalPrintsTheHelp(t *testing.T) {
	dir := twoRegistries(t)
	notty(t)
	code, _, errOut := run(t, "-C", dir)
	if code != ExitConfig || !strings.Contains(errOut, "Usage:") {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
}

// browserOf loads the browser on a project the way `souk` does.
func browserOf(t *testing.T, dir, open string) *browser {
	t.Helper()
	g := Globals{Dir: dir}
	d, err := loadProject(g)
	if err != nil {
		t.Fatal(err)
	}
	tabs, err := loadBrowser(g, d, newReporter(g, "", &strings.Builder{}, &strings.Builder{}))
	if err != nil {
		t.Fatal(err)
	}
	return newBrowser(tabs, open)
}

func pressIn(b *browser, keys ...string) {
	for _, k := range keys {
		b.Update(keyMsg(k))
	}
}

func TestTheBrowserHasSixTabs(t *testing.T) {
	view := browserOf(t, twoRegistries(t), "skills").View()
	for _, tab := range []string{"skills", "plugins", "rules", "bundles", "presets", "registries"} {
		if !strings.Contains(view, tab) {
			t.Fatalf("the browser misses the %s tab:\n%s", tab, view)
		}
	}
}

// The skills tab shows the declared skill with its state, and every skill the
// registries offer, the declared one marked.
func TestTheSkillsTabShowsTheProjectAndTheOffers(t *testing.T) {
	view := browserOf(t, twoRegistries(t), "skills").View()
	for _, want := range []string{"alpha", StateMissing, "acme", "gamma", "default", "beta", "installed"} {
		if !strings.Contains(view, want) {
			t.Fatalf("the skills tab misses %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "golang") {
		t.Fatalf("the skills tab shows a rule:\n%s", view)
	}
}

// tab walks the tabs in order and shift+tab walks them back; each shows its
// own type, the project's half and the registries' half.
func TestEachTabShowsItsOwnType(t *testing.T) {
	dir := localProject(t, "version: 1\nregistries:\n  default: ./local-registry\n"+
		"rules:\n  - source: default\n    include: [rules/golang]\n"+
		"# from preset default@abc\nbundles:\n  - name: tools\n    source: default\n", map[string]string{
		"local-registry/skills/beta/SKILL.md":                   "---\nname: beta\ndescription: b\n---\nb\n",
		"local-registry/rules/golang/golang.md":                 "use gofmt\n",
		"local-registry/rules/python/python.md":                 "use ruff\n",
		"local-registry/bundles/tools/Taskfile.yaml":            "version: '3'\n",
		"local-registry/bundles/lint/Taskfile.yaml":             "version: '3'\n",
		"local-registry/presets/team.yaml":                      "registries: {}\n",
		"local-registry/plugins/kit/.claude-plugin/plugin.json": `{"name":"kit"}`,
	})
	b := browserOf(t, dir, "skills")
	wants := []struct {
		tab  string
		want []string
	}{
		{"skills", []string{"beta"}},
		{"plugins", []string{"kit"}},
		{"rules", []string{"golang", "python"}},
		{"bundles", []string{"tools", "lint"}},
		{"presets", []string{"default@abc", "team"}},
		{"registries", []string{"default", "./local-registry"}},
	}
	for i, w := range wants {
		if i > 0 {
			pressIn(b, "tab")
		}
		view := b.View()
		if !strings.Contains(view, "["+w.tab+"]") {
			t.Fatalf("tab %d is not %s:\n%s", i, w.tab, view)
		}
		for _, s := range w.want {
			if !strings.Contains(view, s) {
				t.Fatalf("the %s tab misses %q:\n%s", w.tab, s, view)
			}
		}
	}
	b.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if view := b.View(); !strings.Contains(view, "[presets]") {
		t.Fatalf("shift+tab did not go back:\n%s", view)
	}
	pressIn(b, "tab", "tab")
	if view := b.View(); !strings.Contains(view, "[skills]") {
		t.Fatalf("tab did not wrap around:\n%s", view)
	}
}

// Read-only: space and enter pick nothing, and q quits with nothing picked.
func TestTheBrowserPicksNothingAndQuitsOnQ(t *testing.T) {
	b := browserOf(t, twoRegistries(t), "skills")
	pressIn(b, "j", " ", "enter")
	if b.quit || b.tab().offers.done || len(b.tab().offers.selected) > 0 {
		t.Fatal("a read-only tab picked")
	}
	if strings.Contains(b.View(), "[ ]") {
		t.Fatalf("a read-only tab draws pick boxes:\n%s", b.View())
	}
	pressIn(b, "q")
	if !b.quit || b.View() != "" {
		t.Fatalf("q did not quit: %q", b.View())
	}
}

// `bundles add` with no names opens the browser on the bundles tab to pick, as
// the other `add`s do: i asks for nothing, and the bundles picked are declared.
// Off a terminal it still needs a name.
func TestBundlesAddWithNothingNamedOpensTheBrowser(t *testing.T) {
	dir := localProject(t, localDefault, map[string]string{
		"local-registry/bundles/tools/Taskfile.yaml": "version: '3'\n",
	})
	before := descriptorOf(t, dir)
	tty(t, "j"+"i"+keyQuit)
	if code, out, errOut := run(t, "-C", dir, "bundles", "add", "--no-sync"); code != ExitOK || out != "" {
		t.Fatalf("exit = %d (%q %q)", code, out, errOut)
	}
	if got := descriptorOf(t, dir); got != before {
		t.Fatalf("i asked for an action:\n%s", got)
	}
	tty(t, "j"+keySpace+keyEnter)
	if code, out, errOut := run(t, "-C", dir, "bundles", "add", "--no-sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q %q)", code, out, errOut)
	}
	if got := descriptorOf(t, dir); !strings.Contains(got, "name: tools") || !strings.Contains(got, "source: default") {
		t.Fatalf("tools was not declared:\n%s", got)
	}
	notty(t)
	if code, _, errOut := run(t, "-C", dir, "bundles", "add"); code != ExitConfig || !strings.Contains(errOut, "needs the name") {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
}

// On the tab `add` opened on, space and enter pick as the picker did; on any
// other tab they pick nothing.
func TestAddPicksOnlyOnItsOwnTab(t *testing.T) {
	dir := twoRegistries(t)
	// tab to rules, try to pick golang there, round to skills; rows: acme, gamma
	tty(t, keyTab+keyTab+"j"+keySpace+strings.Repeat(keyTab, 4)+"j"+keySpace+keyEnter)
	if code, out, errOut := run(t, "-C", dir, "skills", "add", "--no-sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q %q)", code, out, errOut)
	}
	if d := descriptorOf(t, dir); !strings.Contains(d, "skills/gamma") || strings.Contains(d, "golang") {
		t.Fatalf("descriptor misses gamma or picked off its tab:\n%s", d)
	}
}

// actInBrowser drives `souk` on a terminal with keys, then checks that the
// descriptor is the one the equivalent command writes on a twin project, and
// that the command was printed.
func actInBrowser(t *testing.T, twin func(*testing.T) string, keys string, cmd ...string) string {
	t.Helper()
	dir, want := twin(t), twin(t)
	tty(t, keys)
	code, out, errOut := run(t, "-C", dir)
	if code != ExitOK {
		t.Fatalf("exit = %d (%q %q)", code, out, errOut)
	}
	if !strings.Contains(out, "souk "+strings.Join(cmd, " ")) {
		t.Fatalf("the equivalent command was not printed:\n%s", out)
	}
	if code, out, errOut := run(t, append([]string{"-C", want}, cmd...)...); code != ExitOK {
		t.Fatalf("%v: exit = %d (%q %q)", cmd, code, out, errOut)
	}
	got := descriptorOf(t, dir)
	if got != descriptorOf(t, want) {
		t.Fatalf("the browser wrote\n%s\nthe command writes\n%s", got, descriptorOf(t, want))
	}
	return got
}

// i on an offered skill installs it as `skills add` would; q quits and prints
// the command.
func TestTheBrowserInstallsAsAddWould(t *testing.T) {
	// rows: acme, gamma
	got := actInBrowser(t, twoRegistries, "j"+"i"+keyQuit,
		"skills", "add", "--source", "acme", "--include", "skills/gamma")
	if !strings.Contains(got, "skills/gamma") {
		t.Fatalf("gamma was not added:\n%s", got)
	}
}

// d on a declared skill removes it as `skills rm` would: up from the top of
// the offers is the project's list.
func TestTheBrowserRemovesAsRmWould(t *testing.T) {
	got := actInBrowser(t, twoRegistries, "k"+"d"+keyQuit, "skills", "rm", "alpha")
	if strings.Contains(got, "skills/alpha") {
		t.Fatalf("alpha was not removed:\n%s", got)
	}
}

// i on an offered preset applies it as `presets apply` would.
func TestTheBrowserAppliesAPresetAsPresetsApplyWould(t *testing.T) {
	project := func(t *testing.T) string {
		return localProject(t, localDefault, map[string]string{
			"local-registry/skills/beta/SKILL.md": "---\nname: beta\ndescription: b\n---\nb\n",
			"local-registry/presets/team.yaml":    "version: 1\nregistries:\n  default: ./local-registry\nskills:\n  - source: default\n    include: [skills/beta]\n",
		})
	}
	// tab to presets; rows: default, team
	got := actInBrowser(t, project, strings.Repeat(keyTab, 4)+"j"+"i"+keyQuit, "presets", "apply", "team")
	if !strings.Contains(got, "# from preset team") {
		t.Fatalf("team was not applied:\n%s", got)
	}
}

// When an asked action fails, the rest are not run, and every one is still
// printed: the failed one as run, the ones after it as not run.
func TestTheExitSummaryListsEveryActionWhenOneFails(t *testing.T) {
	dir := twoRegistries(t)
	b := browserOf(t, dir, "skills")
	b.actions = []browseAction{
		{"a", []string{"skills", "rm", "nope"}},
		{"b", []string{"skills", "rm", "alpha"}},
	}
	var out strings.Builder
	g := Globals{Dir: dir}
	if err := b.run(g, newReporter(g, "", &out, &strings.Builder{})); err == nil {
		t.Fatal("the failing action did not fail the run")
	}
	if !strings.Contains(out.String(), "souk skills rm nope") || !strings.Contains(out.String(), "souk skills rm alpha (not run)") {
		t.Fatalf("the summary is incomplete:\n%s", out.String())
	}
	if !strings.Contains(descriptorOf(t, dir), "skills/alpha") {
		t.Fatal("an action after the failure was run")
	}
}

// esc cancels what was asked: nothing is run, nothing printed; i asked twice
// is taken back.
func TestTheBrowserDoesNothingOnEscOrWhenTakenBack(t *testing.T) {
	for _, keys := range []string{"j" + "i" + keyEsc, "j" + "i" + "i" + keyQuit} {
		dir := twoRegistries(t)
		before := descriptorOf(t, dir)
		tty(t, keys)
		code, out, errOut := run(t, "-C", dir)
		if code != ExitOK || out != "" {
			t.Fatalf("%q: exit = %d (%q %q)", keys, code, out, errOut)
		}
		if got := descriptorOf(t, dir); got != before {
			t.Fatalf("%q: descriptor changed:\n%s", keys, got)
		}
	}
}
