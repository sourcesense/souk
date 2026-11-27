package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// localProject writes a descriptor plus a `local-registry/` tree and returns the
// project root. Keys of files are project-relative slash paths.
func localProject(t *testing.T, descriptor string, files map[string]string) string {
	t.Helper()
	dir := project(t, descriptor)
	for p, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const localDefault = "version: 1\nregistries:\n  default: ./local-registry\n"

func readFile(t *testing.T, parts ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(parts...))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return string(b)
}

func TestSyncMaterialisesSkillsAndRulesFromAPathRegistry(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\nrules:\n  - source: default\n    include: [rules/golang]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md":            "---\nname: alpha\ndescription: does alpha\n---\nbody\n",
		"local-registry/skills/alpha/references/notes.md": "notes\n",
		"local-registry/rules/golang/README.md":           "---\ndescription: go rule\n---\nthe go rules\n",
		"local-registry/rules/golang/golang.md":           "---\npaths: [\"**/*.go\"]\n---\nuse gofmt\n",
	})
	code, _, errOut := run(t, "-C", dir, "sync")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DefaultSkillsDir, "alpha", "SKILL.md"); got != "---\nname: alpha\ndescription: does alpha\n---\nbody\n" {
		t.Fatalf("SKILL.md changed: %q", got)
	}
	if got := readFile(t, dir, DefaultSkillsDir, "alpha", "references", "notes.md"); got != "notes\n" {
		t.Fatalf("attached file = %q", got)
	}
	if got := readFile(t, dir, DefaultRulesDir, "golang", "golang.md"); got != "---\npaths: [\"**/*.go\"]\n---\nuse gofmt\n" {
		t.Fatalf("rule = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, LockName)); err != nil {
		t.Fatalf("no lock written: %v", err)
	}
}

// The README at a rule's root is the registry's description of it, and Claude
// Code loads every `.md` without a `paths:` key unconditionally: installing it
// would turn that description into a project-wide instruction, so it stays in
// the registry. A README deeper in the tree is content, and is installed.
func TestTheReadmeAtARulesRootIsNotInstalled(t *testing.T) {
	dir := localProject(t, localDefault+"rules:\n  - source: default\n    include: [rules/golang]\n", map[string]string{
		"local-registry/rules/golang/README.md":      "---\ndescription: go rule\n---\nthe go rules\n",
		"local-registry/rules/golang/golang.md":      "use gofmt\n",
		"local-registry/rules/golang/refs/README.md": "how to read these\n",
	})
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, DefaultRulesDir, "golang", "README.md")); !os.IsNotExist(err) {
		t.Fatalf("the rule README was installed: %v", err)
	}
	if got := readFile(t, dir, DefaultRulesDir, "golang", "golang.md"); got != "use gofmt\n" {
		t.Fatalf("rule = %q", got)
	}
	if got := readFile(t, dir, DefaultRulesDir, "golang", "refs", "README.md"); got != "how to read these\n" {
		t.Fatalf("a README inside the tree is content and stays: %q", got)
	}
}

func TestRuleWithoutFrontmatterIsCopiedVerbatim(t *testing.T) {
	dir := localProject(t, localDefault+"rules:\n  - source: default\n    include: [rules/golang]\n", map[string]string{
		"local-registry/rules/golang/golang.md": "use gofmt\n\n---\nnot frontmatter\n",
	})
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DefaultRulesDir, "golang", "golang.md"); got != "use gofmt\n\n---\nnot frontmatter\n" {
		t.Fatalf("rule = %q", got)
	}
}

func TestSkillRenamedWithAsRewritesOnlyTheNameLine(t *testing.T) {
	body := "---\nname: alpha\ndescription: does alpha\nother: keep\n---\nname: not-frontmatter\n"
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n    as: acme-alpha\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": body,
	})
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	got := readFile(t, dir, DefaultSkillsDir, "acme-alpha", "SKILL.md")
	want := strings.Replace(body, "name: alpha\n", "name: acme-alpha\n", 1)
	if got != want {
		t.Fatalf("SKILL.md = %q, want %q", got, want)
	}
}

func TestDigestIsTheCanonicalSerialisationOfTheMaterialisedTree(t *testing.T) {
	tr := tree{
		{path: "b.txt", data: []byte("second")},
		{path: "SKILL.md", data: []byte("first\n"), exec: true},
	}
	tr.sort()
	if tr[0].path != "SKILL.md" {
		t.Fatalf("not sorted by byte order: %v", tr)
	}
	h := sha256.New()
	fmt.Fprintf(h, "100755 SKILL.md\n6\nfirst\n")
	fmt.Fprintf(h, "100644 b.txt\n6\nsecond")
	want := "sha256:" + hex.EncodeToString(h.Sum(nil))
	if got := tr.digest(); got != want {
		t.Fatalf("digest = %s, want %s", got, want)
	}
}

func TestLockShapeForAPathSource(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n    as: renamed\nrules:\n  - source: default\n    include: [rules/golang]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md":  "---\nname: alpha\n---\nbody\n",
		"local-registry/rules/golang/golang.md": "use gofmt\n",
	})
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	lock := readFile(t, dir, LockName)
	for _, want := range []string{
		"version: 1",
		"generated_by: souk ",
		"dir: ./local-registry",
		"name: renamed",
		"path: skills/alpha",
		"digest: sha256:",
		"name: golang",
		"path: rules/golang",
	} {
		if !strings.Contains(lock, want) {
			t.Fatalf("lock misses %q:\n%s", want, lock)
		}
	}
	if strings.Contains(lock, "resolved:") {
		t.Fatalf("a path source has no resolved:\n%s", lock)
	}
	if strings.Contains(lock, "url:") {
		t.Fatalf("a path source carries dir:, not url:\n%s", lock)
	}
}

func TestRepeatedSyncIsANoOp(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\nbody\n",
	})
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	dest := filepath.Join(dir, DefaultSkillsDir, "alpha", "SKILL.md")
	before, err := os.Stat(dest)
	if err != nil {
		t.Fatal(err)
	}
	lockBefore, err := os.Stat(filepath.Join(dir, LockName))
	if err != nil {
		t.Fatal(err)
	}
	code, out, _ := run(t, "-C", dir, "sync")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out, "up to date") {
		t.Fatalf("second sync should report nothing to do:\n%s", out)
	}
	after, _ := os.Stat(dest)
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("an aligned resource was rewritten")
	}
	lockAfter, _ := os.Stat(filepath.Join(dir, LockName))
	if !lockAfter.ModTime().Equal(lockBefore.ModTime()) {
		t.Fatal("an identical lock was rewritten")
	}
}

func TestSyncOverwritesADriftedResource(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\nbody\n",
	})
	run(t, "-C", dir, "sync")
	dest := filepath.Join(dir, DefaultSkillsDir, "alpha")
	if err := os.WriteFile(filepath.Join(dest, "SKILL.md"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "stale.md"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dest, "SKILL.md"); got != "---\nname: alpha\n---\nbody\n" {
		t.Fatalf("not restored: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dest, "stale.md")); err == nil {
		t.Fatal("a file the source does not carry survived")
	}
}

func TestMissingResourceInThePathRegistryIsAnErrorNamingIt(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/ghost]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\n",
	})
	code, _, errOut := run(t, "-C", dir, "sync")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d", code, ExitConfig)
	}
	if !strings.Contains(errOut, "skills/ghost") {
		t.Fatalf("message does not name the resource: %q", errOut)
	}
}

func TestGlobIncludeIsMatchedAgainstTheRegistryTree(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [\"*\"]\n    exclude: [\"skills/experimental-*\"]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md":              "---\nname: alpha\n---\n",
		"local-registry/skills/beta/SKILL.md":               "---\nname: beta\n---\n",
		"local-registry/skills/experimental-gamma/SKILL.md": "---\nname: experimental-gamma\n---\n",
	})
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	for _, name := range []string{"alpha", "beta"} {
		if _, err := os.Stat(filepath.Join(dir, DefaultSkillsDir, name)); err != nil {
			t.Fatalf("%s not materialised", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, DefaultSkillsDir, "experimental-gamma")); err == nil {
		t.Fatal("exclude was not applied to the result of include")
	}
}

func TestIncludePatternMatchingNothingIsExitTwoNamingIt(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [\"skills/nope-*\"]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\n",
	})
	code, _, errOut := run(t, "-C", dir, "sync")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d", code, ExitConfig)
	}
	if !strings.Contains(errOut, "skills/nope-*") {
		t.Fatalf("message does not name the pattern: %q", errOut)
	}
}

func TestSubRegistryIncludeIsUsedAsIs(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [packages/thing]\n", map[string]string{
		"local-registry/packages/thing/SKILL.md": "---\nname: thing\n---\nbody\n",
	})
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DefaultSkillsDir, "thing", "SKILL.md"); got != "---\nname: thing\n---\nbody\n" {
		t.Fatalf("sub-registry skill = %q", got)
	}
}

func TestTheLockIsWrittenLastSoAFailureLeavesThePreviousOne(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\nbody\n",
	})
	run(t, "-C", dir, "sync")
	before := readFile(t, dir, LockName)
	// A second resource the registry does not carry fails the sync.
	body := localDefault + "skills:\n  - source: default\n    include: [skills/alpha]\n  - source: default\n    include: [skills/ghost]\n"
	if err := os.WriteFile(filepath.Join(dir, DescriptorName), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := run(t, "-C", dir, "sync"); code != ExitConfig {
		t.Fatalf("exit = %d", code)
	}
	if got := readFile(t, dir, LockName); got != before {
		t.Fatalf("the previous lock was touched:\n%s", got)
	}
}

func TestSyncJSONCarriesThePlan(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\nbody\n",
	})
	code, out, _ := run(t, "-C", dir, "sync", "--json")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out, `"resource":"alpha"`) || !strings.Contains(out, `"action":"created"`) {
		t.Fatalf("envelope = %s", out)
	}
}

// rewriteDescriptor replaces souk.yaml, the way an edit by hand would.
func rewriteDescriptor(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, DescriptorName), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

const twoSkills = localDefault + "skills:\n  - source: default\n    include: [skills/alpha]\n  - source: default\n    include: [skills/beta]\n"

var twoSkillFiles = map[string]string{
	"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\nbody\n",
	"local-registry/skills/beta/SKILL.md":  "---\nname: beta\n---\nbody\n",
}

func TestSyncDeletesAResourceRemovedFromTheDescriptor(t *testing.T) {
	dir := localProject(t, twoSkills+"rules:\n  - source: default\n    include: [rules/golang]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md":  "---\nname: alpha\n---\nbody\n",
		"local-registry/skills/beta/SKILL.md":   "---\nname: beta\n---\nbody\n",
		"local-registry/rules/golang/golang.md": "use gofmt\n",
	})
	run(t, "-C", dir, "sync")
	rewriteDescriptor(t, dir, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n")
	code, out, errOut := run(t, "-C", dir, "sync")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, DefaultSkillsDir, "beta")); err == nil {
		t.Fatal("the obsolete skill survived")
	}
	if _, err := os.Stat(filepath.Join(dir, DefaultRulesDir, "golang", "golang.md")); err == nil {
		t.Fatal("the obsolete rule survived")
	}
	if _, err := os.Stat(filepath.Join(dir, DefaultSkillsDir, "alpha")); err != nil {
		t.Fatal("the declared skill was deleted too")
	}
	if !strings.Contains(out, "deleted skill beta") {
		t.Fatalf("plan does not report the deletion:\n%s", out)
	}
	if strings.Contains(readFile(t, dir, LockName), "beta") {
		t.Fatal("the new lock still carries the obsolete entry")
	}
}

func TestWithoutAPreviousLockNothingIsDeleted(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", twoSkillFiles)
	run(t, "-C", dir, "sync")
	// Deleting the lock turns every obsolete resource into an orphan.
	if err := os.Remove(filepath.Join(dir, LockName)); err != nil {
		t.Fatal(err)
	}
	orphan := filepath.Join(dir, DefaultSkillsDir, "copied-by-hand")
	if err := os.MkdirAll(orphan, 0o755); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if _, err := os.Stat(orphan); err != nil {
		t.Fatal("an orphan was deleted without --prune")
	}
}

func TestChangingTheManagedDestinationMovesTheTree(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\nrules:\n  - source: default\n    include: [rules/golang]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md":  "---\nname: alpha\n---\nbody\n",
		"local-registry/rules/golang/golang.md": "use gofmt\n",
	})
	run(t, "-C", dir, "sync")
	rewriteDescriptor(t, dir, "version: 1\nskills_dir: agents/skills\nrules_dir: agents/rules\n"+
		"registries:\n  default: ./local-registry\nskills:\n  - source: default\n    include: [skills/alpha]\nrules:\n  - source: default\n    include: [rules/golang]\n")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, "agents", "skills", "alpha", "SKILL.md"); got != "---\nname: alpha\n---\nbody\n" {
		t.Fatalf("new destination = %q", got)
	}
	if got := readFile(t, dir, "agents", "rules", "golang", "golang.md"); got != "use gofmt\n" {
		t.Fatalf("new rule destination = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, DefaultSkillsDir, "alpha")); err == nil {
		t.Fatal("the old destination was not cleaned")
	}
	if _, err := os.Stat(filepath.Join(dir, DefaultRulesDir, "golang", "golang.md")); err == nil {
		t.Fatal("the old rule destination was not cleaned")
	}
}

func TestDryRunPrintsThePlanAndWritesNothing(t *testing.T) {
	dir := localProject(t, twoSkills, twoSkillFiles)
	run(t, "-C", dir, "sync")
	rewriteDescriptor(t, dir, localDefault+"skills:\n  - source: default\n    include: [skills/beta]\n")
	// alpha becomes obsolete, beta is drifted.
	if err := os.WriteFile(filepath.Join(dir, DefaultSkillsDir, "beta", "SKILL.md"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lockBefore := readFile(t, dir, LockName)
	code, out, errOut := run(t, "-C", dir, "sync", "--dry-run")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	for _, want := range []string{"would delete skill alpha", "would update skill beta"} {
		if !strings.Contains(out, want) {
			t.Fatalf("plan misses %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, DefaultSkillsDir, "alpha")); err != nil {
		t.Fatal("--dry-run deleted a resource")
	}
	if got := readFile(t, dir, DefaultSkillsDir, "beta", "SKILL.md"); got != "edited\n" {
		t.Fatalf("--dry-run overwrote a resource: %q", got)
	}
	if got := readFile(t, dir, LockName); got != lockBefore {
		t.Fatal("--dry-run rewrote the lock")
	}
}

func TestSyncRejectsAnUnknownArgument(t *testing.T) {
	dir := localProject(t, localDefault, nil)
	if code, _, _ := run(t, "-C", dir, "sync", "--nope"); code != ExitConfig {
		t.Fatalf("exit = %d, want %d", code, ExitConfig)
	}
}

func TestConcurrentSyncsProduceTheSameBytes(t *testing.T) {
	dir := localProject(t, twoSkills, twoSkillFiles)
	run(t, "-C", dir, "sync")
	want := readFile(t, dir, LockName)
	wantSkill := readFile(t, dir, DefaultSkillsDir, "alpha", "SKILL.md")
	os.RemoveAll(filepath.Join(dir, DefaultSkillsDir))

	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			Run([]string{"-C", dir, "sync"}, io.Discard, io.Discard)
		}()
	}
	wg.Wait()
	if got := readFile(t, dir, LockName); got != want {
		t.Fatalf("lock diverged:\n%s", got)
	}
	if got := readFile(t, dir, DefaultSkillsDir, "alpha", "SKILL.md"); got != wantSkill {
		t.Fatalf("resource diverged: %q", got)
	}
}

func TestAnInterruptedSyncIsCompletedByTheNextOne(t *testing.T) {
	dir := localProject(t, twoSkills, twoSkillFiles)
	run(t, "-C", dir, "sync")
	want := readFile(t, dir, LockName)
	// What an interruption between two resources leaves behind: one applied,
	// the previous lock still on disk.
	if err := os.RemoveAll(filepath.Join(dir, DefaultSkillsDir, "beta")); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DefaultSkillsDir, "beta", "SKILL.md"); got != "---\nname: beta\n---\nbody\n" {
		t.Fatalf("not completed: %q", got)
	}
	if got := readFile(t, dir, LockName); got != want {
		t.Fatalf("lock changed:\n%s", got)
	}
}

func TestAnUnreadableLockVersionIsExitTwo(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", twoSkillFiles)
	if err := os.WriteFile(filepath.Join(dir, LockName), []byte("version: 99\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := run(t, "-C", dir, "sync")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d", code, ExitConfig)
	}
	if !strings.Contains(errOut, LockName) {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestSyncReportsALockOnlyWrite(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\nbody\n",
	})
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if err := os.Remove(filepath.Join(dir, LockName)); err != nil {
		t.Fatal(err)
	}
	code, out, _ := run(t, "-C", dir, "sync")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out, LockName) {
		t.Fatalf("a lock-only sync must name the file it wrote:\n%s", out)
	}
	if strings.Contains(out, "up to date") {
		t.Fatalf("a sync that rewrote the lock is not up to date:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, LockName)); err != nil {
		t.Fatalf("lock not rewritten: %v", err)
	}
}

func TestSyncRefusesASymlinkShippedInsideASkill(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\ndescription: does alpha\n---\nbody\n",
	})
	link := filepath.Join(dir, "local-registry", "skills", "alpha", "escape.md")
	if err := os.Symlink("/etc/passwd", link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	code, _, errOut := run(t, "-C", dir, "sync")
	if code != ExitConfig {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(errOut, "alpha") || !strings.Contains(errOut, "escape.md") || !strings.Contains(errOut, "symlink") {
		t.Fatalf("message = %q", errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, DefaultSkillsDir, "alpha")); !os.IsNotExist(err) {
		t.Fatalf("skill materialised anyway: %v", err)
	}
}

func TestSyncRefusesARuleThatIsASymlink(t *testing.T) {
	dir := localProject(t, localDefault+"rules:\n  - source: default\n    include: [rules/golang]\n", map[string]string{
		"local-registry/rules/other/other.md": "use gofmt\n",
	})
	link := filepath.Join(dir, "local-registry", "rules", "golang")
	if err := os.Symlink("/etc", link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	code, _, errOut := run(t, "-C", dir, "sync")
	if code != ExitConfig || !strings.Contains(errOut, "symlink") {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, DefaultRulesDir, "golang", "golang.md")); !os.IsNotExist(err) {
		t.Fatalf("rule materialised anyway: %v", err)
	}
}

func TestSkillWithoutAsKeepsAMismatchedFrontmatterName(t *testing.T) {
	body := "---\nname: WRONGNAME\ndescription: does alpha\n---\nbody\n"
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": body,
	})
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DefaultSkillsDir, "alpha", "SKILL.md"); got != body {
		t.Fatalf("SKILL.md = %q, want %q", got, body)
	}
}

func TestSkillRenamedWithAsRewritesAMismatchedFrontmatterName(t *testing.T) {
	body := "---\nname: WRONGNAME\ndescription: does alpha\n---\nbody\n"
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n    as: acme-alpha\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": body,
	})
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	got := readFile(t, dir, DefaultSkillsDir, "acme-alpha", "SKILL.md")
	want := strings.Replace(body, "name: WRONGNAME\n", "name: acme-alpha\n", 1)
	if got != want {
		t.Fatalf("SKILL.md = %q, want %q", got, want)
	}
}

// A lock written by a build that still had scaffolds carries a section this one
// does not track. Honouring it in silence would leave the project believing
// souk still manages a rendered tree, so `--check` and `--frozen` report it as
// drift and a plain `sync` writes it out.
func TestALockCarryingScaffoldsIsStaleRatherThanHonoured(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\nbody\n",
	})
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("setup: exit = %d (%q)", code, errOut)
	}
	lockPath := filepath.Join(dir, LockName)
	stale := readFile(t, lockPath) + "scaffolds:\n    - name: discovery\n      source: ./local-registry\n      path: scaffolds/discovery\n"
	if err := os.WriteFile(lockPath, []byte(stale), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := run(t, "-C", dir, "sync", "--check")
	if code != ExitOutOfSync {
		t.Fatalf("--check exit = %d, want %d (%q / %q)", code, ExitOutOfSync, out, errOut)
	}
	if !strings.Contains(out+errOut, "scaffolds") {
		t.Fatalf("--check does not name the retired section: %q / %q", out, errOut)
	}
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, lockPath); strings.Contains(got, "scaffolds:") {
		t.Fatalf("the retired section survived the sync:\n%s", got)
	}
}

// The verb is gone, not hidden: the dispatcher does not know it and no help
// text offers it.
func TestScaffoldsCommandIsGone(t *testing.T) {
	dir := t.TempDir()
	for _, sub := range []string{"ls", "add", "rm", "diff"} {
		code, _, errOut := run(t, "-C", dir, "scaffolds", sub)
		if code != ExitConfig || !strings.Contains(errOut, "unknown command") {
			t.Fatalf("scaffolds %s: exit = %d (%q)", sub, code, errOut)
		}
	}
	if _, ok := commands["scaffolds"]; ok {
		t.Fatal("the command index still carries scaffolds")
	}
	for _, args := range [][]string{{"--help"}, {"help"}} {
		_, out, _ := run(t, append([]string{"-C", dir}, args...)...)
		if strings.Contains(out, "scaffold") {
			t.Fatalf("souk %v still mentions scaffolds:\n%s", args, out)
		}
	}
}

// The two flags that only ever fed the renderer are gone, not hidden: `sync`
// rejects them and its help does not offer them.
func TestTheRendererSyncFlagsAreGone(t *testing.T) {
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", oneBundle("projects"))
	for _, args := range [][]string{
		{"sync", "--var", "a=1"},
		{"sync", "--on-conflict", "overwrite"},
	} {
		code, _, errOut := run(t, append([]string{"-C", dir}, args...)...)
		if code != ExitConfig || !strings.Contains(errOut, "does not accept") {
			t.Fatalf("souk %v: exit = %d (%q)", args, code, errOut)
		}
	}
	_, out, _ := run(t, "-C", dir, "sync", "--help")
	for _, flag := range []string{"--var", "--on-conflict"} {
		if strings.Contains(out, flag) {
			t.Fatalf("sync --help still offers %s:\n%s", flag, out)
		}
	}
}
