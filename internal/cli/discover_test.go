package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// twoRegistries is a project with a conventional `default` registry and a
// conventional `acme` one, so the listings have something to merge.
func twoRegistries(t *testing.T) string {
	t.Helper()
	return localProject(t, "version: 1\nregistries:\n  default: ./local-registry\n  acme: ./acme-registry\nskills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md":  "---\nname: alpha\ndescription: reviews go code\n---\na\n",
		"local-registry/skills/beta/SKILL.md":   "---\nname: beta\ndescription: writes migrations\n---\nb\n",
		"local-registry/rules/golang/README.md": "---\ndescription: gofmt everything\n---\nthe go rules\n",
		"local-registry/rules/golang/golang.md": "use gofmt\n",
		"acme-registry/skills/gamma/SKILL.md":   "---\nname: gamma\ndescription: acme go helper\n---\ng\n",
	})
}

// notty makes the process look non-interactive: a pipe, a CI run.
func notty(t *testing.T) {
	t.Helper()
	prev := isTTY
	isTTY = func() bool { return false }
	t.Cleanup(func() { isTTY = prev })
}

// The keystrokes the prompts are driven with: a form reads keys, not lines.
const (
	keyEnter  = "\r"
	keySpace  = " "
	keyUp     = "k"
	keyAll    = "\x01" // ctrl+a
	keyFilter = "/"
	keyYes    = "y"
	keyNo     = "n"
	keyEsc    = "\x1b"
	keyQuit   = "q"
	keyTab    = "\t"
	keyClear  = "\x15"              // ctrl+u
	keySave   = "\x13"              // ctrl+s
	pickFirst = keySpace + keyEnter // toggle the first candidate, submit
	pickNone  = keyEnter            // submit with nothing toggled: cancel
	pickAll   = keyAll + keyEnter   // select every candidate, submit
	doNothing = keyUp + keyEnter    // move off the default, [n] do nothing
	doMerge   = keyEnter            // the default, [m] merge
)

// tty makes the process look interactive and answers the prompts, in order,
// with the given keystrokes: one reader per prompt, because a form reads its
// input in chunks and would otherwise eat the next prompt's answer. A prompt
// beyond the last reply gets a single esc, which the prompts bind to abort, so
// it is refused and takes its default instead of hanging.
func tty(t *testing.T, replies ...string) {
	t.Helper()
	prevTTY, prevIn := isTTY, promptInput
	isTTY = func() bool { return true }
	promptInput = func() io.Reader {
		if len(replies) == 0 {
			return &keystrokes{keys: []rune(keyEsc)}
		}
		next := replies[0]
		replies = replies[1:]
		return &keystrokes{keys: []rune(next)}
	}
	t.Cleanup(func() { isTTY, promptInput = prevTTY, prevIn })
}

// keystrokes hands out one key per read, the way a terminal does: a reader
// that answers with the whole reply at once would have the form take `/bet` for
// a single word instead of a filter key and three letters. Every reader then
// ends on EOF: a key repeated forever would race the enter that submits and
// abort a prompt that was already answered.
type keystrokes struct {
	keys []rune
}

func (k *keystrokes) Read(p []byte) (int, error) {
	if len(k.keys) == 0 {
		return 0, io.EOF
	}
	n := copy(p, string(k.keys[0]))
	k.keys = k.keys[1:]
	return n, nil
}

func TestLsListsTheInstalledResourcesOfItsType(t *testing.T) {
	dir := twoRegistries(t)
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	code, out, errOut := run(t, "-C", dir, "skills", "ls")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "alpha") || !strings.Contains(out, StateOK) {
		t.Fatalf("skills ls = %q", out)
	}
	// beta is in the registry but not declared, so it is not installed.
	if strings.Contains(out, "beta") {
		t.Fatalf("skills ls listed something that is not declared: %q", out)
	}
	if _, out, _ := run(t, "-C", dir, "rules", "ls"); strings.Contains(out, "alpha") {
		t.Fatalf("rules ls listed a skill: %q", out)
	}
}

func TestLsAllListsWhatTheConventionalRegistriesExpose(t *testing.T) {
	dir := twoRegistries(t)
	code, out, errOut := run(t, "-C", dir, "skills", "ls", "-a")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	for _, want := range []string{"alpha", "beta", "gamma", "reviews go code", "acme"} {
		if !strings.Contains(out, want) {
			t.Fatalf("skills ls -a misses %q:\n%s", want, out)
		}
	}
	if _, out, _ := run(t, "-C", dir, "rules", "ls", "-a"); !strings.Contains(out, "gofmt everything") {
		t.Fatalf("rules ls -a misses the rule description: %q", out)
	}
}

func TestLsAllOnANonConventionalSourcePointsAtAdd(t *testing.T) {
	dir := localProject(t, "version: 1\nregistries:\n  default: ./local-registry\n  third: ./third-party\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md":      "---\nname: alpha\n---\na\n",
		"third-party/packages/x/SKILL.md":           "---\nname: x\n---\nx\n",
		"third-party/packages/x/references/note.md": "n\n",
	})
	code, out, errOut := run(t, "-C", dir, "skills", "ls", "-a")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if strings.Contains(out, "packages/x") {
		t.Fatalf("ls -a walked a non-conventional source: %q", out)
	}
	if !strings.Contains(errOut, "souk skills add") || !strings.Contains(errOut, "third") {
		t.Fatalf("no informational line pointing at add: %q", errOut)
	}
}

func TestInfoPrintsTheRegistryDescription(t *testing.T) {
	dir := twoRegistries(t)
	code, out, errOut := run(t, "-C", dir, "skills", "info", "alpha")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	for _, want := range []string{"alpha", "reviews go code", "skills/alpha"} {
		if !strings.Contains(out, want) {
			t.Fatalf("skills info misses %q:\n%s", want, out)
		}
	}
	// A resource that is only in a registry still has an info page.
	if code, out, _ := run(t, "-C", dir, "skills", "info", "gamma"); code != ExitOK ||
		!strings.Contains(out, "acme go helper") {
		t.Fatalf("info on an uninstalled resource: exit %d, %q", code, out)
	}
	if code, _, _ := run(t, "-C", dir, "skills", "info", "nope"); code != ExitConfig {
		t.Fatalf("unknown name exit = %d, want %d", code, ExitConfig)
	}
}

func TestLsAndInfoAreJSONThroughTheSharedEnvelope(t *testing.T) {
	dir := twoRegistries(t)
	for _, args := range [][]string{{"skills", "ls"}, {"skills", "ls", "-a"}, {"skills", "info", "alpha"}} {
		code, out, _ := run(t, append([]string{"-C", dir, "--json"}, args...)...)
		if code != ExitOK {
			t.Fatalf("%v exit = %d (%q)", args, code, out)
		}
		var env Envelope
		if err := json.Unmarshal([]byte(out), &env); err != nil {
			t.Fatalf("%v is not an envelope: %v (%q)", args, err, out)
		}
		if env.Version != 1 || env.Data == nil {
			t.Fatalf("%v envelope = %+v", args, env)
		}
	}
}

func TestAddWithoutSelectionIsExitTwoWhenNotInteractive(t *testing.T) {
	dir := twoRegistries(t)
	notty(t)
	code, _, errOut := run(t, "-C", dir, "skills", "add", "./acme-registry")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d (%q)", code, ExitConfig, errOut)
	}
	for _, want := range []string{"skills/gamma", "--include", "--all"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("message misses %q:\n%s", want, errOut)
		}
	}
}

func TestAddWithoutSelectionCarriesTheCandidatesInJSON(t *testing.T) {
	dir := twoRegistries(t)
	notty(t)
	code, out, _ := run(t, "-C", dir, "--json", "skills", "add", "./acme-registry")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d", code, ExitConfig)
	}
	var env Envelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("not an envelope: %v (%q)", err, out)
	}
	if env.ExitCode != ExitConfig || !strings.Contains(out, "skills/gamma") {
		t.Fatalf("data misses the candidates: %q", out)
	}
}

func TestAddWithoutSelectionOpensAnInteractivePicker(t *testing.T) {
	dir := twoRegistries(t)
	tty(t, pickFirst)
	code, _, errOut := run(t, "-C", dir, "skills", "add", "./acme-registry")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	got := descriptorOf(t, dir)
	if !strings.Contains(got, "include:\n      - skills/gamma") {
		t.Fatalf("the picked path is not in the descriptor:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(dir, DefaultSkillsDir, "gamma")); err != nil {
		t.Fatalf("the implicit sync did not install it: %v", err)
	}
}

// twoSkillRegistry is a project declaring nothing, so the picker over its two
// skills is free to select either or both.
func twoSkillRegistry(t *testing.T) string {
	t.Helper()
	return localProject(t, "version: 1\nregistries:\n  default: ./local-registry\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\ndescription: reviews go code\n---\na\n",
		"local-registry/skills/beta/SKILL.md":  "---\nname: beta\ndescription: writes migrations\n---\nb\n",
	})
}

func TestThePickerSelectsEverythingAtOnce(t *testing.T) {
	dir := twoSkillRegistry(t)
	tty(t, pickAll)
	if code, _, errOut := run(t, "-C", dir, "skills", "add", "./local-registry"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	got := descriptorOf(t, dir)
	if !strings.Contains(got, "skills/alpha") || !strings.Contains(got, "skills/beta") {
		t.Fatalf("select-all did not select both:\n%s", got)
	}
}

func TestThePickerIsFilterable(t *testing.T) {
	dir := twoSkillRegistry(t)
	// Filter down to beta, then toggle and submit what is left.
	tty(t, keyFilter+"bet"+keyEnter+keySpace+keyEnter)
	if code, _, errOut := run(t, "-C", dir, "skills", "add", "./local-registry"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	got := descriptorOf(t, dir)
	if !strings.Contains(got, "skills/beta") || strings.Contains(got, "skills/alpha") {
		t.Fatalf("the filter did not narrow the picker:\n%s", got)
	}
}

func TestEmptyPickerAnswerWritesNothing(t *testing.T) {
	dir := twoRegistries(t)
	tty(t, pickNone)
	code, _, errOut := run(t, "-C", dir, "skills", "add", "./acme-registry")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if strings.Contains(descriptorOf(t, dir), "gamma") {
		t.Fatalf("an empty answer still wrote an entry:\n%s", descriptorOf(t, dir))
	}
}

func TestEscRefusesThePickerAndWritesNothing(t *testing.T) {
	dir := twoRegistries(t)
	tty(t, keyEsc)
	code, _, errOut := run(t, "-C", dir, "skills", "add", "./acme-registry")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if strings.Contains(descriptorOf(t, dir), "gamma") {
		t.Fatalf("esc still wrote an entry:\n%s", descriptorOf(t, dir))
	}
}

func TestPickerOnANonConventionalRepoWalksForSkillManifests(t *testing.T) {
	dir := localProject(t, "version: 1\nregistries:\n  default: ./local-registry\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md":             "---\nname: alpha\n---\na\n",
		"third-party/.git/objects/keep":                    "x\n",
		"third-party/.hidden/SKILL.md":                     "---\nname: hidden\n---\nh\n",
		"third-party/packages/one/SKILL.md":                "---\nname: one\n---\n1\n",
		"third-party/packages/one/references/deep/note.md": "n\n",
		"third-party/deep/a/b/c/d/e/SKILL.md":              "---\nname: deep\n---\nd\n",
	})
	// What the walk found is read off the non-interactive listing: the form
	// draws the same candidates, but it draws them on a terminal.
	notty(t)
	code, _, errOut := run(t, "-C", dir, "skills", "add", "./third-party")
	if code != ExitConfig {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(errOut, "packages/one") {
		t.Fatalf("the walk did not find the skill: %q", errOut)
	}
	for _, unwanted := range []string{".git", ".hidden", "references/deep"} {
		if strings.Contains(errOut, unwanted) {
			t.Fatalf("the walk did not skip %q: %q", unwanted, errOut)
		}
	}
	if !strings.Contains(errOut, "depth") {
		t.Fatalf("no message about the depth cap: %q", errOut)
	}
	tty(t, pickFirst)
	if code, _, errOut := run(t, "-C", dir, "skills", "add", "./third-party"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(descriptorOf(t, dir), "include:\n      - packages/one") {
		t.Fatalf("descriptor:\n%s", descriptorOf(t, dir))
	}
}

func TestRulesOnANonConventionalRepoRequireAnExplicitInclude(t *testing.T) {
	dir := localProject(t, "version: 1\nregistries:\n  default: ./local-registry\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\na\n",
		"third-party/docs/style.md":            "be nice\n",
	})
	tty(t, pickFirst)
	code, _, errOut := run(t, "-C", dir, "rules", "add", "./third-party")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d (%q)", code, ExitConfig, errOut)
	}
	if !strings.Contains(errOut, SkillManifest) || !strings.Contains(errOut, "--include") {
		t.Fatalf("message does not say why: %q", errOut)
	}
}

func TestSkillDirsSkipsDotDirsAndStopsAtTheDepthCap(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{
		".git/x/SKILL.md", ".hidden/SKILL.md",
		"one/SKILL.md", "one/nested/SKILL.md",
		"a/b/c/d/e/SKILL.md",
		"deep/p/q/r/s/t/SKILL.md",
	} {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("---\nname: x\n---\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	paths, capped := skillDirs(root)
	want := []string{"a/b/c/d/e", "one"}
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Fatalf("paths = %v, want %v", paths, want)
	}
	if !capped {
		t.Fatal("the depth cap was reached and not reported")
	}
}

// stdinFrom points os.Stdin at f for the duration of the test: the real isTTY
// is left in place, so what is exercised is the terminal test itself.
func stdinFrom(t *testing.T, f *os.File) {
	t.Helper()
	prev := os.Stdin
	os.Stdin = f
	t.Cleanup(func() { os.Stdin = prev })
}

func TestIsTTYIsFalseForEverythingThatIsNotATerminal(t *testing.T) {
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	t.Cleanup(func() { pr.Close(); pw.Close() })
	reg, err := os.CreateTemp(t.TempDir(), "")
	if err != nil {
		t.Fatalf("temp file: %v", err)
	}
	t.Cleanup(func() { reg.Close() })
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatalf("open %s: %v", os.DevNull, err)
	}
	t.Cleanup(func() { null.Close() })

	for name, f := range map[string]*os.File{"/dev/null": null, "pipe": pr, "regular file": reg} {
		stdinFrom(t, f)
		if isTTY() {
			t.Fatalf("%s counts as a terminal", name)
		}
	}
}

// The text labels and the --json field names name the same two things: `source`
// is the source, spelled as the lock spells it, and `registry` is the alias the
// descriptor named, in info as in `ls -a`.
func TestInfoJSONFieldNamesMatchTheTextLabels(t *testing.T) {
	dir := localProject(t, "version: 1\nregistries:\n  default: ./local-registry\n  vendor: ./local-registry\n"+
		"skills:\n  - source: vendor\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\ndescription: does alpha\n---\nbody\n",
	})
	_, out, _ := run(t, "-C", dir, "skills", "info", "alpha")
	for _, want := range []string{"source       ./local-registry", "registry     vendor"} {
		if !strings.Contains(out, want) {
			t.Fatalf("info text misses %q:\n%s", want, out)
		}
	}
	code, jsonOut, _ := run(t, "-C", dir, "--json", "skills", "info", "alpha")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, jsonOut)
	}
	var env struct {
		Data struct {
			Source   string `json:"source"`
			Registry string `json:"registry"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &env); err != nil {
		t.Fatal(err)
	}
	if env.Data.Source != "./local-registry" || env.Data.Registry != "vendor" {
		t.Fatalf("json swaps the two: %+v", env.Data)
	}
}

// The info line names the registry by its alias and its source by the path the
// lock, `status` and its own `add` suggestion spell, even when the cleaned path
// happens to read like the alias.
func TestNonConventionalLineSpellsThePathSource(t *testing.T) {
	for _, decl := range []string{"./loose", "../loose"} {
		t.Run(decl, func(t *testing.T) {
			dir := localProject(t, "version: 1\nregistries:\n  default: ./local-registry\n  loose: "+decl+"\n", map[string]string{
				"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\na\n",
				decl + "/packages/x/SKILL.md":          "---\nname: x\n---\nx\n",
			})
			code, _, errOut := run(t, "-C", dir, "skills", "ls", "-a")
			if code != ExitOK {
				t.Fatalf("exit = %d (%q)", code, errOut)
			}
			want := "registry loose (" + decl + ") follows no folder convention"
			if !strings.Contains(errOut, want) {
				t.Fatalf("info line misses %q:\n%s", want, errOut)
			}
			if !strings.Contains(errOut, "souk skills add "+decl+"`") {
				t.Fatalf("suggestion does not spell the source as %q:\n%s", decl, errOut)
			}
		})
	}
}

// A resource that entered through a glob entry is declared: once the lock
// covers it, `info` says what `status` and `<type> ls` say about it, and its
// --json payload carries the same `installed`, `registry`, `source` and `path`
// a literal entry would.
func TestInfoResolvesAGlobEntryFromTheLock(t *testing.T) {
	files := map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\ndescription: does alpha\n---\nbody\n",
		"local-registry/skills/other/SKILL.md": "---\nname: other\ndescription: does other\n---\nbody\n",
	}
	glob := localProject(t, "version: 1\nregistries:\n  default: ./local-registry\n"+
		"skills:\n  - source: default\n    include: [\"skills/*\"]\n", files)

	if code, _, errOut := run(t, "-C", glob, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	code, out, errOut := run(t, "-C", glob, "skills", "info", "alpha")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "state        "+StateOK) {
		t.Fatalf("info on a globbed resource is not ok:\n%s", out)
	}
	code, jsonOut, _ := run(t, "-C", glob, "--json", "skills", "info", "alpha")
	if code != ExitOK {
		t.Fatalf("json exit = %d (%q)", code, jsonOut)
	}
	if !infoInstalled(t, jsonOut) {
		t.Fatalf("json reports a globbed resource as not installed: %s", jsonOut)
	}

	// The same project written with a literal entry answers the same way.
	lit := localProject(t, "version: 1\nregistries:\n  default: ./local-registry\n"+
		"skills:\n  - source: default\n    include: [skills/alpha]\n", files)
	if code, _, errOut := run(t, "-C", lit, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	_, litOut, _ := run(t, "-C", lit, "skills", "info", "alpha")
	if litOut != out {
		t.Fatalf("glob and literal entries disagree:\nglob:\n%s\nliteral:\n%s", out, litOut)
	}

	// A resource the lock does not cover keeps the undeclared answer.
	if _, out, _ := run(t, "-C", lit, "skills", "info", "other"); !strings.Contains(out, "not declared in "+DescriptorName) {
		t.Fatalf("info on an undeclared resource:\n%s", out)
	}
}

// infoInstalled reads the field a wrapper branches on out of an info payload.
func infoInstalled(t *testing.T, jsonOut string) bool {
	t.Helper()
	var env struct {
		Data struct {
			Installed bool `json:"installed"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &env); err != nil {
		t.Fatalf("%v: %s", err, jsonOut)
	}
	return env.Data.Installed
}

// An empty listing still carries the key its documented shape promises, the
// way `status` does, so a consumer can range over it without a nil check.
func TestEmptyListingsCarryAnEmptyListInJSON(t *testing.T) {
	dir := localProject(t, localDefault, map[string]string{"local-registry/README.md": "empty\n"})
	for _, tc := range []struct {
		args []string
		key  string
	}{
		{[]string{"skills", "ls"}, "rows"},
		{[]string{"rules", "ls"}, "rows"},
		{[]string{"rules", "ls", "-a"}, "available"},
	} {
		code, out, errOut := run(t, append([]string{"-C", dir, "--json"}, tc.args...)...)
		if code != ExitOK {
			t.Fatalf("%v exit = %d (%q)", tc.args, code, errOut)
		}
		var env struct {
			Data map[string]json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal([]byte(out), &env); err != nil {
			t.Fatalf("%v is not an envelope: %v (%q)", tc.args, err, out)
		}
		if string(env.Data[tc.key]) != "[]" {
			t.Errorf("%v data.%s = %q, want []", tc.args, tc.key, env.Data[tc.key])
		}
	}
}

// Before the first sync the lock covers nothing, but a glob entry still
// declares what it selects: `info` says so, in the same words the literal form
// of the same entry gets, and carries the diagnostic `status` and `ls` carry.
func TestInfoOnAnUnsyncedGlobEntryReportsItDeclared(t *testing.T) {
	files := map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\ndescription: does alpha\n---\nbody\n",
		"local-registry/skills/other/SKILL.md": "---\nname: other\ndescription: does other\n---\nbody\n",
	}
	glob := localProject(t, localDefault+"skills:\n  - source: default\n    include: [\"skills/a*\"]\n", files)

	code, out, errOut := run(t, "-C", glob, "skills", "info", "alpha")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "state        "+StateMissing) {
		t.Fatalf("info on an unsynced glob entry does not report it declared:\n%s", out)
	}
	if !strings.Contains(errOut, deferredMessage(1)) {
		t.Fatalf("info misses the deferred-entries diagnostic:\n%s", errOut)
	}
	if _, jsonOut, _ := run(t, "-C", glob, "--json", "skills", "info", "alpha"); !infoInstalled(t, jsonOut) {
		t.Fatalf("json reports a declared but unsynced resource as not installed: %s", jsonOut)
	}

	// A resource the same registry publishes and no entry selects keeps the
	// undeclared answer.
	if _, out, _ := run(t, "-C", glob, "skills", "info", "other"); !strings.Contains(out, "not declared in "+DescriptorName) {
		t.Fatalf("info on an undeclared resource:\n%s", out)
	}
	if _, jsonOut, _ := run(t, "-C", glob, "--json", "skills", "info", "other"); infoInstalled(t, jsonOut) {
		t.Fatalf("json reports an undeclared resource as installed: %s", jsonOut)
	}

	// The literal form of the same entry, also unsynced, answers the same way.
	lit := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", files)
	_, litOut, _ := run(t, "-C", lit, "skills", "info", "alpha")
	if litOut != out {
		t.Fatalf("glob and literal entries disagree before sync:\nglob:\n%s\nliteral:\n%s", out, litOut)
	}
}

// symlinkedRuleProject is a path registry publishing one real rule and one
// whose directory is a symlink: `add` refuses the second at sync time, so no
// listing may offer it.
func symlinkedRuleProject(t *testing.T) string {
	t.Helper()
	dir := localProject(t, localDefault, map[string]string{
		"local-registry/rules/good/good.md": "---\ndescription: A good rule\n---\nbe good\n",
		"local-registry/skills/ok/SKILL.md": "---\nname: ok\ndescription: An ok skill\n---\no\n",
	})
	if err := os.Symlink("/etc", filepath.Join(dir, "local-registry", "rules", "linked")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	return dir
}

// `rules ls -a` advertises what `rules add` accepts, so a rule whose
// registry-side file is a symlink is a warning rather than a row.
func TestRulesLsAllDoesNotAdvertiseASymlinkedRule(t *testing.T) {
	dir := symlinkedRuleProject(t)
	code, out, errOut := run(t, "-C", dir, "rules", "ls", "-a")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if strings.Contains(out, "linked") {
		t.Fatalf("rules ls -a advertises a symlinked rule: %q", out)
	}
	if !strings.Contains(out, "good") {
		t.Fatalf("rules ls -a dropped the readable rule too: %q", out)
	}
	for _, want := range []string{"warning", "linked", "default", "symlink"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("warning misses %q: %q", want, errOut)
		}
	}
	code, out, _ = run(t, "-C", dir, "--json", "rules", "ls", "-a")
	if code != ExitOK {
		t.Fatalf("--json exit = %d (%q)", code, out)
	}
	var env struct {
		Data        lsAvailableData `json:"data"`
		Diagnostics []Diagnostic    `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("not an envelope: %v (%q)", err, out)
	}
	names := make([]string, 0, len(env.Data.Available))
	for _, f := range env.Data.Available {
		names = append(names, f.Name)
	}
	if slices.Contains(names, "linked") || !slices.Contains(names, "good") {
		t.Fatalf("--json available = %v", names)
	}
	if !slices.ContainsFunc(env.Diagnostics, func(d Diagnostic) bool {
		return strings.Contains(d.Message, "rule linked in registry default is not listed")
	}) {
		t.Fatalf("--json diagnostics miss the warning: %q", out)
	}
}

// The picker lists what `add` can install, so it does not offer the symlinked
// rule either - and the name, typed anyway, keeps its exit-2 refusal.
func TestAddPickerDoesNotOfferASymlinkedRule(t *testing.T) {
	dir := symlinkedRuleProject(t)
	// The candidate list is the same one the form is built from, read off the
	// non-interactive listing so no terminal is needed to see it.
	notty(t)
	code, out, errOut := run(t, "-C", dir, "rules", "add", "./local-registry")
	if code != ExitConfig {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if strings.Contains(out+errOut, "rules/linked") {
		t.Fatalf("the picker offered a symlinked rule: %q", out+errOut)
	}
	if !strings.Contains(out+errOut, "rules/good") {
		t.Fatalf("the picker dropped the readable rule too: %q", out+errOut)
	}
	tty(t, pickNone)
	if code, _, errOut := run(t, "-C", dir, "rules", "add", "./local-registry"); code != ExitOK {
		t.Fatalf("cancelling the picker: exit = %d (%q)", code, errOut)
	}
	if strings.Contains(descriptorOf(t, dir), "rules/good") {
		t.Fatalf("a cancelled picker still wrote an entry:\n%s", descriptorOf(t, dir))
	}
	code, _, errOut = run(t, "-C", dir, "rules", "add", "--source", "default", "linked")
	if code != ExitConfig || !strings.Contains(errOut, "symlink") {
		t.Fatalf("typed anyway: exit = %d (%q)", code, errOut)
	}
}

// symlinkedDirProject is a path registry publishing one real and one symlinked
// resource of each directory-shaped type: a materialised resource may hold no
// symlink, so the linked skill is a warning rather than a row.
func symlinkedDirProject(t *testing.T) string {
	t.Helper()
	dir := localProject(t, localDefault, map[string]string{
		"local-registry/skills/good/SKILL.md": "---\nname: good\ndescription: A good skill\n---\ng\n",
		"elsewhere/linkedskill/SKILL.md":      "---\nname: linkedskill\ndescription: A linked skill\n---\nl\n",
	})
	for _, l := range [][2]string{
		{"../../elsewhere/linkedskill", "local-registry/skills/linkedskill"},
	} {
		if err := os.Symlink(l[0], filepath.Join(dir, filepath.FromSlash(l[1]))); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	return dir
}

// A symlinked skill directory reaches the listing and is warned out there,
// exactly as a symlinked rule is - it does not vanish before any judgement
// runs.
func TestLsAllDoesNotAdvertiseASymlinkedSkill(t *testing.T) {
	dir := symlinkedDirProject(t)
	for _, tc := range []struct{ group, kept, linked string }{
		{"skills", "good", "linkedskill"},
	} {
		code, out, errOut := run(t, "-C", dir, tc.group, "ls", "-a")
		if code != ExitOK {
			t.Fatalf("%s ls -a exit = %d (%q)", tc.group, code, errOut)
		}
		if strings.Contains(out, tc.linked) {
			t.Fatalf("%s ls -a advertises a symlinked resource: %q", tc.group, out)
		}
		if !strings.Contains(out, tc.kept) {
			t.Fatalf("%s ls -a dropped the readable resource too: %q", tc.group, out)
		}
		for _, want := range []string{"warning", tc.linked, "default", "symlink"} {
			if !strings.Contains(errOut, want) {
				t.Fatalf("%s warning misses %q: %q", tc.group, want, errOut)
			}
		}

		code, out, _ = run(t, "-C", dir, "--json", tc.group, "ls", "-a")
		if code != ExitOK {
			t.Fatalf("%s --json exit = %d (%q)", tc.group, code, out)
		}
		var env struct {
			Data        lsAvailableData `json:"data"`
			Diagnostics []Diagnostic    `json:"diagnostics"`
		}
		if err := json.Unmarshal([]byte(out), &env); err != nil {
			t.Fatalf("not an envelope: %v (%q)", err, out)
		}
		names := make([]string, 0, len(env.Data.Available))
		for _, f := range env.Data.Available {
			names = append(names, f.Name)
		}
		if slices.Contains(names, tc.linked) || !slices.Contains(names, tc.kept) {
			t.Fatalf("%s --json available = %v", tc.group, names)
		}
		if !slices.ContainsFunc(env.Diagnostics, func(d Diagnostic) bool {
			return strings.Contains(d.Message, tc.linked+" in registry default is not listed")
		}) {
			t.Fatalf("%s --json diagnostics miss the warning: %q", tc.group, out)
		}
	}
}

// A glob that selects a symlinked skill refuses, as the same glob over a
// symlinked rule does, instead of narrowing its selection in silence.
func TestGlobOverASymlinkedSkillRefuses(t *testing.T) {
	dir := symlinkedDirProject(t)
	entry := localDefault + "skills:\n  - source: default\n    include: [skills/*]\n"
	if err := os.WriteFile(filepath.Join(dir, DescriptorName), []byte(entry), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := run(t, "-C", dir, "sync")
	if code != ExitConfig || !strings.Contains(errOut, "symlink") || !strings.Contains(errOut, "linkedskill") {
		t.Fatalf("glob over a symlinked skill: exit = %d (%q)", code, errOut)
	}
}

// danglingProject is a path registry publishing one real and one dangling
// symlink of each type. A link whose target is missing is still a symlink in
// a registry resource, so it must be judged as one rather than disappear.
func danglingProject(t *testing.T) string {
	t.Helper()
	dir := localProject(t, localDefault, map[string]string{
		"local-registry/skills/good/SKILL.md":       "---\nname: good\ndescription: A good skill\n---\ng\n",
		"local-registry/rules/good/good.md":         "---\ndescription: A good rule\n---\nbe good\n",
		"local-registry/bundles/good/Taskfile.yaml": "version: '3'\n",
		"local-registry/bundles/good/README.md":     "---\ndescription: A good bundle\n---\n",
	})
	for _, l := range [][2]string{
		{"../../nowhere/gone", "local-registry/skills/dangling"},
		{"../../nowhere/gone", "local-registry/rules/dangler"},
		{"../../nowhere/gone", "local-registry/bundles/danglob"},
	} {
		if err := os.Symlink(l[0], filepath.Join(dir, filepath.FromSlash(l[1]))); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	return dir
}

// A dangling link is scanned like a resolvable one, so the listings warn about
// it by name instead of dropping it in silence.
func TestLsAllWarnsAboutADanglingRegistrySymlink(t *testing.T) {
	dir := danglingProject(t)
	for _, tc := range []struct{ group, kept, linked string }{
		{"skills", "good", "dangling"},
		{"rules", "good", "dangler"},
		{"bundles", "good", "danglob"},
	} {
		code, out, errOut := run(t, "-C", dir, tc.group, "ls", "-a")
		if code != ExitOK {
			t.Fatalf("%s ls -a exit = %d (%q)", tc.group, code, errOut)
		}
		if strings.Contains(out, tc.linked) {
			t.Fatalf("%s ls -a advertises a dangling symlink: %q", tc.group, out)
		}
		if !strings.Contains(out, tc.kept) {
			t.Fatalf("%s ls -a dropped the readable resource too: %q", tc.group, out)
		}
		for _, want := range []string{"warning", tc.linked, "default", "symlink"} {
			if !strings.Contains(errOut, want) {
				t.Fatalf("%s warning misses %q: %q", tc.group, want, errOut)
			}
		}
		if !strings.Contains(errOut, tc.linked+" in registry default is not listed") {
			t.Fatalf("%s warning does not say it is not listed: %q", tc.group, errOut)
		}
	}
}

// `add` on a dangling link refuses it as the symlink it is, not as a name the
// registry never published.
func TestAddRefusesADanglingRegistrySymlink(t *testing.T) {
	for _, tc := range []struct{ group, name string }{
		{"skills", "dangling"},
		{"rules", "dangler"},
	} {
		dir := danglingProject(t)
		code, _, errOut := run(t, "-C", dir, tc.group, "add", tc.name, "--source", "default")
		if code != ExitConfig || !strings.Contains(errOut, "symlink") {
			t.Fatalf("%s add %s: exit = %d (%q)", tc.group, tc.name, code, errOut)
		}
		if strings.Contains(errOut, "does not contain") {
			t.Fatalf("%s add %s blames the registry: %q", tc.group, tc.name, errOut)
		}
	}
}

// A glob that selects a dangling link is exit 2, as it is for a resolvable
// one, instead of narrowing its selection in silence.
func TestGlobOverADanglingSkillRefuses(t *testing.T) {
	dir := danglingProject(t)
	entry := localDefault + "skills:\n  - source: default\n    include: [skills/*]\n"
	if err := os.WriteFile(filepath.Join(dir, DescriptorName), []byte(entry), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := run(t, "-C", dir, "sync")
	if code != ExitConfig || !strings.Contains(errOut, "symlink") || !strings.Contains(errOut, "dangling") {
		t.Fatalf("glob over a dangling skill: exit = %d (%q)", code, errOut)
	}
}

// ------------------------------------------------------- nesting and plugins

// nestedRegistry publishes its skills under category directories, one of which
// is a plugin loading two of them by its `skills` key. `scratch` is in no
// plugin, and `gone` names a skill nobody published.
func nestedRegistry(t *testing.T, descriptor string) string {
	t.Helper()
	return localProject(t, descriptor, map[string]string{
		"local-registry/skills/writing/.claude-plugin/plugin.json": `{"name":"release-tools","skills":["./changelog","./release-notes"]}`,
		"local-registry/skills/gone/.claude-plugin/plugin.json":    `{"name":"gone","skills":["./never-published"]}`,
		"local-registry/skills/writing/changelog/SKILL.md":         "---\nname: changelog\ndescription: writes the changelog\n---\nc\n",
		"local-registry/skills/writing/release-notes/SKILL.md":     "---\nname: release-notes\ndescription: writes release notes\n---\nr\n",
		"local-registry/skills/scratch/SKILL.md":                   "---\nname: scratch\ndescription: listed by no plugin\n---\ns\n",
		"local-registry/rules/commit-style/README.md":              "---\ndescription: how we write commits\n---\nthe commit rules\n",
		"local-registry/rules/commit-style/subjects.md":            "imperative mood\n",
	})
}

// A skill is marked by its own SKILL.md, so a registry may file it under as
// many category directories as it likes: the category is not a resource, and
// the skill still installs flat under its own name.
func TestASkillIsFoundAtWhateverDepthItSits(t *testing.T) {
	dir := nestedRegistry(t, localDefault+"skills:\n  - source: default\n    include: [skills/writing/changelog]\n")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DefaultSkillsDir, "changelog", "SKILL.md"); !strings.Contains(got, "name: changelog") {
		t.Fatalf("not installed flat under its own name: %q", got)
	}
	if !strings.Contains(readFile(t, dir, LockName), "skills/writing/changelog") {
		t.Fatalf("the lock does not record where the registry keeps it:\n%s", readFile(t, dir, LockName))
	}
	// The category itself is not a skill: it carries no SKILL.md.
	if code, _, errOut := run(t, "-C", dir, "skills", "add", "--source", "default", "writing"); code != ExitConfig {
		t.Fatalf("a category was installable: exit = %d (%q)", code, errOut)
	}
}

// orderedRegistries is two registries, the first with two plugins whose
// skills sort the other way round from the plugins, so a listing that sorts by
// skill name alone cannot pass by accident.
func orderedRegistries(t *testing.T) string {
	t.Helper()
	return localProject(t, "version: 1\nregistries:\n  default: ./local-registry\n  acme: ./acme-registry\n", map[string]string{
		"local-registry/plugins/zebra/.claude-plugin/plugin.json":       `{"name":"zebra"}`,
		"local-registry/plugins/zebra/skills/alfa/SKILL.md":             "---\nname: alfa\ndescription: a\n---\na\n",
		"local-registry/plugins/alpha-tools/.claude-plugin/plugin.json": `{"name":"alpha-tools"}`,
		"local-registry/plugins/alpha-tools/skills/zulu/SKILL.md":       "---\nname: zulu\ndescription: z\n---\nz\n",
		"local-registry/plugins/alpha-tools/skills/bravo/SKILL.md":      "---\nname: bravo\ndescription: b\n---\nb\n",
		"local-registry/skills/loner/SKILL.md":                          "---\nname: loner\ndescription: listed by no plugin\n---\nl\n",
		"acme-registry/skills/gamma/SKILL.md":                           "---\nname: gamma\ndescription: acme\n---\ng\n",
	})
}

// order is the rows of a listing, top to bottom, as the names they carry. It
// reads the first cell only: a name that happens to appear in a description is
// not a row, and a test about ordering must not count it as one.
func order(t *testing.T, out string, names ...string) []string {
	t.Helper()
	var seen []string
	for _, line := range strings.Split(out, "\n") {
		cells := strings.Split(line, "\u2502")
		if len(cells) < 2 {
			continue
		}
		name := strings.TrimSpace(cells[1])
		if slices.Contains(names, name) {
			seen = append(seen, name)
		}
	}
	return seen
}

// A plugin is a block, the blocks in the order of the plugins' names. What no
// plugin loads sorts last, because `altre` is a residue and not a heading
// anyone chose.
func TestLsAllOrdersSkillsByPluginNameThenName(t *testing.T) {
	dir := orderedRegistries(t)
	code, out, errOut := run(t, "-C", dir, "skills", "ls", "-a")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	got := order(t, out, "zulu", "alfa", "bravo", "loner")
	want := []string{"bravo", "zulu", "alfa", "loner"}
	if !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v:\n%s", got, want, out)
	}
}

// A plugin belongs to the registry that declares it, so a registry is a block
// of the listing: interleaving two registries by name would group what is not
// one group.
func TestLsAllKeepsEachRegistryInItsOwnBlock(t *testing.T) {
	dir := orderedRegistries(t)
	code, out, errOut := run(t, "-C", dir, "skills", "ls", "-a")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	// `acme` sorts before `default`, and its only skill sorts after some of
	// default's by name: only the registry block can put it first.
	got := order(t, out, "gamma", "alfa", "loner")
	want := []string{"gamma", "alfa", "loner"}
	if !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v:\n%s", got, want, out)
	}
}

// Without a plugin there is nothing to group, so the listing degenerates to the
// alphabetical one it has always been.
func TestLsAllWithoutAPluginStaysAlphabetical(t *testing.T) {
	dir := twoRegistries(t)
	code, out, errOut := run(t, "-C", dir, "skills", "ls", "-a")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	got := order(t, out, "alpha", "beta")
	if !slices.Equal(got, []string{"alpha", "beta"}) {
		t.Fatalf("order = %v:\n%s", got, out)
	}
}

func TestLsAllGroupsSkillsByPluginAndFilesTheRestUnderAltre(t *testing.T) {
	dir := nestedRegistry(t, localDefault)
	code, out, errOut := run(t, "-C", dir, "skills", "ls", "-a")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	for _, want := range []string{"PLUGIN", "release-tools", ungroupedPlugin} {
		if !strings.Contains(out, want) {
			t.Fatalf("listing misses %q:\n%s", want, out)
		}
	}
	// A skill path no scan turned up is dropped rather than believed, so the
	// plugin that loads only such a path leaves no heading behind.
	if strings.Contains(out, "gone") {
		t.Fatalf("a plugin listing an unpublished path was believed:\n%s", out)
	}
}

// `skills add` of a plugin does not declare the plugin: it expands into the
// skill paths it loads, so a skill added upstream does not enter the project.
func TestAddingAPluginWritesTheSkillPathsItLists(t *testing.T) {
	dir := nestedRegistry(t, localDefault)
	code, out, errOut := run(t, "-C", dir, "skills", "add", "--source", "default", "release-tools")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "plugin release-tools (2 skills)") {
		t.Fatalf("the line does not name the plugin: %q", out)
	}
	d := descriptorOf(t, dir)
	for _, want := range []string{"skills/writing/changelog", "skills/writing/release-notes"} {
		if !strings.Contains(d, want) {
			t.Fatalf("descriptor misses %q:\n%s", want, d)
		}
	}
	if strings.Contains(d, "release-tools") {
		t.Fatalf("the plugin itself was written to the descriptor:\n%s", d)
	}
	for _, name := range []string{"changelog", "release-notes"} {
		if got := readFile(t, dir, DefaultSkillsDir, name, "SKILL.md"); !strings.Contains(got, name) {
			t.Fatalf("%s not installed: %q", name, got)
		}
	}
}

// Plugin names and skill names share one namespace: a silent precedence would
// install something other than what was typed.
func TestANameThatIsBothAPluginAndASkillIsExitTwo(t *testing.T) {
	dir := localProject(t, localDefault, map[string]string{
		"local-registry/plugins/tools/.claude-plugin/plugin.json": `{"name":"tools"}`,
		"local-registry/plugins/tools/skills/alpha/SKILL.md":      "---\nname: alpha\ndescription: a\n---\na\n",
		"local-registry/skills/tools/SKILL.md":                    "---\nname: tools\ndescription: t\n---\nt\n",
	})
	code, _, errOut := run(t, "-C", dir, "skills", "add", "--source", "default", "tools")
	if code != ExitConfig || !strings.Contains(errOut, "both a plugin and a skill") {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
}

// Without a plugin nothing is grouped, and the column that would say the same
// thing on every row is not printed.
func TestARegistryWithoutAPluginListsSkillsFlat(t *testing.T) {
	dir := localProject(t, localDefault, map[string]string{
		"local-registry/skills/writing/changelog/SKILL.md": "---\nname: changelog\ndescription: c\n---\nc\n",
	})
	code, out, errOut := run(t, "-C", dir, "skills", "ls", "-a")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if strings.Contains(out, "PLUGIN") || strings.Contains(out, ungroupedPlugin) {
		t.Fatalf("a registry with no plugin grouped something:\n%s", out)
	}
	if !strings.Contains(out, "changelog") {
		t.Fatalf("listing misses the skill:\n%s", out)
	}
}

// A rule's description is the one in the README at its root.
func TestARulesDescriptionComesFromTheReadmeAtItsRoot(t *testing.T) {
	dir := nestedRegistry(t, localDefault)
	code, out, errOut := run(t, "-C", dir, "rules", "ls", "-a")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "how we write commits") {
		t.Fatalf("listing misses the rule description:\n%s", out)
	}
}

// pluginOf is the PLUGIN cell of the listing row that carries name.
func pluginOf(t *testing.T, out, name string) string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		cells := strings.Split(line, "\u2502")
		if len(cells) > 3 && strings.TrimSpace(cells[1]) == name {
			return strings.TrimSpace(cells[2])
		}
	}
	t.Fatalf("no row for %q:\n%s", name, out)
	return ""
}

func lsAll(t *testing.T, dir string) string {
	t.Helper()
	code, out, errOut := run(t, "-C", dir, "skills", "ls", "-a")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	return out
}

// A plugin's `skills` key adds to its `skills/` directory: a path naming a
// directory of skills loads the ones directly under it, and a skill two levels
// down stays ungrouped.
func TestAPluginsSkillsKeyAddsToItsSkillsDirectory(t *testing.T) {
	dir := localProject(t, localDefault, map[string]string{
		"local-registry/.claude-plugin/plugin.json":      `{"name":"matt","skills":["./skills/engineering"]}`,
		"local-registry/skills/engineering/tdd/SKILL.md": "---\nname: tdd\ndescription: t\n---\nt\n",
		"local-registry/skills/ponytail/SKILL.md":        "---\nname: ponytail\ndescription: p\n---\np\n",
		"local-registry/skills/misc/scratch/SKILL.md":    "---\nname: scratch\ndescription: s\n---\ns\n",
	})
	out := lsAll(t, dir)
	for name, want := range map[string]string{"tdd": "matt", "ponytail": "matt", "scratch": ungroupedPlugin} {
		if got := pluginOf(t, out, name); got != want {
			t.Fatalf("%s plugin = %q, want %q:\n%s", name, got, want, out)
		}
	}
}

// A skill two plugins both load is listed once, under the first in name order.
func TestASkillTwoPluginsLoadIsListedUnderTheFirst(t *testing.T) {
	dir := localProject(t, localDefault, map[string]string{
		"local-registry/.claude-plugin/plugin.json":               `{"name":"zeta","skills":"./plugins/alpha/skills"}`,
		"local-registry/plugins/alpha/.claude-plugin/plugin.json": `{"name":"alpha"}`,
		"local-registry/plugins/alpha/skills/shared/SKILL.md":     "---\nname: shared\ndescription: s\n---\ns\n",
		"local-registry/skills/other/SKILL.md":                    "---\nname: other\ndescription: o\n---\no\n",
	})
	for range 10 {
		out := lsAll(t, dir)
		if got := pluginOf(t, out, "shared"); got != "alpha" {
			t.Fatalf("shared plugin = %q:\n%s", got, out)
		}
	}
}

// `add` with nothing named browses every configured registry, and writes one
// entry per registry something was picked from.
func TestAddWithNothingNamedBrowsesEveryRegistry(t *testing.T) {
	dir := twoRegistries(t)
	// rows: acme, gamma, default, alpha (declared), beta
	tty(t, "j"+keySpace+"jjj"+keySpace+keyEnter)
	code, out, errOut := run(t, "-C", dir, "skills", "add", "--no-sync")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	d := descriptorOf(t, dir)
	for _, want := range []string{"source: acme", "skills/gamma", "skills/beta"} {
		if !strings.Contains(d, want) {
			t.Fatalf("descriptor misses %q:\n%s\n%s", want, d, out)
		}
	}
}

func TestAddWithNothingNamedOffAPromptStillNeedsAName(t *testing.T) {
	dir := twoRegistries(t)
	notty(t)
	if code, _, errOut := run(t, "-C", dir, "skills", "add"); code != ExitConfig || !strings.Contains(errOut, "add needs a name") {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
}

// Rules have no plugins: the tree is registry > rule.
func TestRulesAddWithNothingNamedBrowsesRegistriesThenRules(t *testing.T) {
	dir := twoRegistries(t)
	tty(t, "j"+keySpace+keyEnter) // rows: default, golang
	if code, _, errOut := run(t, "-C", dir, "rules", "add", "--no-sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if d := descriptorOf(t, dir); !strings.Contains(d, "rules/golang") {
		t.Fatalf("descriptor misses the rule:\n%s", d)
	}
}

// A plugin below the root takes the union of what its `skills` key names - one
// skill, or a directory of them - and its own `skills/` directory.
func TestAPluginBelowTheRootUnitesEveryPlaceItsSkillsAreListed(t *testing.T) {
	skill := func(n string) string { return "---\nname: " + n + "\ndescription: d\n---\nb\n" }
	dir := localProject(t, localDefault, map[string]string{
		"local-registry/skills/kit/.claude-plugin/plugin.json": `{"name":"kit","skills":["./extra/one","./more"]}`,
		"local-registry/skills/kit/extra/one/SKILL.md":         skill("one"),
		"local-registry/skills/kit/more/two/SKILL.md":          skill("two"),
		"local-registry/skills/kit/skills/three/SKILL.md":      skill("three"),
		"local-registry/skills/four/SKILL.md":                  skill("four"),
	})
	out := lsAll(t, dir)
	for name, want := range map[string]string{"one": "kit", "two": "kit", "three": "kit", "four": ungroupedPlugin} {
		if got := pluginOf(t, out, name); got != want {
			t.Fatalf("%s plugin = %q, want %q:\n%s", name, got, want, out)
		}
	}
}

// A registry's `.claude/` holds what it installs or keeps for itself: never
// registry content, whatever points at it.
func TestDiscoveryNeverOffersARegistrysOwnClaudeDir(t *testing.T) {
	own := map[string]string{
		".claude/skills/own/SKILL.md":                       "---\nname: own\n---\no\n",
		".claude/rules/own/own.md":                          "own rule\n",
		".claude/plugins/ownkit/.claude-plugin/plugin.json": `{"name":"ownkit"}`,
		".claude/plugins/ownkit/skills/kitskill/SKILL.md":   "---\nname: kitskill\n---\nk\n",
		".claude-plugin/plugin.json":                        `{"name":"root","skills":["./.claude/skills","./.claude/skills/own"]}`,
	}
	for _, tc := range []struct {
		name, src string
		files     map[string]string
	}{
		{"conventional", "./local-registry", map[string]string{
			"skills/alpha/SKILL.md":  "---\nname: alpha\n---\na\n",
			"rules/golang/golang.md": "use gofmt\n",
		}},
		{"non-conventional", "./third-party", map[string]string{
			"packages/alpha/SKILL.md": "---\nname: alpha\n---\na\n",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{}
			for p, c := range tc.files {
				files[strings.TrimPrefix(tc.src, "./")+"/"+p] = c
			}
			for p, c := range own {
				files[strings.TrimPrefix(tc.src, "./")+"/"+p] = c
			}
			descriptor := "version: 1\nregistries:\n  default: " + tc.src + "\n"
			dir := localProject(t, descriptor, files)
			notty(t)
			var seen []string
			if tc.name == "conventional" {
				for _, typ := range []string{"skills", "rules", "plugins"} {
					_, out, errOut := run(t, "-C", dir, typ, "ls", "-a")
					seen = append(seen, out, errOut)
				}
			}
			for _, typ := range []string{"skills", "plugins"} {
				_, _, errOut := run(t, "-C", dir, typ, "add", tc.src)
				seen = append(seen, errOut)
			}
			if code, _, errOut := run(t, "-C", dir, "skills", "add", tc.src, "--all"); code != ExitOK {
				t.Fatalf("add --all exit = %d (%q)", code, errOut)
			}
			lock, _ := os.ReadFile(filepath.Join(dir, "souk.lock"))
			seen = append(seen, descriptorOf(t, dir), string(lock))
			all := strings.Join(seen, "\n")
			if !strings.Contains(all, "alpha") {
				t.Fatalf("the registry's own content was not found:\n%s", all)
			}
			for _, unwanted := range []string{".claude/skills/own", ".claude/rules/own", ".claude/plugins", "kitskill", "ownkit"} {
				if strings.Contains(all, unwanted) {
					t.Fatalf("discovery offered %q:\n%s", unwanted, all)
				}
			}
			if _, err := os.Stat(filepath.Join(dir, ".claude", "skills", "own")); err == nil {
				t.Fatal("add --all installed the registry's own .claude/skills/own")
			}
		})
	}
}

// Every harness directory is, like `.claude/`, what a registry installs for
// itself: a skill under one is never offered, whatever points at it.
func TestDiscoveryNeverOffersARegistrysOwnHarnessDirs(t *testing.T) {
	for _, hd := range []string{".agents", ".cursor", ".github", ".opencode", ".gemini", ".devin"} {
		t.Run(hd, func(t *testing.T) {
			files := map[string]string{
				"reg/skills/alpha/SKILL.md":        "---\nname: alpha\n---\na\n",
				"reg/" + hd + "/skills/x/SKILL.md": "---\nname: x\n---\nx\n",
				"reg/.claude-plugin/plugin.json":   `{"name":"root","skills":["./` + hd + `/skills","./` + hd + `/skills/x"]}`,
			}
			dir := localProject(t, "version: 1\nregistries:\n  default: ./reg\n", files)
			notty(t)
			_, out, errOut := run(t, "-C", dir, "skills", "ls", "-a")
			if code, _, e := run(t, "-C", dir, "skills", "add", "./reg", "--all"); code != ExitOK {
				t.Fatalf("add --all exit = %d (%q)", code, e)
			}
			lock, _ := os.ReadFile(filepath.Join(dir, "souk.lock"))
			all := out + errOut + string(lock)
			if !strings.Contains(all, "alpha") {
				t.Fatalf("skills/alpha was not found:\n%s", all)
			}
			if strings.Contains(all, "│ x ") || strings.Contains(all, hd+"/skills/x") {
				t.Fatalf("discovery offered %s/skills/x:\n%s", hd, all)
			}
		})
	}
}
