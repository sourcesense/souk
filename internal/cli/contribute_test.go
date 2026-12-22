package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const contribSkill = "---\nname: alpha\n---\nline one\nline two\n"

// contribProject is a synced project on a git registry whose alpha skill has
// been edited in place: the diverged state `contribute` exists for. The git
// identity is the one the commit must carry.
func contribProject(t *testing.T) (dir, url, tmp string) {
	t.Helper()
	t.Setenv("GIT_AUTHOR_NAME", "Ada Dev")
	t.Setenv("GIT_AUTHOR_EMAIL", "ada@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Ada Dev")
	t.Setenv("GIT_COMMITTER_EMAIL", "ada@example.com")
	url = gitRegistry(t, map[string]string{
		"skills/alpha/SKILL.md": contribSkill,
		"skills/beta/SKILL.md":  "---\nname: beta\n---\nbeta body\n",
	})
	dir, _, tmp = gitProject(t, url, "skills:\n  - source: default\n    include: [skills/alpha]\n  - source: default\n    include: [skills/beta]\n")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	edit := "---\nname: alpha\n---\nline one\nline two edited\nline three\n"
	if err := os.WriteFile(filepath.Join(dir, DefaultSkillsDir, "alpha", SkillManifest), []byte(edit), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, url, tmp
}

// snapshot is every file of the project, by path: what "byte for byte
// unchanged" is judged against.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		out[p] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameSnapshot(t *testing.T, before, after map[string]string) {
	t.Helper()
	if len(before) != len(after) {
		t.Fatalf("the project's files changed: %d before, %d after", len(before), len(after))
	}
	for p, b := range before {
		if a, ok := after[p]; !ok || a != b {
			t.Fatalf("%s changed", p)
		}
	}
}

func branches(t *testing.T, url string) string {
	t.Helper()
	return runGit(t, repoDir(url), "for-each-ref", "--format=%(refname:short)", "refs/heads/souk/")
}

func TestContributeSendsADivergedSkillToItsRegistryAsOneBranch(t *testing.T) {
	notty(t)
	dir, url, tmp := contribProject(t)
	reg := repoDir(url)
	head := runGit(t, reg, "rev-parse", "main")
	before := snapshot(t, dir)

	code, out, errOut := run(t, "-C", dir, "contribute", "--yes")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := branches(t, url); got != "souk/skills/alpha" {
		t.Fatalf("branches = %q, want only souk/skills/alpha", got)
	}
	if n := runGit(t, reg, "rev-list", "--count", "main..souk/skills/alpha"); n != "1" {
		t.Fatalf("the branch holds %s commits, want 1", n)
	}
	if p := runGit(t, reg, "rev-parse", "souk/skills/alpha~1"); p != head {
		t.Fatalf("the commit's parent is %s, want the head of main %s", p, head)
	}
	if names := runGit(t, reg, "diff", "--name-only", "main", "souk/skills/alpha"); names != "skills/alpha/SKILL.md" {
		t.Fatalf("the branch touches %q", names)
	}
	if got := runGit(t, reg, "show", "souk/skills/alpha:skills/alpha/SKILL.md") + "\n"; got != "---\nname: alpha\n---\nline one\nline two edited\nline three\n" {
		t.Fatalf("the branch carries %q", got)
	}
	if got := runGit(t, reg, "rev-parse", "main"); got != head {
		t.Fatalf("main moved to %s", got)
	}
	if who := runGit(t, reg, "log", "-1", "--format=%an <%ae>", "souk/skills/alpha"); who != "Ada Dev <ada@example.com>" {
		t.Fatalf("the commit is authored by %q", who)
	}

	sameSnapshot(t, before, snapshot(t, dir))
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Fatalf("a temp directory was left behind: %s", left[0].Name())
	}

	// The summary and the warning come with --yes too, and the URL closes the run.
	for _, want := range []string{"alpha", "1 file changed, 2 insertions(+), 1 deletion(-)", "next `souk sync`"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if last := lines[len(lines)-1]; !strings.Contains(last, url) || !strings.Contains(last, "souk/skills/alpha") {
		t.Fatalf("the last line is %q, want the remote URL and the branch", last)
	}
}

// A committed skill on a codex machine has a copy for codex and one for
// commit_harnesses: contribute sends the edit to the first, and names the other
// as not contributable from here.
func TestContributeReadsOnlyTheCopyOfTheMachineHarness(t *testing.T) {
	notty(t)
	t.Setenv("GIT_AUTHOR_NAME", "Ada Dev")
	t.Setenv("GIT_AUTHOR_EMAIL", "ada@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Ada Dev")
	t.Setenv("GIT_COMMITTER_EMAIL", "ada@example.com")
	for _, tc := range []struct {
		edited string
		sent   bool
	}{{AgentsSkillsDir, true}, {DefaultSkillsDir, false}} {
		url := gitRegistry(t, map[string]string{"skills/alpha/SKILL.md": contribSkill})
		dir, _, _ := gitProject(t, url, "commit: true\nskills:\n  - source: default\n    include: [skills/alpha]\n")
		writeLocal(t, dir, "harness: codex\n")
		syncOK(t, dir)
		writeAt(t, dir, tc.edited+"/alpha/SKILL.md", strings.Replace(contribSkill, "line two", "line two edited", 1))
		code, out, errOut := run(t, "-C", dir, "contribute", "--yes")
		if code != ExitOK {
			t.Fatalf("%s: exit = %d (%q)", tc.edited, code, errOut)
		}
		if got := branches(t, url) != ""; got != tc.sent {
			t.Fatalf("%s: branch pushed = %v, want %v:\n%s", tc.edited, got, tc.sent, out)
		}
		if tc.sent {
			continue
		}
		if !strings.Contains(out, "the edit is in .claude/skills/alpha") || !strings.Contains(out, "souk harness use") {
			t.Fatalf("output: %s", out)
		}
		if code, _, _ := run(t, "-C", dir, "contribute", "--yes", "alpha"); code != ExitConfig {
			t.Fatalf("naming it: exit = %d, want %d", code, ExitConfig)
		}
		// back on the harness the edited copy is written for, it is sent
		mustRun(t, "-C", dir, "harness", "use", "claude")
		mustRun(t, "-C", dir, "contribute", "--yes")
		if branches(t, url) == "" {
			t.Fatal("the edit was not sent after switching to claude")
		}
	}
}

func TestContributeOnlyProposesWhatDoctorCallsDiverged(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	code, out, errOut := run(t, "-C", dir, "contribute", "--yes")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if strings.Contains(out, "beta") {
		t.Fatalf("the untouched skill is proposed:\n%s", out)
	}
	if got := branches(t, url); strings.Contains(got, "beta") {
		t.Fatalf("a branch was made for the untouched skill: %q", got)
	}
	_, _, doctorErr := run(t, "-C", dir, "doctor")
	if !strings.Contains(doctorErr, `skill "alpha" differs`) || strings.Contains(doctorErr, `skill "beta" differs`) {
		t.Fatalf("doctor does not call alpha diverged:\n%s", doctorErr)
	}
}

func TestContributeWithNothingDivergedIsExitZero(t *testing.T) {
	notty(t)
	url := gitRegistry(t, alphaFiles)
	dir, _, _ := gitProject(t, url, "skills:\n  - source: default\n    include: [skills/alpha]\n")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	code, out, errOut := run(t, "-C", dir, "contribute", "--yes")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "Nothing to contribute") {
		t.Fatalf("output = %q", out)
	}
	if got := branches(t, url); got != "" {
		t.Fatalf("branches = %q", got)
	}
}

func TestContributeShowsTheSummaryAndTheWarningAndQuittingPushesNothing(t *testing.T) {
	tty(t, keyQuit)
	dir, url, tmp := contribProject(t)
	before := snapshot(t, dir)
	code, out, errOut := run(t, "-C", dir, "contribute")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	for _, want := range []string{"alpha", "1 file changed", "next `souk sync`"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "Nothing was contributed") {
		t.Fatalf("the refusal is not acknowledged:\n%s", out)
	}
	if got := branches(t, url); got != "" {
		t.Fatalf("a declined prompt pushed %q", got)
	}
	sameSnapshot(t, before, snapshot(t, dir))
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Fatalf("a temp directory was left behind: %s", left[0].Name())
	}
}

func TestContributeEnterPushesWhatIsPicked(t *testing.T) {
	tty(t, keyEnter)
	dir, url, _ := contribProject(t)
	if code, _, errOut := run(t, "-C", dir, "contribute"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := branches(t, url); got != "souk/skills/alpha" {
		t.Fatalf("branches = %q", got)
	}
}

func TestContributeTheScreenCommitsTheEditedMessage(t *testing.T) {
	tty(t, "e"+keyClear+"skills/alpha: sharper wording"+keyTab+"line two said too little"+keySave+keyEnter)
	dir, url, _ := contribProject(t)
	if code, _, errOut := run(t, "-C", dir, "contribute"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	msg := runGit(t, repoDir(url), "log", "-1", "--format=%B", "souk/skills/alpha")
	if !strings.HasPrefix(msg, "skills/alpha: sharper wording\n\nline two said too little\n\nresolved: ") ||
		!strings.Contains(msg, "- skills/alpha/SKILL.md") {
		t.Fatalf("the commit message is %q", msg)
	}
	if n := runGit(t, repoDir(url), "rev-list", "--count", "main..souk/skills/alpha"); n != "1" {
		t.Fatalf("the branch holds %s commits, want 1", n)
	}
}

func TestContributeLeavingTheScreenStillReportsWhatFailedToBuild(t *testing.T) {
	tty(t, keyQuit)
	dir, url, _ := contribProject(t)
	runGit(t, repoDir(url), "branch", "souk/skills/alpha")
	if err := os.WriteFile(filepath.Join(dir, DefaultSkillsDir, "beta", SkillManifest), []byte("---\nname: beta\n---\nbeta edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ := run(t, "-C", dir, "contribute")
	if code != ExitConfig || !strings.Contains(out, "Nothing was contributed") || !strings.Contains(out, "already exists") {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
}

func TestContributeWithoutATerminalAndWithoutYesPushesNothing(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	code, _, errOut := run(t, "-C", dir, "contribute")
	if code != ExitConfig || !strings.Contains(errOut, "--yes") {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := branches(t, url); got != "" {
		t.Fatalf("branches = %q", got)
	}
}

func TestContributeReadsUncommittedEditsOfADirtyProjectOnADetachedHead(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	runGit(t, dir, "init", "--quiet", "--initial-branch=main")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--quiet", "-m", "one")
	runGit(t, dir, "checkout", "--quiet", "--detach")
	if err := os.WriteFile(filepath.Join(dir, "unrelated.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wantHead := runGit(t, dir, "rev-parse", "HEAD")
	wantStatus := runGit(t, dir, "status", "--porcelain")
	wantRefs := runGit(t, dir, "for-each-ref")
	wantIndex := runGit(t, dir, "ls-files", "--stage")

	code, _, errOut := run(t, "-C", dir, "contribute", "--yes")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := branches(t, url); got != "souk/skills/alpha" {
		t.Fatalf("branches = %q", got)
	}
	for _, c := range []struct{ what, want, got string }{
		{"HEAD", wantHead, runGit(t, dir, "rev-parse", "HEAD")},
		{"status", wantStatus, runGit(t, dir, "status", "--porcelain")},
		{"refs", wantRefs, runGit(t, dir, "for-each-ref")},
		{"index", wantIndex, runGit(t, dir, "ls-files", "--stage")},
	} {
		if c.got != c.want {
			t.Fatalf("the project's git %s changed:\n%s\n--- was\n%s", c.what, c.got, c.want)
		}
	}
}

func TestAfterAContributionTheNextSyncStillOverwritesTheEdit(t *testing.T) {
	notty(t)
	dir, _, _ := contribProject(t)
	lock := readFile(t, dir, LockName)
	if code, _, errOut := run(t, "-C", dir, "contribute", "--yes"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, LockName); got != lock {
		t.Fatalf("the lock changed:\n%s", got)
	}
	if _, _, errOut := run(t, "-C", dir, "doctor"); !strings.Contains(errOut, "digest") {
		t.Fatalf("doctor stopped warning:\n%s", errOut)
	}
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DefaultSkillsDir, "alpha", SkillManifest); got != contribSkill {
		t.Fatalf("sync did not restore the skill: %q", got)
	}
}

func TestContributeMakesOneBranchPerDivergedResourceEachTouchingOnlyItsOwn(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	if err := os.WriteFile(filepath.Join(dir, DefaultSkillsDir, "beta", SkillManifest),
		[]byte("---\nname: beta\n---\nbeta edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run(t, "-C", dir, "contribute", "--yes"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := branches(t, url); got != "souk/skills/alpha\nsouk/skills/beta" {
		t.Fatalf("branches = %q", got)
	}
	reg := repoDir(url)
	for _, name := range []string{"alpha", "beta"} {
		if got := runGit(t, reg, "diff", "--name-only", "main", "souk/skills/"+name); got != "skills/"+name+"/SKILL.md" {
			t.Fatalf("%s touches %q", name, got)
		}
	}
}

// mixedProject declares a skill through the alias, one by a git URL on the
// entry and one from a path registry, plus an unmanaged skill and an orphan
// directory; every managed one is then edited.
func mixedProject(t *testing.T) (dir, url string) {
	t.Helper()
	t.Setenv("GIT_AUTHOR_NAME", "Ada Dev")
	t.Setenv("GIT_AUTHOR_EMAIL", "ada@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Ada Dev")
	t.Setenv("GIT_COMMITTER_EMAIL", "ada@example.com")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("TMPDIR", t.TempDir())
	url = gitRegistry(t, map[string]string{
		"skills/alpha/SKILL.md":  "---\nname: alpha\n---\nalpha\n",
		"skills/viaurl/SKILL.md": "---\nname: viaurl\n---\nviaurl\n",
		"rules/alpha/alpha.md":   "---\ndescription: d\n---\nrule alpha\n",
	})
	dir = localProject(t, "version: 1\nregistries:\n  default: "+url+"\n  local: ./local-reg\n"+
		"skills:\n  - source: default\n    include: [skills/alpha]\n  - source: "+url+"\n    include: [skills/viaurl]\n"+
		"  - source: local\n    include: [skills/viapath]\nunmanaged:\n  - skills/mine\n",
		map[string]string{"local-reg/skills/viapath/SKILL.md": "---\nname: viapath\n---\nviapath\n"})
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	for _, name := range []string{"alpha", "viaurl", "viapath"} {
		edit(t, dir, name)
	}
	for _, name := range []string{"mine", "stray"} {
		p := filepath.Join(dir, DefaultSkillsDir, name)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, SkillManifest), []byte("---\nname: "+name+"\n---\nmine\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir, url
}

func edit(t *testing.T, dir, name string) {
	t.Helper()
	p := filepath.Join(dir, DefaultSkillsDir, name, SkillManifest)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, append(b, "edited\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestContributeListsWhatItCannotContributeAsSkippedAndPushesTheRest(t *testing.T) {
	notty(t)
	dir, url := mixedProject(t)
	before := snapshot(t, dir)
	code, out, errOut := run(t, "-C", dir, "contribute", "--yes")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := branches(t, url); got != "souk/skills/alpha" {
		t.Fatalf("branches = %q", got)
	}
	for _, want := range []string{"skill viaurl: its source is a git URL", "skill viapath: it comes from a path registry"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
	for _, not := range []string{"mine", "stray"} {
		if strings.Contains(out, not) {
			t.Fatalf("%s is mentioned:\n%s", not, out)
		}
	}
	after := snapshot(t, dir)
	sameSnapshot(t, before, after)
}

func TestContributeNamingAnIneligibleResourceIsExitTwoWithTheReason(t *testing.T) {
	notty(t)
	dir, url := mixedProject(t)
	for name, want := range map[string]string{
		"viaurl":  "git URL",
		"viapath": "path registry",
		"mine":    "unmanaged",
		"nosuch":  `"nosuch"`,
	} {
		code, _, errOut := run(t, "-C", dir, "contribute", "--yes", name)
		if code != ExitConfig || !strings.Contains(errOut, want) {
			t.Fatalf("%s: exit = %d, want 2 mentioning %q: %q", name, code, want, errOut)
		}
	}
	if got := branches(t, url); got != "" {
		t.Fatalf("branches = %q, want none", got)
	}
}

func TestContributeAnAmbiguousNameIsExitTwoAndPushesNothing(t *testing.T) {
	notty(t)
	dir, url := mixedProject(t)
	d, err := os.ReadFile(filepath.Join(dir, DescriptorName))
	if err != nil {
		t.Fatal(err)
	}
	d = append(d, "rules:\n  - source: default\n    include: [rules/alpha]\n"...)
	if err := os.WriteFile(filepath.Join(dir, DescriptorName), d, 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	edit(t, dir, "alpha")
	code, _, errOut := run(t, "-C", dir, "contribute", "--yes", "alpha")
	if code != ExitConfig || !strings.Contains(errOut, "ambiguous") || !strings.Contains(errOut, "skill") || !strings.Contains(errOut, "rule") {
		t.Fatalf("exit = %d, want 2 naming both types: %q", code, errOut)
	}
	if got := branches(t, url); got != "" {
		t.Fatalf("branches = %q, want none", got)
	}
}

func TestContributeNamesFilterTheRun(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	edit(t, dir, "beta")
	if code, _, errOut := run(t, "-C", dir, "contribute", "--yes", "beta"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := branches(t, url); got != "souk/skills/beta" {
		t.Fatalf("branches = %q, want only souk/skills/beta", got)
	}
}

func TestContributeANamedResourceThatIsNotDivergedHasNothingToContribute(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	code, out, errOut := run(t, "-C", dir, "contribute", "--yes", "beta")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "beta is not diverged") {
		t.Fatalf("output: %s", out)
	}
	if got := branches(t, url); got != "" {
		t.Fatalf("branches = %q, want none", got)
	}
}

func TestContributeSendsADivergedRuleWithItsUpstreamDescriptionAndReadme(t *testing.T) {
	notty(t)
	t.Setenv("GIT_AUTHOR_NAME", "Ada Dev")
	t.Setenv("GIT_AUTHOR_EMAIL", "ada@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Ada Dev")
	t.Setenv("GIT_COMMITTER_EMAIL", "ada@example.com")
	const rule = "---\ndescription: Go conventions\n---\nuse gofmt\nkeep it small\n"
	const readme = "# golang\nDescription for the registry listing.\n"
	url := gitRegistry(t, map[string]string{
		"skills/alpha/SKILL.md":  contribSkill,
		"rules/golang/golang.md": rule,
		"rules/golang/README.md": readme,
	})
	dir, _, _ := gitProject(t, url, "skills:\n  - source: default\n    include: [skills/alpha]\nrules:\n  - source: default\n    include: [rules/golang]\n")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	ruleFile := filepath.Join(dir, DefaultRulesDir, "golang", "golang.md")
	if err := os.WriteFile(ruleFile, []byte("---\ndescription: Go conventions\n---\nuse gofmt\nkeep it tiny\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	skillFile := filepath.Join(dir, DefaultSkillsDir, "alpha", SkillManifest)
	if err := os.WriteFile(skillFile, []byte("---\nname: alpha\n---\nline one\nline two\nline three\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reg := repoDir(url)
	head := runGit(t, reg, "rev-parse", "main")
	before := snapshot(t, dir)

	code, out, errOut := run(t, "-C", dir, "contribute", "--yes")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := branches(t, url); got != "souk/rules/golang\nsouk/skills/alpha" {
		t.Fatalf("branches = %q, want one per resource", got)
	}
	for branch, only := range map[string]string{
		"souk/rules/golang": "rules/golang/golang.md",
		"souk/skills/alpha": "skills/alpha/SKILL.md",
	} {
		if n := runGit(t, reg, "rev-list", "--count", "main.."+branch); n != "1" {
			t.Fatalf("%s holds %s commits, want 1", branch, n)
		}
		if p := runGit(t, reg, "rev-parse", branch+"~1"); p != head {
			t.Fatalf("%s is not on the head of main", branch)
		}
		if names := runGit(t, reg, "diff", "--name-only", "main", branch); names != only {
			t.Fatalf("%s touches %q, want only %q", branch, names, only)
		}
	}
	if got := runGit(t, reg, "show", "souk/rules/golang:rules/golang/golang.md") + "\n"; got != "---\ndescription: Go conventions\n---\nuse gofmt\nkeep it tiny\n" {
		t.Fatalf("the rule on the branch is %q", got)
	}
	if got := runGit(t, reg, "show", "souk/rules/golang:rules/golang/README.md") + "\n"; got != readme {
		t.Fatalf("the README on the branch is %q", got)
	}
	if !strings.Contains(out, "rule/golang: 1 file changed, 1 insertion(+), 1 deletion(-)") {
		t.Fatalf("output misses the rule summary:\n%s", out)
	}
	if msg := runGit(t, reg, "log", "-1", "--format=%s", "souk/rules/golang"); !strings.HasPrefix(msg, "rules/golang: changes from ") {
		t.Fatalf("commit title = %q", msg)
	}
	sameSnapshot(t, before, snapshot(t, dir))
}

func contribBundle(t *testing.T) (dir, url string) {
	t.Helper()
	t.Setenv("GIT_AUTHOR_NAME", "Ada Dev")
	t.Setenv("GIT_AUTHOR_EMAIL", "ada@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Ada Dev")
	t.Setenv("GIT_COMMITTER_EMAIL", "ada@example.com")
	url = gitRegistry(t, map[string]string{
		"bundles/tools/Taskfile.yaml":         bundleTaskfile,
		"bundles/tools/scripts/check.sh":      bundleScript,
		"bundles/tools/resources/config.json": "{}\n",
		"bundles/tools/README.md":             "---\ndescription: the tools bundle\n---\n",
	})
	reg := repoDir(url)
	makeExec(t, reg, "bundles", "tools", "scripts", "check.sh")
	runGit(t, reg, "add", "-A")
	runGit(t, reg, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--quiet", "-m", "exec")
	dir, _, _ = gitProject(t, url, "bundles:\n  - name: tools\n    source: default\n")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	edit := func(body string, parts ...string) {
		p := filepath.Join(append([]string{dir}, parts...)...)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	edit(bundleScript+"echo fixed\n", ".souk", "bundles", "scripts", "tools", "check.sh")
	edit(bundleTaskfile+"# local\n", ".souk", "bundles", "includes", "Taskfile.tools.yaml")
	edit("# hand-edited aggregator\n", ".souk", "bundles", "Taskfile.yaml")
	edit("{\"mine\": true}\n", DefaultResourcesDir, "tools", "config.json")
	return dir, url
}

func TestContributeSendsABundlesManagedScriptsToItsUpstreamLayout(t *testing.T) {
	notty(t)
	dir, url := contribBundle(t)
	reg := repoDir(url)
	head := runGit(t, reg, "rev-parse", "main")
	before := snapshot(t, dir)

	code, out, errOut := run(t, "-C", dir, "contribute", "--yes")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := branches(t, url); got != "souk/bundles/tools" {
		t.Fatalf("branches = %q, want only souk/bundles/tools", got)
	}
	if n := runGit(t, reg, "rev-list", "--count", "main..souk/bundles/tools"); n != "1" {
		t.Fatalf("the branch holds %s commits, want 1", n)
	}
	if p := runGit(t, reg, "rev-parse", "souk/bundles/tools~1"); p != head {
		t.Fatalf("the commit's parent is %s, want the head of main %s", p, head)
	}
	// Only the two managed files, at the paths the bundle publishes: nothing of
	// the aggregator, the seeded zone or any .souk/ path.
	names := runGit(t, reg, "diff", "--name-only", "main", "souk/bundles/tools")
	if names != "bundles/tools/Taskfile.yaml\nbundles/tools/scripts/check.sh" {
		t.Fatalf("the branch touches %q", names)
	}
	if got := runGit(t, reg, "show", "souk/bundles/tools:bundles/tools/scripts/check.sh") + "\n"; got != bundleScript+"echo fixed\n" {
		t.Fatalf("the script is %q", got)
	}
	if got := runGit(t, reg, "show", "souk/bundles/tools:bundles/tools/Taskfile.yaml") + "\n"; got != bundleTaskfile+"# local\n" {
		t.Fatalf("the taskfile is %q", got)
	}
	if mode := runGit(t, reg, "ls-tree", "souk/bundles/tools", "bundles/tools/scripts/check.sh"); !strings.HasPrefix(mode, "100755 ") {
		t.Fatalf("the script lost its execute bit: %q", mode)
	}
	sameSnapshot(t, before, snapshot(t, dir))

	// The seeded zone is named, not its files.
	if !strings.Contains(out, DefaultResourcesDir+"/tools/") || !strings.Contains(out, "not contributable") {
		t.Fatalf("the seeded zone is not reported:\n%s", out)
	}
	if strings.Contains(out, "config.json") {
		t.Fatalf("a seeded file is named:\n%s", out)
	}
}

func TestContributeLeavesABundleWithOnlySeededEditsAlone(t *testing.T) {
	notty(t)
	dir, url := contribBundle(t)
	// Put the managed zone back: only the seeded file differs from the registry.
	syncCode, _, errOut := run(t, "-C", dir, "sync", "--restore")
	if syncCode != ExitOK {
		t.Fatalf("restore exit = %d (%q)", syncCode, errOut)
	}
	if err := os.WriteFile(filepath.Join(dir, DefaultResourcesDir, "tools", "config.json"), []byte("{\"mine\": true}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := run(t, "-C", dir, "contribute", "--yes")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "Nothing to contribute") {
		t.Fatalf("output = %q", out)
	}
	if got := branches(t, url); got != "" {
		t.Fatalf("branches = %q", got)
	}
}

func asProject(t *testing.T) (dir, url string) {
	t.Helper()
	notty(t)
	t.Setenv("GIT_AUTHOR_NAME", "Ada Dev")
	t.Setenv("GIT_AUTHOR_EMAIL", "ada@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Ada Dev")
	t.Setenv("GIT_COMMITTER_EMAIL", "ada@example.com")
	url = gitRegistry(t, map[string]string{"skills/alpha/SKILL.md": contribSkill})
	dir, _, _ = gitProject(t, url, "skills:\n  - source: default\n    include: [skills/alpha]\n    as: mine\n")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DefaultSkillsDir, "mine", SkillManifest); !strings.Contains(got, "name: mine") {
		t.Fatalf("the installed skill is not renamed: %q", got)
	}
	return dir, url
}

func TestContributeSendsAnAsSkillToItsUpstreamPathAndName(t *testing.T) {
	dir, url := asProject(t)
	edit := "---\nname: mine\n---\nline one\nline two edited\n"
	if err := os.WriteFile(filepath.Join(dir, DefaultSkillsDir, "mine", SkillManifest), []byte(edit), 0o644); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, dir)
	code, out, errOut := run(t, "-C", dir, "contribute", "--yes")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := branches(t, url); got != "souk/skills/alpha" {
		t.Fatalf("branches = %q, want souk/skills/alpha", got)
	}
	reg := repoDir(url)
	if names := runGit(t, reg, "diff", "--name-only", "main", "souk/skills/alpha"); names != "skills/alpha/SKILL.md" {
		t.Fatalf("the branch touches %q", names)
	}
	want := "---\nname: alpha\n---\nline one\nline two edited\n"
	if got := runGit(t, reg, "show", "souk/skills/alpha:skills/alpha/SKILL.md") + "\n"; got != want {
		t.Fatalf("the branch carries %q, want %q", got, want)
	}
	if strings.Contains(out, "mine") {
		t.Fatalf("the alias leaks into the output:\n%s", out)
	}
	sameSnapshot(t, before, snapshot(t, dir))
}

func TestContributeRefusesAnEditToTheNameLineOfAnAsSkill(t *testing.T) {
	dir, url := asProject(t)
	edit := "---\nname: renamed\n---\nline one\nline two\n"
	if err := os.WriteFile(filepath.Join(dir, DefaultSkillsDir, "mine", SkillManifest), []byte(edit), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := run(t, "-C", dir, "contribute", "--yes")
	if code != ExitConfig {
		t.Fatalf("exit = %d (%q), want %d", code, errOut, ExitConfig)
	}
	for _, want := range []string{"mine", "name:"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("message misses %q: %q", want, errOut)
		}
	}
	if got := branches(t, url); got != "" {
		t.Fatalf("a branch was made: %q", got)
	}
}

func TestContributeSendsAddedAndDeletedFilesAsAdditionsAndDeletions(t *testing.T) {
	notty(t)
	t.Setenv("GIT_AUTHOR_NAME", "Ada Dev")
	t.Setenv("GIT_AUTHOR_EMAIL", "ada@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Ada Dev")
	t.Setenv("GIT_COMMITTER_EMAIL", "ada@example.com")
	url := gitRegistry(t, map[string]string{
		"skills/alpha/SKILL.md": contribSkill,
		"skills/alpha/old.md":   "old helper\n",
		"skills/alpha/keep.md":  "kept\n",
	})
	dir, _, _ := gitProject(t, url, "skills:\n  - source: default\n    include: [skills/alpha]\n")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	skill := filepath.Join(dir, DefaultSkillsDir, "alpha")
	if err := os.MkdirAll(filepath.Join(skill, "helpers"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "helpers", "new.sh"), []byte("echo new\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(skill, "old.md")); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, dir)

	code, out, errOut := run(t, "-C", dir, "contribute", "--yes")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	reg := repoDir(url)
	want := "A\tskills/alpha/helpers/new.sh\nD\tskills/alpha/old.md"
	if got := runGit(t, reg, "diff", "--name-status", "main", "souk/skills/alpha"); got != want {
		t.Fatalf("the branch changes:\n%s\nwant:\n%s", got, want)
	}
	if got := runGit(t, reg, "show", "souk/skills/alpha:skills/alpha/helpers/new.sh"); got != "echo new" {
		t.Fatalf("the added file carries %q", got)
	}
	if !strings.Contains(out, "2 files changed, 1 insertion(+), 1 deletion(-)") {
		t.Fatalf("the summary does not count the added and deleted files:\n%s", out)
	}
	sameSnapshot(t, before, snapshot(t, dir))
}

func TestContributeAMovedRefWithACleanDiffBranchesFromTheNewHeadWithOnlyTheEdit(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	reg := repoDir(url)
	// The registry moves on after the lock: an unrelated skill and a new file
	// beside alpha's manifest.
	newHead := commit(t, reg, map[string]string{
		"skills/beta/SKILL.md":  "---\nname: beta\n---\nbeta body, changed upstream\n",
		"skills/alpha/extra.md": "added upstream\n",
	})
	before := snapshot(t, dir)

	code, _, errOut := run(t, "-C", dir, "contribute", "--yes")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if p := runGit(t, reg, "rev-parse", "souk/skills/alpha~1"); p != newHead {
		t.Fatalf("the commit's parent is %s, want the new head %s", p, newHead)
	}
	if names := runGit(t, reg, "diff", "--name-only", "main", "souk/skills/alpha"); names != "skills/alpha/SKILL.md" {
		t.Fatalf("the branch touches %q beside the edit", names)
	}
	want := "---\nname: alpha\n---\nline one\nline two edited\nline three\n"
	if got := runGit(t, reg, "show", "souk/skills/alpha:skills/alpha/SKILL.md") + "\n"; got != want {
		t.Fatalf("the branch carries %q, want %q", got, want)
	}
	if got := runGit(t, reg, "show", "souk/skills/alpha:skills/beta/SKILL.md"); !strings.Contains(got, "changed upstream") {
		t.Fatalf("beta on the branch is %q, want the registry's own change kept", got)
	}
	sameSnapshot(t, before, snapshot(t, dir))
}

func TestContributeAMovedRefWithAConflictingDiffIsExitFourAndCreatesNoBranch(t *testing.T) {
	notty(t)
	dir, url, tmp := contribProject(t)
	reg := repoDir(url)
	commit(t, reg, map[string]string{
		"skills/alpha/SKILL.md": "---\nname: alpha\n---\nline one\nline two rewritten upstream\n",
	})
	before := snapshot(t, dir)

	code, _, errOut := run(t, "-C", dir, "contribute", "--yes")
	if code != ExitConflict {
		t.Fatalf("exit = %d, want %d (%q)", code, ExitConflict, errOut)
	}
	if !strings.Contains(errOut, "souk update") || !strings.Contains(errOut, "redo") {
		t.Fatalf("the message does not say to update and redo: %q", errOut)
	}
	if got := branches(t, url); got != "" {
		t.Fatalf("branches = %q, want none", got)
	}
	sameSnapshot(t, before, snapshot(t, dir))
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Fatalf("a temp directory was left behind: %s", left[0].Name())
	}
}

func TestContributeWarnsWhenTheRegistryRefIsAheadOfTheLock(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	_, out, _ := run(t, "-C", dir, "contribute", "--dry-run")
	if strings.Contains(out, "the lock at") {
		t.Fatalf("a registry level with the lock is reported as moved:\n%s", out)
	}
	newHead := commit(t, repoDir(url), map[string]string{"skills/beta/SKILL.md": "---\nname: beta\n---\nmoved\n"})
	code, out, errOut := run(t, "-C", dir, "contribute", "--dry-run")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "skill/alpha: the default branch of ") || !strings.Contains(out, "is at "+abbrev(newHead)+", the lock at ") ||
		!strings.Contains(out, "souk update") {
		t.Fatalf("the moved ref is not reported:\n%s", out)
	}
}

func TestContributeAnEditAlreadyInTheRegistryLeavesOnlyWhatIsNew(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	edited, err := os.ReadFile(filepath.Join(dir, DefaultSkillsDir, "alpha", SkillManifest))
	if err != nil {
		t.Fatal(err)
	}
	// an earlier contribution of the same edit, merged
	commit(t, repoDir(url), map[string]string{"skills/alpha/SKILL.md": string(edited)})
	if err := os.WriteFile(filepath.Join(dir, DefaultSkillsDir, "alpha", "notes.md"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := run(t, "-C", dir, "contribute", "--yes")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if names := runGit(t, repoDir(url), "diff", "--name-only", "main", "souk/skills/alpha"); names != "skills/alpha/notes.md" {
		t.Fatalf("the branch touches %q", names)
	}
	if !strings.Contains(out, "skill/alpha: 1 file changed") {
		t.Fatalf("the summary counts what the registry already has:\n%s", out)
	}
	if msg := runGit(t, repoDir(url), "log", "-1", "--format=%B", "souk/skills/alpha"); strings.Contains(msg, "SKILL.md") {
		t.Fatalf("the message lists a file the commit does not touch: %q", msg)
	}
}

func TestContributeAnEditTheRegistryAlreadyHasIsNotPushed(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	edited, err := os.ReadFile(filepath.Join(dir, DefaultSkillsDir, "alpha", SkillManifest))
	if err != nil {
		t.Fatal(err)
	}
	commit(t, repoDir(url), map[string]string{"skills/alpha/SKILL.md": string(edited)})
	code, out, _ := run(t, "-C", dir, "contribute", "--yes")
	if code != ExitConfig || !strings.Contains(out, "already in the default branch of") || !strings.Contains(out, "souk update") {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
	if got := branches(t, url); got != "" {
		t.Fatalf("branches = %q", got)
	}
}

func TestContributeOpensNoScreenWhenNothingCanBeContributed(t *testing.T) {
	tty(t) // a screen would read esc and leave
	dir, url, _ := contribProject(t)
	runGit(t, repoDir(url), "branch", "souk/skills/alpha")
	code, out, _ := run(t, "-C", dir, "contribute")
	if code != ExitConfig || strings.Contains(out, "Nothing was contributed") || !strings.Contains(out, "Not pushed:") {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
}

// rejectPushes makes the registry refuse a push of any ref whose name contains
// match ("" refuses every push), the way a server-side hook does.
func rejectPushes(t *testing.T, url, match string) {
	t.Helper()
	hook := "#!/bin/sh\nwhile read old new ref; do\ncase \"$ref\" in *" + match + "*) echo \"denied by policy\" >&2; exit 1;; esac\ndone\nexit 0\n"
	if err := os.WriteFile(filepath.Join(repoDir(url), ".git", "hooks", "pre-receive"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestContributeRefusesAnExistingBranchWithExitTwoAndLeavesItUntouched(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	if code, _, errOut := run(t, "-C", dir, "contribute", "--yes"); code != ExitOK {
		t.Fatalf("first run exit = %d (%q)", code, errOut)
	}
	reg := repoDir(url)
	sha := runGit(t, reg, "rev-parse", "souk/skills/alpha")
	edit(t, dir, "alpha")

	code, _, errOut := run(t, "-C", dir, "contribute", "--yes")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d (%q)", code, ExitConfig, errOut)
	}
	if !strings.Contains(errOut, "souk/skills/alpha") || !strings.Contains(errOut, "already exists") {
		t.Fatalf("the refusal does not name the branch: %q", errOut)
	}
	if got := runGit(t, reg, "rev-parse", "souk/skills/alpha"); got != sha {
		t.Fatalf("the branch moved from %s to %s", sha, got)
	}
}

func TestContributeARejectedPushIsExitThreeWithItsOwnDiagnostic(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	rejectPushes(t, url, "")
	code, out, errOut := run(t, "-C", dir, "contribute", "--yes")
	if code != ExitNetwork {
		t.Fatalf("exit = %d, want %d (%q)", code, ExitNetwork, errOut)
	}
	if !strings.Contains(errOut, "rejected the push") || !strings.Contains(errOut, "denied by policy") {
		t.Fatalf("the diagnostic does not say the registry rejected the push: %q", errOut)
	}
	if got := branches(t, url); got != "" {
		t.Fatalf("branches = %q, want none", got)
	}
	if !strings.Contains(out, "Not pushed") || strings.Contains(strings.ToLower(out+errOut), "fork") {
		t.Fatalf("unexpected report:\n%s\n%s", out, errOut)
	}

	dir2, url2, _ := contribProject(t)
	rejectPushes(t, url2, "")
	code, out, errOut = run(t, "--json", "-C", dir2, "contribute", "--yes")
	if code != ExitNetwork || !strings.Contains(errOut+out, "push-rejected") {
		t.Fatalf("json exit = %d, no push-rejected code: %q", code, errOut)
	}
}

func TestContributeAPartialFailureReportsPushedAndNotPushedAndExitsWithTheWorst(t *testing.T) {
	notty(t)
	for _, tc := range []struct {
		name string
		prep func(t *testing.T, url string)
		code int
		why  string
	}{
		{"existing branch", func(t *testing.T, url string) {
			runGit(t, repoDir(url), "branch", "souk/skills/beta")
		}, ExitConfig, "already exists"},
		{"rejected push", func(t *testing.T, url string) { rejectPushes(t, url, "souk/skills/beta") }, ExitNetwork, "rejected the push"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, url, _ := contribProject(t)
			if err := os.WriteFile(filepath.Join(dir, DefaultSkillsDir, "beta", SkillManifest),
				[]byte("---\nname: beta\n---\nbeta edited\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			tc.prep(t, url)
			code, out, errOut := run(t, "-C", dir, "contribute", "--yes")
			if code != tc.code {
				t.Fatalf("exit = %d, want %d (%q)", code, tc.code, errOut)
			}
			_, report, _ := strings.Cut(out, "next `souk sync`")
			pushed, notPushed, ok := strings.Cut(report, "Not pushed")
			if !ok || !strings.Contains(pushed, "skill/alpha: "+url+" (branch souk/skills/alpha)") ||
				!strings.Contains(notPushed, "skill/beta") || !strings.Contains(notPushed, tc.why) {
				t.Fatalf("report does not split pushed and not pushed:\n%s", out)
			}
			if strings.Contains(pushed, "skill/beta:") {
				t.Fatalf("beta listed as pushed:\n%s", out)
			}
			if got := runGit(t, repoDir(url), "rev-parse", "--verify", "souk/skills/alpha"); got == "" {
				t.Fatal("alpha was not pushed")
			}
			if tc.name == "rejected push" {
				if got := branches(t, url); got != "souk/skills/alpha" {
					t.Fatalf("branches = %q", got)
				}
			}
		})
	}
}

func TestContributeNeverPrintsACredentialOfTheRegistryUrl(t *testing.T) {
	if got := remoteURL("https://user:secret@example.com/org/reg.git"); strings.Contains(got, "secret") {
		t.Fatalf("remoteURL = %q", got)
	}
	got := redact("fatal: unable to access 'https://user:secret@example.com/org/reg.git/': boom")
	if strings.Contains(got, "secret") || !strings.Contains(got, "https://example.com/org/reg.git") {
		t.Fatalf("redact = %q", got)
	}
}

func TestContributeCommitHasTheTitleShapeTheResolvedAndTheTouchedFiles(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	reg := repoDir(url)
	resolved := runGit(t, reg, "rev-parse", "main")

	if code, _, errOut := run(t, "-C", dir, "contribute", "--yes"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	// No origin: the project is the directory's name.
	if title := runGit(t, reg, "log", "-1", "--format=%s", "souk/skills/alpha"); title != "skills/alpha: changes from "+filepath.Base(dir) {
		t.Fatalf("title = %q", title)
	}
	body := runGit(t, reg, "log", "-1", "--format=%b", "souk/skills/alpha")
	for _, want := range []string{"resolved: " + resolved, "- skills/alpha/SKILL.md"} {
		if !strings.Contains(body, want) {
			t.Fatalf("body misses %q:\n%s", want, body)
		}
	}
	if strings.Contains(strings.ToLower(body), "claude") || strings.Contains(body, "Co-Authored-By") {
		t.Fatalf("body carries an attribution:\n%s", body)
	}
}

func TestContributeTakesTheProjectNameFromOrigin(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	runGit(t, dir, "init", "--quiet")
	runGit(t, dir, "remote", "add", "origin", "git@example.com:team/widgets.git")

	if code, _, errOut := run(t, "-C", dir, "contribute", "--yes"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if title := runGit(t, repoDir(url), "log", "-1", "--format=%s", "souk/skills/alpha"); title != "skills/alpha: changes from widgets" {
		t.Fatalf("title = %q", title)
	}
}

func TestContributeMessageReplacesTheTitleOnly(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	reg := repoDir(url)

	if code, _, errOut := run(t, "-C", dir, "contribute", "--yes", "-m", "tighten alpha"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if title := runGit(t, reg, "log", "-1", "--format=%s", "souk/skills/alpha"); title != "tighten alpha" {
		t.Fatalf("title = %q", title)
	}
	body := runGit(t, reg, "log", "-1", "--format=%b", "souk/skills/alpha")
	for _, want := range []string{"resolved: ", "- skills/alpha/SKILL.md"} {
		if !strings.Contains(body, want) {
			t.Fatalf("body misses %q:\n%s", want, body)
		}
	}
}

func TestContributeMessageNeedsAValue(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	if code, _, _ := run(t, "-C", dir, "contribute", "--yes", "-m"); code != ExitConfig {
		t.Fatalf("exit = %d, want %d", code, ExitConfig)
	}
	if got := branches(t, url); got != "" {
		t.Fatalf("branches = %q", got)
	}
}

func TestContributeCommitsAsTheIdentityOfTheUsersGitConfig(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"} {
		os.Unsetenv(k)
	}
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(cfg, []byte("[user]\n\tname = Grace Hopper\n\temail = grace@example.com\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	if code, _, errOut := run(t, "-C", dir, "contribute", "--yes"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if who := runGit(t, repoDir(url), "log", "-1", "--format=%an <%ae> / %cn <%ce>", "souk/skills/alpha"); who != "Grace Hopper <grace@example.com> / Grace Hopper <grace@example.com>" {
		t.Fatalf("identity = %q", who)
	}
}

func TestContributeCommitsAsTheIdentityOfTheProjectsOwnGitConfig(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"} {
		os.Unsetenv(k)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "empty"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	runGit(t, dir, "init", "--quiet")
	runGit(t, dir, "config", "user.name", "Ada Tester")
	runGit(t, dir, "config", "user.email", "ada.tester@example.com")

	if code, _, errOut := run(t, "-C", dir, "contribute", "--yes"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if who := runGit(t, repoDir(url), "log", "-1", "--format=%an <%ae> / %cn <%ce>", "souk/skills/alpha"); who != "Ada Tester <ada.tester@example.com> / Ada Tester <ada.tester@example.com>" {
		t.Fatalf("identity = %q", who)
	}
}

func TestPullRequestURL(t *testing.T) {
	for _, c := range []struct{ remote, want string }{
		{"https://github.com/org/reg.git", "https://github.com/org/reg/pull/new/souk/skills/alpha"},
		{"https://github.com/org/reg", "https://github.com/org/reg/pull/new/souk/skills/alpha"},
		{"git@github.com:org/reg.git", "https://github.com/org/reg/pull/new/souk/skills/alpha"},
		{"ssh://git@github.com/org/reg.git", "https://github.com/org/reg/pull/new/souk/skills/alpha"},
		{"https://git.example.com/scm/x/reg.git", "https://git.example.com/scm/x/reg.git"},
		{"file:///srv/reg", "file:///srv/reg"},
	} {
		if got := pullRequestURL(c.remote, "souk/skills/alpha"); got != c.want {
			t.Errorf("pullRequestURL(%q) = %q, want %q", c.remote, got, c.want)
		}
	}
}
