package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const orphanSkill = "---\nname: mine\ndescription: written by hand\n---\nmy body\n"

// contribOrphanProject is a synced project on one git registry with a skill copied by
// hand under .claude/skills/ and never declared: an orphan.
func contribOrphanProject(t *testing.T) (dir, url string) {
	t.Helper()
	t.Setenv("GIT_AUTHOR_NAME", "Ada Dev")
	t.Setenv("GIT_AUTHOR_EMAIL", "ada@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Ada Dev")
	t.Setenv("GIT_COMMITTER_EMAIL", "ada@example.com")
	url = gitRegistry(t, map[string]string{"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: a\n---\nbody\n"})
	dir, _, _ = gitProject(t, url, "skills:\n  - source: default\n    include: [skills/alpha]\n")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	writeOrphan(t, dir, DefaultSkillsDir, "mine", map[string]string{SkillManifest: orphanSkill, "notes.md": "extra\n"})
	return dir, url
}

func writeOrphan(t *testing.T, dir, under, name string, files map[string]string) {
	t.Helper()
	for p, body := range files {
		full := filepath.Join(dir, under, name, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// twoRegistryOrphanProject is orphanProject with a second git registry, other.
func twoRegistryOrphanProject(t *testing.T) (dir, url, other string) {
	t.Helper()
	dir, url = contribOrphanProject(t)
	other = gitRegistry(t, map[string]string{"skills/zeta/SKILL.md": "---\nname: zeta\ndescription: z\n---\nz\n"})
	p := filepath.Join(dir, DescriptorName)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	desc := strings.Replace(string(b), "  default: "+url+"\n", "  default: "+url+"\n  other: "+other+"\n", 1)
	if err := os.WriteFile(p, []byte(desc), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, url, other
}

func TestContributeAnOrphanWithTwoGitRegistriesAndNoTerminalNeedsRegistry(t *testing.T) {
	notty(t)
	dir, url, other := twoRegistryOrphanProject(t)
	code, _, errOut := run(t, "-C", dir, "contribute", "mine", "--yes")
	if code != ExitConfig || !strings.Contains(errOut, "--registry") {
		t.Fatalf("exit = %d, want 2 asking for --registry: %q", code, errOut)
	}
	if code, _, errOut := run(t, "-C", dir, "contribute", "mine", "--yes", "--registry", "other"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := branches(t, other); got != "souk/skills/mine" {
		t.Fatalf("other's branches = %q", got)
	}
	if got := branches(t, url); got != "" {
		t.Fatalf("default's branches = %q, want none", got)
	}
}

func TestContributeAnOrphanWithTwoGitRegistriesAsksWhichOne(t *testing.T) {
	dir, url, other := twoRegistryOrphanProject(t)
	tty(t, "j"+keyEnter) // the second registry, in alias order: other
	if code, out, errOut := run(t, "-C", dir, "contribute", "mine", "--dry-run"); code != ExitOK ||
		!strings.Contains(out, "would push branch souk/skills/mine to "+other) {
		t.Fatalf("exit = %d (%q):\n%s", code, errOut, out)
	}
	if got := branches(t, url) + branches(t, other); got != "" {
		t.Fatalf("a dry run pushed %q", got)
	}
}

func TestContributeAnOrphanAtAPathOfItsOwn(t *testing.T) {
	notty(t)
	dir, url := contribOrphanProject(t)
	if code, _, errOut := run(t, "-C", dir, "contribute", "mine", "--yes", "--path", "tools/mine-skill"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	names := runGit(t, repoDir(url), "diff", "--name-only", "main", "souk/skills/mine")
	if names != "tools/mine-skill/SKILL.md\ntools/mine-skill/notes.md" {
		t.Fatalf("the branch touches %q", names)
	}
}

func TestContributeAnOrphanRuleAndPluginGoUnderTheirTypesDirectory(t *testing.T) {
	notty(t)
	dir, url := contribOrphanProject(t)
	writeOrphan(t, dir, DefaultRulesDir, "style", map[string]string{"style.md": "be terse\n"})
	writeOrphan(t, dir, DefaultSkillsDir, "kit", map[string]string{".claude-plugin/plugin.json": `{"name":"kit"}` + "\n"})
	if code, _, errOut := run(t, "-C", dir, "contribute", "style", "kit", "--yes"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	reg := repoDir(url)
	if got := runGit(t, reg, "diff", "--name-only", "main", "souk/rules/style"); got != "rules/style/style.md" {
		t.Fatalf("the rule's branch touches %q", got)
	}
	if got := runGit(t, reg, "diff", "--name-only", "main", "souk/plugins/kit"); got != "plugins/kit/.claude-plugin/plugin.json" {
		t.Fatalf("the plugin's branch touches %q", got)
	}
}

func TestContributeAnOrphanIsRefusedWhenThePathExistsInTheRegistry(t *testing.T) {
	notty(t)
	dir, url := contribOrphanProject(t)
	code, out, errOut := run(t, "-C", dir, "contribute", "mine", "--yes", "--path", "skills/alpha")
	if code != ExitConfig || !strings.Contains(out+errOut, "skills/alpha already exists") {
		t.Fatalf("exit = %d, want 2 naming the path: %q\n%s", code, errOut, out)
	}
	if got := branches(t, url); got != "" {
		t.Fatalf("branches = %q, want none", got)
	}
}

func TestContributeAnOrphanDryRunAsJSON(t *testing.T) {
	notty(t)
	dir, url := contribOrphanProject(t)
	code, out, errOut := run(t, "-C", dir, "--json", "contribute", "mine", "--dry-run")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	for _, want := range []string{`"type":"skill","name":"mine","branch":"souk/skills/mine"`, `"outcome":"would-push"`, `"dry_run":true`} {
		if !strings.Contains(out, want) {
			t.Fatalf("json misses %s:\n%s", want, out)
		}
	}
	if got := branches(t, url); got != "" {
		t.Fatalf("a dry run pushed %q", got)
	}
}

func TestContributePublishesAnOrphanAsANewSkillAndLeavesItAnOrphan(t *testing.T) {
	notty(t)
	dir, url := contribOrphanProject(t)
	reg := repoDir(url)
	head := runGit(t, reg, "rev-parse", "main")
	before := snapshot(t, dir)

	code, out, errOut := run(t, "-C", dir, "contribute", "mine", "--yes")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)\n%s", code, errOut, out)
	}
	if got := branches(t, url); got != "souk/skills/mine" {
		t.Fatalf("branches = %q, want souk/skills/mine", got)
	}
	if p := runGit(t, reg, "rev-parse", "souk/skills/mine~1"); p != head {
		t.Fatalf("the commit's parent is %s, want %s", p, head)
	}
	names := runGit(t, reg, "diff", "--name-only", "main", "souk/skills/mine")
	if names != "skills/mine/SKILL.md\nskills/mine/notes.md" {
		t.Fatalf("the branch touches %q", names)
	}
	if got := runGit(t, reg, "show", "souk/skills/mine:skills/mine/SKILL.md") + "\n"; got != orphanSkill {
		t.Fatalf("the branch carries %q", got)
	}
	if !strings.Contains(out, "2 files changed") {
		t.Fatalf("output misses the summary:\n%s", out)
	}
	sameSnapshot(t, before, snapshot(t, dir))
	if _, doctorOut, doctorErr := run(t, "-C", dir, "doctor"); !strings.Contains(doctorOut+doctorErr, `skill "mine" is under`) {
		t.Fatalf("mine is no longer an orphan:\n%s%s", doctorOut, doctorErr)
	}
}
