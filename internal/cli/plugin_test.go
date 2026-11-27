package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// qualityManifest is a plugin.json naming paths through keys souk does not
// know - a mod's `types`, and a nested one - so the materialised set cannot
// come from a fixed list of keys.
const qualityManifest = `{"name":"polaris-quality","description":"runs the quality gate before a commit",` +
	`"types":"./types.d.ts","extensions":{"deep":["./extra/mod.ts"]},"skills":"./more"}`

const qualityHooks = `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[` +
	`{"type":"command","command":"${CLAUDE_PLUGIN_ROOT}/scripts/gate.sh"}]}]},"modules":["./register.tsx"]}`

// pluginFiles is a registry publishing the polaris-quality plugin under a
// directory that is not its name, beside a plain skill. Everything the plugin
// directory holds that Claude Code would not read is there too, so a test can
// see it stays behind.
func pluginFiles() map[string]string {
	return map[string]string{
		"local-registry/plugins/quality/.claude-plugin/plugin.json": qualityManifest,
		"local-registry/plugins/quality/hooks/hooks.json":           qualityHooks,
		"local-registry/plugins/quality/hooks/register.tsx":         "export default {}\n",
		"local-registry/plugins/quality/scripts/gate.sh":            "#!/bin/sh\ntask check\n",
		"local-registry/plugins/quality/skills/gate/SKILL.md":       "---\nname: gate\ndescription: runs the gate\n---\ng\n",
		"local-registry/plugins/quality/skills/gate/ref.md":         "ref\n",
		"local-registry/plugins/quality/skills/README.md":           "not a skill\n",
		"local-registry/plugins/quality/more/review/SKILL.md":       "---\nname: review\ndescription: reviews\n---\nr\n",
		"local-registry/plugins/quality/more/notes.txt":             "not a skill either\n",
		"local-registry/plugins/quality/.mcp.json":                  `{"mcpServers":{"context7":{"command":"npx"}}}`,
		"local-registry/plugins/quality/types.d.ts":                 "export {}\n",
		"local-registry/plugins/quality/extra/mod.ts":               "export {}\n",
		"local-registry/plugins/quality/extra/unused.ts":            "unused\n",
		"local-registry/plugins/quality/README.md":                  "# quality\n",
		"local-registry/plugins/quality/docs/guide.md":              "guide\n",
		"local-registry/plugins/quality/rules/style/style.md":       "a rule\n",
		"local-registry/skills/alpha/SKILL.md":                      "---\nname: alpha\ndescription: does alpha\n---\na\n",
	}
}

// pluginProject is a project on pluginFiles, with the hook script executable.
func pluginProject(t *testing.T, descriptor string) string {
	t.Helper()
	dir := localProject(t, descriptor, pluginFiles())
	makeExec(t, dir, "local-registry", "plugins", "quality", "scripts", "gate.sh")
	return dir
}

// installed lists the files of a materialised plugin, slash separated.
func installed(t *testing.T, dir, name string) []string {
	t.Helper()
	root := filepath.Join(dir, DefaultSkillsDir, name)
	var out []string
	err := filepath.WalkDir(root, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

// lockPlugins reads the plugin section of the lock on disk.
func lockPlugins(t *testing.T, dir string) []LockEntry {
	t.Helper()
	var l struct {
		Plugins []LockEntry `yaml:"plugins"`
	}
	if err := yaml.Unmarshal([]byte(readFile(t, dir, LockName)), &l); err != nil {
		t.Fatal(err)
	}
	return l.Plugins
}

// mustRun runs souk and fails the test on any exit but 0, returning stdout.
func mustRun(t *testing.T, args ...string) string {
	t.Helper()
	code, out, errOut := run(t, args...)
	if code != ExitOK {
		t.Fatalf("%v: exit = %d (%q %q)", args, code, out, errOut)
	}
	return out
}

func TestPluginsAddInstallsWhatClaudeCodeReads(t *testing.T) {
	dir := pluginProject(t, localDefault)
	mustRun(t, "-C", dir, "plugins", "add", "--source", "default", "polaris-quality")

	want := []string{
		".claude-plugin/plugin.json",
		".mcp.json",
		"extra/mod.ts",
		"hooks/hooks.json",
		"hooks/register.tsx",
		"more/review/SKILL.md",
		"scripts/gate.sh",
		"skills/gate/SKILL.md",
		"skills/gate/ref.md",
		"types.d.ts",
	}
	if got := installed(t, dir, "polaris-quality"); !slices.Equal(got, want) {
		t.Fatalf("installed = %v\nwant        %v", got, want)
	}
	st, err := os.Stat(filepath.Join(dir, DefaultSkillsDir, "polaris-quality", "scripts", "gate.sh"))
	if err != nil || st.Mode().Perm()&0o100 == 0 {
		t.Fatalf("the hook script lost its executable bit: %v %v", st, err)
	}
	if d := descriptorOf(t, dir); !strings.Contains(d, "plugins:\n  - source: default\n    include:\n      - plugins/quality\n") {
		t.Fatalf("descriptor:\n%s", d)
	}
	lock := lockPlugins(t, dir)
	if len(lock) != 1 || lock[0].Name != "polaris-quality" || lock[0].Path != "plugins/quality" || lock[0].Digest == "" {
		t.Fatalf("lock plugins = %+v", lock)
	}
	// Nothing outside the skills directory is written for a plugin.
	absent(t, dir, ".mcp.json")
	absent(t, dir, ".claude", "settings.json")
}

// A plugin at a registry's root, shaped like mattpocock/skills: what is
// installed is the plugin as Claude Code reads it, not the repo.
func TestARootPluginDoesNotDragTheRepoIn(t *testing.T) {
	dir := localProject(t, localDefault, map[string]string{
		"local-registry/.claude-plugin/plugin.json":         `{"name":"matt","skills":["./skills/engineering"]}`,
		"local-registry/.claude-plugin/marketplace.json":    `{"plugins":[{"name":"other","source":"./"}]}`,
		"local-registry/skills/engineering/tdd/SKILL.md":    "---\nname: tdd\ndescription: t\n---\nt\n",
		"local-registry/skills/engineering/triage/SKILL.md": "---\nname: triage\ndescription: t\n---\nt\n",
		"local-registry/skills/misc/scratch/SKILL.md":       "---\nname: scratch\ndescription: s\n---\ns\n",
		"local-registry/rules/style/style.md":               "rule\n",
		"local-registry/presets/go.yaml":                    "version: 1\n",
		"local-registry/README.md":                          "readme\n",
		"local-registry/nested/.claude-plugin/plugin.json":  `{"name":"nested"}`,
	})
	mustRun(t, "-C", dir, "plugins", "add", "--source", "default", "--include", ".")
	want := []string{
		".claude-plugin/marketplace.json",
		".claude-plugin/plugin.json",
		"skills/engineering/tdd/SKILL.md",
		"skills/engineering/triage/SKILL.md",
	}
	if got := installed(t, dir, "matt"); !slices.Equal(got, want) {
		t.Fatalf("installed = %v\nwant        %v", got, want)
	}
}

func TestAsOnAPluginEntryIsRefused(t *testing.T) {
	dir := pluginProject(t, localDefault+"plugins:\n  - source: default\n    include: [plugins/quality]\n    as: quality\n")
	code, _, errOut := run(t, "-C", dir, "sync")
	if code != ExitConfig || !strings.Contains(errOut, "as") || !strings.Contains(errOut, "plugin") {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	code, _, errOut = run(t, "-C", pluginProject(t, localDefault), "plugins", "add", "polaris-quality", "--source", "default", "--as", "q")
	if code != ExitConfig || !strings.Contains(errOut, "as") {
		t.Fatalf("--as on a plugin: exit = %d (%q)", code, errOut)
	}
}

// A plugin and a skill share the skills directory, so one name is one
// directory: neither may overwrite the other.
func TestAPluginAndASkillWithOneNameAreExitTwo(t *testing.T) {
	files := pluginFiles()
	files["local-registry/skills/polaris-quality/SKILL.md"] = "---\nname: polaris-quality\ndescription: d\n---\nx\n"
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/polaris-quality]\nplugins:\n  - source: default\n    include: [plugins/quality]\n", files)
	code, _, errOut := run(t, "-C", dir, "sync")
	if code != ExitConfig || !strings.Contains(errOut, "polaris-quality") || !strings.Contains(errOut, "plugin") {
		t.Fatalf("sync: exit = %d (%q)", code, errOut)
	}
	absent(t, dir, DefaultSkillsDir, "polaris-quality")

	dir = localProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/polaris-quality]\n", files)
	mustRun(t, "-C", dir, "sync")
	before := descriptorOf(t, dir)
	code, _, errOut = run(t, "-C", dir, "plugins", "add", "--source", "default", "polaris-quality")
	if code != ExitConfig || !strings.Contains(errOut, "polaris-quality") {
		t.Fatalf("add: exit = %d (%q)", code, errOut)
	}
	if got := descriptorOf(t, dir); got != before {
		t.Fatalf("the descriptor kept the clashing entry:\n%s", got)
	}
	if got := readFile(t, dir, DefaultSkillsDir, "polaris-quality", SkillManifest); !strings.Contains(got, "name: polaris-quality") {
		t.Fatalf("the skill was overwritten: %q", got)
	}
}

func TestPluginsRmTakesThePluginOutOfDescriptorLockAndTree(t *testing.T) {
	dir := pluginProject(t, localDefault)
	mustRun(t, "-C", dir, "plugins", "add", "--source", "default", "polaris-quality")
	mustRun(t, "-C", dir, "plugins", "rm", "polaris-quality")
	if d := descriptorOf(t, dir); strings.Contains(d, "plugins") {
		t.Fatalf("descriptor:\n%s", d)
	}
	if got := lockPlugins(t, dir); len(got) != 0 {
		t.Fatalf("lock plugins = %+v", got)
	}
	absent(t, dir, DefaultSkillsDir, "polaris-quality")
}

// A long-form entry is removed by the plugin's name too, which only the lock
// and the registry know.
func TestPluginsRmFindsALongFormEntryByName(t *testing.T) {
	dir := pluginProject(t, localDefault+"plugins:\n  - source: default\n    include: [plugins/quality]\n")
	mustRun(t, "-C", dir, "sync")
	mustRun(t, "-C", dir, "plugins", "rm", "polaris-quality")
	absent(t, dir, DefaultSkillsDir, "polaris-quality")
}

func TestPluginsLsAndStatusListPluginsWithTheirType(t *testing.T) {
	dir := pluginProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\nplugins:\n  - source: default\n    include: [plugins/quality]\n")
	mustRun(t, "-C", dir, "sync")

	out := mustRun(t, "-C", dir, "plugins", "ls")
	if !strings.Contains(out, "polaris-quality") || strings.Contains(out, "alpha") {
		t.Fatalf("plugins ls:\n%s", out)
	}
	out = mustRun(t, "-C", dir, "status", "--json")
	var env struct {
		Data statusData `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(env.Data.Rows, func(r StatusRow) bool {
		return r.Resource == "polaris-quality" && r.Type == TypePlugin && r.State == StateOK
	}) {
		t.Fatalf("status rows = %+v", env.Data.Rows)
	}
}

func TestPluginsLsAllListsEveryPluginWithItsDescription(t *testing.T) {
	dir := pluginProject(t, localDefault)
	out := mustRun(t, "-C", dir, "plugins", "ls", "-a")
	if !strings.Contains(out, "polaris-quality") || !strings.Contains(out, "runs the quality gate") {
		t.Fatalf("plugins ls -a:\n%s", out)
	}
	if strings.Contains(out, "alpha") {
		t.Fatalf("a skill was listed as a plugin:\n%s", out)
	}
	out = mustRun(t, "-C", dir, "plugins", "ls", "-a", "--json")
	var env struct {
		Data lsAvailableData `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err)
	}
	if len(env.Data.Available) != 1 || env.Data.Available[0].Type != TypePlugin || env.Data.Available[0].Path != "plugins/quality" {
		t.Fatalf("available = %+v", env.Data.Available)
	}
}

func TestPluginsAddWithoutASelectionIsExitTwoWithTheCandidates(t *testing.T) {
	notty(t)
	dir := pluginProject(t, localDefault)
	code, _, errOut := run(t, "-C", dir, "plugins", "add", "--source", "default")
	if code != ExitConfig || !strings.Contains(errOut, "plugins/quality") {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if code, _, _ := run(t, "-C", dir, "plugins", "add"); code != ExitConfig {
		t.Fatalf("bare add off a prompt: exit = %d", code)
	}
}

// --source and --include pick one plugin among homonyms.
func TestPluginsAddFromASourceAndAPath(t *testing.T) {
	files := pluginFiles()
	files["acme-registry/tools/quality/.claude-plugin/plugin.json"] = `{"name":"polaris-quality","description":"acme's"}`
	files["acme-registry/tools/quality/commands/check.md"] = "check\n"
	dir := localProject(t, "version: 1\nregistries:\n  default: ./local-registry\n  acme: ./acme-registry\n", files)
	mustRun(t, "-C", dir, "plugins", "add", "--source", "acme", "--include", "tools/quality")
	if got := installed(t, dir, "polaris-quality"); !slices.Equal(got, []string{".claude-plugin/plugin.json", "commands/check.md"}) {
		t.Fatalf("installed = %v", got)
	}
}

func TestSyncRestoresAnEditedPluginAndDoctorCallsItDiverged(t *testing.T) {
	fakeHome(t)
	dir := pluginProject(t, localDefault+"plugins:\n  - source: default\n    include: [plugins/quality]\n")
	mustRun(t, "-C", dir, "sync")
	hook := filepath.Join(dir, DefaultSkillsDir, "polaris-quality", "hooks", "hooks.json")
	if err := os.WriteFile(hook, []byte(`{"hooks":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, out := doctor(t, dir); !strings.Contains(out, "digest-drifted") && !strings.Contains(out, "differs from the digest") {
		t.Fatalf("doctor does not report the edited plugin:\n%s", out)
	}
	if code, _, _ := run(t, "-C", dir, "sync", "--check"); code != ExitOutOfSync {
		t.Fatalf("sync --check on an edited plugin: exit = %d", code)
	}
	mustRun(t, "-C", dir, "sync")
	if got := readFile(t, hook); got != qualityHooks {
		t.Fatalf("hooks.json not restored: %q", got)
	}
}

func TestSyncCheckCatchesAPluginDeclaredButNeverSynced(t *testing.T) {
	dir := pluginProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n")
	mustRun(t, "-C", dir, "sync")
	writeAt(t, dir, DescriptorName, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\nplugins:\n  - source: default\n    include: [plugins/quality]\n")
	if code, _, errOut := run(t, "-C", dir, "sync", "--check"); code != ExitOutOfSync {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
}

func TestDoctorWarnsAboutAPluginRootPathTheTreeLacks(t *testing.T) {
	fakeHome(t)
	files := pluginFiles()
	files["local-registry/plugins/quality/.mcp.json"] = `{"mcpServers":{"x":{"command":"${CLAUDE_PLUGIN_ROOT}/tools/server.js"}}}`
	files["local-registry/plugins/quality/tools/server.js"] = "server\n"
	dir := doctorProject(t, localDefault+"plugins:\n  - source: default\n    include: [plugins/quality]\n", files)
	_, out := doctor(t, dir)
	if !strings.Contains(out, "tools/server.js") || !strings.Contains(out, "polaris-quality") {
		t.Fatalf("doctor misses the uninstalled server:\n%s", out)
	}
	if strings.Contains(out, "scripts/gate.sh") {
		t.Fatalf("doctor flagged a script that is installed:\n%s", out)
	}
}

func TestDoctorWarnsWhenAPluginAndOneOfItsSkillsAreBothInstalled(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [plugins/quality/skills/gate]\nplugins:\n  - source: default\n    include: [plugins/quality]\n", pluginFiles())
	_, out := doctor(t, dir)
	if !strings.Contains(out, "gate") || !strings.Contains(out, "twice") {
		t.Fatalf("doctor misses the doubly loaded skill:\n%s", out)
	}
}

func TestDoctorReportsAHandCopiedPluginAsAnOrphanUnlessUnmanaged(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\n", pluginFiles())
	writeAt(t, dir, ".claude/skills/house/.claude-plugin/plugin.json", `{"name":"house"}`)
	_, out := doctor(t, dir)
	if !strings.Contains(out, `plugin "house" is under .claude/skills but not declared`) || !strings.Contains(out, "plugins/house") {
		t.Fatalf("doctor misses the orphan plugin:\n%s", out)
	}
	writeAt(t, dir, DescriptorName, localDefault+"skills:\n  - source: default\n    include: [skills/alpha]\nunmanaged:\n  - plugins/house\n")
	_, out = doctor(t, dir)
	if strings.Contains(out, "house") {
		t.Fatalf("an unmanaged plugin is reported:\n%s", out)
	}
	mustRun(t, "-C", dir, "sync", "--prune")
	if _, err := os.Stat(filepath.Join(dir, ".claude/skills/house/.claude-plugin/plugin.json")); err != nil {
		t.Fatalf("--prune deleted an unmanaged plugin: %v", err)
	}
}

// A skill inside a plugin is still a skill: an existing entry naming its path
// keeps installing it flat, without the plugin's hooks.
func TestASkillInsideAPluginInstallsAlone(t *testing.T) {
	dir := pluginProject(t, localDefault+"skills:\n  - source: default\n    include: [plugins/quality/skills/gate]\n")
	mustRun(t, "-C", dir, "sync")
	if got := installed(t, dir, "gate"); !slices.Equal(got, []string{"SKILL.md", "ref.md"}) {
		t.Fatalf("installed = %v", got)
	}
	absent(t, dir, DefaultSkillsDir, "polaris-quality")
	mustRun(t, "-C", dir, "skills", "add", "--source", "default", "review")
	if got := installed(t, dir, "review"); !slices.Equal(got, []string{"SKILL.md"}) {
		t.Fatalf("review installed = %v", got)
	}
}

// `skills add <plugin>` keeps meaning the plugin's skills, one entry each, and
// none of its hooks.
func TestSkillsAddOfAPluginNameAddsItsSkillsOneByOne(t *testing.T) {
	dir := pluginProject(t, localDefault)
	out := mustRun(t, "-C", dir, "skills", "add", "--source", "default", "polaris-quality")
	if !strings.Contains(out, "plugin polaris-quality (2 skills)") {
		t.Fatalf("output: %q", out)
	}
	d := descriptorOf(t, dir)
	for _, want := range []string{"plugins/quality/skills/gate", "plugins/quality/more/review"} {
		if !strings.Contains(d, want) {
			t.Fatalf("descriptor misses %s:\n%s", want, d)
		}
	}
	if strings.Contains(d, "plugins:") {
		t.Fatalf("the plugin itself was declared:\n%s", d)
	}
	absent(t, dir, DefaultSkillsDir, "polaris-quality")
	for _, name := range []string{"gate", "review"} {
		if _, err := os.Stat(filepath.Join(dir, DefaultSkillsDir, name, SkillManifest)); err != nil {
			t.Fatalf("%s not installed: %v", name, err)
		}
	}
}

func TestAPresetCarriesPlugins(t *testing.T) {
	files := pluginFiles()
	files["local-registry/presets/polaris.yaml"] = "version: 1\nregistries:\n  house: ./local-registry\nplugins:\n  - source: house\n    include: [plugins/quality]\n"
	dir := localProject(t, localDefault, files)
	mustRun(t, "-C", dir, "presets", "apply", "polaris")
	if d := descriptorOf(t, dir); !strings.Contains(d, "plugins:") || !strings.Contains(d, "plugins/quality") {
		t.Fatalf("descriptor:\n%s", d)
	}
	if got := lockPlugins(t, dir); len(got) != 1 || got[0].Name != "polaris-quality" {
		t.Fatalf("lock plugins = %+v", got)
	}
}

func TestUpdateMovesAPluginToTheNewRevision(t *testing.T) {
	url := gitRegistry(t, map[string]string{
		"quality/.claude-plugin/plugin.json": `{"name":"polaris-quality"}`,
		"quality/scripts/gate.sh":            "v1\n",
	})
	dir, _, _ := gitProject(t, url, "plugins:\n  - source: default\n    include: [quality]\n")
	mustRun(t, "-C", dir, "sync")
	commit(t, repoDir(url), map[string]string{"quality/scripts/gate.sh": "v2\n"})
	mustRun(t, "-C", dir, "sync")
	if got := readFile(t, dir, DefaultSkillsDir, "polaris-quality", "scripts", "gate.sh"); got != "v1\n" {
		t.Fatalf("a plain sync moved the plugin: %q", got)
	}
	mustRun(t, "-C", dir, "update", "polaris-quality")
	if got := readFile(t, dir, DefaultSkillsDir, "polaris-quality", "scripts", "gate.sh"); got != "v2\n" {
		t.Fatalf("update did not move the plugin: %q", got)
	}
}

func TestContributeSendsAnEditedPluginBack(t *testing.T) {
	notty(t)
	t.Setenv("GIT_AUTHOR_NAME", "Ada Dev")
	t.Setenv("GIT_AUTHOR_EMAIL", "ada@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Ada Dev")
	t.Setenv("GIT_COMMITTER_EMAIL", "ada@example.com")
	url := gitRegistry(t, map[string]string{
		".claude-plugin/plugin.json": `{"name":"polaris-quality"}`,
		"scripts/gate.sh":            "v1\n",
		"README.md":                  "readme\n",
	})
	dir, _, _ := gitProject(t, url, "plugins:\n  - source: default\n    include: [.]\n")
	mustRun(t, "-C", dir, "sync")
	writeAt(t, dir, ".claude/skills/polaris-quality/scripts/gate.sh", "v1 fixed\n")
	mustRun(t, "-C", dir, "contribute", "--yes")
	reg := repoDir(url)
	if got := runGit(t, reg, "diff", "--name-only", "main", "souk/plugins/polaris-quality"); got != "scripts/gate.sh" {
		t.Fatalf("the branch touches %q", got)
	}
}

func TestDescriptorUnmanagedAcceptsAPlugin(t *testing.T) {
	d := mustParse(t, minimal+"unmanaged:\n  - plugins/house\n")
	if !slices.Contains(d.Unmanaged, "plugins/house") {
		t.Fatalf("unmanaged = %v", d.Unmanaged)
	}
}

// souk reads no marketplace: a registry whose marketplace names a plugin that
// has no plugin.json publishes no plugin.
func TestAMarketplaceDecidesNothing(t *testing.T) {
	dir := localProject(t, localDefault, map[string]string{
		"local-registry/.claude-plugin/marketplace.json": `{"plugins":[{"name":"tools","skills":["./skills/alpha"]}]}`,
		"local-registry/skills/alpha/SKILL.md":           "---\nname: alpha\ndescription: a\n---\na\n",
	})
	if out := mustRun(t, "-C", dir, "skills", "ls", "-a"); strings.Contains(out, "tools") {
		t.Fatalf("the marketplace grouped a skill:\n%s", out)
	}
	if out := mustRun(t, "-C", dir, "plugins", "ls", "-a"); strings.Contains(out, "tools") {
		t.Fatalf("the marketplace published a plugin:\n%s", out)
	}
}

func TestPluginsAddWithNothingNamedOpensThePluginsPicker(t *testing.T) {
	dir := pluginProject(t, localDefault)
	tty(t, "j"+keySpace+keyEnter) // rows: default, polaris-quality
	mustRun(t, "-C", dir, "plugins", "add")
	if d := descriptorOf(t, dir); !strings.Contains(d, "plugins:\n  - source: default\n    include:\n      - plugins/quality") {
		t.Fatalf("descriptor:\n%s", d)
	}
	if got := lockPlugins(t, dir); len(got) != 1 || got[0].Name != "polaris-quality" {
		t.Fatalf("lock plugins = %+v", got)
	}
}

// A plugin from a git registry is restored from the content cache, without the
// network, like a skill.
func TestAPluginIsRestoredOfflineFromTheCache(t *testing.T) {
	url := gitRegistry(t, map[string]string{
		".claude-plugin/plugin.json": `{"name":"polaris-quality"}`,
		"scripts/gate.sh":            "v1\n",
		"README.md":                  "readme\n",
	})
	dir, _, _ := gitProject(t, url, "plugins:\n  - source: default\n    include: [.]\n")
	mustRun(t, "-C", dir, "sync")
	if err := os.RemoveAll(repoDir(url)); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, DefaultSkillsDir, "polaris-quality")); err != nil {
		t.Fatal(err)
	}
	mustRun(t, "-C", dir, "sync")
	if got := readFile(t, dir, DefaultSkillsDir, "polaris-quality", "scripts", "gate.sh"); got != "v1\n" {
		t.Fatalf("gate.sh = %q", got)
	}
}

// dependentFiles is pluginFiles with polaris-quality depending on a plugin
// published under a directory that is not its name, which depends on nothing.
func dependentFiles() map[string]string {
	files := pluginFiles()
	files["local-registry/plugins/quality/.claude-plugin/plugin.json"] =
		`{"name":"polaris-quality","types":"./types.d.ts","extensions":{"deep":["./extra/mod.ts"]},"skills":"./more","dependencies":["file-openers"]}`
	files["local-registry/plugins/openers/.claude-plugin/plugin.json"] = `{"name":"file-openers"}`
	files["local-registry/plugins/openers/hooks/hooks.json"] = `{"modules":["./register.ts"]}`
	return files
}

func TestPluginsAddAddsTheDependenciesOfAPlugin(t *testing.T) {
	fakeHome(t)
	dir := localProject(t, localDefault, dependentFiles())
	out := mustRun(t, "-C", dir, "plugins", "add", "--source", "default", "polaris-quality")
	if !strings.Contains(out, "added plugin default plugins/openers") {
		t.Fatalf("add does not say it added the dependency:\n%s", out)
	}
	if d := descriptorOf(t, dir); !strings.Contains(d, "      - plugins/quality\n") || !strings.Contains(d, "      - plugins/openers\n") {
		t.Fatalf("descriptor:\n%s", d)
	}
	if got := installed(t, dir, "file-openers"); !slices.Equal(got, []string{".claude-plugin/plugin.json", "hooks/hooks.json"}) {
		t.Fatalf("installed = %v", got)
	}
	if _, out := doctor(t, dir); strings.Contains(out, "plugin-dependency-missing") || strings.Contains(out, "depends on") {
		t.Fatalf("doctor reports an installed dependency:\n%s", out)
	}
	// Adding it again, or the dependency alone, is a no-op.
	mustRun(t, "-C", dir, "plugins", "add", "--source", "default", "polaris-quality", "file-openers")
	if d := descriptorOf(t, dir); strings.Count(d, "plugins/openers") != 1 {
		t.Fatalf("the dependency was declared twice:\n%s", d)
	}
}

func TestALongFormDependencyKeepsTheSourceOfItsPlugin(t *testing.T) {
	files := dependentFiles()
	acme := map[string]string{}
	for k, v := range files {
		if strings.HasPrefix(k, "local-registry/plugins/") {
			acme["acme-registry/"+strings.TrimPrefix(k, "local-registry/")] = v
		}
	}
	for k, v := range acme {
		files[k] = v
	}
	dir := localProject(t, "version: 1\nregistries:\n  default: ./local-registry\n  acme: ./acme-registry\n", files)
	makeExec(t, dir, "acme-registry", "plugins", "quality", "scripts", "gate.sh")
	mustRun(t, "-C", dir, "plugins", "add", "polaris-quality", "--source", "acme")
	if d := descriptorOf(t, dir); !strings.Contains(d, "source: acme") || !strings.Contains(d, "plugins/openers") {
		t.Fatalf("descriptor:\n%s", d)
	}
	if got := lockPlugins(t, dir); len(got) != 2 {
		t.Fatalf("lock plugins = %+v", got)
	}
}

func TestPluginsAddRefusesADependencyTheRegistryLacks(t *testing.T) {
	files := dependentFiles()
	delete(files, "local-registry/plugins/openers/.claude-plugin/plugin.json")
	delete(files, "local-registry/plugins/openers/hooks/hooks.json")
	dir := localProject(t, localDefault, files)
	before := descriptorOf(t, dir)
	code, _, errOut := run(t, "-C", dir, "plugins", "add", "--source", "default", "polaris-quality")
	if code != ExitConfig || !strings.Contains(errOut, `"file-openers"`) {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := descriptorOf(t, dir); got != before {
		t.Fatalf("descriptor changed:\n%s", got)
	}
}

func TestDoctorReportsAMissingDependency(t *testing.T) {
	fakeHome(t)
	dir := doctorProject(t, localDefault+"plugins:\n  - source: default\n    include: [plugins/quality]\n", dependentFiles())
	code, out := doctor(t, dir)
	if code == ExitOK || !strings.Contains(out, `depends on plugin "file-openers"`) || !strings.Contains(out, "souk plugins add file-openers") {
		t.Fatalf("doctor: exit = %d\n%s", code, out)
	}
}

func TestPluginsRmRefusesAPluginAnotherDependsOn(t *testing.T) {
	dir := localProject(t, localDefault, dependentFiles())
	mustRun(t, "-C", dir, "plugins", "add", "--source", "default", "polaris-quality")
	before := descriptorOf(t, dir)
	code, _, errOut := run(t, "-C", dir, "plugins", "rm", "file-openers")
	if code != ExitConfig || !strings.Contains(errOut, "required by") || !strings.Contains(errOut, "polaris-quality") {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := descriptorOf(t, dir); got != before {
		t.Fatalf("descriptor changed:\n%s", got)
	}
	mustRun(t, "-C", dir, "plugins", "rm", "polaris-quality", "file-openers")
	if d := descriptorOf(t, dir); strings.Contains(d, "plugins") {
		t.Fatalf("descriptor:\n%s", d)
	}
}
