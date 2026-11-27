package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// syncedBundleDoctorProject is a project with one installed bundle, coherent
// with its lock: the state every bundle check is normally run against.
func syncedBundleDoctorProject(t *testing.T) string {
	t.Helper()
	fakeHome(t)
	dir := bundleProject(t)
	syncOK(t, dir)
	return dir
}

// doctorCodes are the diagnostic codes a `--json` run carries, which is where
// the exit-code contract and the machine-readable output meet.
func doctorCodes(t *testing.T, dir string) (int, []string, string) {
	t.Helper()
	code, out, errOut := run(t, "-C", dir, "--json", "doctor")
	var payload struct {
		Diagnostics []struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("json: %v\n%s%s", err, out, errOut)
	}
	var codes []string
	var messages string
	for _, d := range payload.Diagnostics {
		codes = append(codes, d.Code)
		messages += d.Message + "\n"
	}
	return code, codes, messages
}

// A synced bundle project is healthy: none of the six checks has anything to say.
func TestDoctorIsSilentOnAHealthyBundleProject(t *testing.T) {
	dir := syncedBundleDoctorProject(t)
	code, out := doctor(t, dir)
	if code != ExitOK {
		t.Fatalf("exit = %d, want 0:\n%s", code, out)
	}
	if !strings.Contains(out, "0 errors, 0 warnings") {
		t.Fatalf("a healthy bundle project reported something:\n%s", out)
	}
}

// Check 1: a declared bundle whose registry directory lost its taskfile is not
// a bundle any more, and that is an error.
func TestDoctorErrorsOnABundleWithoutATaskfileInTheRegistry(t *testing.T) {
	dir := syncedBundleDoctorProject(t)
	if err := os.Remove(filepath.Join(dir, "local-registry", "bundles", "projects", BundleTaskfile)); err != nil {
		t.Fatal(err)
	}
	code, out := doctor(t, dir)
	if code != ExitOutOfSync {
		t.Fatalf("exit = %d, want %d:\n%s", code, ExitOutOfSync, out)
	}
	for _, want := range []string{"projects", BundleTaskfile} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
}

// Check 2: a symlink anywhere in a bundle is an error, as everywhere else.
func TestDoctorErrorsOnASymlinkInABundle(t *testing.T) {
	for _, at := range []string{"link.md", "scripts/link.sh", "resources/link.json"} {
		t.Run(at, func(t *testing.T) {
			dir := syncedBundleDoctorProject(t)
			p := filepath.Join(dir, "local-registry", "bundles", "projects", filepath.FromSlash(at))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("/etc/passwd", p); err != nil {
				t.Fatal(err)
			}
			code, codes, messages := doctorCodes(t, dir)
			if code != ExitOutOfSync || !slices.Contains(codes, "unsafe-path") {
				t.Fatalf("exit = %d, codes = %v:\n%s", code, codes, messages)
			}
		})
	}
}

// Check 3: the managed zone is compared with the lock, and a divergence names
// the file rather than only the bundle.
func TestDoctorNamesTheDivergingManagedFile(t *testing.T) {
	for _, f := range [][]string{
		{"includes", "Taskfile.projects.yaml"},
		{"scripts", "projects", "check.sh"},
	} {
		t.Run(filepath.Join(f...), func(t *testing.T) {
			dir := syncedBundleDoctorProject(t)
			p := filepath.Join(append([]string{dir, BundlesDir}, f...)...)
			if err := os.WriteFile(p, []byte("mine\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			code, out := doctor(t, dir)
			if code != ExitOK {
				t.Fatalf("drift in the managed zone is a warning, exit = %d:\n%s", code, out)
			}
			want := filepath.ToSlash(filepath.Join(append([]string{BundlesDir}, f...)...))
			if !strings.Contains(out, want) || !strings.Contains(out, "souk sync --restore") {
				t.Fatalf("output does not name %s and the fix:\n%s", want, out)
			}
		})
	}
}

// A managed file that is gone entirely is a missing bundle, named by the file
// that stands for it.
func TestDoctorErrorsOnAMissingBundle(t *testing.T) {
	dir := syncedBundleDoctorProject(t)
	if err := os.RemoveAll(filepath.Join(dir, BundlesDir, "includes")); err != nil {
		t.Fatal(err)
	}
	code, out := doctor(t, dir)
	if code != ExitOutOfSync {
		t.Fatalf("exit = %d, want %d:\n%s", code, ExitOutOfSync, out)
	}
	if !strings.Contains(out, "Taskfile.projects.yaml") || !strings.Contains(out, "souk sync") {
		t.Fatalf("output does not name the file and the fix:\n%s", out)
	}
}

// Check 4: the marked block is a warning when it is not there, carrying the fix.
func TestDoctorWarnsOnAMissingMarkedBlock(t *testing.T) {
	dir := syncedBundleDoctorProject(t)
	writeTaskfile(t, dir, "version: '3'\n")
	code, out := doctor(t, dir)
	if code != ExitOK {
		t.Fatalf("a missing block is a warning, exit = %d:\n%s", code, out)
	}
	if !strings.Contains(out, ProjectTaskfile) || !strings.Contains(out, "souk sync") {
		t.Fatalf("output does not name the file and the fix:\n%s", out)
	}
}

// A block that no longer points at the aggregator is the same warning: souk
// rewrites it, and until it does the project's tasks are not what it thinks.
func TestDoctorWarnsOnABlockNotPointingAtTheAggregator(t *testing.T) {
	dir := syncedBundleDoctorProject(t)
	body := readFile(t, dir, ProjectTaskfile)
	writeTaskfile(t, dir, strings.Replace(body, "./.souk/bundles/Taskfile.yaml", "./elsewhere.yaml", 1))
	code, codes, messages := doctorCodes(t, dir)
	if code != ExitOK || !slices.Contains(codes, "taskfile-block") {
		t.Fatalf("exit = %d, codes = %v:\n%s", code, codes, messages)
	}
}

// twoBundles is a registry publishing two bundles that define the same task.
func twoBundles() map[string]string {
	files := oneBundle("projects")
	for p, body := range oneBundle("release") {
		files[p] = body
	}
	return files
}

// Check 5: two installed bundles defining one task name is an error that names
// both bundles and the task - Task refuses to run anything at all in that case,
// with a message that names the include instead.
func TestDoctorErrorsOnATaskNameTwoBundlesDefine(t *testing.T) {
	fakeHome(t)
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n  - name: release\n    source: default\n", twoBundles())
	syncOK(t, dir)
	code, out := doctor(t, dir)
	if code != ExitOutOfSync {
		t.Fatalf("exit = %d, want %d:\n%s", code, ExitOutOfSync, out)
	}
	for _, want := range []string{"projects", "release", "check"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
}

// Check 5, second half: a name the aggregator excludes is not defined any more,
// so it cannot collide.
func TestDoctorDoesNotCountAnExcludedTaskAsACollision(t *testing.T) {
	fakeHome(t)
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n  - name: release\n    source: default\n    excludes: [check]\n", twoBundles())
	syncOK(t, dir)
	code, out := doctor(t, dir)
	if code != ExitOK {
		t.Fatalf("an excluded name is no collision, exit = %d:\n%s", code, out)
	}
	if strings.Contains(out, "both define") {
		t.Fatalf("output reports a collision:\n%s", out)
	}
}

// Check 6: the seed zone belongs to the project. Editing a seeded resource
// leaves doctor clean, and no diagnostic ever names a file under it.
func TestDoctorNeverInspectsTheSeededZone(t *testing.T) {
	dir := syncedBundleDoctorProject(t)
	writeAt(t, dir, DefaultResourcesDir+"/projects/config.json", "{\"mine\": true}\n")
	writeAt(t, dir, DefaultResourcesDir+"/projects/extra.json", "{}\n")
	if err := os.Remove(filepath.Join(dir, DefaultResourcesDir, "projects", "deep", "note.txt")); err != nil {
		t.Fatal(err)
	}
	code, out := doctor(t, dir)
	if code != ExitOK {
		t.Fatalf("the seed zone is not checked, exit = %d:\n%s", code, out)
	}
	if strings.Contains(out, DefaultResourcesDir) {
		t.Fatalf("a diagnostic names a file under %s:\n%s", DefaultResourcesDir, out)
	}
}

// A symlink the project put under `<resources_dir>/` is the project's business:
// doctor does not look there at all.
func TestDoctorIgnoresASymlinkUnderTheResourcesDir(t *testing.T) {
	dir := syncedBundleDoctorProject(t)
	p := filepath.Join(dir, DefaultResourcesDir, "projects", "link.json")
	if err := os.Symlink("/etc/passwd", p); err != nil {
		t.Fatal(err)
	}
	code, out := doctor(t, dir)
	if code != ExitOK || strings.Contains(out, "link.json") {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
}

// --fix gains nothing destructive from bundles: it never rewrites or deletes a
// seeded resource.
func TestDoctorFixLeavesSeededResourcesAlone(t *testing.T) {
	dir := syncedBundleDoctorProject(t)
	gitInit(t, dir)
	writeAt(t, dir, DefaultResourcesDir+"/projects/config.json", "mine\n")
	if code, out := doctor(t, dir, "--fix"); code != ExitOK {
		t.Fatalf("exit = %d:\n%s", code, out)
	}
	if got := readFile(t, dir, DefaultResourcesDir, "projects", "config.json"); got != "mine\n" {
		t.Fatalf("--fix rewrote a seeded resource: %q", got)
	}
}

// The bundle checks speak `--json` like every other one, and carry the codes a
// caller can act on.
func TestDoctorBundleChecksHonourJSON(t *testing.T) {
	fakeHome(t)
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n  - name: release\n    source: default\n", twoBundles())
	syncOK(t, dir)
	writeTaskfile(t, dir, "version: '3'\n")
	code, codes, messages := doctorCodes(t, dir)
	if code != ExitOutOfSync {
		t.Fatalf("exit = %d, want %d:\n%s", code, ExitOutOfSync, messages)
	}
	for _, want := range []string{"task-collision", "taskfile-block"} {
		if !slices.Contains(codes, want) {
			t.Fatalf("codes %v miss %q:\n%s", codes, want, messages)
		}
	}
}

// The collision check is doctor's, not sync's: a sync that installs two
// colliding bundles succeeds, and the cost of reading every `tasks:` key is
// paid only where the diagnostic is owed.
func TestSyncDoesNotReportATaskCollision(t *testing.T) {
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n  - name: release\n    source: default\n", twoBundles())
	code, out, errOut := run(t, "-C", dir, "sync")
	if code != ExitOK {
		t.Fatalf("exit = %d:\n%s%s", code, out, errOut)
	}
	if strings.Contains(out+errOut, "both define") {
		t.Fatalf("sync reported a collision:\n%s%s", out, errOut)
	}
}
