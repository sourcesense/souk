package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// syncedProject is a project whose alpha skill and golang rule are already
// materialised and locked: the coherent starting point every CI mode judges.
func syncedProject(t *testing.T) string {
	t.Helper()
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\nrules:\n  - source: default\n    include: [rules/golang]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md":  "---\nname: alpha\n---\nbody\n",
		"local-registry/rules/golang/golang.md": "use gofmt\n",
	})
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("setup sync: exit = %d (%q)", code, errOut)
	}
	return dir
}

func TestCheckIsExitZeroOnACoherentProject(t *testing.T) {
	dir := syncedProject(t)
	if code, _, errOut := run(t, "-C", dir, "sync", "--check"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
}

func TestCheckIsExitOneWhenTheTreeDiverges(t *testing.T) {
	dir := syncedProject(t)
	skill := filepath.Join(dir, DefaultSkillsDir, "alpha", "SKILL.md")
	if err := os.WriteFile(skill, []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ := run(t, "-C", dir, "sync", "--check")
	if code != ExitOutOfSync {
		t.Fatalf("exit = %d, want %d", code, ExitOutOfSync)
	}
	if !strings.Contains(out, "alpha") {
		t.Fatalf("the divergence is not named:\n%s", out)
	}
	if got := readFile(t, skill); got != "edited\n" {
		t.Fatalf("--check wrote: %q", got)
	}
}

func TestCheckIsExitOneWhenTheDescriptorDeclaresSomethingTheLockDoesNot(t *testing.T) {
	dir := localProject(t, twoSkills, twoSkillFiles)
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("setup: exit = %d (%q)", code, errOut)
	}
	rewriteDescriptor(t, dir, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n")
	lockBefore := readFile(t, dir, LockName)
	code, out, _ := run(t, "-C", dir, "sync", "--check")
	if code != ExitOutOfSync {
		t.Fatalf("exit = %d, want %d", code, ExitOutOfSync)
	}
	if !strings.Contains(out, "beta") {
		t.Fatalf("the difference is not named:\n%s", out)
	}
	if got := readFile(t, dir, LockName); got != lockBefore {
		t.Fatal("--check rewrote the lock")
	}
	if _, err := os.Stat(filepath.Join(dir, DefaultSkillsDir, "beta")); err != nil {
		t.Fatal("--check deleted a resource")
	}
}

func TestCheckWithAnAbsentLockIsExitOneNotTwo(t *testing.T) {
	dir := syncedProject(t)
	if err := os.Remove(filepath.Join(dir, LockName)); err != nil {
		t.Fatal(err)
	}
	code, _, _ := run(t, "-C", dir, "sync", "--check")
	if code != ExitOutOfSync {
		t.Fatalf("exit = %d, want %d", code, ExitOutOfSync)
	}
	if _, err := os.Stat(filepath.Join(dir, LockName)); err == nil {
		t.Fatal("--check wrote a lock")
	}
}

func TestCheckIgnoresOrphans(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\nbody\n",
	})
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("setup: exit = %d (%q)", code, errOut)
	}
	orphan := filepath.Join(dir, DefaultSkillsDir, "copied-by-hand")
	if err := os.MkdirAll(orphan, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(orphan, "SKILL.md"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := run(t, "-C", dir, "sync", "--check"); code != ExitOK {
		t.Fatalf("exit = %d (%q / %q)", code, out, errOut)
	}
	if _, err := os.Stat(orphan); err != nil {
		t.Fatal("--check deleted an orphan")
	}
}

func TestCheckAndAWritingModeTogetherAreExitTwo(t *testing.T) {
	dir := syncedProject(t)
	for _, mode := range []string{"--frozen", "--prune", "--restore"} {
		code, _, errOut := run(t, "-C", dir, "sync", "--check", mode)
		if code != ExitConfig {
			t.Fatalf("--check %s: exit = %d, want %d", mode, code, ExitConfig)
		}
		if !strings.Contains(errOut, "--check writes nothing: run the other modes separately") {
			t.Fatalf("--check %s: stderr = %q", mode, errOut)
		}
	}
}

// --dry-run writes nothing either, so it is the one mode --check does not
// contradict: the pair runs the check and exits on its verdict.
func TestCheckAndDryRunTogetherRunTheCheck(t *testing.T) {
	dir := syncedProject(t)
	if code, _, errOut := run(t, "-C", dir, "sync", "--check", "--dry-run"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
}

func TestFrozenMaterialisesWithoutRewritingTheLock(t *testing.T) {
	dir := syncedProject(t)
	lockBefore := readFile(t, dir, LockName)
	if err := os.RemoveAll(filepath.Join(dir, DefaultSkillsDir, "alpha")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, DefaultRulesDir, "golang", "golang.md"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run(t, "-C", dir, "sync", "--frozen"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DefaultSkillsDir, "alpha", "SKILL.md"); got != "---\nname: alpha\n---\nbody\n" {
		t.Fatalf("missing resource not materialised: %q", got)
	}
	if got := readFile(t, dir, DefaultRulesDir, "golang", "golang.md"); got != "use gofmt\n" {
		t.Fatalf("drifted resource not materialised: %q", got)
	}
	if got := readFile(t, dir, LockName); got != lockBefore {
		t.Fatalf("--frozen rewrote the lock:\n%s", got)
	}
}

func TestFrozenIsExitOneWhenTheDescriptorMovesTheLock(t *testing.T) {
	dir := syncedProject(t)
	lockBefore := readFile(t, dir, LockName)
	rewriteDescriptor(t, dir, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n  - source: default\n    include: [skills/beta]\nrules:\n  - source: default\n    include: [rules/golang]\n")
	beta := filepath.Join(dir, "local-registry", "skills", "beta")
	if err := os.MkdirAll(beta, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(beta, "SKILL.md"), []byte("---\nname: beta\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ := run(t, "-C", dir, "sync", "--frozen")
	if code != ExitOutOfSync {
		t.Fatalf("exit = %d, want %d", code, ExitOutOfSync)
	}
	if !strings.Contains(out, "beta") {
		t.Fatalf("the difference is not named:\n%s", out)
	}
	if got := readFile(t, dir, LockName); got != lockBefore {
		t.Fatal("--frozen rewrote the lock")
	}
	if _, err := os.Stat(filepath.Join(dir, DefaultSkillsDir, "beta")); err == nil {
		t.Fatal("--frozen materialised an entry the lock does not declare")
	}
}

func TestFrozenNeverResolves(t *testing.T) {
	// No lock, a git source that could only be resolved over the network:
	// --frozen reports the lock, not the network.
	dir, _, _ := gitProject(t, "file:///nonexistent/registry.git", "skills:\n  - source: default\n    include: [skills/alpha]\n")
	code, _, errOut := run(t, "-C", dir, "sync", "--frozen")
	if code != ExitOutOfSync {
		t.Fatalf("exit = %d, want %d (%q)", code, ExitOutOfSync, errOut)
	}
}

func TestRestoreRestoresTheManagedTree(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\nbody\n",
	})
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("setup: exit = %d (%q)", code, errOut)
	}
	if err := os.RemoveAll(filepath.Join(dir, DefaultSkillsDir, "alpha")); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := run(t, "-C", dir, "sync", "--restore"); code != ExitOK {
		t.Fatalf("exit = %d (%q / %q)", code, out, errOut)
	}
	if got := readFile(t, dir, DefaultSkillsDir, "alpha", "SKILL.md"); got != "---\nname: alpha\n---\nbody\n" {
		t.Fatalf("not restored: %q", got)
	}
}

func TestRestoreWithNothingToRestoreIsExitZero(t *testing.T) {
	dir := syncedProject(t)
	code, out, errOut := run(t, "-C", dir, "sync", "--restore")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "Nothing to restore.") {
		t.Fatalf("output = %q", out)
	}
}

func TestPruneDeletesOrphansAndPlainSyncDoesNot(t *testing.T) {
	dir := syncedProject(t)
	orphanSkill := filepath.Join(dir, DefaultSkillsDir, "copied-by-hand")
	if err := os.MkdirAll(orphanSkill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(orphanSkill, "SKILL.md"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	orphanRule := filepath.Join(dir, DefaultRulesDir, "mine")
	if err := os.MkdirAll(orphanRule, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(orphanRule, "mine.md"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A bare `.md` in the rules directory is not an orphan: souk never
	// materialises that shape, so it is the project's own rule and --prune
	// leaves it where it is.
	own := filepath.Join(dir, DefaultRulesDir, "own.md")
	if err := os.WriteFile(own, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	for _, p := range []string{orphanSkill, orphanRule, own} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("plain sync deleted %s", p)
		}
	}

	code, out, errOut := run(t, "-C", dir, "sync", "--prune")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	for _, p := range []string{orphanSkill, orphanRule} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("--prune kept the orphan %s", p)
		}
	}
	if _, err := os.Stat(own); err != nil {
		t.Fatalf("--prune deleted the project's own rule: %v", err)
	}
	if !strings.Contains(out, "deleted skill copied-by-hand") {
		t.Fatalf("the plan does not report the orphan:\n%s", out)
	}
	// The managed resources are untouched.
	if got := readFile(t, dir, DefaultSkillsDir, "alpha", "SKILL.md"); got != "---\nname: alpha\n---\nbody\n" {
		t.Fatalf("--prune deleted a managed resource: %q", got)
	}
	if got := readFile(t, dir, DefaultRulesDir, "golang", "golang.md"); got != "use gofmt\n" {
		t.Fatalf("--prune deleted a managed rule: %q", got)
	}
}

func TestDeletingTheLockTurnsAnObsoleteResourceIntoAnOrphan(t *testing.T) {
	dir := localProject(t, twoSkills, twoSkillFiles)
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("setup: exit = %d (%q)", code, errOut)
	}
	rewriteDescriptor(t, dir, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n")
	if err := os.Remove(filepath.Join(dir, LockName)); err != nil {
		t.Fatal(err)
	}
	beta := filepath.Join(dir, DefaultSkillsDir, "beta")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if _, err := os.Stat(beta); err != nil {
		t.Fatal("an orphan was deleted by a plain sync")
	}
	if code, _, errOut := run(t, "-C", dir, "sync", "--prune"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if _, err := os.Stat(beta); err == nil {
		t.Fatal("--prune kept the orphan")
	}
}

func TestPruneSparesAnUnmanagedResource(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\nunmanaged:\n  - skills/mine\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\nbody\n",
		".claude/skills/mine/SKILL.md":         "---\nname: mine\n---\nbody\n",
		".claude/skills/orphan/SKILL.md":       "---\nname: orphan\n---\nbody\n",
	})
	if code, _, errOut := run(t, "-C", dir, "sync", "--prune"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, DefaultSkillsDir, "mine")); err != nil {
		t.Fatalf("--prune deleted an unmanaged resource: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, DefaultSkillsDir, "orphan")); err == nil {
		t.Fatal("--prune kept the orphan")
	}
}
