package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// commented is a descriptor that carries everything a hand-written one carries:
// comments in every position, blank lines, flow style and inline comments.
const commented = `# yaml-language-server: $schema=https://x/souk.schema.json
version: 1

# where things come from
registries:
  default: ./local-registry
  acme: ./acme-registry   # our own

skills:
  - source: default   # the good one
    include: [skills/alpha]
  # a comment before an entry
  - source: acme
    include: ["skills/beta"]

rules:
  - source: default
    include: [rules/golang]
`

func descriptorOf(t *testing.T, dir string) string {
	t.Helper()
	return readFile(t, dir, DescriptorName)
}

func TestAddPreservesCommentsBlankLinesAndFormatting(t *testing.T) {
	dir := localProject(t, commented, map[string]string{
		"local-registry/skills/alpha/SKILL.md":  "---\nname: alpha\n---\na\n",
		"local-registry/skills/gamma/SKILL.md":  "---\nname: gamma\n---\ng\n",
		"acme-registry/skills/beta/SKILL.md":    "---\nname: beta\n---\nb\n",
		"local-registry/rules/golang/golang.md": "go\n",
	})
	code, _, errOut := run(t, "-C", dir, "skills", "add", "--source", "default", "gamma")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	got := descriptorOf(t, dir)
	want := strings.Replace(commented,
		"    include: [\"skills/beta\"]\n",
		"    include: [\"skills/beta\"]\n  - source: default\n    include:\n      - skills/gamma\n", 1)
	if got != want {
		t.Fatalf("descriptor =\n%s\nwant\n%s", got, want)
	}
}

// A bare name names no registry, so add refuses it and shows the invocation
// that names one.
func TestAddBareNameWithoutASourceIsRefusedWithTheLongForm(t *testing.T) {
	dir := localProject(t, localDefault, map[string]string{
		"local-registry/rules/golang/golang.md": "use gofmt\n",
	})
	code, _, errOut := run(t, "-C", dir, "rules", "add", "golang")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d (%q)", code, ExitConfig, errOut)
	}
	if !strings.Contains(errOut, "souk rules add golang --source default") {
		t.Fatalf("stderr does not show the long form: %q", errOut)
	}
	if got := descriptorOf(t, dir); got != localDefault {
		t.Fatalf("descriptor changed: %q", got)
	}
}

func TestAddWithSourceWritesLongFormWithTheConventionPath(t *testing.T) {
	dir := localProject(t, "version: 1\nregistries:\n  default: ./local-registry\n  acme: ./acme-registry\n",
		map[string]string{"acme-registry/rules/golang/golang.md": "acme go\n"})
	if code, _, errOut := run(t, "-C", dir, "rules", "add", "golang", "--source", "acme"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	got := descriptorOf(t, dir)
	if !strings.Contains(got, "- source: acme") || !strings.Contains(got, "include:\n      - rules/golang") {
		t.Fatalf("descriptor = %q", got)
	}
}

func TestAddURLWithIncludeAndAs(t *testing.T) {
	dir := localProject(t, "version: 1\nregistries:\n  default: ./local-registry\n", map[string]string{
		"other/skills/x/SKILL.md": "---\nname: x\n---\nx\n",
	})
	if code, _, errOut := run(t, "-C", dir, "skills", "add", "./other", "--include", "skills/x", "--as", "y"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	got := descriptorOf(t, dir)
	if !strings.Contains(got, "- source: ./other") || !strings.Contains(got, "as: y") {
		t.Fatalf("descriptor = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, DefaultSkillsDir, "y", "SKILL.md")); err != nil {
		t.Fatalf("skill not materialised under its new name: %v", err)
	}
}

func TestAddAllWritesAGlobPerRegistryConvention(t *testing.T) {
	dir := localProject(t, "version: 1\nregistries:\n  default: ./local-registry\n", map[string]string{
		"local-registry/skills/a/SKILL.md": "---\nname: a\n---\na\n",
	})
	if code, _, errOut := run(t, "-C", dir, "skills", "add", "./local-registry", "--all", "--no-sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := descriptorOf(t, dir); !strings.Contains(got, "include:\n      - skills/*") {
		t.Fatalf("conventional registry glob = %q", got)
	}
}

func TestAddAsWithMoreThanOneResourceIsExitTwo(t *testing.T) {
	dir := localProject(t, localDefault, nil)
	code, _, errOut := run(t, "-C", dir, "skills", "add", "--source", "default", "a", "b", "--as", "x")
	if code != ExitConfig {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	code, _, errOut = run(t, "-C", dir, "skills", "add", "./r", "--all", "--as", "x")
	if code != ExitConfig {
		t.Fatalf("--all --as exit = %d (%q)", code, errOut)
	}
}

func TestAddOnANameCollisionSuggestsAs(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\na\n",
		"acme/skills/alpha/SKILL.md":           "---\nname: alpha\n---\na\n",
	})
	code, _, errOut := run(t, "-C", dir, "skills", "add", "./acme", "--include", "skills/alpha")
	if code != ExitConfig {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(errOut, "--as") {
		t.Fatalf("collision message does not suggest --as: %q", errOut)
	}
	if got := descriptorOf(t, dir); strings.Contains(got, "./acme") {
		t.Fatalf("a rejected add wrote to the descriptor: %q", got)
	}
}

func TestAddWithoutASelectionIsExitTwo(t *testing.T) {
	dir := localProject(t, localDefault, map[string]string{
		"acme-registry/skills/beta/SKILL.md": "---\nname: beta\n---\nb\n",
	})
	notty(t)
	code, _, errOut := run(t, "-C", dir, "skills", "add", "./acme-registry")
	if code != ExitConfig {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(errOut, "--include") || !strings.Contains(errOut, "--all") {
		t.Fatalf("message does not point at the two selections: %q", errOut)
	}
}

func TestRmRemovesTheEntryAndTheFollowingSyncDeletesTheTree(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n  - source: default\n    include: [skills/beta]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\na\n",
		"local-registry/skills/beta/SKILL.md":  "---\nname: beta\n---\nb\n",
	})
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	if code, _, errOut := run(t, "-C", dir, "skills", "rm", "alpha"); code != ExitOK {
		t.Fatalf("rm exit = %d (%q)", code, errOut)
	}
	if got := descriptorOf(t, dir); strings.Contains(got, "alpha") {
		t.Fatalf("descriptor still declares alpha: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, DefaultSkillsDir, "alpha")); !os.IsNotExist(err) {
		t.Fatalf("the implicit sync did not delete the tree: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, DefaultSkillsDir, "beta")); err != nil {
		t.Fatalf("beta was deleted too: %v", err)
	}
}

func TestRmOneOfSeveralIncludePathsKeepsTheOthers(t *testing.T) {
	dir := localProject(t, "version: 1\nregistries:\n  default: ./r\n"+
		"skills:\n  - source: default\n    include:\n      - skills/a\n      - skills/b\n",
		map[string]string{
			"r/skills/a/SKILL.md": "---\nname: a\n---\na\n",
			"r/skills/b/SKILL.md": "---\nname: b\n---\nb\n",
		})
	if code, _, errOut := run(t, "-C", dir, "skills", "rm", "a"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	got := descriptorOf(t, dir)
	if strings.Contains(got, "skills/a") || !strings.Contains(got, "skills/b") {
		t.Fatalf("descriptor = %q", got)
	}
}

func TestRmUnknownNameIsExitTwo(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", nil)
	if code, _, _ := run(t, "-C", dir, "skills", "rm", "nope"); code != ExitConfig {
		t.Fatalf("exit = %d", code)
	}
}

func TestNoSyncLeavesTheTreeAlone(t *testing.T) {
	dir := localProject(t, localDefault+"rules:\n  - source: default\n    include: [rules/golang]\n", map[string]string{
		"local-registry/rules/golang/golang.md": "go\n",
	})
	if code, _, errOut := run(t, "-C", dir, "rules", "rm", "golang", "--no-sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, LockName)); !os.IsNotExist(err) {
		t.Fatalf("--no-sync still ran a sync")
	}
}

func TestRegistryAddLsRm(t *testing.T) {
	dir := localProject(t, localDefault, nil)
	if code, _, errOut := run(t, "-C", dir, "registry", "add", "acme", "github.com/acme/registry"); code != ExitOK {
		t.Fatalf("add exit = %d (%q)", code, errOut)
	}
	// two aliases with the same url are legal
	if code, _, errOut := run(t, "-C", dir, "registry", "add", "acme2", "github.com/acme/registry"); code != ExitOK {
		t.Fatalf("duplicate url exit = %d (%q)", code, errOut)
	}
	// the same alias with the same url is a no-op
	if code, _, errOut := run(t, "-C", dir, "registry", "add", "acme", "github.com/acme/registry"); code != ExitOK {
		t.Fatalf("re-add exit = %d (%q)", code, errOut)
	}
	code, out, errOut := run(t, "-C", dir, "registry", "ls")
	if code != ExitOK {
		t.Fatalf("ls exit = %d (%q)", code, errOut)
	}
	for _, want := range []string{"acme", "acme2", "default"} {
		if !strings.Contains(out, want) {
			t.Fatalf("ls output misses %s: %q", want, out)
		}
	}
	if code, _, errOut := run(t, "-C", dir, "registry", "rm", "acme2"); code != ExitOK {
		t.Fatalf("rm exit = %d (%q)", code, errOut)
	}
	if got := descriptorOf(t, dir); strings.Contains(got, "acme2") {
		t.Fatalf("descriptor = %q", got)
	}
	if !strings.Contains(descriptorOf(t, dir), "acme: github.com/acme/registry") {
		t.Fatalf("registry add did not write the alias: %q", descriptorOf(t, dir))
	}
}

func TestRegistryRmOfAnAliasInUseIsExitTwo(t *testing.T) {
	dir := localProject(t, "version: 1\nregistries:\n  default: ./r\n  acme: ./acme\n"+
		"skills:\n  - source: acme\n    include: [skills/a]\n", nil)
	if code, _, _ := run(t, "-C", dir, "registry", "rm", "acme"); code != ExitConfig {
		t.Fatalf("exit = %d", code)
	}
}

func TestThereIsNoRegistrySetDefault(t *testing.T) {
	dir := localProject(t, localDefault, nil)
	if code, _, _ := run(t, "-C", dir, "registry", "set-default", "acme"); code != ExitConfig {
		t.Fatalf("exit = %d", code)
	}
}

func TestRmPreservesEverythingItDidNotTouch(t *testing.T) {
	dir := localProject(t, commented, map[string]string{
		"local-registry/skills/alpha/SKILL.md":  "---\nname: alpha\n---\na\n",
		"acme-registry/skills/beta/SKILL.md":    "---\nname: beta\n---\nb\n",
		"local-registry/rules/golang/golang.md": "go\n",
	})
	if code, _, errOut := run(t, "-C", dir, "skills", "rm", "beta", "--no-sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	// the entry goes with the comment written above it; every other line stays
	want := strings.Replace(commented,
		"  # a comment before an entry\n  - source: acme\n    include: [\"skills/beta\"]\n", "", 1)
	if got := descriptorOf(t, dir); got != want {
		t.Fatalf("descriptor =\n%s\nwant\n%s", got, want)
	}
}

func TestRmOfTheLastEntryRemovesTheSection(t *testing.T) {
	dir := localProject(t, localDefault+"rules:\n  - source: default\n    include: [rules/golang]\n", nil)
	if code, _, errOut := run(t, "-C", dir, "rules", "rm", "golang", "--no-sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := descriptorOf(t, dir); got != localDefault {
		t.Fatalf("descriptor = %q", got)
	}
}

func TestARefForcesLongForm(t *testing.T) {
	dir := project(t, "version: 1\nregistries:\n  default: github.com/acme/registry\n")
	if code, _, errOut := run(t, "-C", dir, "skills", "add", "--source", "default", "alpha", "--ref", "v1", "--no-sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	got := descriptorOf(t, dir)
	if !strings.Contains(got, "- source: default\n    ref: v1\n    include:\n      - skills/alpha") {
		t.Fatalf("descriptor = %q", got)
	}
}

func TestAddingTheSameEntryTwiceIsANoOp(t *testing.T) {
	dir := localProject(t, localDefault, map[string]string{
		"local-registry/rules/golang/golang.md": "go\n",
	})
	for range 2 {
		if code, _, errOut := run(t, "-C", dir, "rules", "add", "--source", "default", "golang"); code != ExitOK {
			t.Fatalf("exit = %d (%q)", code, errOut)
		}
	}
	if n := strings.Count(descriptorOf(t, dir), "- rules/golang"); n != 1 {
		t.Fatalf("the entry was written %d times: %q", n, descriptorOf(t, dir))
	}
}

func TestAddCreatesTheSectionWhenItIsMissing(t *testing.T) {
	dir := localProject(t, localDefault, map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\na\n",
	})
	if code, _, errOut := run(t, "-C", dir, "skills", "add", "--source", "default", "alpha"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := descriptorOf(t, dir); got != localDefault+"\nskills:\n  - source: default\n    include:\n      - skills/alpha\n" {
		t.Fatalf("descriptor = %q", got)
	}
}

// A failed implicit sync must leave souk.yaml exactly as it was: a descriptor
// the sync cannot satisfy is broken for every later command, not only for the
// entry that failed.
func TestAFailedSyncAfterAddRestoresTheDescriptor(t *testing.T) {
	url := gitRegistry(t, alphaFiles)
	dir, _, _ := gitProject(t, url, "skills:\n  - source: default\n    include: [skills/alpha]\n")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("setup sync exit = %d (%q)", code, errOut)
	}
	before := descriptorOf(t, dir)

	code, _, errOut := run(t, "-C", dir, "skills", "add", "--source", "default", "beta", "--ref", "v9.9.9")
	if code != ExitNetwork {
		t.Fatalf("exit = %d, want %d (%q)", code, ExitNetwork, errOut)
	}
	if got := descriptorOf(t, dir); got != before {
		t.Fatalf("descriptor was left mutated:\n%s\nwant\n%s", got, before)
	}
}

func TestAnExitTwoSyncAfterAddRestoresTheDescriptorCommentsIncluded(t *testing.T) {
	dir := localProject(t, commented, map[string]string{
		"local-registry/skills/alpha/SKILL.md":  "---\nname: alpha\n---\na\n",
		"acme-registry/skills/beta/SKILL.md":    "---\nname: beta\n---\nb\n",
		"local-registry/rules/golang/golang.md": "go\n",
	})
	code, _, errOut := run(t, "-C", dir, "skills", "add", "./local-registry", "--include", "skills/nope")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d (%q)", code, ExitConfig, errOut)
	}
	if got := descriptorOf(t, dir); got != commented {
		t.Fatalf("descriptor was left mutated:\n%s\nwant\n%s", got, commented)
	}
}

func TestNoSyncKeepsWritingTheEntryTheSyncCouldNotSatisfy(t *testing.T) {
	url := gitRegistry(t, alphaFiles)
	dir, _, _ := gitProject(t, url, "skills:\n  - source: default\n    include: [skills/alpha]\n")
	code, _, errOut := run(t, "-C", dir, "skills", "add", "--source", "default", "beta", "--ref", "v9.9.9", "--no-sync")
	if code != ExitOK {
		t.Fatalf("exit = %d, want %d (%q)", code, ExitOK, errOut)
	}
	if got := descriptorOf(t, dir); !strings.Contains(got, "v9.9.9") {
		t.Fatalf("--no-sync did not write the entry: %q", got)
	}
}

func TestAddAllOnANonConventionalSourceSelectsWhatThePickerLists(t *testing.T) {
	dir := localProject(t, localDefault, map[string]string{
		"loose-repo/tools/reviewer/SKILL.md": "---\nname: reviewer\n---\nr\n",
	})
	if code, _, errOut := run(t, "-C", dir, "skills", "add", "./loose-repo", "--all"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := descriptorOf(t, dir); !strings.Contains(got, "include:\n      - tools/reviewer") {
		t.Fatalf("descriptor = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, DefaultSkillsDir, "reviewer", "SKILL.md")); err != nil {
		t.Fatalf("the implicit sync did not materialise the skill: %v", err)
	}
}

// A skill at the top of a repo with no convention has a `/`-less path: what
// discovery turns up must be what the descriptor accepts and a sync installs,
// written literally or through a glob.
func TestAddTopLevelSkillOfANonConventionalSource(t *testing.T) {
	for _, args := range [][]string{
		{"--all"},
		{"--include", "archify"},
		{"--include", "archify*"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			dir := localProject(t, localDefault, map[string]string{
				"loose-repo/archify/SKILL.md": "---\nname: archify\n---\na\n",
			})
			argv := append([]string{"-C", dir, "skills", "add", "--source", "./loose-repo"}, args...)
			if code, _, errOut := run(t, argv...); code != ExitOK {
				t.Fatalf("exit = %d (%q)", code, errOut)
			}
			if _, err := os.Stat(filepath.Join(dir, DefaultSkillsDir, "archify", "SKILL.md")); err != nil {
				t.Fatalf("the implicit sync did not materialise the skill: %v", err)
			}
		})
	}
}

func TestAddSeveralRefsCreatesTheMissingSectionOnce(t *testing.T) {
	files := map[string]string{
		"local-registry/rules/golang/golang.md": "go\n",
		"local-registry/rules/java/java.md":     "java\n",
		"local-registry/rules/python/python.md": "py\n",
		"local-registry/skills/alpha/SKILL.md":  "---\nname: alpha\n---\na\n",
		"local-registry/skills/beta/SKILL.md":   "---\nname: beta\n---\nb\n",
	}
	for _, tc := range []struct {
		name       string
		descriptor string
		args       []string
		want       string
	}{
		{"missing section", localDefault, []string{"rules", "add", "--source", "default", "golang", "java"},
			"\nrules:\n  - source: default\n    include:\n      - rules/golang\n  - source: default\n    include:\n      - rules/java\n"},
		{"three refs", localDefault, []string{"rules", "add", "--source", "default", "golang", "java", "python"},
			"\nrules:\n  - source: default\n    include:\n      - rules/golang\n  - source: default\n    include:\n      - rules/java\n  - source: default\n    include:\n      - rules/python\n"},
		{"existing section", localDefault + "rules:\n  - source: default\n    include: [rules/python]\n",
			[]string{"rules", "add", "--source", "default", "golang", "java"},
			"rules:\n  - source: default\n    include: [rules/python]\n  - source: default\n    include:\n      - rules/golang\n  - source: default\n    include:\n      - rules/java\n"},
		{"missing skills section", localDefault, []string{"skills", "add", "--source", "default", "alpha", "beta"},
			"\nskills:\n  - source: default\n    include:\n      - skills/alpha\n  - source: default\n    include:\n      - skills/beta\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := localProject(t, tc.descriptor, files)
			code, _, errOut := run(t, append([]string{"-C", dir}, append(tc.args, "--no-sync")...)...)
			if code != ExitOK {
				t.Fatalf("exit = %d (%q)", code, errOut)
			}
			if got := descriptorOf(t, dir); !strings.Contains(got, tc.want) {
				t.Fatalf("descriptor =\n%s\nwant it to contain\n%s", got, tc.want)
			}
		})
	}
}

func TestNoSyncStillRefusesAnIncludeThatSelectsNothing(t *testing.T) {
	files := map[string]string{"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\na\n"}
	for _, tc := range []struct{ name, include, want string }{
		{"literal path", "skills/nothere", "does not contain the skill skills/nothere"},
		{"glob", "skills/nope*", `include "skills/nope*" matches nothing`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := localProject(t, localDefault, files)
			code, _, errOut := run(t, "-C", dir, "skills", "add",
				"--source", "default", "--include", tc.include, "--no-sync")
			if code != ExitConfig {
				t.Fatalf("exit = %d, want %d (%q)", code, ExitConfig, errOut)
			}
			if !strings.Contains(errOut, tc.want) {
				t.Fatalf("error = %q, want it to mention %q", errOut, tc.want)
			}
			if got := descriptorOf(t, dir); got != localDefault {
				t.Fatalf("descriptor was left mutated:\n%s", got)
			}
		})
	}
}

// The refusal an absolute alias raises must cite a line the reader can open.
// An add resolves its source before it splices anything, so the citation is
// the `registries:` key that binds the alias, never the entry the rollback is
// about to take away again.
func TestAddOnAnAbsoluteAliasCitesTheRegistriesLine(t *testing.T) {
	const absAlias = localDefault + "  abs2: /tmp/absreg\n"
	files := map[string]string{
		"local-registry/skills/alpha/SKILL.md":  "---\nname: alpha\n---\na\n",
		"local-registry/rules/golang/golang.md": "use gofmt\n",
	}
	// The alias sits on line 4 of the fixture; a source typed on the command
	// line is written nowhere, so it is refused without a citation.
	const registriesLine = DescriptorName + ":4:"
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"skills add", []string{"skills", "add", "zz", "--source", "abs2"}, registriesLine},
		{"rules add", []string{"rules", "add", "zz", "--source", "abs2"}, registriesLine},
		{"inline path", []string{"skills", "add", "zz", "--source", "/tmp/absreg"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := localProject(t, absAlias, files)
			code, _, errOut := run(t, append([]string{"-C", dir}, tc.args...)...)
			if code != ExitConfig {
				t.Fatalf("exit = %d, want %d (%q)", code, ExitConfig, errOut)
			}
			if !strings.Contains(errOut, "absolute path") {
				t.Fatalf("error = %q, want the absolute-path refusal", errOut)
			}
			if tc.want == "" {
				if strings.Contains(errOut, DescriptorName+":") {
					t.Fatalf("command-line source blames a descriptor line: %q", errOut)
				}
			} else if !strings.Contains(errOut, tc.want) {
				t.Fatalf("error = %q, want it to cite %q", errOut, tc.want)
			}
			if got := descriptorOf(t, dir); got != absAlias {
				t.Fatalf("descriptor was left mutated:\n%s", got)
			}
		})
	}
}

// An entry the descriptor already carries stays the site of the mistake.
func TestAbsoluteAliasDeclaredByAnEntryStillCitesTheEntry(t *testing.T) {
	dir := localProject(t, localDefault+"  abs2: /tmp/absreg\nskills:\n  - source: abs2\n    include: [skills/yy]\n",
		map[string]string{"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\na\n"})
	code, _, errOut := run(t, "-C", dir, "skills", "add", "--source", "default", "alpha")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d (%q)", code, ExitConfig, errOut)
	}
	if !strings.Contains(errOut, DescriptorName+":6:") {
		t.Fatalf("error = %q, want it to cite the entry line", errOut)
	}
}

// Re-adding what the descriptor already declares is the same no-op however the
// user spells the source: what the two entries resolve to decides it, not
// whether they are written the same way.
func TestReAddingADeclaredEntryWithAnExplicitSourceIsANoOp(t *testing.T) {
	for _, source := range []string{"default", "./local-registry"} {
		for _, name := range []string{"alpha", "Alpha"} {
			t.Run(source+"/"+name, func(t *testing.T) {
				dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
					"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\na\n",
				})
				before := descriptorOf(t, dir)
				code, out, errOut := run(t, "-C", dir, "skills", "add", name, "--source", source)
				if code != ExitOK {
					t.Fatalf("exit = %d (%q)", code, errOut)
				}
				if !strings.Contains(out, "is already declared") {
					t.Fatalf("stdout = %q", out)
				}
				if got := descriptorOf(t, dir); got != before {
					t.Fatalf("descriptor = %q, want %q", got, before)
				}
			})
		}
	}
}

func TestAddingTheSameNameFromASecondRegistryStillCollides(t *testing.T) {
	dir := localProject(t, "version: 1\nregistries:\n  default: ./local-registry\n  acme: ./acme-registry\n"+
		"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\na\n",
		"acme-registry/skills/alpha/SKILL.md":  "---\nname: alpha\n---\nacme\n",
	})
	code, _, errOut := run(t, "-C", dir, "skills", "add", "alpha", "--source", "acme")
	if code != ExitConfig {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(errOut, "declared twice") || !strings.Contains(errOut, "acme-registry") ||
		!strings.Contains(errOut, "local-registry") {
		t.Fatalf("stderr = %q", errOut)
	}
}

// Two entries the user wrote by hand that select one and the same registry
// resource are still exit 2, but the message says what is true of them: it
// cannot name the same source and path on both sides of an "and".
func TestTwoEntriesSelectingOneResourceAreNotReportedAsASelfCollision(t *testing.T) {
	_, err := parse(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n"+
		"  - source: ./local-registry\n    include: [skills/alpha]\n")
	wantConfigError(t, err, "declared twice")
	if n := strings.Count(err.Error(), "skills/alpha"); n != 1 {
		t.Fatalf("the message names the same path %d times: %q", n, err.Error())
	}
	if strings.Contains(err.Error(), "rename one with `as`") {
		t.Fatalf("the remedy is not a rename: %q", err.Error())
	}
}

// A name reaches the same check the explicit --include forms do: the registry
// either publishes what the name resolves to or the add is refused.
func TestNoSyncRefusesANameTheRegistryDoesNotPublish(t *testing.T) {
	files := map[string]string{
		"local-registry/rules/java/java.md":    "java\n",
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\na\n",
	}
	t.Run("unpublished", func(t *testing.T) {
		dir := localProject(t, localDefault, files)
		code, _, errOut := run(t, "-C", dir, "skills", "add", "--source", "default", "java", "--no-sync")
		if code != ExitConfig {
			t.Fatalf("exit = %d, want %d (%q)", code, ExitConfig, errOut)
		}
		if want := "does not contain the skill skills/java"; !strings.Contains(errOut, want) {
			t.Fatalf("error = %q, want it to mention %q", errOut, want)
		}
		if got := descriptorOf(t, dir); got != localDefault {
			t.Fatalf("descriptor was left mutated:\n%s", got)
		}
	})
	t.Run("published", func(t *testing.T) {
		dir := localProject(t, localDefault, files)
		code, out, errOut := run(t, "-C", dir, "skills", "add", "--source", "default", "alpha", "--no-sync")
		if code != ExitOK {
			t.Fatalf("exit = %d (%q)", code, errOut)
		}
		if !strings.Contains(out, "added skill default skills/alpha") {
			t.Fatalf("output = %q", out)
		}
		if want := "\nskills:\n  - source: default\n    include:\n      - skills/alpha\n"; !strings.Contains(descriptorOf(t, dir), want) {
			t.Fatalf("descriptor =\n%s\nwant it to contain\n%s", descriptorOf(t, dir), want)
		}
	})
}

// A subscription already selects the resource the add names, so the add is the
// same documented no-op a literal entry gets - and never writes the second
// entry the next sync would refuse as "declared twice".
func TestAddOfAResourceAGlobEntryAlreadySelectsIsANoOp(t *testing.T) {
	files := map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\na\n",
		"local-registry/skills/beta/SKILL.md":  "---\nname: beta\n---\nb\n",
	}
	const globbed = localDefault + "skills:\n  - source: default\n    include: [skills/*]\n"
	for _, name := range []string{"alpha", "Alpha"} {
		t.Run(name, func(t *testing.T) {
			dir := localProject(t, globbed, files)
			code, out, errOut := run(t, "-C", dir, "skills", "add", name, "--source", "default", "--no-sync")
			if code != ExitOK {
				t.Fatalf("exit = %d (%q)", code, errOut)
			}
			if !strings.Contains(out, "is already declared") {
				t.Fatalf("stdout = %q", out)
			}
			if got := descriptorOf(t, dir); got != globbed {
				t.Fatalf("descriptor was left mutated:\n%s", got)
			}
			if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
				t.Fatalf("sync after the add: exit = %d (%q)", code, errOut)
			}
		})
	}
}

// A glob that does not select the incoming resource is not an answer: the add
// goes through as it always did.
func TestAddOfAResourceTheGlobDoesNotSelectIsWritten(t *testing.T) {
	const globbed = localDefault + "skills:\n  - source: default\n    include: [skills/a*]\n"
	dir := localProject(t, globbed, map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\na\n",
		"local-registry/skills/beta/SKILL.md":  "---\nname: beta\n---\nb\n",
	})
	code, out, errOut := run(t, "-C", dir, "skills", "add", "--source", "default", "beta", "--no-sync")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "added skill default skills/beta") {
		t.Fatalf("stdout = %q", out)
	}
	if want := "\n      - skills/beta\n"; !strings.Contains(descriptorOf(t, dir), want) {
		t.Fatalf("descriptor =\n%s\nwant it to contain %q", descriptorOf(t, dir), want)
	}
}

// Deciding the no-op reads what is on disk and nothing else: a glob on a git
// source no sync has resolved stays deferred instead of reaching the network.
func TestAddDoesNotReachForTheNetworkToDecideTheNoOp(t *testing.T) {
	const desc = "version: 1\nregistries:\n  default: ./local-registry\n" +
		"  remote: https://example.invalid/reg.git\n" +
		"skills:\n  - source: remote\n    include: [skills/*]\n"
	dir := localProject(t, desc, map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\na\n",
	})
	code, out, errOut := run(t, "-C", dir, "skills", "add", "--source", "default", "alpha", "--no-sync")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "added skill default skills/alpha") {
		t.Fatalf("stdout = %q", out)
	}
}

// `registry add --ref` declares the channel, and the alias is then written in
// the long form. An alias with no channel keeps the one-line short form.
func TestRegistryAddWritesTheChannel(t *testing.T) {
	dir := localProject(t, localDefault, nil)
	if code, out, errOut := run(t, "-C", dir, "registry", "add", "edge", "github.com/acme/registry", "--ref", "develop"); code != ExitOK {
		t.Fatalf("add exit = %d (%q %q)", code, out, errOut)
	}
	got := descriptorOf(t, dir)
	if !strings.Contains(got, "source: github.com/acme/registry") || !strings.Contains(got, "ref: develop") {
		t.Fatalf("descriptor = %q", got)
	}
	code, out, errOut := run(t, "-C", dir, "registry", "ls")
	if code != ExitOK {
		t.Fatalf("ls exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "REF") || !strings.Contains(out, "develop") {
		t.Fatalf("ls does not show the channel: %q", out)
	}
	// Re-pointing the same alias at another channel is the alias already being
	// in use, exactly as another url is.
	if code, _, _ := run(t, "-C", dir, "registry", "add", "edge", "github.com/acme/registry", "--ref", "main"); code != ExitConfig {
		t.Fatalf("exit = %d", code)
	}
	// The same alias, the same channel, is the no-op it is without one.
	if code, _, errOut := run(t, "-C", dir, "registry", "add", "edge", "github.com/acme/registry", "--ref", "develop"); code != ExitOK {
		t.Fatalf("re-add exit = %d (%q)", code, errOut)
	}
	// A path registry has no revision and so no channel.
	if code, _, _ := run(t, "-C", dir, "registry", "add", "local", "./other", "--ref", "develop"); code != ExitConfig {
		t.Fatalf("exit = %d", code)
	}
}
