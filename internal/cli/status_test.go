package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func project(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, DescriptorName), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestStatusPrintsOneRowPerResource(t *testing.T) {
	dir := project(t, specExample)
	code, out, errOut := run(t, "-C", dir, "status")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if !strings.Contains(lines[1], "RESOURCE") || !strings.Contains(lines[1], "ORIGIN") {
		t.Fatalf("header = %q", lines[1])
	}
	// 8 statically resolvable resources, plus the border, the header, its rule
	// and the bottom border.
	if len(lines) != 12 {
		t.Fatalf("got %d lines:\n%s", len(lines), out)
	}
	for _, want := range []string{"golang-review", "acme-golang-review", "sourcesense-deploy"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "missing") {
		t.Fatalf("nothing is materialised, so every row should be missing:\n%s", out)
	}
	if strings.Contains(out, "orphan") {
		t.Fatalf("there is no orphan state:\n%s", out)
	}
}

func TestStatusOriginIsRefForGitAndDirForPath(t *testing.T) {
	dir := project(t, "version: 1\nregistries:\n  default: github.com/sourcesense/claude-registry\n  local: ./local-registry\n"+
		"skills:\n  - source: local\n    include: [skills/a]\n"+
		"  - source: default\n    ref: v1.2.0\n    include: [skills/b]\n")
	_, out, _ := run(t, "-C", dir, "status")
	if !strings.Contains(out, "local-registry") || !strings.Contains(out, "v1.2.0") {
		t.Fatalf("origins wrong:\n%s", out)
	}
}

func TestStatusIgnoresOrphans(t *testing.T) {
	dir := project(t, minimal+"skills:\n  - source: default\n    include: [skills/declared]\n")
	if err := os.MkdirAll(filepath.Join(dir, DefaultSkillsDir, "copied-by-hand"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, out, _ := run(t, "-C", dir, "status")
	if strings.Contains(out, "copied-by-hand") {
		t.Fatalf("orphan produced a row:\n%s", out)
	}
}

func TestStatusStateFollowsTheFilesystem(t *testing.T) {
	dir := project(t, minimal+"skills:\n  - source: default\n    include: [skills/alpha]\nrules:\n  - source: default\n    include: [rules/golang]\n")
	if err := os.MkdirAll(filepath.Join(dir, DefaultSkillsDir, "alpha"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, out, _ := run(t, "-C", dir, "status")
	for _, want := range []string{"alpha", "skill", StateOK, "golang", "rule", StateMissing} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
}

func TestStatusJSONCarriesTheSameRows(t *testing.T) {
	dir := project(t, specExample)
	code, out, errOut := run(t, "-C", dir, "--json", "status")
	if code != ExitOK || errOut != "" {
		t.Fatalf("exit = %d, stderr = %q", code, errOut)
	}
	var env struct {
		Command string `json:"command"`
		Data    struct {
			Rows []StatusRow `json:"rows"`
		} `json:"data"`
		ExitCode int `json:"exit_code"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("stdout is not json: %q", out)
	}
	if env.Command != "status" || env.ExitCode != ExitOK {
		t.Fatalf("envelope = %+v", env)
	}
	if len(env.Data.Rows) != 8 {
		t.Fatalf("rows = %d\n%+v", len(env.Data.Rows), env.Data.Rows)
	}
	for _, r := range env.Data.Rows {
		if r.Resource == "" || r.Type == "" || r.Origin == "" || r.State == "" {
			t.Fatalf("incomplete row: %+v", r)
		}
	}
}

func TestStatusOnAnInvalidDescriptorIsExitTwo(t *testing.T) {
	dir := project(t, "version: 1\nskills:\n  - source: default\n    include: [skills/golang-review]\n")
	code, _, errOut := run(t, "-C", dir, "status")
	if code != ExitConfig {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(errOut, "default") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestStatusWithoutADescriptorIsExitTwo(t *testing.T) {
	if code, _, _ := run(t, "-C", t.TempDir(), "status"); code != ExitConfig {
		t.Fatalf("exit = %d", code)
	}
}

func TestStatusReportsDriftedAgainstTheLockDigest(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\nrules:\n  - source: default\n    include: [rules/golang]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md":  "---\nname: alpha\n---\nbody\n",
		"local-registry/rules/golang/golang.md": "use gofmt\n",
	})
	run(t, "-C", dir, "sync")
	if _, out, _ := run(t, "-C", dir, "status"); strings.Contains(out, StateDrifted) {
		t.Fatalf("a freshly synced project is aligned:\n%s", out)
	}
	if err := os.WriteFile(filepath.Join(dir, DefaultSkillsDir, "alpha", "SKILL.md"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, DefaultRulesDir, "golang")); err != nil {
		t.Fatal(err)
	}
	_, out, _ := run(t, "-C", dir, "status")
	for _, want := range []string{"alpha", StateDrifted, "golang", StateMissing} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
}

func TestStatusOriginCarriesTheAbbreviatedResolved(t *testing.T) {
	dir := project(t, "version: 1\nregistries:\n  default: github.com/sourcesense/claude-registry\n"+
		"skills:\n  - source: default\n    ref: v1.2.0\n    include: [skills/alpha]\n")
	lock := "version: 1\ngenerated_by: souk 1.0.0\nsources:\n" +
		"  - url: github.com/sourcesense/claude-registry\n    ref: v1.2.0\n    resolved: 3f9a1c2b8e4d5f60\n"
	if err := os.WriteFile(filepath.Join(dir, LockName), []byte(lock), 0o644); err != nil {
		t.Fatal(err)
	}
	_, out, _ := run(t, "-C", dir, "status")
	if !strings.Contains(out, "v1.2.0@3f9a1c2") {
		t.Fatalf("origin misses the abbreviated resolved:\n%s", out)
	}
}

func TestDeferredEntriesDiagnosticIsSingularForOneGlobEntry(t *testing.T) {
	dir := project(t, minimal+"skills:\n  - source: default\n    include: ['skills/*']\n")
	lock := "version: 1\ngenerated_by: souk 1.0.0\nsources:\n" +
		"  - url: github.com/sourcesense/claude-registry\n    resolved: 3f9a1c2b8e4d5f60\n"
	if err := os.WriteFile(filepath.Join(dir, LockName), []byte(lock), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"status"}, {"skills", "ls"}, {"doctor"}} {
		_, _, errOut := run(t, append([]string{"-C", dir}, args...)...)
		if !strings.Contains(errOut, "1 entry declared with a glob") {
			t.Fatalf("%v: deferred diagnostic is not singular:\n%s", args, errOut)
		}
	}
}

// The origin column is what a user compares against the lock, so a path
// source has to read there exactly as `dir` reads in the lock.
func TestStatusOriginMatchesTheLockDirForAPathRegistry(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\ndescription: does alpha\n---\nbody\n",
	})
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	lock := readFile(t, dir, LockName)
	if !strings.Contains(lock, "dir: ./local-registry") {
		t.Fatalf("lock does not write the dir as expected:\n%s", lock)
	}
	for _, args := range [][]string{{"status"}, {"skills", "ls"}, {"skills", "info", "alpha"}} {
		_, out, _ := run(t, append([]string{"-C", dir}, args...)...)
		if !strings.Contains(out, "./local-registry") {
			t.Fatalf("%v origin does not match the lock's dir:\n%s", args, out)
		}
		if strings.Contains(out, "(alias") {
			t.Fatalf("%v origin carries an alias parenthetical:\n%s", args, out)
		}
	}
}

// A glob entry is what `add --all` writes on a conventional registry, so the
// resources it selects have to appear once the lock records them.
func TestStatusListsAGlobEntryFromTheLock(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: ['skills/*']\n", map[string]string{
		"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\ndescription: does alpha\n---\nbody\n",
		"local-registry/skills/beta/SKILL.md":  "---\nname: beta\ndescription: does beta\n---\nbody\n",
	})
	// Before the first sync the lock knows nothing, so the entry is deferred.
	_, out, errOut := run(t, "-C", dir, "status")
	if !strings.Contains(errOut, "1 entry declared with a glob") {
		t.Fatalf("no deferred diagnostic before the first sync:\n%s", errOut)
	}
	if !strings.Contains(out, "No resources declared") {
		t.Fatalf("stdout = %q", out)
	}
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync exit = %d (%q)", code, errOut)
	}
	for _, args := range [][]string{{"status"}, {"skills", "ls"}} {
		_, out, errOut := run(t, append([]string{"-C", dir}, args...)...)
		for _, want := range []string{"alpha", "beta", "./local-registry", StateOK} {
			if !strings.Contains(out, want) {
				t.Fatalf("%v output misses %q:\n%s", args, want, out)
			}
		}
		if strings.Contains(errOut, "declared with a glob") {
			t.Fatalf("%v still defers an entry the lock covers:\n%s", args, errOut)
		}
	}
}

func TestStatusListsBundlesAsTheirOwnType(t *testing.T) {
	dir := project(t, minimal+"  acme: github.com/acme/registry\n"+
		"bundles:\n  - name: release\n    source: default\n  - name: projects\n    source: acme\n    ref: v1.0.0\n")
	code, out, errOut := run(t, "-C", dir, "status")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	for _, want := range []string{"release", "projects", TypeBundle, "v1.0.0"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
	_, jsonOut, _ := run(t, "-C", dir, "--json", "status")
	var payload struct {
		Data statusData `json:"data"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &payload); err != nil {
		t.Fatal(err)
	}
	var rows []StatusRow
	for _, row := range payload.Data.Rows {
		if row.Type == TypeBundle {
			rows = append(rows, row)
		}
	}
	if len(rows) != 2 || rows[0].Resource != "release" || rows[1].Origin != "v1.0.0" {
		t.Fatalf("bundle rows = %+v", rows)
	}
}

// A bundle and a skill may share a name: they are different types, installed in
// different places, and neither one's state may be read off the other's.
func TestStatusDoesNotConfuseABundleWithASkillOfTheSameName(t *testing.T) {
	dir := project(t, minimal+"skills:\n  - source: default\n    include: [skills/release]\nbundles:\n  - name: release\n    source: default\n")
	if err := os.MkdirAll(filepath.Join(dir, DefaultSkillsDir, "release"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, out, _ := run(t, "-C", dir, "--json", "status")
	var payload struct {
		Data statusData `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatal(err)
	}
	for _, row := range payload.Data.Rows {
		if row.Type == TypeBundle && row.State != StateMissing {
			t.Fatalf("the bundle is not installed, yet its row reads %+v", row)
		}
	}
}

func TestStatusRowsForAnUnmanagedResource(t *testing.T) {
	dir := project(t, minimal+"unmanaged:\n  - skills/my-hack\n  - rules/house-style\n")
	if err := os.MkdirAll(filepath.Join(dir, DefaultSkillsDir, "my-hack"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := run(t, "-C", dir, "status")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	// The one that is there is unmanaged; the one that is not is missing, the
	// same word a declared resource gets, because the question is the same.
	if !strings.Contains(out, "my-hack") || !strings.Contains(out, StateUnmanaged) {
		t.Fatalf("no unmanaged row:\n%s", out)
	}
	if !strings.Contains(out, "house-style") || !strings.Contains(out, StateMissing) {
		t.Fatalf("a declared unmanaged resource that is absent is missing:\n%s", out)
	}
}
