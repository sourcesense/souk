package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeHome points the shadowing check at an empty directory, so a real
// ~/.claude/ never decides whether a test passes.
func fakeHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	prev := userHome
	userHome = func() (string, error) { return dir, nil }
	t.Cleanup(func() { userHome = prev })
	return dir
}

// doctorProject is a project whose managed tree and lock are already in place:
// the state doctor is normally run against.
func doctorProject(t *testing.T, descriptor string, files map[string]string) string {
	t.Helper()
	dir := localProject(t, descriptor, files)
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("setup sync: exit %d (%q)", code, errOut)
	}
	return dir
}

const describedSkill = "---\nname: alpha\ndescription: does alpha\n---\nbody\n"

// doctor runs the command and returns the exit code plus stdout and stderr joined.
func doctor(t *testing.T, dir string, args ...string) (int, string) {
	t.Helper()
	code, out, errOut := run(t, append([]string{"-C", dir, "doctor"}, args...)...)
	return code, out + errOut
}

func TestDoctorOnAHealthyProjectIsExitZero(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\nrules:\n  - source: default\n    include: [rules/golang]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md":  describedSkill,
		"local-registry/rules/golang/golang.md": "---\ndescription: go rule\npaths: [\"**/*.go\"]\n---\nuse gofmt\n",
	})
	code, out := doctor(t, dir)
	if code != ExitOK {
		t.Fatalf("exit = %d, want 0:\n%s", code, out)
	}
	if strings.Contains(out, "error") && !strings.Contains(out, "0 errors") {
		t.Fatalf("healthy project reported something:\n%s", out)
	}
}

func TestDoctorReportsAnOrphanWithBothFixes(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
	})
	writeAt(t, dir, DefaultSkillsDir+"/my-hack/SKILL.md", "---\nname: my-hack\ndescription: hack\n---\n")
	code, out := doctor(t, dir)
	if code != ExitOK {
		t.Fatalf("an orphan is a warning, exit = %d:\n%s", code, out)
	}
	for _, want := range []string{"my-hack", "unmanaged:", "- skills/my-hack", "souk sync --prune"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
}

func TestDoctorIsExitOneWhenAResourceIsMissing(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
	})
	os.RemoveAll(filepath.Join(dir, DefaultSkillsDir, "alpha"))
	code, out := doctor(t, dir)
	if code != ExitOutOfSync {
		t.Fatalf("exit = %d, want %d:\n%s", code, ExitOutOfSync, out)
	}
	if !strings.Contains(out, "souk sync") || !strings.Contains(out, "alpha") {
		t.Fatalf("output does not name the resource and the fix:\n%s", out)
	}
}

func TestDoctorWarnsOnADivergentDigest(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
	})
	writeAt(t, dir, DefaultSkillsDir+"/alpha/SKILL.md", describedSkill+"edited\n")
	code, out := doctor(t, dir)
	if code != ExitOK {
		t.Fatalf("a divergent digest is a warning, exit = %d:\n%s", code, out)
	}
	for _, want := range []string{"overwrites it", "souk sync --restore", "souk contribute", "unmanaged: [skills/alpha]"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
}

func TestDoctorNamesContributeOnADivergentRule(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"rules:\n  - source: default\n    include: [rules/golang]\n", map[string]string{
		"local-registry/rules/golang/golang.md": "---\ndescription: d\n---\nrule\n",
	})
	writeAt(t, dir, DefaultRulesDir+"/golang/golang.md", "---\ndescription: d\n---\nrule edited\n")
	code, out := doctor(t, dir)
	if code != ExitOK {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
	for _, want := range []string{"souk sync --restore", "souk contribute", "unmanaged: [rules/golang]"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
}

func TestDoctorNamesContributeOnADivergentBundle(t *testing.T) {
	notty(t)
	dir, _ := contribBundle(t)
	code, out := doctor(t, dir)
	if code != ExitOK {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
	for _, want := range []string{"souk sync --restore", "souk contribute"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
}

func TestDoctorIsExitOneWhenThePathRegistryLostAResource(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
	})
	os.RemoveAll(filepath.Join(dir, "local-registry", "skills", "alpha"))
	code, out := doctor(t, dir)
	if code != ExitOutOfSync || !strings.Contains(out, "no longer contains") {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
}

func TestDoctorIsExitOneWhenTheLockDoesNotMatchTheDescriptor(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
		"local-registry/skills/beta/SKILL.md":  "---\nname: beta\ndescription: does beta\n---\n",
	})
	rewriteDescriptor(t, dir, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n  - source: default\n    include: [skills/beta]\n")
	code, out := doctor(t, dir)
	if code != ExitOutOfSync || !strings.Contains(out, LockName) {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
}

func TestDoctorWarnsWhenTheLockIsAbsent(t *testing.T) {
	fakeHome(t)
	dir := localProject(t, localDefault, nil)
	code, out := doctor(t, dir)
	if code != ExitOK || !strings.Contains(out, LockName+" does not exist") {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
}

func TestDoctorWarnsWhenTheLockIsNotCommitted(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
	})
	gitInit(t, dir)
	code, out := doctor(t, dir)
	if code != ExitOK || !strings.Contains(out, "not committed") {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
}

func TestDoctorWarnsOnAResourceShadowedByTheUserLevelOne(t *testing.T) {
	home := fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
	})
	shadow := filepath.Join(home, ".claude", "skills", "alpha")
	if err := os.MkdirAll(shadow, 0o755); err != nil {
		t.Fatal(err)
	}
	code, out := doctor(t, dir)
	if code != ExitOK {
		t.Fatalf("shadowing is a warning, exit = %d:\n%s", code, out)
	}
	for _, want := range []string{shadow, DefaultSkillsDir + "/alpha", "`as`"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
}

func TestDoctorSkipsTheHomeCheckWhenItIsUnreadable(t *testing.T) {
	prev := userHome
	userHome = func() (string, error) { return "", os.ErrNotExist }
	t.Cleanup(func() { userHome = prev })
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
	})
	if code, out := doctor(t, dir); code != ExitOK || strings.Contains(out, "user level") {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
}

// A registry directory with no `SKILL.md` is not a skill at all, so it is
// never installed. The manifest can still go missing from the installed tree,
// by hand, and that is what this reports.
func TestDoctorIsExitOneOnAnInstalledSkillWithoutItsManifest(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
		"local-registry/skills/alpha/notes.md": "notes\n",
	})
	if err := os.Remove(filepath.Join(dir, DefaultSkillsDir, "alpha", SkillManifest)); err != nil {
		t.Fatal(err)
	}
	code, out := doctor(t, dir)
	if code != ExitOutOfSync || !strings.Contains(out, "has no "+SkillManifest) {
		t.Fatalf("exit = %d, output misses the manifest error:\n%s", code, out)
	}
}

func TestDoctorArtefactErrors(t *testing.T) {
	long := strings.Repeat("x", maxDescription+1)
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"frontmatter without name", map[string]string{
			"local-registry/skills/alpha/SKILL.md": "---\ndescription: only a description\n---\n"}, "`name` and `description`"},
		{"no frontmatter at all", map[string]string{
			"local-registry/skills/alpha/SKILL.md": "just a body\n"}, "`name` and `description`"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakeHome(t)
			dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", tc.files)
			code, out := doctor(t, dir)
			if code != ExitOutOfSync || !strings.Contains(out, tc.want) {
				t.Fatalf("exit = %d, output misses %q:\n%s", code, tc.want, out)
			}
		})
	}
	t.Run("long description is a warning", func(t *testing.T) {
		fakeHome(t)
		dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
			"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\ndescription: " + long + "\n---\n"})
		code, out := doctor(t, dir)
		if code != ExitOK || !strings.Contains(out, "character `description`") {
			t.Fatalf("exit = %d:\n%s", code, out)
		}
	})
}

func TestDoctorIsExitOneWhenTheManifestNameIsNotTheDirectoryName(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
	})
	// A divergence introduced downstream is reported the same way one that
	// came from the registry is.
	writeAt(t, dir, DefaultSkillsDir+"/alpha/SKILL.md", "---\nname: other\ndescription: does alpha\n---\n")
	code, out := doctor(t, dir)
	if code != ExitOutOfSync || !strings.Contains(out, "not the directory name") {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
}

func TestDoctorIsExitOneOnARulePathsThatIsNotAListOfStrings(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"rules:\n  - source: default\n    include: [rules/golang]\n", map[string]string{
		"local-registry/rules/golang/golang.md": "---\ndescription: go\npaths: \"**/*.go\"\n---\nuse gofmt\n",
	})
	code, out := doctor(t, dir)
	if code != ExitOutOfSync || !strings.Contains(out, "list of strings") {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
}

func TestDoctorIsExitOneOnASymlinkInsideAResource(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
	})
	link := filepath.Join(dir, DefaultSkillsDir, "alpha", "escape")
	if err := os.Symlink("/etc/passwd", link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	code, out := doctor(t, dir)
	if code != ExitOutOfSync || !strings.Contains(out, "symlink") {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
}

func TestDoctorIsExitOneOnTwoSkillsDifferingOnlyByCase(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
	})
	if err := os.Mkdir(filepath.Join(dir, DefaultSkillsDir, "Alpha"), 0o755); err != nil {
		t.Skipf("case-insensitive filesystem: %v", err)
	}
	code, out := doctor(t, dir)
	if code != ExitOutOfSync || !strings.Contains(out, "only by case") {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
}

func TestDoctorWarnsOnALongManifestAndAnUndescribedLocalRule(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\nrules:\n  - source: default\n    include: [rules/golang]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md":  describedSkill + strings.Repeat("line\n", maxManifestLines),
		"local-registry/rules/golang/README.md": "the go rules, with no frontmatter\n",
		"local-registry/rules/golang/golang.md": "---\npaths: [\"**/*.go\"]\n---\nuse gofmt\n",
	})
	code, out := doctor(t, dir)
	if code != ExitOK {
		t.Fatalf("both are warnings, exit = %d:\n%s", code, out)
	}
	for _, want := range []string{"lines, over the 500", "no frontmatter `description`"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
}

func TestDoctorWarnsOnAnUnreachableRegistry(t *testing.T) {
	fakeHome(t)
	dir := localProject(t, "version: 1\nregistries:\n  default: ./nowhere\nskills:\n  - source: default\n    include: [skills/alpha]\n", nil)
	code, out := doctor(t, dir)
	if !strings.Contains(out, "not a readable directory") {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
}

func TestDoctorWarnsWhenGitMayConvertNewlines(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
	})
	gitInit(t, dir)
	gitCmd(t, dir, "config", "core.autocrlf", "true")
	code, out := doctor(t, dir)
	if code != ExitOK || !strings.Contains(out, ".claude/** -text") {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
}

func TestDoctorWarnsOnFilemodeOffOnlyWithAnExecutableResource(t *testing.T) {
	fakeHome(t)
	descriptor := localDefault + "skills:\n  - source: default\n    include: [skills/alpha]\n"
	files := map[string]string{"local-registry/skills/alpha/SKILL.md": describedSkill}
	dir := doctorProject(t, descriptor, files)
	gitInit(t, dir)
	gitCmd(t, dir, "config", "core.filemode", "false")
	if _, out := doctor(t, dir); strings.Contains(out, "core.filemode") {
		t.Fatalf("no executable file, so no warning:\n%s", out)
	}

	files["local-registry/skills/alpha/tool.sh"] = "#!/bin/sh\n"
	dir = localProject(t, descriptor, files)
	if err := os.Chmod(filepath.Join(dir, "local-registry", "skills", "alpha", "tool.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync: %d (%q)", code, errOut)
	}
	gitInit(t, dir)
	gitCmd(t, dir, "config", "core.filemode", "false")
	code, out := doctor(t, dir)
	if code != ExitOK || !strings.Contains(out, "git update-index --chmod=+x") ||
		!strings.Contains(out, "tool.sh") {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
}

func TestDoctorJSONCarriesEverythingInDiagnostics(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
	})
	os.RemoveAll(filepath.Join(dir, DefaultSkillsDir, "alpha"))
	code, out, _ := run(t, "-C", dir, "--json", "doctor")
	if code != ExitOutOfSync {
		t.Fatalf("exit = %d", code)
	}
	var env Envelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("json: %v (%q)", err, out)
	}
	if env.Command != "doctor" || env.ExitCode != ExitOutOfSync {
		t.Fatalf("envelope = %+v", env)
	}
	found := false
	for _, d := range env.Diagnostics {
		if d.Code == "resource-missing" && d.Resource == "alpha" {
			found = true
		}
	}
	if !found {
		t.Fatalf("diagnostics do not carry the check: %+v", env.Diagnostics)
	}
}

func TestDoctorFixAddsTheTextAttribute(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
	})
	gitInit(t, dir)
	gitCmd(t, dir, "config", "core.autocrlf", "true")
	if code, out := doctor(t, dir, "--fix"); code != ExitOK {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
	if got := readFile(t, dir, ".gitattributes"); got != ".claude/** -text\n" {
		t.Fatalf(".gitattributes = %q", got)
	}
	// It is idempotent, and it needs no --force.
	if code, out := doctor(t, dir, "--fix"); code != ExitOK {
		t.Fatalf("second run: exit = %d:\n%s", code, out)
	}
	if got := readFile(t, dir, ".gitattributes"); got != ".claude/** -text\n" {
		t.Fatalf("second run rewrote .gitattributes: %q", got)
	}
}

func TestDoctorFixWritesOnePatternPerCustomDestination(t *testing.T) {
	fakeHome(t)
	dir := localProject(t, "version: 1\nregistries:\n  default: ./local-registry\n", nil)
	writeLocal(t, dir, "harnesses:\n  - name: mine\n    skills: agents/skills\n    rules: agents/rules\n")
	gitInit(t, dir)
	gitCmd(t, dir, "config", "core.autocrlf", "true")
	if code, out := doctor(t, dir, "--fix"); code != ExitOK {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
	if got := readFile(t, dir, ".gitattributes"); got != "agents/skills/** -text\nagents/rules/** -text\n" {
		t.Fatalf(".gitattributes = %q", got)
	}
}

func TestDoctorFixLeavesGitattributesAloneWhenNothingWasReported(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
	})
	gitInit(t, dir)
	gitCmd(t, dir, "config", "core.autocrlf", "false")
	code, out := doctor(t, dir, "--fix")
	if code != ExitOK {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, ".gitattributes")); !os.IsNotExist(err) {
		t.Fatalf(".gitattributes was created: %v", err)
	}
	if strings.Contains(out, ".gitattributes") {
		t.Fatalf("--fix reported a fix it did not need:\n%s", out)
	}
}

func TestDoctorRejectsAnUnknownArgument(t *testing.T) {
	dir := localProject(t, localDefault, nil)
	if code, _ := doctor(t, dir, "--repair"); code != ExitConfig {
		t.Fatalf("exit = %d, want %d", code, ExitConfig)
	}
}

func writeAt(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func gitInit(t *testing.T, dir string) {
	t.Helper()
	gitCmd(t, dir, "init", "--quiet")
}

func gitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v (%s)", args, err, out)
	}
}

// The lock carries the names a glob selected, so doctor compares descriptor
// and lock on a glob-only project like on any other.
func TestDoctorComparesAGlobEntryTheLockCovers(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: ['skills/*']\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
		"local-registry/skills/beta/SKILL.md":  "---\nname: beta\ndescription: does beta\n---\nbody\n",
	})
	os.RemoveAll(filepath.Join(dir, DefaultSkillsDir, "alpha"))
	writeAt(t, dir, DefaultSkillsDir+"/beta/SKILL.md", "---\nname: beta\ndescription: edited\n---\nedited\n")
	code, out := doctor(t, dir)
	if code != ExitOutOfSync {
		t.Fatalf("exit = %d, want %d:\n%s", code, ExitOutOfSync, out)
	}
	for _, want := range []string{"alpha", "missing", "beta", "differs from the digest"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "declared with a glob") {
		t.Fatalf("doctor still defers an entry the lock covers:\n%s", out)
	}
}

// Before the first sync there is nothing to resolve the glob against, so the
// deferral - and the message that explains it - is still the right answer.
func TestDoctorDefersAGlobEntryTheLockDoesNotCover(t *testing.T) {
	fakeHome(t)
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: ['skills/*']\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
	})
	code, out := doctor(t, dir)
	if code != ExitOK {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
	if !strings.Contains(out, "1 entry declared with a glob") {
		t.Fatalf("output misses the deferred diagnostic:\n%s", out)
	}
}

// `default` is an ordinary alias: a descriptor without it works everywhere.
func TestDescriptorWithoutDefaultWorksEverywhere(t *testing.T) {
	fakeHome(t)
	dir := localProject(t, "version: 1\nregistries:\n  local: ./local-registry\n"+
		"skills:\n  - source: local\n    include: [skills/reviewer]\n", map[string]string{
		"local-registry/skills/reviewer/SKILL.md": "---\nname: reviewer\ndescription: reviews\n---\nbody\n",
	})
	for _, cmd := range []string{"sync", "status", "doctor"} {
		if code, _, errOut := run(t, "-C", dir, cmd); code != ExitOK {
			t.Fatalf("%s: exit = %d, want %d (%q)", cmd, code, ExitOK, errOut)
		}
	}
}

func TestDoctorIsExitOneOnASymlinkShippedByTheRegistry(t *testing.T) {
	fakeHome(t)
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
	})
	link := filepath.Join(dir, "local-registry", "skills", "alpha", "escape.md")
	if err := os.Symlink("/etc/passwd", link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	code, out := doctor(t, dir)
	if code != ExitOutOfSync || !strings.Contains(out, "symlink") || !strings.Contains(out, "escape.md") {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
}

func TestDoctorReportsARegistrySkillWhoseManifestNameIsNotTheDirectoryName(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: WRONGNAME\ndescription: does alpha\n---\nbody\n",
	})
	code, out := doctor(t, dir)
	if code != ExitOutOfSync || !strings.Contains(out, "not the directory name") {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
}

func TestDoctorWarnsOnAnUnreachableRegistryNoEntryNames(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"  ghost: ./nowhere\nskills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
	})
	code, out := doctor(t, dir)
	if code != ExitOK || strings.Count(out, "not a readable directory") != 1 ||
		!strings.Contains(out, "registry nowhere (alias ghost) is not a readable directory") {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
}

func TestDoctorIsSilentOnAReachableRegistryNoEntryNames(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"  spare: ./spare-registry\nskills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
		"spare-registry/skills/beta/SKILL.md":  "---\nname: beta\ndescription: does beta\n---\nbody\n",
	})
	code, out := doctor(t, dir)
	if code != ExitOK || strings.Contains(out, "not a readable directory") {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
}

func TestDoctorWarnsOnceOnAnUnreachableRegistryAnEntryNames(t *testing.T) {
	fakeHome(t)
	dir := localProject(t, "version: 1\nregistries:\n  default: ./nowhere\nskills:\n  - source: default\n    include: [skills/alpha]\n", nil)
	code, out := doctor(t, dir, "--json")
	var payload struct {
		Diagnostics []struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	n := 0
	for _, d := range payload.Diagnostics {
		if d.Code == "registry-unreachable" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("exit = %d, %d unreachable diagnostics:\n%s", code, n, out)
	}
}

// A bundle that no sync has installed yet is missing, like any other declared
// resource, and the diagnostic names the file that stands for it and the fix.
func TestDoctorReportsANeverSyncedBundleAsMissing(t *testing.T) {
	fakeHome(t)
	dir := localProject(t, "version: 1\nregistries:\n  default: ./reg\nbundles:\n  - name: release\n    source: default\n",
		map[string]string{"reg/bundles/release/Taskfile.yaml": "version: '3'\n"})
	code, out, errOut := run(t, "-C", dir, "doctor")
	if code != ExitOutOfSync {
		t.Fatalf("exit = %d, want %d:\n%s%s", code, ExitOutOfSync, out, errOut)
	}
	if !strings.Contains(out+errOut, "Taskfile.release.yaml") || !strings.Contains(out+errOut, "souk sync") {
		t.Fatalf("doctor does not name the file and the fix:\n%s%s", out, errOut)
	}
}

func TestDoctorIsSilentOnAnUnmanagedResource(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\nunmanaged:\n  - skills/my-hack\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
	})
	writeAt(t, dir, DefaultSkillsDir+"/my-hack/SKILL.md", "---\nname: my-hack\ndescription: hack\n---\n")
	code, out := doctor(t, dir)
	if code != ExitOK {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
	if strings.Contains(out, "orphan") || strings.Contains(out, "my-hack") {
		t.Fatalf("a declared unmanaged resource is not an orphan:\n%s", out)
	}
}

func TestDoctorWarnsWhenAnUnmanagedResourceIsGone(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\nunmanaged:\n  - skills/my-hack\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
	})
	code, out := doctor(t, dir)
	if code != ExitOK {
		t.Fatalf("nothing can fix it, so it is a warning, exit = %d:\n%s", code, out)
	}
	if !strings.Contains(out, "my-hack") || !strings.Contains(out, "drop the line") {
		t.Fatalf("output misses the unmanaged-missing warning:\n%s", out)
	}
}

// orphanProject is a synced project with two orphans next to its one declared
// skill: my-hack and their-hack, asked about in that order.
func orphanProject(t *testing.T) string {
	t.Helper()
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": describedSkill,
	})
	writeAt(t, dir, DefaultSkillsDir+"/my-hack/SKILL.md", "---\nname: my-hack\ndescription: hack\n---\n")
	writeAt(t, dir, DefaultSkillsDir+"/their-hack/SKILL.md", "---\nname: their-hack\ndescription: hack\n---\n")
	return dir
}

func TestDoctorFixAsksForEachOrphanOnATerminal(t *testing.T) {
	fakeHome(t)
	dir := orphanProject(t)
	tty(t, keyYes, keyNo)
	code, out := doctor(t, dir, "--fix")
	if code != ExitOK {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
	desc := readFile(t, dir, DescriptorName)
	if !strings.Contains(desc, "unmanaged:\n  - skills/my-hack\n") {
		t.Fatalf("yes does not declare my-hack unmanaged:\n%s", desc)
	}
	if strings.Contains(desc, "their-hack") {
		t.Fatalf("no declares their-hack anyway:\n%s", desc)
	}
	if strings.Contains(out, `"my-hack" is under`) || !strings.Contains(out, `"their-hack" is under`) {
		t.Fatalf("only the refused orphan is still reported:\n%s", out)
	}
}

func TestDoctorUnmanageOrphansDeclaresEveryOrphanWithoutAsking(t *testing.T) {
	fakeHome(t)
	dir := orphanProject(t)
	tty(t) // any prompt would be refused, and declare nothing
	code, out := doctor(t, dir, "--fix", "--unmanage-orphans")
	if code != ExitOK {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
	desc := readFile(t, dir, DescriptorName)
	if !strings.Contains(desc, "unmanaged:\n  - skills/my-hack\n  - skills/their-hack\n") {
		t.Fatalf("not every orphan is declared unmanaged:\n%s", desc)
	}
	if strings.Contains(out, "is under") || !strings.Contains(out, "0 warnings") {
		t.Fatalf("an orphan declared unmanaged is still reported:\n%s", out)
	}
}

func TestDoctorUnmanageOrphansAloneFixesOnlyTheOrphans(t *testing.T) {
	fakeHome(t)
	dir := localProject(t, shortFormDescriptor, shortFormFiles())
	writeAt(t, dir, DefaultSkillsDir+"/my-hack/SKILL.md", "---\nname: my-hack\ndescription: hack\n---\n")
	notty(t)
	code, out := doctor(t, dir, "--unmanage-orphans")
	desc := descriptorOf(t, dir)
	if !strings.Contains(desc, "unmanaged:\n  - skills/my-hack\n") {
		t.Fatalf("the orphan is not declared unmanaged:\n%s", desc)
	}
	if strings.Contains(desc, "include:") || strings.Contains(out, "rewrote") {
		t.Fatalf("--unmanage-orphans without --fix rewrote the short-form entries:\n%s\n%s", out, desc)
	}
	if code != ExitOutOfSync || strings.Count(out, "short-form") < 3 {
		t.Fatalf("exit = %d, the short-form entries are not still reported:\n%s", code, out)
	}
}

func TestDoctorFixWithUnmanageOrphansAppliesBoth(t *testing.T) {
	fakeHome(t)
	dir := localProject(t, shortFormDescriptor, shortFormFiles())
	writeAt(t, dir, DefaultSkillsDir+"/my-hack/SKILL.md", "---\nname: my-hack\ndescription: hack\n---\n")
	notty(t)
	_, out := doctor(t, dir, "--fix", "--unmanage-orphans")
	desc := descriptorOf(t, dir)
	if !strings.Contains(desc, "unmanaged:\n  - skills/my-hack\n") || !strings.Contains(out, "rewrote 3 short-form entries") {
		t.Fatalf("--fix --unmanage-orphans did not apply both:\n%s\n%s", out, desc)
	}
}

func TestDoctorFixOffATerminalReportsOrphansAndLeavesThem(t *testing.T) {
	fakeHome(t)
	dir := orphanProject(t)
	before := readFile(t, dir, DescriptorName)
	notty(t)
	code, out := doctor(t, dir, "--fix")
	if code != ExitOK {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
	if after := readFile(t, dir, DescriptorName); after != before {
		t.Fatalf("the descriptor changed off a terminal:\n%s", after)
	}
	for _, want := range []string{`"my-hack" is under`, `"their-hack" is under`} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %s:\n%s", want, out)
		}
	}
}

// shortFormFiles is a registry whose resources sit off the convention's path:
// a skill under a category and a plugin whose directory is not its name, so a
// rewrite has to find where each one is.
func shortFormFiles() map[string]string {
	files := pluginFiles()
	files["local-registry/skills/lang/omega/SKILL.md"] = "---\nname: omega\ndescription: does omega\n---\nbody\n"
	files["local-registry/rules/golang/golang.md"] = "---\ndescription: go rule\npaths: [\"**/*.go\"]\n---\nuse gofmt\n"
	return files
}

const shortFormDescriptor = localDefault + "skills:\n  - omega\nplugins:\n  - polaris-quality\nrules:\n  - golang\n"

func TestDoctorReportsEachShortFormEntry(t *testing.T) {
	fakeHome(t)
	dir := localProject(t, shortFormDescriptor, shortFormFiles())
	code, out := doctor(t, dir)
	if code != ExitOutOfSync {
		t.Fatalf("exit = %d, want %d:\n%s", code, ExitOutOfSync, out)
	}
	for _, want := range []string{`"omega"`, `"polaris-quality"`, `"golang"`, "souk doctor --fix"} {
		if !strings.Contains(out, want) {
			t.Fatalf("doctor does not report %s:\n%s", want, out)
		}
	}
	if n := strings.Count(out, "short-form"); n < 3 {
		t.Fatalf("short-form entries reported %d times, want 3:\n%s", n, out)
	}
}

func TestDoctorFixRewritesShortFormEntriesIntoTheLongForm(t *testing.T) {
	fakeHome(t)
	dir := localProject(t, shortFormDescriptor, shortFormFiles())
	code, out := doctor(t, dir, "--fix")
	if strings.Contains(out, "names no registry") || !strings.Contains(out, "rewrote 3 short-form entries in the long form") {
		t.Fatalf("doctor --fix (exit %d) did not report the rewrite alone:\n%s", code, out)
	}
	got := descriptorOf(t, dir)
	for _, want := range []string{
		"skills:\n  - source: default\n    include:\n      - skills/lang/omega\n",
		"plugins:\n  - source: default\n    include:\n      - plugins/quality\n",
		"rules:\n  - source: default\n    include:\n      - rules/golang\n",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("descriptor missing %q:\n%s", want, got)
		}
	}
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("the rewritten descriptor does not sync: exit %d (%q)", code, errOut)
	}
}

func TestDoctorReportsABundleWithoutSource(t *testing.T) {
	fakeHome(t)
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n", oneBundle("projects"))
	code, out := doctor(t, dir)
	if code != ExitOutOfSync || !strings.Contains(out, `"projects"`) || !strings.Contains(out, "souk doctor --fix") {
		t.Fatalf("exit = %d, the sourceless bundle is not reported:\n%s", code, out)
	}
}

func TestDoctorFixGivesABundleWithoutSourceTheDefaultAlias(t *testing.T) {
	fakeHome(t)
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    excludes: [projects:check]\n", oneBundle("projects"))
	_, out := doctor(t, dir, "--fix")
	if strings.Contains(out, "names no registry") || !strings.Contains(out, "rewrote 1 short-form entry in the long form") {
		t.Fatalf("doctor --fix did not report the rewrite alone:\n%s", out)
	}
	want := "bundles:\n  - name: projects\n    source: default\n    excludes:\n      - projects:check\n"
	if got := descriptorOf(t, dir); !strings.Contains(got, want) {
		t.Fatalf("descriptor missing %q:\n%s", want, got)
	}
}

// The lock records where a short-form entry resolved, which is the only answer
// for a git registry doctor does not read.
func TestDoctorFixTakesThePathTheLockRecorded(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/lang/omega]\n", shortFormFiles())
	if err := os.WriteFile(filepath.Join(dir, DescriptorName), []byte(localDefault+"skills:\n  - omega\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// the registry has moved on: only the lock still knows where omega was
	if err := os.RemoveAll(filepath.Join(dir, "local-registry", "skills", "lang")); err != nil {
		t.Fatal(err)
	}
	doctor(t, dir, "--fix")
	if got := descriptorOf(t, dir); !strings.Contains(got, "      - skills/lang/omega\n") {
		t.Fatalf("the rewrite ignored the lock:\n%s", got)
	}
}
