package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// presetProject is a project with two conventional path registries, the second
// of which publishes the presets.
func presetProject(t *testing.T, descriptor string, extra map[string]string) string {
	t.Helper()
	files := map[string]string{
		"local-registry/skills/alpha/SKILL.md":  "---\nname: alpha\n---\na\n",
		"local-registry/skills/beta/SKILL.md":   "---\nname: beta\n---\nb\n",
		"local-registry/rules/golang/golang.md": "use gofmt\n",
		"acme-registry/skills/gamma/SKILL.md":   "---\nname: gamma\n---\ng\n",
		"other-registry/skills/delta/SKILL.md":  "---\nname: delta\n---\nd\n",
	}
	for k, v := range extra {
		files[k] = v
	}
	return localProject(t, descriptor, files)
}

const presetDefault = "version: 1\nregistries:\n  default: ./local-registry\n"

// goService is the spec's example preset, aimed at the local registries.
const goService = `version: 1
description: Go service

registries:
  local: ./local-registry
  acme: ./acme-registry

skills:
  - source: local
    include: [skills/alpha]
  - source: acme
    include: [skills/gamma]

rules:
  - source: local
    include: [rules/golang]
`

func presetFiles() map[string]string {
	return map[string]string{
		"local-registry/presets/go-service.yaml": goService,
		"acme-registry/skills/gamma/SKILL.md":    "---\nname: gamma\n---\ng\n",
	}
}

var provenance = regexp.MustCompile(`# from preset go-service@[0-9a-f]{7}`)

func TestPresetApplyWritesEveryEntryWithProvenance(t *testing.T) {
	dir := presetProject(t, presetDefault, presetFiles())
	code, out, errOut := run(t, "-C", dir, "presets", "apply", "go-service")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q %q)", code, out, errOut)
	}
	got := descriptorOf(t, dir)
	for _, want := range []string{"acme: ./acme-registry", "include:\n      - skills/alpha", "include:\n      - rules/golang"} {
		if !strings.Contains(got, want) {
			t.Fatalf("descriptor missing %q:\n%s", want, got)
		}
	}
	// one provenance comment per written entry: 2 skills, 1 rule, 2 registries
	if n := len(provenance.FindAllString(got, -1)); n != 5 {
		t.Fatalf("provenance comments = %d, want 5:\n%s", n, got)
	}
	// apply syncs
	if readFile(t, dir, DefaultSkillsDir, "gamma", "SKILL.md") == "" {
		t.Fatal("apply did not sync")
	}
	// nothing about presets reaches the lockfile
	if lock := readFile(t, dir, LockName); strings.Contains(lock, "preset") {
		t.Fatalf("lock mentions a preset:\n%s", lock)
	}
}

func TestPresetUnknownKeyIsExitTwo(t *testing.T) {
	for _, key := range []string{"skills_dir: .claude/skills\n", "rules_dir: .claude/rules\n", "resources_dir: resources\n", "presets: []\n"} {
		dir := presetProject(t, presetDefault, map[string]string{
			"local-registry/presets/p.yaml": "version: 1\n" + key,
		})
		code, _, errOut := run(t, "-C", dir, "presets", "apply", "p")
		if code != ExitConfig {
			t.Fatalf("%q: exit = %d, want %d", key, code, ExitConfig)
		}
		if !strings.Contains(errOut, "unknown key") {
			t.Fatalf("%q: stderr = %q", key, errOut)
		}
	}
}

// `default` is an ordinary alias, so a preset declares and names it like any other.
func TestPresetDeclaringTheDefaultAliasApplies(t *testing.T) {
	dir := presetProject(t, "version: 1\nregistries:\n  house: ./local-registry\n", map[string]string{
		"local-registry/presets/p.yaml": "version: 1\nregistries:\n  default: ./local-registry\n" +
			"skills:\n  - source: default\n    include: [skills/alpha]\n",
	})
	code, _, errOut := run(t, "-C", dir, "presets", "apply", "p")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := descriptorOf(t, dir); !strings.Contains(got, "default: ./local-registry") {
		t.Fatalf("the default alias was not written:\n%s", got)
	}
	if readFile(t, dir, DefaultSkillsDir, "alpha", "SKILL.md") == "" {
		t.Fatal("apply did not sync the entry on the default alias")
	}
}

func TestPresetShortFormIsExitTwo(t *testing.T) {
	dir := presetProject(t, presetDefault, map[string]string{
		"local-registry/presets/p.yaml": "version: 1\nskills:\n  - alpha\n",
	})
	code, _, errOut := run(t, "-C", dir, "presets", "apply", "p")
	if code != ExitConfig {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(errOut, "short-form") || !strings.Contains(errOut, "include: [skills/alpha]") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestPresetBundleWithoutSourceIsExitTwo(t *testing.T) {
	dir := presetProject(t, presetDefault, map[string]string{
		"local-registry/presets/p.yaml": "version: 1\nbundles:\n  - name: release\n",
	})
	code, _, errOut := run(t, "-C", dir, "presets", "apply", "p")
	if code != ExitConfig || !strings.Contains(errOut, "release") || !strings.Contains(errOut, "source: <alias>") {
		t.Fatalf("exit = %d, stderr = %q", code, errOut)
	}
}

func TestPresetApplyWritesGlobsAndExcludeVerbatim(t *testing.T) {
	dir := presetProject(t, presetDefault, map[string]string{
		"local-registry/presets/p.yaml": "version: 1\nregistries:\n  local: ./local-registry\nskills:\n  - source: local\n    include: [\"skills/*\"]\n    exclude: [\"skills/beta\"]\n",
	})
	if code, _, errOut := run(t, "-C", dir, "presets", "apply", "p", "--no-sync"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	got := descriptorOf(t, dir)
	if !strings.Contains(got, "include:\n      - skills/*") || !strings.Contains(got, "exclude:\n      - skills/beta") {
		t.Fatalf("globs were not written verbatim:\n%s", got)
	}
}

func TestPresetApplySkipsAnIdenticalEntryWithAWarning(t *testing.T) {
	dir := presetProject(t, presetDefault+"  local: ./local-registry\nskills:\n  - source: local\n    include: [skills/alpha]\n",
		map[string]string{"local-registry/presets/p.yaml": "version: 1\nregistries:\n  local: ./local-registry\nskills:\n  - source: local\n    include: [skills/alpha]\n"})
	code, _, errOut := run(t, "-C", dir, "presets", "apply", "p", "--no-sync")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(errOut, "warning") {
		t.Fatalf("no warning: %q", errOut)
	}
	if got := descriptorOf(t, dir); strings.Contains(got, "from preset") {
		t.Fatalf("the entry was written anyway:\n%s", got)
	}
}

func TestPresetApplyRegistryAliasRules(t *testing.T) {
	same := presetProject(t, presetDefault+"  acme: ./acme-registry\n",
		map[string]string{"local-registry/presets/p.yaml": "version: 1\nregistries:\n  acme: ./acme-registry\n"})
	code, _, errOut := run(t, "-C", same, "presets", "apply", "p", "--no-sync")
	if code != ExitOK {
		t.Fatalf("identical alias: exit = %d (%q)", code, errOut)
	}
	if strings.Contains(errOut, "warning") {
		t.Fatalf("identical alias should be a silent no-op: %q", errOut)
	}

	other := presetProject(t, presetDefault+"  acme: ./other-registry\n",
		map[string]string{"local-registry/presets/p.yaml": "version: 1\nregistries:\n  acme: ./acme-registry\n"})
	if code, _, _ := run(t, "-C", other, "presets", "apply", "p", "--no-sync"); code != ExitConfig {
		t.Fatalf("same alias different url: exit = %d, want %d", code, ExitConfig)
	}
}

func TestPresetApplyIsAdditiveAndNotCommutative(t *testing.T) {
	const same = "version: 1\nregistries:\n  house: ./local-registry\n" +
		"skills:\n  - source: house\n    include: [skills/alpha]\n"
	files := map[string]string{
		"local-registry/presets/base.yaml": same,
		"local-registry/presets/obs.yaml":  same,
	}
	dir := presetProject(t, presetDefault, files)
	code, _, errOut := run(t, "-C", dir, "presets", "apply", "base", "obs", "--no-sync")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	got := descriptorOf(t, dir)
	if !strings.Contains(errOut, "warning") {
		t.Fatalf("the collision was not a warning: %q", errOut)
	}
	// The second preset writes nothing the first already wrote, so every
	// provenance comment names the first.
	if !strings.Contains(got, "from preset base@") || strings.Contains(got, "from preset obs@") {
		t.Fatalf("the first preset did not win:\n%s", got)
	}
}

func TestPresetApplyDryRunWritesNothing(t *testing.T) {
	dir := presetProject(t, presetDefault, presetFiles())
	before := descriptorOf(t, dir)
	code, out, errOut := run(t, "-C", dir, "presets", "apply", "go-service", "--dry-run")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if descriptorOf(t, dir) != before {
		t.Fatal("--dry-run wrote to the descriptor")
	}
	if _, err := os.Stat(filepath.Join(dir, LockName)); err == nil {
		t.Fatal("--dry-run synced")
	}
	if !strings.Contains(out, "skills/alpha") {
		t.Fatalf("--dry-run did not show what it would add: %q", out)
	}
}

func TestPresetsLsAndInfo(t *testing.T) {
	dir := presetProject(t, presetDefault, presetFiles())
	code, out, errOut := run(t, "-C", dir, "presets", "ls", "-a")
	if code != ExitOK {
		t.Fatalf("ls -a exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "go-service") || !strings.Contains(out, "Go service") {
		t.Fatalf("ls -a = %q", out)
	}
	code, out, errOut = run(t, "-C", dir, "presets", "info", "go-service")
	if code != ExitOK {
		t.Fatalf("info exit = %d (%q)", code, errOut)
	}
	for _, want := range []string{"skills/alpha", "acme"} {
		if !strings.Contains(out, want) {
			t.Fatalf("info does not mention %q: %q", want, out)
		}
	}
}

func TestRefusedPresetVerbs(t *testing.T) {
	dir := presetProject(t, presetDefault, presetFiles())
	for verb, hint := range map[string]string{
		"ls":     "skills ls",
		"rm":     "skills rm",
		"update": "re-apply",
		"diff":   "--dry-run",
	} {
		code, _, errOut := run(t, "-C", dir, "presets", verb, "go-service")
		if code != ExitConfig {
			t.Fatalf("presets %s: exit = %d, want %d", verb, code, ExitConfig)
		}
		if !strings.Contains(errOut, hint) {
			t.Fatalf("presets %s: stderr = %q, want a pointer at %q", verb, errOut, hint)
		}
	}
}

func TestInitWithPreset(t *testing.T) {
	dir := t.TempDir()
	// the first preset declares the registry the second one is named in
	reg := filepath.Join(dir, "local-registry", "presets")
	if err := os.MkdirAll(reg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(reg, "p.yaml"), []byte("version: 1\nregistries:\n  house: ./local-registry\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	loc := rawServer(t, map[string]string{"/local.yaml": presetDefault}) + "/local.yaml"
	code, _, errOut := run(t, "-C", dir, "init", "--preset", loc, "--preset", "p")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := descriptorOf(t, dir); !strings.Contains(got, "house: ./local-registry") {
		t.Fatalf("init --preset did not apply:\n%s", got)
	}
	if code, _, _ := run(t, "-C", dir, "init", "--preset", "p"); code != ExitConfig {
		t.Fatalf("init --preset over an existing descriptor: exit = %d", code)
	}
}

func TestPresetApplyJSONEnvelope(t *testing.T) {
	dir := presetProject(t, presetDefault, presetFiles())
	code, out, _ := run(t, "-C", dir, "--json", "presets", "apply", "go-service", "--no-sync")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, out)
	}
	var env struct {
		Command string `json:"command"`
		Data    struct {
			Presets []string `json:"presets"`
			Added   []string `json:"added"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("stdout is not json: %q", out)
	}
	if env.Command != "presets apply" || len(env.Data.Added) == 0 {
		t.Fatalf("envelope = %+v", env)
	}
}

// The rollback of a failed `presets apply` covers everything the expansion
// wrote, not one entry at a time.
func TestAFailedSyncAfterPresetApplyRestoresTheWholeExpansion(t *testing.T) {
	broken := strings.Replace(goService, "include: [skills/gamma]", "include: [skills/nope]", 1)
	dir := presetProject(t, presetDefault, map[string]string{
		"local-registry/presets/go-service.yaml": broken,
		"acme-registry/skills/gamma/SKILL.md":    "---\nname: gamma\n---\ng\n",
	})
	before := descriptorOf(t, dir)

	code, _, errOut := run(t, "-C", dir, "presets", "apply", "go-service")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d (%q)", code, ExitConfig, errOut)
	}
	if got := descriptorOf(t, dir); got != before {
		t.Fatalf("descriptor was left mutated:\n%s\nwant\n%s", got, before)
	}
}

// The referential closure (SPEC section 5): a preset that names an alias it
// does not declare binds to whatever the applying project means by that name,
// so it is refused where it is read, not where it later fails to fetch.
const loosePreset = "version: 1\nskills:\n  - source: house\n    include: [skills/release-notes]\n"

func TestPresetNamingAnUndeclaredAliasIsExitTwo(t *testing.T) {
	for _, args := range [][]string{
		{"presets", "apply", "loose"},
		{"presets", "apply", "loose", "--dry-run"},
		{"presets", "info", "loose"},
	} {
		dir := presetProject(t, presetDefault, map[string]string{
			"local-registry/presets/loose.yaml": loosePreset,
		})
		code, _, errOut := run(t, append([]string{"-C", dir}, args...)...)
		if code != ExitConfig {
			t.Fatalf("%v: exit = %d, want %d", args, code, ExitConfig)
		}
		if !strings.Contains(errOut, "house") || !strings.Contains(errOut, "skills/release-notes") {
			t.Fatalf("%v: stderr = %q, want the alias and the entry", args, errOut)
		}
		if got := descriptorOf(t, dir); strings.Contains(got, "house") {
			t.Fatalf("the descriptor was mutated anyway:\n%s", got)
		}
	}
}

// `ls -a` advertises what a project could apply, so an unapplicable preset is a
// warning and not a row - one broken preset does not hide the others.
func TestPresetsLsDoesNotAdvertiseAnUnapplicablePreset(t *testing.T) {
	files := presetFiles()
	files["local-registry/presets/loose.yaml"] = loosePreset
	dir := presetProject(t, presetDefault, files)
	code, out, errOut := run(t, "-C", dir, "presets", "ls", "-a")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if strings.Contains(out, "loose") {
		t.Fatalf("ls -a advertises an unapplicable preset: %q", out)
	}
	if !strings.Contains(out, "go-service") {
		t.Fatalf("ls -a dropped the applicable presets too: %q", out)
	}
	if !strings.Contains(errOut, "loose") || !strings.Contains(errOut, "warning") {
		t.Fatalf("no warning about the unapplicable preset: %q", errOut)
	}
	code, out, _ = run(t, "-C", dir, "--json", "presets", "ls", "-a")
	if code != ExitOK {
		t.Fatalf("--json exit = %d (%q)", code, out)
	}
	var env struct {
		Data        lsAvailableData `json:"data"`
		Diagnostics []Diagnostic    `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("not an envelope: %v (%q)", err, out)
	}
	names := make([]string, 0, len(env.Data.Available))
	for _, f := range env.Data.Available {
		names = append(names, f.Name)
	}
	if slices.Contains(names, "loose") || !slices.Contains(names, "go-service") {
		t.Fatalf("--json available = %v", names)
	}
	if !slices.ContainsFunc(env.Diagnostics, func(d Diagnostic) bool {
		return strings.Contains(d.Message, "preset loose in registry default is not listed")
	}) {
		t.Fatalf("--json diagnostics miss the warning: %q", out)
	}
}

// A source that is not an alias declares nothing: it carries its own origin.
func TestPresetSourceThatIsNotAnAliasNeedsNoDeclaration(t *testing.T) {
	dir := presetProject(t, presetDefault, map[string]string{
		"local-registry/presets/p.yaml": "version: 1\nskills:\n" +
			"  - source: ./acme-registry\n    include: [skills/gamma]\n" +
			"  - source: github.com/acme/claude-registry\n    ref: v1\n    include: [skills/thing]\n",
	})
	code, _, errOut := run(t, "-C", dir, "presets", "apply", "p", "--no-sync")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
}

// A preset that names `default` without declaring it binds to whatever the
// applying project means by it, which is what the closure exists to prevent.
func TestPresetNamingAnUndeclaredDefaultAliasIsExitTwo(t *testing.T) {
	dir := presetProject(t, presetDefault, map[string]string{
		"local-registry/presets/p.yaml": "version: 1\nskills:\n  - source: default\n    include: [skills/alpha]\n",
	})
	code, _, errOut := run(t, "-C", dir, "presets", "apply", "p", "--no-sync")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d", code, ExitConfig)
	}
	if !strings.Contains(errOut, "default") || !strings.Contains(errOut, "skills/alpha") {
		t.Fatalf("stderr = %q", errOut)
	}
}

// SPEC section 5 defines collision at apply on the literal entry, so a preset
// entry that merely resolves to a name the project already declares is not
// apply's business: the dry-run previews it, and the following sync is what
// reports the duplicate name (section 3).
const aliasedAlpha = "version: 1\nregistries:\n  house: ./local-registry\nskills:\n  - source: house\n    include: [skills/alpha]\n"

func TestPresetApplyDryRunPreviewsANameCollision(t *testing.T) {
	dir := presetProject(t, presetDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n",
		map[string]string{"local-registry/presets/base.yaml": aliasedAlpha})
	before := descriptorOf(t, dir)

	code, out, errOut := run(t, "-C", dir, "presets", "apply", "base", "--dry-run")
	if code != ExitOK {
		t.Fatalf("exit = %d, want %d (%q %q)", code, ExitOK, out, errOut)
	}
	if descriptorOf(t, dir) != before {
		t.Fatal("--dry-run wrote to the descriptor")
	}
	if !strings.Contains(out, "skills/alpha") {
		t.Fatalf("--dry-run did not show what it would add: %q", out)
	}
	if !strings.Contains(errOut, "warning") || !strings.Contains(errOut, "alpha") {
		t.Fatalf("--dry-run did not report the collision: %q", errOut)
	}
}

func TestPresetApplyLeavesANameCollisionToTheSync(t *testing.T) {
	dir := presetProject(t, presetDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n",
		map[string]string{"local-registry/presets/base.yaml": aliasedAlpha})
	before := descriptorOf(t, dir)

	code, _, errOut := run(t, "-C", dir, "presets", "apply", "base")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d (%q)", code, ExitConfig, errOut)
	}
	if !strings.Contains(errOut, "declared twice") {
		t.Fatalf("the sync did not report the duplicate name: %q", errOut)
	}
	if strings.Contains(errOut, "applying the preset") {
		t.Fatalf("apply refused the entry instead of writing it: %q", errOut)
	}
	if !strings.Contains(errOut, "was restored") {
		t.Fatalf("the expansion was not rolled back: %q", errOut)
	}
	if got := descriptorOf(t, dir); got != before {
		t.Fatalf("the failed sync did not restore the descriptor:\n%s\nwant\n%s", got, before)
	}
}

// A failed `init --preset` is not half an init: the descriptor it wrote goes
// away, so the corrected retry is not refused as already-initialised.
func TestAFailedInitPresetLeavesNoDescriptor(t *testing.T) {
	dir := t.TempDir()
	reg := filepath.Join(dir, "local-registry", "presets")
	if err := os.MkdirAll(reg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(reg, "p.yaml"), []byte("version: 1\nregistries:\n  house: ./local-registry\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	loc := rawServer(t, map[string]string{"/local.yaml": presetDefault}) + "/local.yaml"
	code, _, _ := run(t, "-C", dir, "init", "--preset", loc, "--preset", "nope")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d", code, ExitConfig)
	}
	if _, err := os.Stat(filepath.Join(dir, DescriptorName)); !os.IsNotExist(err) {
		t.Fatalf("%s survived the failure (%v)", DescriptorName, err)
	}
	if code, _, errOut := run(t, "-C", dir, "init", "--preset", loc, "--preset", "p"); code != ExitOK {
		t.Fatalf("retry exit = %d (%q)", code, errOut)
	}
}

// A preset is read with the descriptor's grammar, so the retired section is
// refused there too, with the same pointer at its successor.
func TestPresetCarryingScaffoldsIsExitTwo(t *testing.T) {
	dir := presetProject(t, presetDefault, map[string]string{
		"local-registry/presets/p.yaml": "version: 1\nscaffolds:\n  - name: service\n    source: house\n",
	})
	code, _, errOut := run(t, "-C", dir, "presets", "apply", "p", "--no-sync")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d (%q)", code, ExitConfig, errOut)
	}
	for _, want := range []string{"scaffolds", "bundles:"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("stderr does not mention %q: %q", want, errOut)
		}
	}
}

// A preset composes bundles the way it composes skills and rules: the entries
// merge into the descriptor, and an entry the project already declares loses.
func TestPresetApplyMergesBundles(t *testing.T) {
	dir := presetProject(t, presetDefault+"bundles:\n  - name: release\n    source: default\n", map[string]string{
		"local-registry/presets/p.yaml": "version: 1\nregistries:\n  local: ./local-registry\n" +
			"bundles:\n  - name: projects\n    source: local\n    excludes: [release:version]\n" +
			"  - name: release\n    source: local\n",
		"local-registry/bundles/projects/Taskfile.yaml": "version: '3'\n",
		"local-registry/bundles/release/Taskfile.yaml":  "version: '3'\n",
	})
	code, out, errOut := run(t, "-C", dir, "presets", "apply", "p", "--no-sync")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q %q)", code, out, errOut)
	}
	got := descriptorOf(t, dir)
	for _, want := range []string{"- name: projects", "excludes:\n      - release:version"} {
		if !strings.Contains(got, want) {
			t.Fatalf("descriptor missing %q:\n%s", want, got)
		}
	}
	if n := strings.Count(got, "name: release"); n != 1 {
		t.Fatalf("the project already declares release, so the preset's must be skipped:\n%s", got)
	}
	if !strings.Contains(errOut, "already declared") {
		t.Fatalf("the skip was not reported: %q", errOut)
	}
	d, err := LoadDescriptor(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Bundles) != 2 {
		t.Fatalf("bundles = %+v", d.Bundles)
	}
}

func TestPresetMayNotSetResourcesDir(t *testing.T) {
	dir := presetProject(t, presetDefault, map[string]string{
		"local-registry/presets/p.yaml": "version: 1\nresources_dir: res\n",
	})
	code, _, errOut := run(t, "-C", dir, "presets", "apply", "p")
	if code != ExitConfig || !strings.Contains(errOut, "unknown key") || !strings.Contains(errOut, "resources_dir") {
		t.Fatalf("exit = %d, stderr = %q", code, errOut)
	}
}

// A preset declares where a registry is, never which channel of it to read:
// that is the applying project's choice, like `resources_dir` and like the
// `default` alias a preset may not declare either.
func TestAPresetMayNotDeclareARegistryChannel(t *testing.T) {
	dir := presetProject(t, presetDefault, map[string]string{
		"local-registry/presets/p.yaml": "version: 1\nregistries:\n  house:\n    source: github.com/acme/reg\n    ref: develop\n",
	})
	code, _, errOut := run(t, "-C", dir, "presets", "apply", "p")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d (%q)", code, ExitConfig, errOut)
	}
	if !strings.Contains(errOut, "declares a ref") || !strings.Contains(errOut, "applying project's choice") {
		t.Fatalf("stderr = %q", errOut)
	}
}

// The channel a project has on an alias the preset also requires is not a
// conflict: the preset says nothing about the channel, and the sources agree.
func TestAPresetAppliesOverAnAliasThatHasAChannel(t *testing.T) {
	dir := presetProject(t, "version: 1\nregistries:\n  default: ./local-registry\n"+
		"  house:\n    source: github.com/acme/reg\n    ref: develop\n", map[string]string{
		"local-registry/presets/p.yaml": "version: 1\nregistries:\n  house: github.com/acme/reg\n" +
			"skills:\n  - source: house\n    include: [skills/alpha]\n",
	})
	code, _, errOut := run(t, "-C", dir, "presets", "apply", "p", "--dry-run")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
}
