package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// gitRegistry commits files into a fresh repo on `main` and returns the URL a
// descriptor can point at. `file://` is used rather than a bare path so git
// speaks its real transport, which is what makes `--depth 1` meaningful.
func gitRegistry(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	runGit(t, dir, "init", "--quiet", "--initial-branch=main")
	commit(t, dir, files)
	return "file://" + filepath.ToSlash(dir)
}

// repoDir is the working directory of a URL gitRegistry returned.
func repoDir(url string) string { return strings.TrimPrefix(url, "file://") }

func commit(t *testing.T, dir string, files map[string]string) string {
	t.Helper()
	for p, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com",
		"commit", "--quiet", "-m", "commit")
	return runGit(t, dir, "rev-parse", "HEAD")
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// gitProject is a project whose `default` registry is a git repo, with an
// isolated cache root and an isolated temp directory so a test can watch both.
func gitProject(t *testing.T, url, entries string) (dir, cacheRoot, tmp string) {
	t.Helper()
	cacheRoot, tmp = t.TempDir(), t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheRoot)
	t.Setenv("TMPDIR", tmp)
	dir = project(t, "version: 1\nregistries:\n  default: "+url+"\n"+entries)
	return dir, cacheRoot, tmp
}

const alphaSkill = "---\nname: alpha\n---\nbody\n"

var alphaFiles = map[string]string{"skills/alpha/SKILL.md": alphaSkill}

func TestSyncResolvesTheRefToAShaAndRecordsBoth(t *testing.T) {
	url := gitRegistry(t, alphaFiles)
	head := runGit(t, repoDir(url), "rev-parse", "HEAD")
	dir, _, tmp := gitProject(t, url, "skills:\n  - source: default\n    include: [skills/alpha]\n")

	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DefaultSkillsDir, "alpha", "SKILL.md"); got != alphaSkill {
		t.Fatalf("skill = %q", got)
	}
	lock := readFile(t, dir, LockName)
	if !strings.Contains(lock, "resolved: "+head) {
		t.Fatalf("lock does not pin the resolved sha %s:\n%s", head, lock)
	}
	if !strings.Contains(lock, "ref: HEAD") {
		t.Fatalf("lock does not record the ref:\n%s", lock)
	}
	// The clone is a temp directory that is read and deleted.
	left, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("the clone was not deleted: %v", left[0].Name())
	}
}

func TestSyncMaterialisesFromResolvedNotFromRef(t *testing.T) {
	url := gitRegistry(t, alphaFiles)
	dir, cacheRoot, _ := gitProject(t, url, "skills:\n  - source: default\n    include: [skills/alpha]\n")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	pinned := readFile(t, dir, LockName)

	// The branch moves on; nothing re-resolves it, so the pin still rules.
	commit(t, repoDir(url), map[string]string{"skills/alpha/SKILL.md": "---\nname: alpha\n---\nmoved on\n"})
	os.RemoveAll(filepath.Join(dir, DefaultSkillsDir))
	os.RemoveAll(cacheRoot)

	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DefaultSkillsDir, "alpha", "SKILL.md"); got != alphaSkill {
		t.Fatalf("materialised from the ref, not the resolved: %q", got)
	}
	if got := readFile(t, dir, LockName); got != pinned {
		t.Fatalf("sync moved the pin:\n%s", got)
	}
}

func TestTheSameRepoOnTwoRefsIsTwoSourceEntries(t *testing.T) {
	url := gitRegistry(t, map[string]string{
		"skills/alpha/SKILL.md": alphaSkill,
		"skills/beta/SKILL.md":  "---\nname: beta\n---\nbody\n",
	})
	runGit(t, repoDir(url), "branch", "next")
	dir, _, _ := gitProject(t, url,
		"skills:\n"+
			"  - source: default\n    ref: main\n    include: [skills/alpha]\n"+
			"  - source: default\n    ref: next\n    include: [skills/beta]\n")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	lock := readFile(t, dir, LockName)
	if n := strings.Count(lock, "ref: "); n != 2 {
		t.Fatalf("want two source entries, got %d:\n%s", n, lock)
	}
	if !strings.Contains(lock, "ref: main") || !strings.Contains(lock, "ref: next") {
		t.Fatalf("lock misses one of the two refs:\n%s", lock)
	}

	// Dropping the last resource of a ref drops its source entry.
	rewriteDescriptor(t, dir, "version: 1\nregistries:\n  default: "+url+"\n"+
		"skills:\n  - source: default\n    ref: main\n    include: [skills/alpha]\n")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if lock := readFile(t, dir, LockName); strings.Contains(lock, "ref: next") {
		t.Fatalf("the orphaned source entry survived:\n%s", lock)
	}
}

func TestCredentialsNeverReachTheLock(t *testing.T) {
	d := &Descriptor{Registries: map[string]Registry{}}
	src, err := d.source("https://user:token@GitHub.com/acme/repo.git", 1)
	if err != nil {
		t.Fatal(err)
	}
	l := &Lock{}
	l.addSource(src, "main", "3f9a1c2b")
	if l.Sources[0].URL != "github.com/acme/repo" {
		t.Fatalf("url = %q", l.Sources[0].URL)
	}
	if got := lockSource(src); got != "github.com/acme/repo" {
		t.Fatalf("entry source = %q", got)
	}
}

func TestAnAlignedTreeIsANoOpWithoutTheNetwork(t *testing.T) {
	url := gitRegistry(t, alphaFiles)
	dir, _, _ := gitProject(t, url, "skills:\n  - source: default\n    include: [skills/alpha]\n")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	// The remote disappears: an aligned tree must not go looking for it.
	os.RemoveAll(repoDir(url))
	code, out, errOut := run(t, "-C", dir, "sync")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "up to date") {
		t.Fatalf("second sync was not a no-op:\n%s", out)
	}
}

func TestAMissingResourceTheContentCacheCoversStaysOffline(t *testing.T) {
	url := gitRegistry(t, alphaFiles)
	dir, _, _ := gitProject(t, url, "skills:\n  - source: default\n    include: [skills/alpha]\n")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	os.RemoveAll(filepath.Join(dir, DefaultSkillsDir, "alpha"))
	os.RemoveAll(repoDir(url))

	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DefaultSkillsDir, "alpha", "SKILL.md"); got != alphaSkill {
		t.Fatalf("not restored from the content cache: %q", got)
	}

	// A drifted resource is the same story: the cache covers it, so the remote
	// is not needed to overwrite it.
	if err := os.WriteFile(filepath.Join(dir, DefaultSkillsDir, "alpha", "SKILL.md"),
		[]byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DefaultSkillsDir, "alpha", "SKILL.md"); got != alphaSkill {
		t.Fatalf("drift not repaired from the content cache: %q", got)
	}
}

func TestNoCacheMakesTheContentCacheInvisible(t *testing.T) {
	url := gitRegistry(t, alphaFiles)
	dir, _, _ := gitProject(t, url, "skills:\n  - source: default\n    include: [skills/alpha]\n")
	run(t, "-C", dir, "sync")
	os.RemoveAll(filepath.Join(dir, DefaultSkillsDir, "alpha"))
	os.RemoveAll(repoDir(url))

	if code, _, _ := run(t, "-C", dir, "--no-cache", "sync"); code != ExitNetwork {
		t.Fatal("--no-cache read the content cache")
	}
}

func TestACorruptContentCacheEntryIsDiscarded(t *testing.T) {
	url := gitRegistry(t, alphaFiles)
	dir, cacheRoot, _ := gitProject(t, url, "skills:\n  - source: default\n    include: [skills/alpha]\n")
	run(t, "-C", dir, "sync")

	// Corrupting the cache must cost a clone, never a wrong tree under .claude/.
	corrupted := 0
	filepath.WalkDir(filepath.Join(cacheRoot, "souk", "content"), func(p string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() && filepath.Base(p) == SkillManifest {
			os.WriteFile(p, []byte("---\nname: alpha\n---\ntampered\n"), 0o644)
			corrupted++
		}
		return nil
	})
	if corrupted == 0 {
		t.Fatal("no content cache entry was written")
	}
	os.RemoveAll(filepath.Join(dir, DefaultSkillsDir, "alpha"))

	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DefaultSkillsDir, "alpha", "SKILL.md"); got != alphaSkill {
		t.Fatalf("the corrupt entry was used: %q", got)
	}
}

func TestARestoreThatNeedsTheNetworkWithoutOneIsExitThreeNamingIt(t *testing.T) {
	url := gitRegistry(t, map[string]string{
		"skills/alpha/SKILL.md": alphaSkill,
		"skills/beta/SKILL.md":  "---\nname: beta\n---\nbody\n",
	})
	dir, cacheRoot, _ := gitProject(t, url, "skills:\n  - source: default\n    include: [skills/alpha]\n  - source: default\n    include: [skills/beta]\n")
	run(t, "-C", dir, "sync")
	os.RemoveAll(filepath.Join(dir, DefaultSkillsDir))
	os.RemoveAll(cacheRoot)
	os.RemoveAll(repoDir(url))

	code, _, errOut := run(t, "-C", dir, "sync")
	if code != ExitNetwork {
		t.Fatalf("exit = %d, want %d (%q)", code, ExitNetwork, errOut)
	}
	for _, name := range []string{"alpha", "beta"} {
		if !strings.Contains(errOut, name) {
			t.Fatalf("stderr does not name %s: %q", name, errOut)
		}
	}
}

func TestAnEntryWithNoResolvedAndNoNetworkIsExitThree(t *testing.T) {
	dir, _, _ := gitProject(t, "file:///nonexistent/registry.git", "skills:\n  - source: default\n    include: [skills/alpha]\n")
	code, _, errOut := run(t, "-C", dir, "sync")
	if code != ExitNetwork {
		t.Fatalf("exit = %d, want %d (%q)", code, ExitNetwork, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, LockName)); err == nil {
		t.Fatal("a failed resolution wrote a lock")
	}
}

func TestTheDiscoveryHalfHasATTLAndTheContentHalfDoesNot(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", root)
	c := newCache(Globals{})
	src := Source{Git: "github.com/acme/repo"}
	from := t.TempDir()
	if err := os.WriteFile(filepath.Join(from, "f.md"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	c.putContent(src, "3f9a", "skills/alpha", from)
	if _, ok := c.content(src, "3f9a", "skills/alpha"); !ok {
		t.Fatal("the content half did not keep the entry")
	}
	if _, ok := c.content(src, "other", "skills/alpha"); ok {
		t.Fatal("the content half is not keyed by the resolved revision")
	}

	c.putDiscovery(src, "main", from)
	if _, ok := c.discovery(src, "main", time.Hour); !ok {
		t.Fatal("the discovery half did not keep the entry")
	}
	if _, ok := c.discovery(src, "main", -time.Second); ok {
		t.Fatal("the discovery half ignored its TTL")
	}

	// --no-cache makes both halves invisible.
	off := newCache(Globals{NoCache: true})
	if _, ok := off.content(src, "3f9a", "skills/alpha"); ok {
		t.Fatal("--no-cache still saw the content half")
	}
	if _, ok := off.discovery(src, "main", time.Hour); ok {
		t.Fatal("--no-cache still saw the discovery half")
	}
}

func TestAGitFailureKeepsTheWholeSentenceNotItsLastLine(t *testing.T) {
	for _, c := range []struct {
		name string
		msg  string
		want string
	}{
		{
			name: "permission denied, four lines under a clone",
			msg: "Cloning into '/tmp/souk-clone-1'...\n" +
				"git@github.com: Permission denied (publickey).\n" +
				"fatal: Could not read from remote repository.\n" +
				"\n" +
				"Please make sure you have the correct access rights\n" +
				"and the repository exists.",
			want: "fatal: Could not read from remote repository. " +
				"Please make sure you have the correct access rights and the repository exists.",
		},
		{
			name: "a single-line fatal is unchanged",
			msg:  "fatal: repository 'https://example.test/nope' not found",
			want: "fatal: repository 'https://example.test/nope' not found",
		},
		{
			name: "progress counters never reach the diagnostic",
			msg: "Cloning into 'x'...\n" +
				"remote: Counting objects: 100% (5/5), done.\n" +
				"remote: Compressing objects: 100% (3/3), done.\n" +
				"error: could not lock config file .git/config: Permission denied",
			want: "error: could not lock config file .git/config: Permission denied",
		},
		{
			name: "no fatal or error line falls back to the last line",
			msg:  "Cloning into 'x'...\nwarning: something odd",
			want: "warning: something odd",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := gitFailure(c.msg); got != c.want {
				t.Errorf("gitFailure:\n got %q\nwant %q", got, c.want)
			}
		})
	}
}

// A registry alias may declare a channel, and every entry that names the alias
// reads it: the develop-only skill is discoverable, `sync` takes it, and the
// lock records the channel as the ref, not HEAD.
func TestARegistryChannelIsWhatEveryEntryNamingItReads(t *testing.T) {
	url := gitRegistry(t, alphaFiles)
	runGit(t, repoDir(url), "checkout", "--quiet", "-b", "develop")
	commit(t, repoDir(url), map[string]string{"skills/edge/SKILL.md": "---\nname: edge\n---\nedge\n"})
	head := runGit(t, repoDir(url), "rev-parse", "develop")
	runGit(t, repoDir(url), "checkout", "--quiet", "main")

	cacheRoot, tmp := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheRoot)
	t.Setenv("TMPDIR", tmp)
	dir := project(t, "version: 1\nregistries:\n  default:\n    source: "+url+
		"\n    ref: develop\nskills:\n  - source: default\n    include: [skills/edge]\n")

	// Discovery reads the channel too: `ls -a` is the registry as the channel
	// has it, not as main does.
	code, out, errOut := run(t, "-C", dir, "skills", "ls", "-a")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "edge") {
		t.Fatalf("`skills ls -a` does not see the channel:\n%s", out)
	}

	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DefaultSkillsDir, "edge", "SKILL.md"); !strings.Contains(got, "edge") {
		t.Fatalf("skill = %q", got)
	}
	lock := readFile(t, dir, LockName)
	if !strings.Contains(lock, "ref: develop") || !strings.Contains(lock, "resolved: "+head) {
		t.Fatalf("the lock does not record the channel:\n%s", lock)
	}
}

// An entry that pins its own ref wins over the channel: the channel is the
// default for the alias, never an override of what an entry asked for.
func TestAnEntryRefWinsOverTheRegistryChannel(t *testing.T) {
	url := gitRegistry(t, alphaFiles)
	runGit(t, repoDir(url), "branch", "develop")
	main := runGit(t, repoDir(url), "rev-parse", "main")
	commit(t, repoDir(url), map[string]string{"skills/alpha/SKILL.md": "---\nname: alpha\n---\nmain moved\n"})

	cacheRoot, tmp := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cacheRoot)
	t.Setenv("TMPDIR", tmp)
	dir := project(t, "version: 1\nregistries:\n  default:\n    source: "+url+
		"\n    ref: develop\nskills:\n  - source: default\n    ref: "+main+"\n    include: [skills/alpha]\n")

	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DefaultSkillsDir, "alpha", "SKILL.md"); got != alphaSkill {
		t.Fatalf("the channel overrode the entry's own ref: %q", got)
	}
	if lock := readFile(t, dir, LockName); strings.Contains(lock, "ref: develop") {
		t.Fatalf("the lock records the channel, not the entry's ref:\n%s", lock)
	}
}
