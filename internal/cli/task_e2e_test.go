package cli

import (
	"encoding/json"
	"errors"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The conformance tests. Every other test here checks the files souk writes;
// these check that Task reads them the way the design assumes. They are the
// only place the two `flatten: true` levels, the `realpath` variable
// expressions and `excludes:` meet the tool they exist for, which is what
// catches a regression in the generated shape that no golden file would
// notice.
//
// They need a `task` binary. On a machine without one they skip rather than
// fail: the wiring is still unverified there, and saying so is honest, whereas
// failing would only report the absence of a tool.

// requireTask is the `task` binary these tests drive, or a skip. Every test
// calls it before it does any work, so a machine without Task spends nothing
// on a project it will not exercise.
func requireTask(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("task")
	if err != nil {
		t.Skipf("no task binary on PATH: %v", err)
	}
	return bin
}

// runTask runs `task` with the given working directory and returns its exit
// code and its combined output. Task reports a colliding include on stderr and
// its task list on stdout, and both are the subject here.
func runTask(t *testing.T, dir string, args ...string) (int, string) {
	t.Helper()
	cmd := exec.Command(requireTask(t), args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, string(out)
	case errors.As(err, &exit):
		return exit.ExitCode(), string(out)
	}
	t.Fatalf("task %v: %v", args, err)
	return 0, ""
}

// listing is the task names `task -l` offers at the project root, each mapped
// to the taskfile that defines it. The JSON form of the same listing is what
// makes the assertions exact: a name that came out prefixed is a different
// key, not a substring, and the defining file tells the project's definition
// of a name from the bundle's.
func listing(t *testing.T, dir string) map[string]string {
	t.Helper()
	code, out := runTask(t, dir, "-l", "--json")
	if code != 0 {
		t.Fatalf("task -l --json exit = %d:\n%s", code, out)
	}
	var doc struct {
		Tasks []struct {
			Name     string `json:"name"`
			Location struct {
				Taskfile string `json:"taskfile"`
			} `json:"location"`
		} `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("task -l --json: %v in %q", err, out)
	}
	names := map[string]string{}
	for _, task := range doc.Tasks {
		names[task.Name] = task.Location.Taskfile
	}
	return names
}

// e2eBundle is a registry tree for a bundle carrying the taskfile given, with
// both managed zones and the seed zone populated.
func e2eBundle(name, taskfile string) map[string]string {
	return map[string]string{
		"local-registry/bundles/" + name + "/Taskfile.yaml":         taskfile,
		"local-registry/bundles/" + name + "/scripts/run.sh":        "#!/bin/sh\necho hi\n",
		"local-registry/bundles/" + name + "/resources/config.json": "{}\n",
		"local-registry/bundles/" + name + "/README.md":             "---\ndescription: the " + name + " bundle\n---\n",
	}
}

func mergeFiles(a, b map[string]string) map[string]string {
	out := maps.Clone(a)
	maps.Copy(out, b)
	return out
}

// synced writes the project, syncs it and fails on anything but a clean sync:
// what these tests are about starts after souk has finished.
func synced(t *testing.T, descriptor string, files map[string]string) string {
	t.Helper()
	dir := localProject(t, descriptor, files)
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	return dir
}

// resolved is the project root as `realpath` reports it: the three variables
// are resolved paths, and a temporary directory is behind a symlink on more
// than one platform.
func realpathOf(t *testing.T, dir string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

// A bundle writes its task names out in full, because neither `flatten: true`
// gives them a prefix. What reaches the project root is exactly what the
// bundle wrote.
const projectsTaskfile = `version: '3'
tasks:
  projects:check:
    desc: check the projects
    silent: true
    cmds:
      - echo checked
  projects:paths:
    desc: print the contract
    silent: true
    cmds:
      - echo "{{.SCRIPTS_DIR}}"
      - echo "{{.RESOURCES_DIR}}"
      - echo "{{.PROJECT_ROOT}}"
`

func TestTaskListsABundlesTasksUnprefixed(t *testing.T) {
	requireTask(t)
	dir := synced(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", e2eBundle("projects", projectsTaskfile))

	// Two `flatten: true` levels and no namespace from either: the name the
	// bundle wrote is exactly the name Task offers.
	names := listing(t, dir)
	if _, ok := names["projects:check"]; !ok {
		t.Fatalf("task -l does not list the bundle's task unprefixed: %v", slices.Sorted(maps.Keys(names)))
	}
}

func TestTheThreeVariablesResolveToAbsolutePathsInsideTheProject(t *testing.T) {
	requireTask(t)
	dir := synced(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", e2eBundle("projects", projectsTaskfile))

	code, out := runTask(t, dir, "projects:paths")
	if code != 0 {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
	root := realpathOf(t, dir)
	want := []string{
		filepath.Join(root, filepath.FromSlash(BundlesDir), "scripts", "projects"),
		filepath.Join(root, DefaultResourcesDir, "projects"),
		root,
	}
	got := strings.Split(strings.TrimSpace(out), "\n")
	if len(got) != 3 {
		t.Fatalf("got %d lines, want SCRIPTS_DIR, RESOURCES_DIR, PROJECT_ROOT:\n%s", len(got), out)
	}
	for i, w := range want {
		if got[i] != w {
			t.Fatalf("variable %d = %q, want the absolute %q", i, got[i], w)
		}
	}
}

// A bundle may be a taskfile alone: its scripts and resources directories are
// never written, and its tasks still run with the same three absolute paths.
func TestTheThreeVariablesResolveForABundleWithoutScriptsOrResources(t *testing.T) {
	requireTask(t)
	dir := synced(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", map[string]string{
		"local-registry/bundles/projects/Taskfile.yaml": projectsTaskfile,
		"local-registry/bundles/projects/README.md":     "---\ndescription: the projects bundle\n---\n",
	})
	absent(t, dir, BundlesDir, "scripts", "projects")
	absent(t, dir, DefaultResourcesDir, "projects")

	code, out := runTask(t, dir, "projects:paths")
	if code != 0 {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
	root := realpathOf(t, dir)
	want := filepath.Join(root, filepath.FromSlash(BundlesDir), "scripts", "projects") + "\n" +
		filepath.Join(root, DefaultResourcesDir, "projects") + "\n" + root
	if got := strings.TrimSpace(out); got != want {
		t.Fatalf("variables =\n%s\nwant\n%s", got, want)
	}
}

func TestTheThreeVariablesAreTheSameFromASubdirectory(t *testing.T) {
	requireTask(t)
	dir := synced(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", mergeFiles(
		e2eBundle("projects", projectsTaskfile),
		map[string]string{"deep/nested/keep.txt": "x\n"},
	))

	code, fromRoot := runTask(t, dir, "projects:paths")
	if code != 0 {
		t.Fatalf("exit from the root = %d:\n%s", code, fromRoot)
	}
	code, fromSub := runTask(t, filepath.Join(dir, "deep", "nested"), "projects:paths")
	if code != 0 {
		t.Fatalf("exit from a subdirectory = %d:\n%s", code, fromSub)
	}
	// A bundle never assumes where it was invoked from, only where it was
	// installed.
	if fromSub != fromRoot {
		t.Fatalf("from a subdirectory:\n%s\nfrom the root:\n%s", fromSub, fromRoot)
	}
}

// The bundle whose `release:version` the project also defines, and whose
// `release:open` calls that name from inside the bundle.
const releaseTaskfile = `version: '3'
tasks:
  release:version:
    desc: the bundle version
    silent: true
    cmds:
      - echo bundle-version
  release:open:
    desc: open a release
    silent: true
    cmds:
      - task: release:version
`

// The project's own taskfile, defining the colliding name. souk splices its
// block into this file and leaves the rest of it alone.
const projectRelease = `version: '3'

tasks:
  release:version:
    desc: the project version
    silent: true
    cmds:
      - echo project-version
`

func TestACollidingTaskNameBreaksTaskAndExcludesRepairsIt(t *testing.T) {
	requireTask(t)
	files := mergeFiles(e2eBundle("release", releaseTaskfile), map[string]string{ProjectTaskfile: projectRelease})
	dir := synced(t, localDefault+"bundles:\n  - name: release\n    source: default\n", files)

	// Two definitions of one name is an error, not an override, and Task runs
	// nothing at all - not even the listing.
	code, out := runTask(t, dir, "-l")
	if code == 0 {
		t.Fatalf("task -l succeeded with a colliding name:\n%s", out)
	}
	if !strings.Contains(out, "release:version") {
		t.Fatalf("the error does not name the colliding task:\n%s", out)
	}

	// souk's answer is `excludes` on the entry, which it writes into the
	// aggregator and nowhere near the project's file.
	dir2 := synced(t, localDefault+"bundles:\n  - name: release\n    source: default\n    excludes: [release:version]\n", files)
	names := listing(t, dir2)
	// The project's own definition stands alone: the one name is defined by
	// the project's file, and the bundle's copy of it is gone.
	want := filepath.Join(realpathOf(t, dir2), ProjectTaskfile)
	if got := realpathOf(t, names["release:version"]); got != want {
		t.Fatalf("release:version comes from %q, want the project's %q", got, want)
	}
	if _, ok := names["release:open"]; !ok {
		t.Fatalf("the rest of the bundle is gone too: %v", slices.Sorted(maps.Keys(names)))
	}
}

func TestACallToAnExcludedNameFromInsideTheBundleResolvesToTheProjects(t *testing.T) {
	requireTask(t)
	dir := synced(t, localDefault+"bundles:\n  - name: release\n    source: default\n    excludes: [release:version]\n",
		mergeFiles(e2eBundle("release", releaseTaskfile), map[string]string{ProjectTaskfile: projectRelease}))

	code, out := runTask(t, dir, "release:open")
	if code != 0 {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
	// `excludes` works through the nesting: the call from `release:open`
	// reaches the project's definition, not the one the bundle shipped.
	if strings.TrimSpace(out) != "project-version" {
		t.Fatalf("release:open printed %q, want the project's definition", out)
	}
}

const kubernetesTaskfile = `version: '3'
tasks:
  kubernetes:deploy:
    desc: deploy to the cluster
    silent: true
    cmds:
      - echo deployed
`

func TestTwoBundlesBothReachTheProjectRootUnprefixed(t *testing.T) {
	requireTask(t)
	dir := synced(t, localDefault+"bundles:\n  - name: projects\n    source: default\n  - name: kubernetes\n    source: default\n", mergeFiles(
		e2eBundle("projects", projectsTaskfile),
		e2eBundle("kubernetes", kubernetesTaskfile),
	))

	names := listing(t, dir)
	for _, want := range []string{"projects:check", "kubernetes:deploy"} {
		if _, ok := names[want]; !ok {
			t.Fatalf("task -l misses %q: %v", want, slices.Sorted(maps.Keys(names)))
		}
	}
}
