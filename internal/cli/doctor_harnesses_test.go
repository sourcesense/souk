package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const alphaDescriptor = localDefault + "skills:\n  - source: default\n    include: [skills/alpha]\n"

// harnessProject is a synced project whose machine runs the given harnesses.
func harnessProject(t *testing.T, local, descriptor string, files map[string]string) string {
	t.Helper()
	dir := localProject(t, descriptor, files)
	writeLocal(t, dir, local)
	syncOK(t, dir)
	return dir
}

// An undeclared skill in `.agents/skills/` is an orphan for codex, which reads
// that directory, and is not looked at for claude, which does not.
func TestDoctorLooksForOrphansInTheMachineHarnessDirs(t *testing.T) {
	fakeHome(t)
	for local, want := range map[string]bool{"harnesses: [codex]\n": true, "harnesses: [claude]\n": false} {
		dir := harnessProject(t, local, alphaDescriptor, map[string]string{"local-registry/skills/alpha/SKILL.md": describedSkill})
		writeAt(t, dir, AgentsSkillsDir+"/stray/SKILL.md", "---\nname: stray\ndescription: s\n---\n")
		_, codes, messages := doctorCodes(t, dir)
		if got := slices.Contains(codes, "orphan-resource"); got != want {
			t.Fatalf("%s: orphan reported = %v, want %v: %v\n%s", local, got, want, codes, messages)
		}
		if want && !strings.Contains(messages, "under "+AgentsSkillsDir) {
			t.Fatalf("orphan message misses its directory:\n%s", messages)
		}
	}
}

// A skill of the same name in a home directory a machine harness reads is
// shadowed: `~/.agents/skills` for codex, which `~/.claude/skills` is not.
func TestDoctorLooksForShadowsInTheMachineHarnessHomes(t *testing.T) {
	for _, tc := range []struct {
		local, home string
		want        bool
	}{
		{"harnesses: [codex]\n", ".agents/skills", true},
		{"harnesses: [codex]\n", ".claude/skills", false},
		{"harnesses: [opencode]\n", ".config/opencode/skills", true},
		{"harnesses: [claude]\n", ".agents/skills", false},
	} {
		home := fakeHome(t)
		dir := harnessProject(t, tc.local, alphaDescriptor, map[string]string{"local-registry/skills/alpha/SKILL.md": describedSkill})
		shadow := filepath.Join(home, filepath.FromSlash(tc.home), "alpha")
		if err := os.MkdirAll(shadow, 0o755); err != nil {
			t.Fatal(err)
		}
		code, codes, messages := doctorCodes(t, dir)
		if got := slices.Contains(codes, "shadowed-resource"); got != tc.want || code != ExitOK {
			t.Fatalf("%s %s: exit %d, shadowed = %v, want %v\n%s", tc.local, tc.home, code, got, tc.want, messages)
		}
		if tc.want && !strings.Contains(messages, shadow) {
			t.Fatalf("message misses %s:\n%s", shadow, messages)
		}
	}
}

// Two harnesses sharing a home directory report the shadow once.
func TestDoctorReportsASharedHomeShadowOnce(t *testing.T) {
	home := fakeHome(t)
	dir := harnessProject(t, "harnesses: [codex, gemini]\n", alphaDescriptor, map[string]string{"local-registry/skills/alpha/SKILL.md": describedSkill})
	if err := os.MkdirAll(filepath.Join(home, ".agents", "skills", "alpha"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, codes, messages := doctorCodes(t, dir)
	n := 0
	for _, c := range codes {
		if c == "shadowed-resource" {
			n++
		}
	}
	if n != 1 || strings.Count(messages, filepath.Join(home, ".agents", "skills", "alpha")) != 1 {
		t.Fatalf("shadows = %d:\n%s", n, messages)
	}
}

// skippedLines are the info diagnostics doctor prints for resources a machine
// harness does not load.
func skippedLines(t *testing.T, dir string) []string {
	t.Helper()
	code, out, errOut := run(t, "-C", dir, "--json", "doctor")
	var payload struct {
		Diagnostics []struct{ Level, Code, Message string } `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("json: %v\n%s%s", err, out, errOut)
	}
	if code != ExitOK {
		t.Fatalf("exit = %d:\n%s%s", code, out, errOut)
	}
	var lines []string
	for _, d := range payload.Diagnostics {
		if d.Code == "skipped-resource" {
			if d.Level != LevelInfo {
				t.Fatalf("a skipped resource is %s, want info: %s", d.Level, d.Message)
			}
			lines = append(lines, d.Message)
		}
	}
	return lines
}

// A plugin with `[claude, codex]` is one info line, for codex; with `[codex]`
// alone (scenario 5) it is the same line, and never a warning.
func TestDoctorSaysWhichHarnessSkipsAResource(t *testing.T) {
	fakeHome(t)
	for _, local := range []string{"harnesses: [claude, codex]\n", "harnesses: [codex]\n"} {
		dir := pluginProject(t, localDefault+"plugins:\n  - source: default\n    include: [plugins/quality]\n")
		writeLocal(t, dir, local)
		syncOK(t, dir)
		got := skippedLines(t, dir)
		want := []string{"skipped plugin polaris-quality for codex: codex does not load Claude Code plugins"}
		if !slices.Equal(got, want) {
			t.Fatalf("%s: info lines = %q, want %q", local, got, want)
		}
	}
}

// `doctor --fix` covers every directory souk writes on the machine with a
// `-text` line, and appends only the lines `.gitattributes` lacks.
func TestDoctorFixCoversEveryHarnessDirWithTheTextAttribute(t *testing.T) {
	fakeHome(t)
	for _, tc := range []struct{ local, before, after string }{
		{"harnesses: [codex]\n", "", ".agents/skills/** -text\n"},
		{"harnesses: [claude, codex]\n", "", ".agents/skills/** -text\n.claude/** -text\n"},
		{"harnesses: [claude, codex]\n", ".claude/** -text\n", ".claude/** -text\n.agents/skills/** -text\n"},
	} {
		dir := harnessProject(t, tc.local, harnessDescriptor, harnessFiles())
		if tc.before != "" {
			writeAt(t, dir, ".gitattributes", tc.before)
		}
		gitInit(t, dir)
		gitCmd(t, dir, "config", "core.autocrlf", "true")
		if code, out := doctor(t, dir, "--fix"); code != ExitOK {
			t.Fatalf("%s: exit = %d:\n%s", tc.local, code, out)
		}
		if got := readFile(t, dir, ".gitattributes"); got != tc.after {
			t.Fatalf("%s with %q: .gitattributes = %q, want %q", tc.local, tc.before, got, tc.after)
		}
		if code, out := doctor(t, dir); code != ExitOK || strings.Contains(out, "gitattributes") {
			t.Fatalf("%s: still reported after --fix:\n%s", tc.local, out)
		}
	}
}

// Divergence is checked in every copy the machine writes: an edit to the
// `.agents/skills` one alone is drift.
func TestDoctorChecksDivergenceInEveryHarnessCopy(t *testing.T) {
	fakeHome(t)
	dir := harnessProject(t, "harnesses: [claude, codex]\n", alphaDescriptor, map[string]string{"local-registry/skills/alpha/SKILL.md": describedSkill})
	writeAt(t, dir, AgentsSkillsDir+"/alpha/SKILL.md", describedSkill+"edited\n")
	if _, codes, messages := doctorCodes(t, dir); !slices.Contains(codes, "digest-drifted") {
		t.Fatalf("drift not reported: %v\n%s", codes, messages)
	}
}

// doctor names only the copy that is actually missing, not every copy.
func TestDoctorNamesOnlyTheMissingCopy(t *testing.T) {
	fakeHome(t)
	dir := harnessProject(t, "harnesses: [claude, codex]\n", alphaDescriptor, map[string]string{"local-registry/skills/alpha/SKILL.md": describedSkill})
	if err := os.RemoveAll(filepath.Join(dir, AgentsSkillsDir, "alpha")); err != nil {
		t.Fatal(err)
	}
	_, out := doctor(t, dir)
	if !strings.Contains(out, "missing from .agents/skills/alpha;") {
		t.Fatalf("doctor:\n%s", out)
	}
}

// A copy a dropped harness left is a warning: one sync would delete, or, once
// edited, one sync leaves in place.
func TestDoctorWarnsOnACopyNoHarnessOfTheMachineWrites(t *testing.T) {
	fakeHome(t)
	dir := harnessProject(t, "harnesses: [claude, codex]\n", alphaDescriptor, map[string]string{"local-registry/skills/alpha/SKILL.md": describedSkill})
	writeLocal(t, dir, "harnesses: [codex]\n")
	_, out := doctor(t, dir)
	if !strings.Contains(out, "skill \"alpha\" is still at .claude/skills/alpha") || !strings.Contains(out, "souk sync") {
		t.Fatalf("doctor:\n%s", out)
	}
	writeAt(t, dir, DefaultSkillsDir+"/alpha/SKILL.md", "edited\n")
	mustRun(t, "-C", dir, "sync")
	_, codes, messages := doctorCodes(t, dir)
	if !slices.Contains(codes, "leftover-copy") || !strings.Contains(messages, "differs from the digest") {
		t.Fatalf("drifted copy not reported: %v\n%s", codes, messages)
	}
}
