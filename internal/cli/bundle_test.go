package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// A bundle is copied, never rendered: the taskfile carries a `{{ }}` that no
// sync may touch.
const bundleTaskfile = "version: '3'\ntasks:\n  check:\n    cmds:\n      - echo {{ .Release.Name }}\n"

const bundleScript = "#!/bin/sh\necho hi\n"

// oneBundle is the registry tree of a bundle with both zones and a README.
func oneBundle(name string) map[string]string {
	return map[string]string{
		"local-registry/bundles/" + name + "/Taskfile.yaml":           bundleTaskfile,
		"local-registry/bundles/" + name + "/scripts/check.sh":        bundleScript,
		"local-registry/bundles/" + name + "/resources/config.json":   "{}\n",
		"local-registry/bundles/" + name + "/resources/deep/note.txt": "note\n",
		"local-registry/bundles/" + name + "/README.md":               "---\ndescription: the " + name + " bundle\n---\n",
	}
}

func makeExec(t *testing.T, parts ...string) {
	t.Helper()
	if err := os.Chmod(filepath.Join(parts...), 0o755); err != nil {
		t.Fatal(err)
	}
}

func absent(t *testing.T, parts ...string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(parts...)); !os.IsNotExist(err) {
		t.Fatalf("%s exists: %v", filepath.Join(parts...), err)
	}
}

// lockBundles reads the bundle section of the lock on disk.
func lockBundles(t *testing.T, dir string) []LockEntry {
	t.Helper()
	var l struct {
		Bundles []LockEntry `yaml:"bundles"`
	}
	if err := yaml.Unmarshal([]byte(readFile(t, dir, LockName)), &l); err != nil {
		t.Fatal(err)
	}
	return l.Bundles
}

func TestSyncInstallsTheTwoZonesOfABundleVerbatim(t *testing.T) {
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", oneBundle("projects"))
	makeExec(t, dir, "local-registry/bundles/projects/scripts/check.sh")

	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}

	if got := readFile(t, dir, BundlesDir, "includes", "Taskfile.projects.yaml"); got != bundleTaskfile {
		t.Fatalf("taskfile = %q: a bundle is copied, not rendered", got)
	}
	script := filepath.Join(dir, BundlesDir, "scripts", "projects", "check.sh")
	if got := readFile(t, script); got != bundleScript {
		t.Fatalf("script = %q", got)
	}
	st, err := os.Stat(script)
	if err != nil || st.Mode()&0o100 == 0 {
		t.Fatalf("script mode = %v (%v): the execute bit is not preserved", st.Mode(), err)
	}
	if got := readFile(t, dir, DefaultResourcesDir, "projects", "config.json"); got != "{}\n" {
		t.Fatalf("resource = %q", got)
	}
	if got := readFile(t, dir, DefaultResourcesDir, "projects", "deep", "note.txt"); got != "note\n" {
		t.Fatalf("nested resource = %q", got)
	}
	// The README is the description: it is installed nowhere.
	absent(t, dir, DefaultResourcesDir, "projects", "README.md")
	absent(t, dir, BundlesDir, "includes", "README.md")
	absent(t, dir, BundlesDir, "scripts", "projects", "README.md")
	// The seed zone is the project's: it never appears under .souk/.
	absent(t, dir, BundlesDir, "resources")
}

func TestManagedBundleFilesAreRewrittenAndSeededResourcesAreLeftAlone(t *testing.T) {
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", oneBundle("projects"))
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	edit := func(parts ...string) {
		if err := os.WriteFile(filepath.Join(parts...), []byte("mine\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	edit(dir, BundlesDir, "includes", "Taskfile.projects.yaml")
	edit(dir, BundlesDir, "scripts", "projects", "check.sh")
	edit(dir, DefaultResourcesDir, "projects", "config.json")

	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, BundlesDir, "includes", "Taskfile.projects.yaml"); got != bundleTaskfile {
		t.Fatalf("taskfile = %q: a managed file is rewritten without a prompt", got)
	}
	if got := readFile(t, dir, BundlesDir, "scripts", "projects", "check.sh"); got != bundleScript {
		t.Fatalf("script = %q: a managed file is rewritten without a prompt", got)
	}
	if got := readFile(t, dir, DefaultResourcesDir, "projects", "config.json"); got != "mine\n" {
		t.Fatalf("resource = %q: a seeded file that exists is the project's", got)
	}
}

// A script the bundle no longer publishes goes; a file the project added under
// the seed zone stays, because souk never owns it.
func TestASyncCleansTheManagedZoneAndNotTheSeedZone(t *testing.T) {
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", oneBundle("projects"))
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if err := os.Remove(filepath.Join(dir, "local-registry/bundles/projects/scripts/check.sh")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, DefaultResourcesDir, "projects", "mine.json"), []byte("[]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	absent(t, dir, BundlesDir, "scripts", "projects", "check.sh")
	if got := readFile(t, dir, DefaultResourcesDir, "projects", "mine.json"); got != "[]\n" {
		t.Fatalf("the project's own file under the seed zone = %q", got)
	}
}

func TestABundleWithNeitherScriptsNorResourcesInstallsCleanly(t *testing.T) {
	dir := localProject(t, localDefault+"bundles:\n  - name: release\n    source: default\n", map[string]string{
		"local-registry/bundles/release/Taskfile.yaml": bundleTaskfile,
	})
	code, out, errOut := run(t, "-C", dir, "sync")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if strings.Contains(out+errOut, "warning") {
		t.Fatalf("a bundle with one zone is not a warning:\n%s%s", out, errOut)
	}
	if got := readFile(t, dir, BundlesDir, "includes", "Taskfile.release.yaml"); got != bundleTaskfile {
		t.Fatalf("taskfile = %q", got)
	}
	absent(t, dir, BundlesDir, "scripts", "release")
	absent(t, dir, DefaultResourcesDir, "release")
}

func TestABundleWithoutATaskfileIsRefused(t *testing.T) {
	dir := localProject(t, localDefault+"bundles:\n  - name: release\n    source: default\n", map[string]string{
		"local-registry/bundles/release/scripts/check.sh": bundleScript,
	})
	code, _, errOut := run(t, "-C", dir, "sync")
	if code != ExitConfig {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(errOut, "Taskfile.yaml") {
		t.Fatalf("error does not name the missing file: %q", errOut)
	}
	absent(t, dir, BundlesDir)
}

func TestTheBundleLockEntryDigestsTheManagedZoneOnly(t *testing.T) {
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", oneBundle("projects"))
	makeExec(t, dir, "local-registry/bundles/projects/scripts/check.sh")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	got := lockBundles(t, dir)
	if len(got) != 1 {
		t.Fatalf("lock bundles = %v", got)
	}
	want := tree{
		{path: "includes/Taskfile.projects.yaml", data: []byte(bundleTaskfile)},
		{path: "scripts/projects/check.sh", exec: true, data: []byte(bundleScript)},
	}.digest()
	if got[0].Name != "projects" || got[0].Source != "./local-registry" || got[0].Path != "bundles/projects" {
		t.Fatalf("lock entry = %+v", got[0])
	}
	if got[0].Digest != want {
		t.Fatalf("digest = %q, want the managed zone's %q", got[0].Digest, want)
	}

	// A resource added upstream lands, and leaves the digest where it was: the
	// lock records nothing under the resources directory.
	if err := os.WriteFile(filepath.Join(dir, "local-registry/bundles/projects/resources/extra.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DefaultResourcesDir, "projects", "extra.txt"); got != "x\n" {
		t.Fatalf("resource added upstream = %q", got)
	}
	if after := lockBundles(t, dir)[0].Digest; after != want {
		t.Fatalf("digest moved to %q: the seed zone is not in it", after)
	}
	if strings.Contains(readFile(t, dir, LockName), DefaultResourcesDir+"/") {
		t.Fatalf("the lock names something under %s", DefaultResourcesDir)
	}
}

func TestTwoBundlesNeverCollideOverAZone(t *testing.T) {
	files := oneBundle("projects")
	for p, body := range oneBundle("release") {
		files[p] = body
	}
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n  - name: release\n    source: default\n", files)
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	for _, name := range []string{"projects", "release"} {
		if got := readFile(t, dir, BundlesDir, "scripts", name, "check.sh"); got != bundleScript {
			t.Fatalf("%s script = %q", name, got)
		}
		if got := readFile(t, dir, DefaultResourcesDir, name, "config.json"); got != "{}\n" {
			t.Fatalf("%s resource = %q", name, got)
		}
		if _, err := os.Stat(filepath.Join(dir, BundlesDir, "includes", "Taskfile."+name+".yaml")); err != nil {
			t.Fatalf("%s taskfile: %v", name, err)
		}
	}
	// Each bundle seeds under its own name, so the shared file name is two files.
	if err := os.WriteFile(filepath.Join(dir, DefaultResourcesDir, "projects", "config.json"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, dir, DefaultResourcesDir, "release", "config.json"); got != "{}\n" {
		t.Fatalf("the other bundle's resource = %q", got)
	}
}

func TestASymlinkInABundleIsRefusedBeforeAnythingIsWritten(t *testing.T) {
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", oneBundle("projects"))
	link := filepath.Join(dir, "local-registry/bundles/projects/scripts/passwd")
	if err := os.Symlink("/etc/passwd", link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	code, _, errOut := run(t, "-C", dir, "sync")
	if code != ExitConfig {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(errOut, "symlink") {
		t.Fatalf("error = %q", errOut)
	}
	absent(t, dir, BundlesDir)
	absent(t, dir, DefaultResourcesDir)
}

func TestRemovingABundleRemovesItsManagedZoneAndItsLockEntryOnly(t *testing.T) {
	files := oneBundle("projects")
	files["local-registry/skills/alpha/SKILL.md"] = "---\nname: alpha\ndescription: a\n---\nbody\n"
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\nbundles:\n  - name: projects\n    source: default\n", files)
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if err := os.WriteFile(filepath.Join(dir, DescriptorName), []byte(localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := run(t, "-C", dir, "sync")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "deleted bundle projects") {
		t.Fatalf("output = %q", out)
	}
	absent(t, dir, BundlesDir, "includes", "Taskfile.projects.yaml")
	absent(t, dir, BundlesDir, "scripts", "projects")
	if got := lockBundles(t, dir); len(got) != 0 {
		t.Fatalf("lock still carries %v", got)
	}
	// The seed zone is the project's: removing the bundle never touches it.
	if got := readFile(t, dir, DefaultResourcesDir, "projects", "config.json"); got != "{}\n" {
		t.Fatalf("resource = %q", got)
	}
}

func TestASecondSyncRewritesNoManagedBundleFile(t *testing.T) {
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", oneBundle("projects"))
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	taskfile := filepath.Join(dir, BundlesDir, "includes", "Taskfile.projects.yaml")
	before, err := os.Stat(taskfile)
	if err != nil {
		t.Fatal(err)
	}
	code, out, errOut := run(t, "-C", dir, "sync")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "up to date") {
		t.Fatalf("output = %q", out)
	}
	after, err := os.Stat(taskfile)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("an aligned managed zone was rewritten")
	}
}

// The seed zone is written when a file is missing, whatever the managed zone
// says: a resource deleted on purpose comes back, and that is the documented
// consequence of tracking nothing the project owns.
func TestADeletedSeededResourceComesBack(t *testing.T) {
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", oneBundle("projects"))
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if err := os.Remove(filepath.Join(dir, DefaultResourcesDir, "projects", "config.json")); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DefaultResourcesDir, "projects", "config.json"); got != "{}\n" {
		t.Fatalf("resource = %q", got)
	}
}

func TestABundleSeedsUnderTheConfiguredResourcesDir(t *testing.T) {
	dir := localProject(t, localDefault+"resources_dir: assets\nbundles:\n  - name: projects\n    source: default\n", oneBundle("projects"))
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, "assets", "projects", "config.json"); got != "{}\n" {
		t.Fatalf("resource = %q", got)
	}
	absent(t, dir, DefaultResourcesDir)
}

// An edited resource is not drift, by construction: the digest never saw it.
func TestAnEditedResourceLeavesCheckClean(t *testing.T) {
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", oneBundle("projects"))
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if err := os.WriteFile(filepath.Join(dir, DefaultResourcesDir, "projects", "config.json"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := run(t, "-C", dir, "sync", "--check"); code != ExitOK {
		t.Fatalf("exit = %d (%q / %q)", code, out, errOut)
	}
}

func TestAnAbsolutePathOrATraversalInABundleIsRefused(t *testing.T) {
	res := Resource{Name: "projects", Type: TypeBundle}
	for _, p := range []string{"/etc/passwd", "../outside.txt", "scripts/../../outside.txt"} {
		src := tree{{path: BundleTaskfile, data: []byte(bundleTaskfile)}, {path: p, data: []byte("x")}}
		if _, err := materialiseBundle(src, res); err == nil || codeOf(err) != ExitConfig {
			t.Fatalf("%q was not refused: %v", p, err)
		}
	}
}

// An installed bundle is not a skill: nothing in it is judged against a
// SKILL.md, and a clean project stays clean.
func TestDoctorIsCleanOnAnInstalledBundle(t *testing.T) {
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", oneBundle("projects"))
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	code, out, errOut := run(t, "-C", dir, "doctor")
	if code != ExitOK {
		t.Fatalf("doctor exit = %d:\n%s%s", code, out, errOut)
	}
}

// `as` renames the installed bundle: every path in both zones, the aggregator's
// include key and the three variables follow it, while `name` stays what selects
// the bundle in the registry.
func TestAsSetsTheInstalledNameEverywhere(t *testing.T) {
	desc := localDefault + "bundles:\n  - name: projects\n    source: default\n    as: proj\n"
	dir := localProject(t, desc, oneBundle("projects"))
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, BundlesDir, "includes", "Taskfile.proj.yaml"); got != bundleTaskfile {
		t.Fatalf("taskfile = %q", got)
	}
	if got := readFile(t, dir, BundlesDir, "scripts", "proj", "check.sh"); got != bundleScript {
		t.Fatalf("script = %q", got)
	}
	if got := readFile(t, dir, DefaultResourcesDir, "proj", "config.json"); got != "{}\n" {
		t.Fatalf("resource = %q", got)
	}
	// Nothing is installed under the registry-side name.
	absent(t, dir, BundlesDir, "includes", "Taskfile.projects.yaml")
	absent(t, dir, BundlesDir, "scripts", "projects")
	absent(t, dir, DefaultResourcesDir, "projects")

	agg := readFile(t, dir, BundlesDir, AggregatorName)
	for _, want := range []string{
		"  proj:\n",
		"    taskfile: ./includes/Taskfile.proj.yaml\n",
		`sh: realpath "{{.ROOT_DIR}}/.souk/bundles/scripts/proj"`,
		`sh: realpath "{{.ROOT_DIR}}/resources/proj"`,
	} {
		if !strings.Contains(agg, want) {
			t.Fatalf("aggregator does not carry %q:\n%s", want, agg)
		}
	}
	if strings.Contains(agg, "projects") {
		t.Fatalf("the registry-side name reached the aggregator:\n%s", agg)
	}
}

// The same bundle declared twice under two names installs twice, with no path
// collision in either zone: both zones are namespaced by the installed name.
func TestOneBundleInstalledTwiceUnderTwoNames(t *testing.T) {
	desc := localDefault + "bundles:\n  - name: projects\n    source: default\n    as: one\n  - name: projects\n    source: default\n    as: two\n"
	dir := localProject(t, desc, oneBundle("projects"))
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	for _, name := range []string{"one", "two"} {
		if got := readFile(t, dir, BundlesDir, "includes", "Taskfile."+name+".yaml"); got != bundleTaskfile {
			t.Fatalf("%s taskfile = %q", name, got)
		}
		if got := readFile(t, dir, BundlesDir, "scripts", name, "check.sh"); got != bundleScript {
			t.Fatalf("%s script = %q", name, got)
		}
		if got := readFile(t, dir, DefaultResourcesDir, name, "config.json"); got != "{}\n" {
			t.Fatalf("%s resource = %q", name, got)
		}
	}
	agg := readFile(t, dir, BundlesDir, AggregatorName)
	if strings.Count(agg, "taskfile: ./includes/") != 2 {
		t.Fatalf("aggregator =\n%s", agg)
	}
	if code, out, errOut := run(t, "-C", dir, "sync", "--check"); code != ExitOK {
		t.Fatalf("check exit = %d (%q %q)", code, out, errOut)
	}
}

// A top-level entry a bundle carries that souk does not know is ignored: the
// two zones are the whole model, and there is no third regime to put it under.
func TestAnUnknownTopLevelEntryInABundleIsIgnored(t *testing.T) {
	files := oneBundle("projects")
	files["local-registry/bundles/projects/CHANGELOG.md"] = "# changes\n"
	files["local-registry/bundles/projects/charts/values.yaml"] = "replicas: 1\n"
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", files)
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	for _, p := range [][]string{
		{dir, BundlesDir, "CHANGELOG.md"},
		{dir, BundlesDir, "charts"},
		{dir, DefaultResourcesDir, "projects", "charts"},
	} {
		absent(t, p...)
	}
	if code, out, errOut := run(t, "-C", dir, "sync", "--check"); code != ExitOK {
		t.Fatalf("check exit = %d (%q %q)", code, out, errOut)
	}
}
