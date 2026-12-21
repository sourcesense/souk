package cli

import (
	"slices"
	"strings"
	"testing"
)

func TestHarnessesAddCreatesLocalAndRmBackToClaudeDeletesIt(t *testing.T) {
	dir := project(t, localDefault)
	out := mustRun(t, "-C", dir, "harnesses", "add", "codex")
	if got := readFile(t, dir, ".souk", "local.yaml"); got != "harnesses: [claude, codex]\n" {
		t.Fatalf("local.yaml = %q", got)
	}
	if !strings.Contains(out, "souk sync") {
		t.Fatalf("add does not say sync is needed: %q", out)
	}
	out = mustRun(t, "-C", dir, "harnesses", "rm", "codex")
	absent(t, dir, ".souk", "local.yaml")
	if !strings.Contains(out, "souk sync") {
		t.Fatalf("rm does not say sync is needed: %q", out)
	}
}

func TestHarnessesAddRefusesAnUnknownNameListingTheValidOnes(t *testing.T) {
	dir := project(t, localDefault)
	code, _, errOut := run(t, "-C", dir, "harnesses", "add", "kiro")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d", code, ExitConfig)
	}
	if !strings.Contains(errOut, "kiro") || !strings.Contains(errOut, "claude, codex, cursor") {
		t.Fatalf("error does not list the valid names: %q", errOut)
	}
	absent(t, dir, ".souk", "local.yaml")
}

func TestHarnessesLsShowsAPluginSkippedForCodex(t *testing.T) {
	dir := pluginProject(t, localDefault+"plugins:\n  - source: default\n    include: [plugins/quality]\n")
	writeLocal(t, dir, "harnesses: [claude, codex]\n")
	syncOK(t, dir)
	out := mustRun(t, "-C", dir, "harnesses", "ls")
	for _, want := range []string{
		"claude: .claude/skills, .claude/rules",
		"codex: .agents/skills",
		"skipped plugin polaris-quality: codex does not load Claude Code plugins",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("ls misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "claude does not load") {
		t.Fatalf("claude skips nothing:\n%s", out)
	}
}

func TestCompletionOffersTheHarnessNames(t *testing.T) {
	dir := project(t, localDefault)
	wantAll(t, candidates(t, "-C", dir, "harnesses"), "ls", "add", "rm")
	wantAll(t, candidates(t, "-C", dir, "harnesses", "add"), harnessNames()...)
	writeLocal(t, dir, "harnesses: [claude, codex]\n")
	got := candidates(t, "-C", dir, "harnesses", "rm")
	wantAll(t, got, "claude", "codex")
	if slices.Contains(got, "cursor") {
		t.Fatalf("rm offers a harness the machine does not have: %v", got)
	}
}

// `harnesses rm` removes a custom harness by its name; `add` still refuses a
// name that is not in the table.
func TestHarnessesRmRemovesACustomHarnessByName(t *testing.T) {
	dir := project(t, localDefault)
	writeLocal(t, dir, "harnesses:\n  - codex\n  - name: mine\n    skills: tools/skills\n")
	mustRun(t, "-C", dir, "harnesses", "rm", "mine")
	if got := readFile(t, dir, LocalName); strings.Contains(got, "mine") || !strings.Contains(got, "codex") {
		t.Fatalf("local.yaml = %q", got)
	}
	if code, _, _ := run(t, "-C", dir, "harnesses", "add", "mine"); code != ExitConfig {
		t.Fatalf("add mine: exit = %d, want %d", code, ExitConfig)
	}
	if code, _, _ := run(t, "-C", dir, "harnesses", "rm", "kiro"); code != ExitConfig {
		t.Fatalf("rm kiro: exit = %d, want %d", code, ExitConfig)
	}
}
