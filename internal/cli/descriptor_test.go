package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const specExample = `# yaml-language-server: $schema=https://raw.githubusercontent.com/sourcesense/souk/main/souk.schema.json
version: 1

skills_dir: .claude/skills
rules_dir: .claude/rules

registries:
  default: github.com/sourcesense/claude-registry
  acme: github.com/acme/claude-registry
  local: ./local-registry

skills:
  - source: default
    include: [skills/golang-review]
  - source: acme
    ref: main
    include:
      - packages/db-migrations
      - packages/otel-tracing
  - source: github.com/mattpocock/skills
    ref: v2.1.0
    include: ["*"]
    exclude: ["packages/experimental-*"]
  - source: local
    include: [skills/my-hack]
  - source: acme
    include: [skills/golang-review]
    as: acme-golang-review

rules:
  - source: default
    include: [rules/golang]
  - source: default
    include: [rules/java]
  - source: acme
    include: [rules/sourcesense-deploy]
`

const minimal = "version: 1\nregistries:\n  default: github.com/sourcesense/claude-registry\n"

func parse(t *testing.T, body string) (*Descriptor, error) {
	t.Helper()
	return ParseDescriptor([]byte(body), t.TempDir())
}

func mustParse(t *testing.T, body string) *Descriptor {
	t.Helper()
	d, err := parse(t, body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return d
}

// wantConfigError asserts exit 2 and that the message mentions each substring.
func wantConfigError(t *testing.T, err error, must ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error")
	}
	if code := codeOf(err); code != ExitConfig {
		t.Fatalf("exit = %d, want %d (%v)", code, ExitConfig, err)
	}
	for _, s := range must {
		if !strings.Contains(err.Error(), s) {
			t.Fatalf("message %q does not mention %q", err.Error(), s)
		}
	}
}

func TestSpecExampleLoads(t *testing.T) {
	d := mustParse(t, specExample)
	if d.SkillsDir != ".claude/skills" || d.RulesDir != ".claude/rules" {
		t.Fatalf("dirs = %q %q", d.SkillsDir, d.RulesDir)
	}
	res, err := d.Resources()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range res {
		names = append(names, r.Type+":"+r.Name)
	}
	want := []string{
		"skill:golang-review", "skill:db-migrations", "skill:otel-tracing",
		"skill:my-hack", "skill:acme-golang-review",
		"rule:golang", "rule:java", "rule:sourcesense-deploy",
	}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("resources = %v\nwant %v", names, want)
	}
	if d.Deferred(nil) != 1 {
		t.Fatalf("deferred = %d, want 1 (the ['*'] entry)", d.Deferred(nil))
	}
}

// A short-form entry names no registry, so it is refused, and the refusal
// spells the long form it should have been written in.
func TestShortFormEntryIsRefusedWithTheLongForm(t *testing.T) {
	for _, c := range []struct{ section, name, path string }{
		{"skills", "golang-review", "skills/golang-review"},
		{"rules", "golang", "rules/golang"},
		{"plugins", "toolbox", "plugins/toolbox"},
	} {
		_, err := parse(t, minimal+c.section+":\n  - "+c.name+"\n")
		wantConfigError(t, err, DescriptorName+":5:", c.name, "source: default", c.path, "souk doctor --fix")
	}
}

// A bundle without `source:` names no registry either: it is refused the same
// way, with the source it should carry.
func TestBundleWithoutSourceIsRefusedWithTheLongForm(t *testing.T) {
	_, err := parse(t, minimal+"bundles:\n  - name: release\n")
	wantConfigError(t, err, DescriptorName+":5:", "release", "source: default", "souk doctor --fix")
}

// `default` is an alias like any other: a descriptor may leave it out.
func TestDescriptorWithoutDefaultAliasLoads(t *testing.T) {
	mustParse(t, "version: 1\nregistries:\n  local: ./local-registry\n"+
		"skills:\n  - source: local\n    include: [skills/reviewer]\n")
	mustParse(t, "version: 1\nregistries: {}\n")
}

// A `/`-less path is only a bare name on a registry that follows the
// convention, so it is the sync, which has read the registry, that refuses it.
func TestBareNameInIncludeOnAConventionalRegistryIsExitTwo(t *testing.T) {
	dir := localProject(t, localDefault+"skills:\n  - source: default\n    include: [golang-review]\n", map[string]string{
		"local-registry/skills/golang-review/SKILL.md": "---\nname: golang-review\n---\ng\n",
	})
	code, _, errOut := run(t, "-C", dir, "sync")
	if code != ExitConfig || !strings.Contains(errOut, "bare name") ||
		!strings.Contains(errOut, "skills/golang-review") {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
}

// exclude matches the way include does: a pattern without a `/` also matches
// the resource name.
func TestBareNameInExcludeDropsByName(t *testing.T) {
	d := mustParse(t, minimal+"skills:\n  - source: default\n    include: [skills/*]\n    exclude: [golang-review]\n")
	rs, err := d.ResourcesWith(func(Entry, Source) ([]match, error) {
		return []match{{path: "skills/golang-review"}, {path: "skills/other"}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 1 || rs[0].Path != "skills/other" {
		t.Fatalf("resources = %+v", rs)
	}
}

func TestExcludeFiltersTheResultOfInclude(t *testing.T) {
	d := mustParse(t, minimal+
		"skills:\n  - source: default\n    include: [skills/a, skills/b]\n    exclude: [skills/b]\n")
	res, _ := d.Resources()
	if len(res) != 1 || res[0].Name != "a" {
		t.Fatalf("resources = %+v", res)
	}
}

func TestExcludeEmptyingTheIncludeIsExitTwo(t *testing.T) {
	_, err := parse(t, minimal+"skills:\n  - source: default\n    include: [skills/a]\n    exclude: [skills/a]\n")
	wantConfigError(t, err, "selects nothing")
}

func TestRulePathMayNotNameAFile(t *testing.T) {
	_, err := parse(t, minimal+"rules:\n  - source: default\n    include: [rules/golang/gofmt.md]\n")
	wantConfigError(t, err, "rules/golang/gofmt", "directory")
}

func TestNameDefaultsToTheLastPathComponent(t *testing.T) {
	d := mustParse(t, minimal+
		"skills:\n  - source: default\n    include: [packages/nested/db-migrations]\n"+
		"rules:\n  - source: default\n    include: [rules/deep/golang]\n")
	res, _ := d.Resources()
	if res[0].Name != "db-migrations" || res[1].Name != "golang" {
		t.Fatalf("names = %q %q", res[0].Name, res[1].Name)
	}
}

func TestNameCollisionIsExitTwoCaseInsensitive(t *testing.T) {
	_, err := parse(t, "version: 1\nregistries:\n  default: github.com/x/y\n  acme: github.com/acme/r\n"+
		"skills:\n  - source: default\n    include: [skills/golang-review]\n  - source: acme\n    include: [skills/Golang-Review]\n")
	wantConfigError(t, err, "github.com/acme/r", "skills/Golang-Review", "skills/golang-review", "as")
}

func TestCollisionAcrossTypesIsAllowed(t *testing.T) {
	mustParse(t, minimal+"skills:\n  - source: default\n    include: [skills/golang]\nrules:\n  - source: default\n    include: [rules/golang]\n")
}

func TestAsRequiresExactlyOneLiteralPath(t *testing.T) {
	for _, body := range []string{
		"skills:\n  - source: default\n    include: [skills/a, skills/b]\n    as: one\n",
		"skills:\n  - source: default\n    include: [skills/*]\n    as: one\n",
	} {
		_, err := parse(t, minimal+body)
		wantConfigError(t, err, "as", "exactly one path")
	}
}

func TestAsTakesPartInCollisionDetection(t *testing.T) {
	_, err := parse(t, minimal+"skills:\n  - source: default\n    include: [skills/golang-review]\n"+
		"  - source: default\n    include: [skills/other]\n    as: Golang-Review\n")
	wantConfigError(t, err, "declared twice")
}

func TestAsMustBeAValidResourceName(t *testing.T) {
	_, err := parse(t, minimal+"skills:\n  - source: default\n    include: [skills/a]\n    as: nested/name\n")
	wantConfigError(t, err, "not a valid")
}

func TestCanonicalGit(t *testing.T) {
	same := []string{
		"github.com/acme/repo",
		"https://github.com/acme/repo",
		"https://user:token@GitHub.com/acme/repo.git",
		"git@github.com:acme/repo.git",
		"ssh://git@github.com/acme/repo/",
	}
	for _, s := range same {
		if got := CanonicalGit(s); got != "github.com/acme/repo" {
			t.Fatalf("CanonicalGit(%q) = %q", s, got)
		}
	}
	if got := CanonicalGit("ssh://git@Host:2222/Org/Repo.git"); got != "host:2222/Org/Repo" {
		t.Fatalf("port/case = %q", got)
	}
}

func TestPathSourceIsRelativeToTheRootAndAbsoluteIsExitTwo(t *testing.T) {
	d := mustParse(t, "version: 1\nregistries:\n  default: github.com/x/y\n  local: ./local-registry\n"+
		"skills:\n  - source: local\n    include: [skills/a]\n")
	res, _ := d.Resources()
	if !res[0].Source.IsPath() || res[0].Source.Dir != "local-registry" {
		t.Fatalf("source = %+v", res[0].Source)
	}
	_, err := parse(t, minimal+"skills:\n  - source: /abs/registry\n    include: [skills/a]\n")
	wantConfigError(t, err, "absolute")
}

func TestRefOnAPathSourceIsExitTwo(t *testing.T) {
	_, err := parse(t, minimal+"skills:\n  - source: ./local\n    ref: main\n    include: [skills/a]\n")
	wantConfigError(t, err, "ref")
}

func TestManagedDirsDefaultAndValidate(t *testing.T) {
	d := mustParse(t, minimal)
	if d.SkillsDir != DefaultSkillsDir || d.RulesDir != DefaultRulesDir {
		t.Fatalf("defaults = %q %q", d.SkillsDir, d.RulesDir)
	}
	d = mustParse(t, minimal+"skills_dir: agents/skills\nrules_dir: agents/rules\n")
	if d.SkillsDir != "agents/skills" || d.RulesDir != "agents/rules" {
		t.Fatalf("dirs = %q %q", d.SkillsDir, d.RulesDir)
	}
	for _, bad := range []string{"skills_dir: /abs\n", "rules_dir: ../outside\n"} {
		_, err := parse(t, minimal+bad)
		wantConfigError(t, err)
	}
}

// The rendering regime is gone, and a descriptor written against it is refused
// by name rather than as an unknown key: `scaffolds:` has a successor to point
// at, and `vars:` had nothing left to feed.
func TestRetiredRenderingKeysAreExitTwo(t *testing.T) {
	_, err := parse(t, minimal+"scaffolds:\n  - discovery\n")
	wantConfigError(t, err, "scaffolds", "bundles:")
	_, err = parse(t, minimal+"vars:\n  ci: jenkins\n")
	wantConfigError(t, err, "vars", "not templated")
}

func TestUnknownKeysAreExitTwo(t *testing.T) {
	cases := []string{
		"presets:\n  - go-service\n",
		"skills:\n  - source: default\n    includes: [skills/a]\n",
	}
	for _, body := range cases {
		_, err := parse(t, minimal+body)
		wantConfigError(t, err, "unknown key")
	}
}

func TestDuplicateTopLevelKeyIsExitTwo(t *testing.T) {
	_, err := parse(t, minimal+"registries:\n  acme: github.com/acme/r\n")
	wantConfigError(t, err, "twice", "registries")
}

func TestUnrecognisedVersionIsExitTwo(t *testing.T) {
	_, err := parse(t, "version: 2\nregistries:\n  default: github.com/x/y\n")
	wantConfigError(t, err, "update souk")
}

func TestLoadDescriptorReadsTheRoot(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, DescriptorName), []byte(specExample), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDescriptor(dir); err != nil {
		t.Fatal(err)
	}
}

// A path registry written as `./x` is not an alias of `x`: the parenthetical
// names a genuine alias, so it compares the canonicalised text.
func TestSourceStringHidesNormalisationAndKeepsRealAliases(t *testing.T) {
	d := mustParse(t, "version: 1\nregistries:\n  default: github.com/x/y\n  local: ./local-registry\n")
	cases := []struct{ text, want string }{
		{"./team-registry", "team-registry"},
		{"./team-registry/", "team-registry"},
		{"./a/../team-registry", "team-registry"},
		{"local", "local-registry (alias local)"},
		{"github.com/x/y", "github.com/x/y"},
		{"https://github.com/x/y.git", "github.com/x/y"},
		{"default", "github.com/x/y (alias default)"},
	}
	for _, tc := range cases {
		src, err := d.source(tc.text, 0)
		if err != nil {
			t.Fatalf("source(%q): %v", tc.text, err)
		}
		if got := src.String(); got != tc.want {
			t.Fatalf("source(%q).String() = %q, want %q", tc.text, got, tc.want)
		}
	}
}

// The messages a new user meets name a `./`-prefixed path registry bare: the
// directory is not an alias of itself.
func TestPathRegistryIsNamedBareInTheMessagesItAppearsIn(t *testing.T) {
	noAlias := func(t *testing.T, what, msg string) {
		t.Helper()
		if strings.Contains(msg, "(alias") {
			t.Fatalf("%s presents the directory as an alias of itself: %q", what, msg)
		}
		if !strings.Contains(msg, "local-registry") && !strings.Contains(msg, "loose-repo") {
			t.Fatalf("%s does not name the registry: %q", what, msg)
		}
	}

	t.Run("missing selection", func(t *testing.T) {
		notty(t)
		dir := localProject(t, localDefault, map[string]string{
			"loose-repo/packages/x/SKILL.md": "---\nname: x\n---\nx\n",
		})
		code, _, errOut := run(t, "-C", dir, "skills", "add", "--source", "./loose-repo")
		if code != ExitConfig {
			t.Fatalf("exit = %d (%q)", code, errOut)
		}
		noAlias(t, "the missing-selection error", errOut)
	})

	t.Run("include matches nothing", func(t *testing.T) {
		dir := localProject(t, localDefault+"skills:\n  - source: ./local-registry\n    include: [skills/nope-*]\n",
			map[string]string{"local-registry/skills/alpha/SKILL.md": "---\nname: alpha\n---\na\n"})
		code, _, errOut := run(t, "-C", dir, "sync")
		if code != ExitConfig {
			t.Fatalf("exit = %d (%q)", code, errOut)
		}
		noAlias(t, "the empty-include error", errOut)
	})

	t.Run("duplicate name", func(t *testing.T) {
		_, err := parse(t, localDefault+"skills:\n  - source: ./local-registry\n    include: [skills/alpha]\n"+
			"  - source: ./local-registry\n    include: [nested/alpha]\n")
		wantConfigError(t, err, "declared twice")
		noAlias(t, "the name-collision error", err.Error())
	})
}

// An absolute-path source reached through an alias no entry declares is
// refused at the alias's own line in `registries:`, never at `:0`; a refusal
// an entry raises keeps citing that entry's line.
func TestAbsoluteAliasSourceCitesTheRegistriesLine(t *testing.T) {
	const registries = "version: 1\nregistries:\n  default: ./reg\n  abs2: /tmp/absreg\n"
	d := mustParse(t, registries)
	if got := d.Registries["abs2"].Line; got != 4 {
		t.Fatalf("Registries[abs2].Line = %d, want 4", got)
	}
	_, err := d.source("abs2", 0)
	wantConfigError(t, err, DescriptorName+":4:", "absolute path")

	_, err = parse(t, registries+"skills:\n  - source: abs2\n    include: [skills/zz]\n")
	wantConfigError(t, err, DescriptorName+":6:", "absolute path")

	// A source typed on the command line is written in no file, so it is
	// refused without a citation rather than at a line the descriptor lacks.
	_, err = d.source("/tmp/absreg", 0)
	wantConfigError(t, err, "absolute path")
	if strings.Contains(err.Error(), DescriptorName) {
		t.Fatalf("command-line source blames the descriptor: %q", err)
	}
}

// A bare `host/org/repo` is a git source everywhere it is accepted, and the
// url handed to `git` is the `https://` form of it; every other spelling
// reaches `git` exactly as written, and the canonical identity never moves.
func TestBareHostPathSourceFetchesOverHTTPS(t *testing.T) {
	d := mustParse(t, "version: 1\nregistries:\n  default: github.com/acme/repo\n"+
		"skills:\n  - source: default\n    include: [skills/a]\n")
	res, err := d.Resources()
	if err != nil {
		t.Fatalf("Resources: %v", err)
	}
	src := res[0].Source
	if src.IsPath() {
		t.Fatalf("bare host/path classified as a path: %+v", src)
	}
	if src.Git != "github.com/acme/repo" {
		t.Fatalf("identity = %q", src.Git)
	}
	if src.Fetch != "https://github.com/acme/repo" {
		t.Fatalf("fetch url = %q", src.Fetch)
	}
	// A bare source an entry writes itself is no alias: the diagnostic stays
	// unadorned, exactly as it is for the `https://` spelling.
	bare, err := d.source("github.com/acme/repo", 0)
	if err != nil {
		t.Fatalf("source: %v", err)
	}
	if got := bare.String(); got != "github.com/acme/repo" {
		t.Fatalf("String() = %q", got)
	}

	untouched := []string{
		"https://github.com/acme/repo",
		"https://user:token@github.com/acme/repo.git",
		"ssh://git@github.com/acme/repo",
		"git@github.com:acme/repo.git",
	}
	for _, s := range untouched {
		got, err := d.source(s, 0)
		if err != nil {
			t.Fatalf("source(%q): %v", s, err)
		}
		if got.Fetch != s {
			t.Fatalf("source(%q).Fetch = %q, want it untouched", s, got.Fetch)
		}
	}
}

// --- bundles ---------------------------------------------------------------

func TestBundleEntryAcceptsExactlyItsKeys(t *testing.T) {
	d := mustParse(t, specExample+"\nbundles:\n  - name: release\n    source: default\n"+
		"  - name: projects\n    source: acme\n    ref: main\n    include: [bundles/projects]\n    as: proj\n    excludes: [release:version]\n")
	if len(d.Bundles) != 2 {
		t.Fatalf("got %d bundles", len(d.Bundles))
	}
	if got := d.Bundles[1]; got.Name != "projects" || got.Source != "acme" || got.Ref != "main" ||
		!reflect.DeepEqual(got.Include, []string{"bundles/projects"}) || got.As != "proj" ||
		!reflect.DeepEqual(got.Excludes, []string{"release:version"}) {
		t.Fatalf("entry = %+v", got)
	}
	res, err := d.Resources()
	if err != nil {
		t.Fatal(err)
	}
	var bundles []string
	for _, r := range res {
		if r.Type == TypeBundle {
			bundles = append(bundles, r.Name+" "+r.Path)
		}
	}
	// A bundle with no include sits where the convention puts it; `as` renames
	// the installed bundle and leaves the registry path alone.
	want := []string{"release bundles/release", "proj bundles/projects"}
	if !reflect.DeepEqual(bundles, want) {
		t.Fatalf("bundles = %v, want %v", bundles, want)
	}
}

func TestBundleEntryRejectsAnyOtherKey(t *testing.T) {
	_, err := parse(t, minimal+"bundles:\n  - name: release\n    source: default\n    exclude: [a]\n")
	wantConfigError(t, err, "exclude", "name, source, ref, include, as, excludes")
}

func TestBundleEntryRejectsTheRenderingKeys(t *testing.T) {
	_, err := parse(t, minimal+"bundles:\n  - name: release\n    source: default\n    vars: {a: 1}\n")
	wantConfigError(t, err, "vars", "not templated")
	_, err = parse(t, minimal+"bundles:\n  - name: release\n    source: default\n    on_conflict: overwrite\n")
	wantConfigError(t, err, "on_conflict", "zones decide what is overwritten")
}

func TestBundleIncludeIsOneLiteralPath(t *testing.T) {
	_, err := parse(t, minimal+"bundles:\n  - name: release\n    source: default\n    include: [bundles/a, bundles/b]\n")
	wantConfigError(t, err, "include", "one")
	_, err = parse(t, minimal+"bundles:\n  - name: release\n    source: default\n    include: [bundles/*]\n")
	wantConfigError(t, err, "include", "one")
	_, err = parse(t, minimal+"bundles:\n  - name: release\n    source: default\n    include: [release]\n")
	wantConfigError(t, err, "bare name", "bundles/release")
}

func TestBundleExcludesEmptyIsTheSameAsAbsent(t *testing.T) {
	with := mustParse(t, minimal+"bundles:\n  - name: release\n    source: default\n    excludes: []\n")
	without := mustParse(t, minimal+"bundles:\n  - name: release\n    source: default\n")
	if !reflect.DeepEqual(with.Bundles[0].Excludes, without.Bundles[0].Excludes) {
		t.Fatalf("%v != %v", with.Bundles[0].Excludes, without.Bundles[0].Excludes)
	}
}

func TestBundleNeedsAName(t *testing.T) {
	_, err := parse(t, minimal+"bundles:\n  - source: default\n    include: [bundles/release]\n")
	wantConfigError(t, err, "name")
	_, err = parse(t, minimal+"bundles:\n  - release\n")
	wantConfigError(t, err, "mapping")
}

func TestResourcesDirDefaultsToResources(t *testing.T) {
	if got := mustParse(t, minimal).ResourcesDir; got != DefaultResourcesDir {
		t.Fatalf("resources_dir = %q, want %q", got, DefaultResourcesDir)
	}
	if got := mustParse(t, minimal+"resources_dir: deploy/res\n").ResourcesDir; got != "deploy/res" {
		t.Fatalf("resources_dir = %q", got)
	}
}

func TestResourcesDirIsValidatedLikeTheOtherManagedDirs(t *testing.T) {
	for body, want := range map[string]string{
		"resources_dir: /abs\n":       "absolute",
		"resources_dir: ../outside\n": "escapes the project root",
		"resources_dir: \"\"\n":       "non-empty",
	} {
		_, err := parse(t, minimal+body)
		wantConfigError(t, err, "resources_dir", want)
	}
}

// An alias is a source, or a source plus the channel every entry naming it
// tracks. Both forms parse, and the short one keeps meaning what it meant.
func TestARegistryAliasTakesAChannel(t *testing.T) {
	d := mustParse(t, "version: 1\nregistries:\n"+
		"  default: github.com/acme/reg\n"+
		"  edge:\n    source: github.com/acme/reg\n    ref: develop\n")
	if got := d.Registries[DefaultAlias]; got.Source != "github.com/acme/reg" || got.Ref != "" {
		t.Fatalf("default = %+v", got)
	}
	if got := d.Registries["edge"]; got.Ref != "develop" {
		t.Fatalf("edge = %+v", got)
	}
	src, err := d.source("edge", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := gitRef(src, ""); got != "develop" {
		t.Fatalf("gitRef = %q, want develop", got)
	}
	if got := gitRef(src, "v1.0.0"); got != "v1.0.0" {
		t.Fatalf("an entry's own ref lost to the channel: %q", got)
	}
	plain, err := d.source(DefaultAlias, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := gitRef(plain, ""); got != DefaultRef {
		t.Fatalf("an alias with no channel = %q, want %s", got, DefaultRef)
	}
}

// A path registry is committed with the project and has no revision, so it has
// no channel either - the same refusal an entry gets.
func TestAChannelOnAPathRegistryIsRefused(t *testing.T) {
	_, err := parse(t, "version: 1\nregistries:\n  default: ./reg\n"+
		"  local:\n    source: ./other\n    ref: develop\n")
	wantConfigError(t, err, DescriptorName+":4:", "path registry and has no ref")
}

// The long form is closed, and an alias must say where it points.
func TestTheRegistryLongFormIsClosed(t *testing.T) {
	_, err := parse(t, "version: 1\nregistries:\n  default: github.com/acme/reg\n"+
		"  edge:\n    source: github.com/acme/reg\n    branch: develop\n")
	wantConfigError(t, err, DescriptorName+":6:", "unknown key", "branch", "source, ref")

	_, err = parse(t, "version: 1\nregistries:\n  default: github.com/acme/reg\n  edge:\n    ref: develop\n")
	wantConfigError(t, err, "declares no source")

	_, err = parse(t, "version: 1\nregistries:\n  default: github.com/acme/reg\n  edge: [a, b]\n")
	wantConfigError(t, err, "must be a source, or a mapping of source, ref")
}

func TestUnmanagedRefusesWhatItCannotResolveToOneDirectory(t *testing.T) {
	for name, body := range map[string]string{
		"a glob":              minimal + "unmanaged:\n  - skills/local-*\n",
		"a bare name":         minimal + "unmanaged:\n  - my-hack\n",
		"a bundle":            minimal + "unmanaged:\n  - bundles/release\n",
		"a nested path":       minimal + "unmanaged:\n  - skills/a/b\n",
		"a mapping":           minimal + "unmanaged:\n  - name: my-hack\n",
		"a repeated entry":    minimal + "unmanaged:\n  - skills/a\n  - skills/a\n",
		"a resource declared": minimal + "skills:\n  - source: default\n    include: [skills/alpha]\nunmanaged:\n  - skills/alpha\n",
	} {
		if _, err := ParseDescriptor([]byte(body), t.TempDir()); err == nil {
			t.Fatalf("%s should not parse", name)
		}
	}
}

func TestUnmanagedParses(t *testing.T) {
	d, err := ParseDescriptor([]byte(minimal+"unmanaged:\n  - skills/my-hack\n  - rules/house-style\n"), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Unmanaged) != 2 {
		t.Fatalf("unmanaged = %v", d.Unmanaged)
	}
	if typ, name := unmanagedType(d.Unmanaged[1]); typ != TypeRule || name != "house-style" {
		t.Fatalf("second entry = %s %q", typ, name)
	}
}
