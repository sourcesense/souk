package cli

import (
	"slices"
	"strings"
	"testing"
)

func TestHarnessUseWritesLocalAndBackToClaudeDeletesIt(t *testing.T) {
	dir := project(t, localDefault)
	for _, name := range []string{"codex", "cursor"} {
		out := mustRun(t, "-C", dir, "harness", "use", name)
		if got := readFile(t, dir, LocalName); got != "harness: "+name+"\n" {
			t.Fatalf("local.yaml = %q", got)
		}
		if !strings.Contains(out, "souk sync") {
			t.Fatalf("use does not say sync is needed: %q", out)
		}
	}
	mustRun(t, "-C", dir, "harness", "use", "claude")
	absent(t, dir, LocalName)
}

func TestHarnessUseTakesOneKnownName(t *testing.T) {
	dir := project(t, localDefault)
	code, _, errOut := run(t, "-C", dir, "harness", "use", "kiro")
	if code != ExitConfig || !strings.Contains(errOut, "kiro") || !strings.Contains(errOut, "claude, codex, cursor") {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	for _, args := range [][]string{{}, {"codex", "cursor"}} {
		if code, _, _ := run(t, append([]string{"-C", dir, "harness", "use"}, args...)...); code != ExitConfig {
			t.Fatalf("use %v: exit = %d, want %d", args, code, ExitConfig)
		}
	}
	absent(t, dir, LocalName)
}

func TestHarnessLsMarksTheActiveOneAndWhatItSkips(t *testing.T) {
	dir := pluginProject(t, localDefault+"plugins:\n  - source: default\n    include: [plugins/quality]\n")
	writeLocal(t, dir, "harness: codex\n")
	syncOK(t, dir)
	out := mustRun(t, "-C", dir, "harness", "ls")
	for _, want := range []string{
		"  claude: .claude/skills, .claude/rules",
		"* codex: .agents/skills",
		"skipped plugin polaris-quality: codex does not load Claude Code plugins",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("ls misses %q:\n%s", want, out)
		}
	}
	if strings.Count(out, "*") != 1 || strings.Count(out, "skipped") != 1 {
		t.Fatalf("one harness is active, and only its skips are listed:\n%s", out)
	}
}

func TestCompletionOffersTheHarnessNames(t *testing.T) {
	dir := project(t, localDefault)
	wantAll(t, candidates(t, "-C", dir, "harness"), "ls", "use")
	got := candidates(t, "-C", dir, "harness", "use")
	wantAll(t, got, harnessNames()...)
	if slices.Contains(got, "ls") {
		t.Fatalf("use offers a subcommand: %v", got)
	}
}
