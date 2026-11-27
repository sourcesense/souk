package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBundlesLsListsTheDeclaredBundlesWithSourceAndDescription(t *testing.T) {
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", oneBundle("projects"))
	code, out, errOut := run(t, "-C", dir, "bundles", "ls")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	for _, want := range []string{"NAME", "SOURCE", "DESCRIPTION", "projects", "local-registry", "the projects bundle"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
}

func TestBundlesLsJSONCarriesNameSourceAndDescription(t *testing.T) {
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", oneBundle("projects"))
	code, out, errOut := run(t, "-C", dir, "--json", "bundles", "ls")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	var env struct {
		Data struct {
			Bundles []bundleRow `json:"bundles"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("envelope: %v (%q)", err, out)
	}
	if len(env.Data.Bundles) != 1 {
		t.Fatalf("rows = %#v", env.Data.Bundles)
	}
	row := env.Data.Bundles[0]
	if row.Name != "projects" || row.Description != "the projects bundle" || !strings.Contains(row.Source, "local-registry") {
		t.Fatalf("row = %#v", row)
	}
}

func TestBundlesLsAllListsWhatTheRegistryPublishes(t *testing.T) {
	files := oneBundle("projects")
	for p, body := range oneBundle("release") {
		files[p] = body
	}
	// A directory under `bundles/` with no Taskfile.yaml is not a bundle.
	files["local-registry/bundles/notabundle/README.md"] = "---\ndescription: not one\n---\n"
	dir := localProject(t, localDefault, files)
	code, out, errOut := run(t, "-C", dir, "bundles", "ls", "-a")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	for _, want := range []string{"NAME", "REGISTRY", "DESCRIPTION", "projects", "release", "the release bundle"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "notabundle") {
		t.Fatalf("a directory with no %s is not a bundle:\n%s", BundleTaskfile, out)
	}
}

func TestBundlesLsAllJSONCarriesTheDescriptions(t *testing.T) {
	dir := localProject(t, localDefault, oneBundle("projects"))
	code, out, errOut := run(t, "-C", dir, "--json", "bundles", "ls", "-a")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	var env struct {
		Data struct {
			Available []found `json:"available"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("envelope: %v (%q)", err, out)
	}
	if len(env.Data.Available) != 1 || env.Data.Available[0].Description != "the projects bundle" ||
		env.Data.Available[0].Type != TypeBundle {
		t.Fatalf("available = %#v", env.Data.Available)
	}
}

// A bundle with no README, or one with no description in it, is listed all the
// same: discovery falls back to the empty description and never errors.
func TestBundlesDescriptionFallsBackToEmpty(t *testing.T) {
	files := map[string]string{
		"local-registry/bundles/bare/Taskfile.yaml": bundleTaskfile,
	}
	dir := localProject(t, localDefault+"bundles:\n  - name: bare\n    source: default\n", files)
	for _, args := range [][]string{{"bundles", "ls"}, {"bundles", "ls", "-a"}} {
		code, out, errOut := run(t, append([]string{"-C", dir}, args...)...)
		if code != ExitOK {
			t.Fatalf("%v: exit = %d (%q)", args, code, errOut)
		}
		if !strings.Contains(out, "bare") {
			t.Fatalf("%v: output misses the bundle:\n%s", args, out)
		}
	}
}

func TestBundlesAddWritesTheEntryAndSyncs(t *testing.T) {
	dir := localProject(t, localDefault, oneBundle("projects"))
	code, _, errOut := run(t, "-C", dir, "bundles", "add", "projects", "--source", "default")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DescriptorName); !strings.Contains(got, "bundles:") || !strings.Contains(got, "name: projects") {
		t.Fatalf("descriptor = %q", got)
	}
	readFile(t, dir, BundlesDir, "includes", "Taskfile.projects.yaml")
	readFile(t, dir, DefaultResourcesDir, "projects", "config.json")
}

func TestBundlesAddWithoutSourceIsRefused(t *testing.T) {
	dir := localProject(t, localDefault, oneBundle("projects"))
	code, _, errOut := run(t, "-C", dir, "bundles", "add", "projects")
	if code != ExitConfig || !strings.Contains(errOut, "--source default") {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DescriptorName); got != localDefault {
		t.Fatalf("descriptor changed:\n%s", got)
	}
}

// The descriptor is left exactly as it was found when the implicit sync fails.
func TestBundlesAddRestoresTheDescriptorWhenTheSyncFails(t *testing.T) {
	before := localDefault
	dir := localProject(t, before, map[string]string{
		"local-registry/bundles/broken/Taskfile.yaml":     bundleTaskfile,
		"local-registry/bundles/broken/scripts/README.md": "x\n",
	})
	// A symlink anywhere in a bundle is refused before anything is written.
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "local-registry/bundles/broken/scripts/link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	code, _, _ := run(t, "-C", dir, "bundles", "add", "broken", "--source", "default")
	if code == ExitOK {
		t.Fatalf("the sync should have failed")
	}
	if got := readFile(t, dir, DescriptorName); got != before {
		t.Fatalf("descriptor was not restored:\n%s", got)
	}
}

func TestBundlesRmDropsTheEntryAndTheManagedFilesAndKeepsTheResources(t *testing.T) {
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", oneBundle("projects"))
	if code, _, errOut := run(t, "-C", dir, "sync"); code != ExitOK {
		t.Fatalf("sync: exit = %d (%q)", code, errOut)
	}
	code, out, errOut := run(t, "-C", dir, "bundles", "rm", "projects")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := readFile(t, dir, DescriptorName); strings.Contains(got, "projects") {
		t.Fatalf("descriptor still declares it:\n%s", got)
	}
	absent(t, dir, BundlesDir, "includes", "Taskfile.projects.yaml")
	absent(t, dir, BundlesDir, "scripts", "projects")
	// The seed zone belongs to the project, and the command says so.
	readFile(t, dir, DefaultResourcesDir, "projects", "config.json")
	said := out + errOut
	for _, want := range []string{filepath.ToSlash(filepath.Join(DefaultResourcesDir, "projects")), "config.json", "deep/note.txt"} {
		if !strings.Contains(said, want) {
			t.Fatalf("rm does not say what it left alone (%q):\n%s", want, said)
		}
	}
}

func TestBundlesRmRefusesANameNothingDeclares(t *testing.T) {
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", oneBundle("projects"))
	code, _, errOut := run(t, "-C", dir, "bundles", "rm", "nope")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d", code, ExitConfig)
	}
	if !strings.Contains(errOut, "nope") {
		t.Fatalf("stderr = %q", errOut)
	}
}

// Adding what the descriptor already declares is a no-op, not a collision.
func TestBundlesAddTwiceIsANoOp(t *testing.T) {
	dir := localProject(t, localDefault+"bundles:\n  - name: projects\n    source: default\n", oneBundle("projects"))
	code, out, errOut := run(t, "-C", dir, "bundles", "add", "projects", "--source", "default")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "already declared") {
		t.Fatalf("output = %q", out)
	}
	if strings.Count(readFile(t, dir, DescriptorName), "name: projects") != 1 {
		t.Fatalf("the entry was written twice:\n%s", readFile(t, dir, DescriptorName))
	}
}

func TestBundlesAppearsInTheCommandIndexAndInItsOwnHelp(t *testing.T) {
	_, out, _ := run(t, "help")
	if !strings.Contains(out, "bundles") {
		t.Fatalf("the command index misses bundles:\n%s", out)
	}
	_, help, _ := run(t, "-C", t.TempDir(), "bundles", "--help")
	for _, want := range []string{"souk bundles", "ls", "add", "rm"} {
		if !strings.Contains(help, want) {
			t.Fatalf("help misses %q:\n%s", want, help)
		}
	}
}
