package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

// movedFiles is what the git registry of these tests looks like after a commit
// that changes every resource it publishes.
var (
	updateFiles = map[string]string{
		"skills/alpha/SKILL.md":  "---\nname: alpha\n---\nbody\n",
		"rules/golang/golang.md": "---\ndescription: gofmt\n---\nuse gofmt\n",
	}
	updateMoved = map[string]string{
		"skills/alpha/SKILL.md":  "---\nname: alpha\n---\nmoved\n",
		"rules/golang/golang.md": "---\ndescription: gofmt\n---\nmoved\n",
	}
)

func TestUpdateReResolvesEveryGitSourceRewritesTheLockAndSyncs(t *testing.T) {
	notty(t)
	url := gitRegistry(t, updateFiles)
	dir, _, _ := gitProject(t, url, "skills:\n  - source: default\n    include: [skills/alpha]\n")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	first := readFile(t, dir, LockName)
	moved := commit(t, repoDir(url), updateMoved)
	if strings.Contains(first, moved) {
		t.Fatal("the lock already pins the new commit")
	}
	code, out, errOut := run(t, "-C", dir, "update")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	lock := readFile(t, dir, LockName)
	if !strings.Contains(lock, moved) {
		t.Fatalf("the lock was not moved to %s:\n%s", moved, lock)
	}
	if lock == first {
		t.Fatal("the lock was not rewritten")
	}
	if got := readFile(t, dir, DefaultSkillsDir, "alpha", SkillManifest); !strings.Contains(got, "moved") {
		t.Fatalf("the tree was not synced: %q", got)
	}
	if !strings.Contains(out, "alpha") {
		t.Fatalf("output does not name what moved:\n%s", out)
	}
}

func TestUpdateThroughANameMovesEveryResourceOfThatSource(t *testing.T) {
	notty(t)
	url := gitRegistry(t, updateFiles)
	dir, _, _ := gitProject(t, url,
		"skills:\n  - source: default\n    include: [skills/alpha]\nrules:\n  - source: default\n    include: [rules/golang]\n")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	moved := commit(t, repoDir(url), updateMoved)
	code, out, errOut := run(t, "-C", dir, "skills", "update", "alpha")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	// The name selected the source; every resource on it moves with it.
	for _, want := range []string{"alpha", "golang"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output does not list %s as affected:\n%s", want, out)
		}
	}
	if got := readFile(t, dir, DefaultRulesDir, "golang", "golang.md"); !strings.Contains(got, "moved") {
		t.Fatalf("the rule did not move with the source: %q", got)
	}
	if lock := readFile(t, dir, LockName); strings.Count(lock, moved) < 2 {
		t.Fatalf("the lock does not pin %s everywhere:\n%s", moved, lock)
	}
}

func TestUpdateOfANameThatExistsInTwoTypesIsExitTwo(t *testing.T) {
	notty(t)
	url := gitRegistry(t, map[string]string{
		"skills/golang/SKILL.md": "---\nname: golang\n---\nbody\n",
		"rules/golang/golang.md": "---\ndescription: gofmt\n---\nuse gofmt\n",
	})
	dir, _, _ := gitProject(t, url, "skills:\n  - source: default\n    include: [skills/golang]\nrules:\n  - source: default\n    include: [rules/golang]\n")
	code, _, errOut := run(t, "-C", dir, "update", "golang")
	if code != ExitConfig {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	for _, want := range []string{"skills update golang", "rules update golang"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("the message does not point at %q:\n%s", want, errOut)
		}
	}
}

func TestUpdateOfAnUnknownNameIsExitTwo(t *testing.T) {
	notty(t)
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\nbody\n",
	})
	code, _, errOut := run(t, "-C", dir, "update", "nope")
	if code != ExitConfig || !strings.Contains(errOut, "nope") {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
}

func TestUpdateNeverReResolvesAPathSource(t *testing.T) {
	notty(t)
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\nbody\n",
	})
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	before := readFile(t, dir, LockName)
	code, _, errOut := run(t, "-C", dir, "update")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if after := readFile(t, dir, LockName); after != before {
		t.Fatalf("a path source has no ref to re-resolve:\n%s", after)
	}
	// Naming the resource says the same thing rather than inventing a ref.
	if code, _, errOut := run(t, "-C", dir, "update", "alpha"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if after := readFile(t, dir, LockName); after != before {
		t.Fatalf("the lock moved:\n%s", after)
	}
}

func TestUpdateAsksForConfirmationWhenMoreThanOneResourceMoves(t *testing.T) {
	url := gitRegistry(t, updateFiles)
	dir, _, _ := gitProject(t, url, "skills:\n  - source: default\n    include: [skills/alpha]\nrules:\n  - source: default\n    include: [rules/golang]\n")
	notty(t)
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	before := readFile(t, dir, LockName)
	moved := commit(t, repoDir(url), updateMoved)

	tty(t, keyNo)
	code, _, errOut := run(t, "-C", dir, "skills", "update", "alpha")
	if code != ExitOK {
		t.Fatalf("declining is not a failure: exit = %d (%q)", code, errOut)
	}
	if after := readFile(t, dir, LockName); after != before {
		t.Fatalf("a declined update wrote the lock:\n%s", after)
	}

	tty(t, keyYes)
	if code, _, errOut := run(t, "-C", dir, "skills", "update", "alpha"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if after := readFile(t, dir, LockName); !strings.Contains(after, moved) {
		t.Fatalf("the accepted update did not move the lock:\n%s", after)
	}
}

func TestUpdateNeverPromptsUnderJSON(t *testing.T) {
	url := gitRegistry(t, updateFiles)
	dir, _, _ := gitProject(t, url, "skills:\n  - source: default\n    include: [skills/alpha]\nrules:\n  - source: default\n    include: [rules/golang]\n")
	notty(t)
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	moved := commit(t, repoDir(url), updateMoved)
	tty(t) // a terminal with nothing to answer with: a prompt would hang
	code, out, errOut := run(t, "-C", dir, "--json", "skills", "update", "alpha")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	var env Envelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("output is not the envelope: %v\n%s", err, out)
	}
	if env.Command != "skills update" {
		t.Fatalf("command = %q", env.Command)
	}
	if !strings.Contains(out, moved) {
		t.Fatalf("the payload does not carry the new revision:\n%s", out)
	}
	if lock := readFile(t, dir, LockName); !strings.Contains(lock, moved) {
		t.Fatalf("the lock was not moved:\n%s", lock)
	}
}

func TestUpdateThroughANameLeavesTheOtherSourcesAlone(t *testing.T) {
	notty(t)
	one := gitRegistry(t, map[string]string{"skills/alpha/SKILL.md": "---\nname: alpha\n---\nbody\n"})
	two := gitRegistry(t, map[string]string{"skills/beta/SKILL.md": "---\nname: beta\n---\nbody\n"})
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("TMPDIR", t.TempDir())
	dir := project(t, "version: 1\nregistries:\n  default: "+one+"\n  other: "+two+
		"\nskills:\n  - source: default\n    include: [skills/alpha]\n  - source: other\n    include: [skills/beta]\n")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	pinned := commit(t, repoDir(two), map[string]string{"skills/beta/SKILL.md": "---\nname: beta\n---\nmoved\n"})
	if code, _, errOut := run(t, "-C", dir, "update", "alpha"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if lock := readFile(t, dir, LockName); strings.Contains(lock, pinned) {
		t.Fatalf("a source nothing selected moved:\n%s", lock)
	}
	if got := readFile(t, dir, DefaultSkillsDir, "beta", SkillManifest); strings.Contains(got, "moved") {
		t.Fatalf("beta moved: %q", got)
	}
}

func TestUpdateRejectsAnUnknownFlag(t *testing.T) {
	notty(t)
	dir := localProject(t, localDefault, nil)
	if code, _, _ := run(t, "-C", dir, "update", "--everything"); code != ExitConfig {
		t.Fatalf("exit = %d", code)
	}
}

// A project on path sources alone re-resolves nothing, so `affected` is empty.
// The envelope documents it as a list: empty is `[]`, never `null`.
func TestUpdateAffectedIsAnEmptyListWhenNothingMoves(t *testing.T) {
	notty(t)
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n",
		map[string]string{"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\nbody\n"})
	code, out, errOut := run(t, "-C", dir, "--json", "update")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	var env struct {
		Data struct {
			Affected []affected `json:"affected"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("output is not the envelope: %v\n%s", err, out)
	}
	if env.Data.Affected == nil {
		t.Fatalf("affected is null, not an empty list:\n%s", out)
	}
}
