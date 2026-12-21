package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The docs are the written record a user reads before declaring their first
// bundle, and scaffolds are gone from the tool. These tests keep the prose
// honest about that: the vocabulary of the retired design may not survive in a
// page a user reads as current, and the pages the bundle design owes the user
// have to carry the things that design decided.
//
// The pages are `docs/*.md` plus the README - one level, so a page added
// later is covered without touching this list. Two subdirectories fall outside
// it on purpose. `docs/proposals/` holds the design document the tool was
// built from, which argues *against* scaffolds by naming them. `docs/adr/` is
// a record of decisions as they were taken: an ADR that no longer holds is
// superseded, not rewritten, so its body keeps the vocabulary of its own time
// and only its header says so - which TestADRsThatNoLongerHoldSaySo checks.
func docsPages(t *testing.T) []string {
	t.Helper()
	pages, _ := filepath.Glob("../../docs/*.md")
	if len(pages) == 0 {
		t.Fatal("docs/*.md must exist")
	}
	return append(pages, "../../README.md")
}

// retiredVocabulary is the whole vocabulary of the design bundles replaced:
// one of these four words left in a page means the page still describes a tool
// that no longer exists.
var retiredVocabulary = regexp.MustCompile(`(?i)scaffold|values\.yaml|\.tmpl|on_conflict`)

func readDoc(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s must exist: %v", filepath.Base(path), err)
	}
	return string(b)
}

// TestDocsCarryNoScaffoldVocabulary is criterion P8: no page a user reads as
// current still refers to scaffolds, `values.yaml`, `.tmpl` or `on_conflict`.
func TestDocsCarryNoScaffoldVocabulary(t *testing.T) {
	// The one exemption: souk's own refusals name the retired keys, because
	// that is the message a user upgrading a descriptor will meet, and a page
	// that quotes one is documenting the present rather than the past.
	refusal := regexp.MustCompile(`is not a bundle key|is no longer a souk key`)
	for _, page := range docsPages(t) {
		body := readDoc(t, page)
		for i, line := range strings.Split(body, "\n") {
			if refusal.MatchString(line) {
				continue
			}
			if m := retiredVocabulary.FindString(line); m != "" {
				t.Errorf("%s:%d still speaks the retired design (%q): %s",
					filepath.Base(page), i+1, m, strings.TrimSpace(line))
			}
		}
	}
}

// TestDocsDescribeBundles is the other half: each page owes the bundle design
// the part of it a user meets there. A page may say more; it may not say less.
func TestDocsDescribeBundles(t *testing.T) {
	for _, tc := range []struct {
		page  string
		needs []string
	}{
		// P1, P2: the layout, the two zones, the description, the entry keys,
		// `resources_dir`, the aggregator, the marked block, the variables.
		{"../../docs/file-formats.md", []string{
			"bundles/", "Taskfile.yaml", "scripts/", "resources/", "README.md",
			"resources_dir", "excludes",
			".souk/bundles/Taskfile.yaml", "# souk:begin", "# souk:end",
			"SCRIPTS_DIR", "RESOURCES_DIR", "PROJECT_ROOT",
		}},
		// P3: the verbs.
		{"../../docs/commands.md", []string{
			"souk bundles ls", "souk bundles ls -a", "souk bundles add", "souk bundles rm",
			"souk harnesses ls", "souk harnesses add", "souk harnesses rm",
		}},
		// P4: zero to a `task -l` that lists a bundle's tasks.
		{"../../docs/getting-started.md", []string{
			"souk bundles add", "task -l", "projects:check",
		}},
		// P5: `--check` in CI, and what it can never fail on.
		{"../../docs/ci.md", []string{
			"sync --check", "resources_dir",
		}},
		// P6: the four accepted limits.
		{"../../docs/limits.md", []string{
			"Helm chart", "one taskfile", "dependencies between bundles", "# souk:begin",
		}},
	} {
		body := readDoc(t, tc.page)
		for _, want := range tc.needs {
			if !strings.Contains(body, want) {
				t.Errorf("%s does not mention %q", filepath.Base(tc.page), want)
			}
		}
	}
}

// TestSeedingConsequencesAreDocumented is criterion P7. A resource is written
// only when it is missing, and the three consequences of that are the ones a
// user meets in their own repository rather than in a test: a file added
// upstream arrives, a file deleted on purpose comes back, and a file renamed
// upstream lands beside the one it replaced, which stays.
func TestSeedingConsequencesAreDocumented(t *testing.T) {
	body := readDoc(t, "../../docs/file-formats.md") + readDoc(t, "../../docs/getting-started.md")
	for _, want := range []string{
		"added upstream", "comes back", "beside",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the seeding consequences do not say %q anywhere a user meets them", want)
		}
	}
}

// TestADRsThatNoLongerHoldSaySo keeps the exemption above honest: an ADR is
// left with the vocabulary of its own time only because its header declares it
// superseded. One that still names the retired design without saying it is
// superseded is a page a user can read as current.
func TestADRsThatNoLongerHoldSaySo(t *testing.T) {
	entries, err := os.ReadDir("../../docs/adr")
	if err != nil {
		t.Fatalf("docs/adr must exist: %v", err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		body := readDoc(t, filepath.Join("../../docs/adr", e.Name()))
		if !retiredVocabulary.MatchString(body) {
			continue
		}
		if !strings.Contains(body, "Superseded by") {
			t.Errorf("%s names the retired design but carries no `Superseded by` header", e.Name())
		}
	}
}

// TestDocsCarryNoLocalRegistryVocabulary is the same rule for the pattern
// ADR-0007 retired. A page that still tells a user to copy a resource into
// `./local-registry` is describing the shape souk had before `unmanaged:`, and
// following it now commits the same tree twice. The ADRs are outside
// docsPages, so the record of the decision keeps its own words.
func TestDocsCarryNoLocalRegistryVocabulary(t *testing.T) {
	retired := regexp.MustCompile(`(?i)local[ -]registry`)
	for _, page := range docsPages(t) {
		for i, line := range strings.Split(readDoc(t, page), "\n") {
			if m := retired.FindString(line); m != "" {
				t.Errorf("%s:%d still sends the user to a local registry (%q): %s",
					filepath.Base(page), i+1, m, strings.TrimSpace(line))
			}
		}
	}
}

// Souk 3.0.0 moved destinations from the descriptor to the machine's harnesses
// and kept managed resources out of git by default (ADR-0015). The tests below
// keep the pages a user reads as current on that model: SPEC.md included,
// CHANGELOG.md excluded, because the 3.0.0 entry has to name what it removed.
func harnessPages(t *testing.T) []string {
	return append(docsPages(t), "../../SPEC.md")
}

// TestDocsNameNoManagedDirKeys: `skills_dir` and `rules_dir` are refused by
// every command, so a page that still shows them teaches a descriptor that
// does not load.
func TestDocsNameNoManagedDirKeys(t *testing.T) {
	retired := regexp.MustCompile(`skills_dir|rules_dir`)
	for _, page := range harnessPages(t) {
		for i, line := range strings.Split(readDoc(t, page), "\n") {
			if m := retired.FindString(line); m != "" {
				t.Errorf("%s:%d still names %s: %s", filepath.Base(page), i+1, m, strings.TrimSpace(line))
			}
		}
	}
}

// TestDocsDoNotCommitByDefault: `commit:` defaults to false; no page may still
// say the managed tree goes into git unless the project asks for it.
func TestDocsDoNotCommitByDefault(t *testing.T) {
	retired := regexp.MustCompile(`(?i)managed resources are committed|committed by default|default true|committato \(default`)
	for _, page := range harnessPages(t) {
		for i, line := range strings.Split(readDoc(t, page), "\n") {
			if m := retired.FindString(line); m != "" {
				t.Errorf("%s:%d still commits managed resources by default (%q): %s",
					filepath.Base(page), i+1, m, strings.TrimSpace(line))
			}
		}
	}
}

// TestDocsDescribeHarnesses: each page owes the harness model the part of it a
// user meets there.
func TestDocsDescribeHarnesses(t *testing.T) {
	for _, tc := range []struct {
		page  string
		needs []string
	}{
		{"../../README.md", []string{
			".souk/local.yaml", "souk harnesses add", "commit_harnesses", "commit: true", "souk sync",
		}},
		{"../../docs/getting-started.md", []string{
			"git clone", "souk harnesses add codex", ".agents/skills", "skipped rule commit-style for codex",
		}},
		{"../../docs/file-formats.md", []string{
			".souk/local.yaml", "commit_harnesses", "commit: true", "custom", ".git/info/exclude", "/.souk/local.yaml",
		}},
		{"../../docs/commands.md", []string{
			"git rm -r --cached", "skipped plugin", "souk: info: skipped",
		}},
		{"../../docs/ci.md", []string{
			"commit: true", "commit_harnesses",
		}},
		{"../../docs/limits.md", []string{
			"does not load Claude Code plugins", "does not load rules",
		}},
		{"../../SPEC.md", []string{
			".souk/local.yaml", "commit_harnesses", "harness",
		}},
	} {
		body := readDoc(t, tc.page)
		for _, want := range tc.needs {
			if !strings.Contains(body, want) {
				t.Errorf("%s does not mention %q", filepath.Base(tc.page), want)
			}
		}
	}
	if strings.Contains(readDoc(t, "../../docs/limits.md"), "multi-target") {
		t.Error("limits.md still lists no multi-target: harnesses replaced it")
	}
}

// TestChangelogListsTheBreakingChangesOf300 is the one place the removed keys
// are named.
func TestChangelogListsTheBreakingChangesOf300(t *testing.T) {
	body := readDoc(t, "../../CHANGELOG.md")
	start := strings.Index(body, "\n## 3.0.0")
	if start < 0 {
		t.Fatal("CHANGELOG.md has no 3.0.0 entry")
	}
	entry := body[start+1:]
	if end := strings.Index(entry[1:], "\n## "); end >= 0 {
		entry = entry[:end+1]
	}
	for _, want := range []string{"### Breaking", "commit:", "skills_dir", "rules_dir", ".souk/local.yaml", "commit_harnesses", "souk harnesses"} {
		if !strings.Contains(entry, want) {
			t.Errorf("the 3.0.0 entry does not mention %q", want)
		}
	}
}
