package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// syncedBundleProject is a project with one installed bundle, coherent with its
// lock: the starting point every drift test moves away from.
func syncedBundleProject(t *testing.T) string {
	t.Helper()
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", oneBundle("projects"))
	syncOK(t, dir)
	return dir
}

func checkFails(t *testing.T, dir string) string {
	t.Helper()
	code, out, errOut := run(t, "-C", dir, "sync", "--check")
	if code != ExitOutOfSync {
		t.Fatalf("exit = %d, want %d (%q / %q)", code, ExitOutOfSync, out, errOut)
	}
	return out + errOut
}

// Editing a managed file is drift, and the check names the file rather than
// only the bundle it belongs to: the fix is a file, not a resource.
func TestEditingAManagedBundleFileIsDriftNamingTheFile(t *testing.T) {
	for _, f := range [][]string{
		{"includes", "Taskfile.projects.yaml"},
		{"scripts", "projects", "check.sh"},
	} {
		t.Run(filepath.Join(f...), func(t *testing.T) {
			dir := syncedBundleProject(t)
			p := filepath.Join(append([]string{dir, BundlesDir}, f...)...)
			if err := os.WriteFile(p, []byte("mine\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			out := checkFails(t, dir)
			if !strings.Contains(out, "projects") {
				t.Fatalf("the bundle is not named:\n%s", out)
			}
			if want := filepath.ToSlash(filepath.Join(append([]string{BundlesDir}, f...)...)); !strings.Contains(out, want) {
				t.Fatalf("the diverging file %s is not named:\n%s", want, out)
			}
		})
	}
}

// The aggregator is souk's own file: an edit to it is drift, and a plain sync
// puts it back.
func TestEditingTheAggregatorIsDriftASyncRepairs(t *testing.T) {
	dir := syncedBundleProject(t)
	p := filepath.Join(dir, BundlesDir, AggregatorName)
	if err := os.WriteFile(p, []byte("version: '3'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := checkFails(t, dir)
	if !strings.Contains(out, filepath.ToSlash(filepath.Join(BundlesDir, AggregatorName))) {
		t.Fatalf("the aggregator is not named:\n%s", out)
	}
	if got := readFile(t, p); got != "version: '3'\n" {
		t.Fatalf("--check wrote: %q", got)
	}
	syncOK(t, dir)
	if got := readFile(t, p); got != oneBundleAggregator {
		t.Fatalf("aggregator =\n%s", got)
	}
}

// An aggregator that no longer says what the descriptor says is drift, even
// when the lock is exactly where it should be: `excludes` never reaches the
// lock, and the aggregator is generated from the descriptor.
func TestAnAggregatorOutOfStepWithTheDescriptorIsDrift(t *testing.T) {
	dir := syncedBundleProject(t)
	lockBefore := readFile(t, dir, LockName)
	rewriteDescriptor(t, dir, localDefault+"bundles:\n  - name: projects\n    source: default\n    excludes: [projects:check]\n")
	out := checkFails(t, dir)
	if !strings.Contains(out, filepath.ToSlash(filepath.Join(BundlesDir, AggregatorName))) {
		t.Fatalf("the aggregator is not named:\n%s", out)
	}
	if got := readFile(t, dir, LockName); got != lockBefore {
		t.Fatal("--check rewrote the lock")
	}
	syncOK(t, dir)
	if got := readFile(t, dir, BundlesDir, AggregatorName); !strings.Contains(got, "projects:check") {
		t.Fatalf("the sync did not repair the aggregator:\n%s", got)
	}
}

// A block someone deleted is drift the check reports and a plain sync repairs.
func TestAMissingBlockIsDriftASyncRepairs(t *testing.T) {
	dir := syncedBundleProject(t)
	writeTaskfile(t, dir, "version: '3'\n")
	out := checkFails(t, dir)
	if !strings.Contains(out, ProjectTaskfile) {
		t.Fatalf("the taskfile is not named:\n%s", out)
	}
	if got := readFile(t, dir, ProjectTaskfile); got != "version: '3'\n" {
		t.Fatalf("--check wrote: %q", got)
	}
	syncOK(t, dir)
	if got := readFile(t, dir, ProjectTaskfile); got != createdTaskfile {
		t.Fatalf("Taskfile.yaml =\n%s", got)
	}
}

// An edited resource is never drift, however the managed zone is judged: the
// digest does not see the seed zone.
func TestAnEditedResourceIsSilentEvenBesideManagedDrift(t *testing.T) {
	dir := syncedBundleProject(t)
	res := filepath.Join(dir, DefaultResourcesDir, "projects", "config.json")
	if err := os.WriteFile(res, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := run(t, "-C", dir, "sync", "--check"); code != ExitOK {
		t.Fatalf("exit = %d (%q / %q)", code, out, errOut)
	}
	// And the file is named nowhere, drift or not.
	if err := os.WriteFile(filepath.Join(dir, BundlesDir, AggregatorName), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := checkFails(t, dir); strings.Contains(out, DefaultResourcesDir+"/") {
		t.Fatalf("the check names something under %s:\n%s", DefaultResourcesDir, out)
	}
}

// --restore rebuilds everything souk owns - the two managed trees, the
// aggregator and the block - and leaves the seed zone exactly as the project
// left it.
func TestRestoreRebuildsTheManagedZoneAndLeavesTheResourcesAlone(t *testing.T) {
	dir := syncedBundleProject(t)
	res := filepath.Join(dir, DefaultResourcesDir, "projects", "config.json")
	if err := os.WriteFile(res, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, BundlesDir)); err != nil {
		t.Fatal(err)
	}
	writeTaskfile(t, dir, "version: '3'\n")

	if code, out, errOut := run(t, "-C", dir, "sync", "--restore"); code != ExitOK {
		t.Fatalf("exit = %d (%q / %q)", code, out, errOut)
	}
	if got := readFile(t, dir, BundlesDir, "includes", "Taskfile.projects.yaml"); got != bundleTaskfile {
		t.Fatalf("taskfile = %q", got)
	}
	if got := readFile(t, dir, BundlesDir, "scripts", "projects", "check.sh"); got != bundleScript {
		t.Fatalf("script = %q", got)
	}
	if got := readFile(t, dir, BundlesDir, AggregatorName); got != oneBundleAggregator {
		t.Fatalf("aggregator =\n%s", got)
	}
	if got := readFile(t, dir, ProjectTaskfile); got != createdTaskfile {
		t.Fatalf("Taskfile.yaml =\n%s", got)
	}
	if got := readFile(t, res); got != "mine\n" {
		t.Fatalf("--restore rewrote a seeded resource: %q", got)
	}
}

// A second sync writes no file with identical content: the generated files
// included, which are the ones regenerated whole every time.
func TestASecondSyncRewritesNoGeneratedFile(t *testing.T) {
	dir := syncedBundleProject(t)
	stamps := map[string]os.FileInfo{}
	for _, p := range []string{
		filepath.Join(dir, BundlesDir, AggregatorName),
		filepath.Join(dir, ProjectTaskfile),
		filepath.Join(dir, DefaultResourcesDir, "projects", "config.json"),
	} {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		stamps[p] = st
	}
	code, out, errOut := run(t, "-C", dir, "sync")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "up to date") {
		t.Fatalf("output = %q", out)
	}
	for p, before := range stamps {
		after, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if !after.ModTime().Equal(before.ModTime()) {
			t.Fatalf("%s was rewritten with identical content", p)
		}
	}
}

// A resource renamed upstream arrives beside the old one, which stays: the
// documented consequence of tracking nothing the project owns.
func TestARenamedResourceArrivesBesideTheOldOne(t *testing.T) {
	dir := syncedBundleProject(t)
	reg := filepath.Join(dir, "local-registry", "bundles", "projects", "resources")
	if err := os.Rename(filepath.Join(reg, "config.json"), filepath.Join(reg, "settings.json")); err != nil {
		t.Fatal(err)
	}
	syncOK(t, dir)
	if got := readFile(t, dir, DefaultResourcesDir, "projects", "settings.json"); got != "{}\n" {
		t.Fatalf("the renamed resource = %q", got)
	}
	if got := readFile(t, dir, DefaultResourcesDir, "projects", "config.json"); got != "{}\n" {
		t.Fatalf("the old name = %q: souk never deletes what the project owns", got)
	}
}

// `update` moves a bundle's pinned revision the way it moves a skill's, and
// says what the revision changed from and to.
func TestUpdateReResolvesABundlesRef(t *testing.T) {
	notty(t)
	files := map[string]string{
		"bundles/projects/Taskfile.yaml":         bundleTaskfile,
		"bundles/projects/scripts/check.sh":      bundleScript,
		"bundles/projects/resources/config.json": "{}\n",
	}
	url := gitRegistry(t, files)
	dir, _, _ := gitProject(t, url, "bundles:\n  - name: projects\n    source: default\n")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	first := readFile(t, dir, LockName)

	files["bundles/projects/scripts/check.sh"] = "#!/bin/sh\necho moved\n"
	moved := commit(t, repoDir(url), files)
	if strings.Contains(first, moved) {
		t.Fatal("the lock already pins the new commit")
	}
	code, out, errOut := run(t, "-C", dir, "update")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, moved[:7]) {
		t.Fatalf("the revision change is not reported:\n%s", out)
	}
	if !strings.Contains(out, "projects") {
		t.Fatalf("the bundle is not named as moved:\n%s", out)
	}
	if lock := readFile(t, dir, LockName); !strings.Contains(lock, moved) {
		t.Fatalf("the lock was not moved to %s:\n%s", moved, lock)
	}
	if got := readFile(t, dir, BundlesDir, "scripts", "projects", "check.sh"); got != "#!/bin/sh\necho moved\n" {
		t.Fatalf("the managed zone did not move: %q", got)
	}
}

// The per-type form selects the same source by a bundle's name.
func TestBundlesUpdateSelectsTheBundlesSource(t *testing.T) {
	notty(t)
	files := map[string]string{"bundles/projects/Taskfile.yaml": bundleTaskfile}
	url := gitRegistry(t, files)
	dir, _, _ := gitProject(t, url, "bundles:\n  - name: projects\n    source: default\n")
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	files["bundles/projects/Taskfile.yaml"] = bundleTaskfile + "# moved\n"
	moved := commit(t, repoDir(url), files)
	code, out, errOut := run(t, "-C", dir, "bundles", "update", "projects")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, moved[:7]) {
		t.Fatalf("the revision change is not reported:\n%s", out)
	}
	if got := readFile(t, dir, BundlesDir, "includes", "Taskfile.projects.yaml"); !strings.Contains(got, "# moved") {
		t.Fatalf("the managed zone did not move: %q", got)
	}
}
