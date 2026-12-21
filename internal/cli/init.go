package cli

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Default managed destinations (SPEC section 2): Claude Code's skill and rule
// directories, and resources_dir, overridable in the descriptor, which init
// does not write.
// resources_dir is where a bundle seeds its resources: they are the project's
// own files, which is why it defaults outside .claude/.
const (
	DefaultSkillsDir    = ".claude/skills"
	DefaultRulesDir     = ".claude/rules"
	DefaultResourcesDir = "resources"
)

// DefaultPresetEnv names the preset init applies, in place of the default
// preset, on every init on the machine; --preset wins over it.
const DefaultPresetEnv = "SOUK_DEFAULT_PRESET"

// defaultPresetBase is where souk publishes its own repository raw; tests
// point it at a local server.
var defaultPresetBase = "https://raw.githubusercontent.com/sourcesense/souk/"

// releaseVersion is a version a release tag carries: GoReleaser strips the v.
var releaseVersion = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$`)

// defaultPreset is the default preset at the tag matching the binary's
// version, or on main for an untagged build.
func defaultPreset() string {
	tag := "main"
	if releaseVersion.MatchString(Version) {
		tag = "v" + Version
	}
	return defaultPresetBase + tag + "/presets/default.yaml"
}

const descriptorTemplate = `# yaml-language-server: $schema=%s
version: 1

registries: {}
`

type initData struct {
	Descriptor  string `json:"descriptor"`
	SkillsFound int    `json:"skills_found"`
	RulesFound  int    `json:"rules_found"`
}

func runInit(g Globals, args []string, r *Reporter) error {
	var presets []string
	noPreset := false
	for i := 0; i < len(args); i++ {
		name, inline, hasInline := strings.Cut(args[i], "=")
		switch {
		case name == "--preset":
			v := inline
			if !hasInline {
				if i+1 >= len(args) {
					return errf(ExitConfig, "invalid-flag", "flag --preset needs a value")
				}
				i++
				v = args[i]
			}
			presets = append(presets, v)
		case args[i] == "--no-preset":
			noPreset = true
		default:
			return errf(ExitConfig, "unexpected-argument", "init takes no arguments, got %s", args[i])
		}
	}
	switch {
	case noPreset && len(presets) > 0:
		return errf(ExitConfig, "invalid-flag", "--no-preset and --preset exclude each other")
	case noPreset:
	case len(presets) > 0:
	case os.Getenv(DefaultPresetEnv) != "":
		presets = []string{os.Getenv(DefaultPresetEnv)}
	default:
		presets = []string{defaultPreset()}
	}
	if len(presets) > 0 && !isPresetLocation(presets[0]) {
		return errf(ExitConfig, "preset-name-on-fresh-project",
			"a new project declares no registry, so the preset %q has nowhere to be looked up; give its location:\n"+
				"         -> a file in a git repository: <git-url>//<path>@<ref>\n"+
				"         -> a raw file: https://...",
			presets[0])
	}
	dir, err := startDir(g)
	if err != nil {
		return err
	}
	if root, err := FindRoot(dir); err == nil {
		return errf(ExitConfig, "already-initialised",
			"%s already exists in %s", DescriptorName, root)
	}

	path := filepath.Join(dir, DescriptorName)
	body := fmt.Sprintf(descriptorTemplate, SchemaURL)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		return errf(ExitConfig, "write-failed", "cannot write %s: %v", path, err)
	}

	r.Verbosef("project root: %s", dir)
	skills := countSkills(filepath.Join(dir, filepath.FromSlash(DefaultSkillsDir)))
	rules := countRules(filepath.Join(dir, filepath.FromSlash(DefaultRulesDir)))
	r.SetData(initData{Descriptor: path, SkillsFound: skills, RulesFound: rules})
	r.Printf("Created %s", DescriptorName)
	r.Printf("Found %s and %s already under %s and %s; souk does not adopt them.",
		plural(skills, "skill"), plural(rules, "rule"), DefaultSkillsDir, DefaultRulesDir)
	r.Printf("Run `souk doctor` to see what to do with them.")
	if len(presets) == 0 {
		return nil
	}
	// init --preset is init plus apply: the descriptor exists by now, so apply
	// finds the project root the same way every other command does.
	r.SetCommand("init")
	err = applyPresets(g, presets, false, false, true, r)
	if err != nil {
		// One command, one outcome: a preset that does not apply leaves no
		// half-initialised project behind, so the corrected retry is not
		// refused as already-initialised.
		os.Remove(path)
		r.Diag(Diagnostic{Level: LevelWarning, Code: "init-rolled-back", Message: fmt.Sprintf(
			"nothing was applied, so the %s this init wrote was removed", DescriptorName)})
	}
	return err
}

// isAbsSource reports whether a path source is rooted, on either separator.
func isAbsSource(s string) bool {
	return filepath.IsAbs(s) || strings.HasPrefix(filepath.ToSlash(s), "/")
}

func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	if s, ok := strings.CutSuffix(noun, "y"); ok { // "entry" -> "entries"
		noun = s + "ie"
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// countSkills counts the directories directly under dir: a skill is a directory.
func countSkills(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() {
			n++
		}
	}
	return n
}

// countRules counts the .md files under dir, recursively, like Claude Code's
// own scan of the rules directory.
func countRules(dir string) int {
	n := 0
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && strings.EqualFold(filepath.Ext(d.Name()), ".md") {
			n++
		}
		return nil
	})
	return n
}
