package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// LocalName is the machine's own file under the project: which harnesses this
// clone materialises for. It is never committed.
const LocalName = ".souk/local.yaml"

// AgentsSkillsDir is the skill directory most harnesses share: the first
// tie-break of the covering rule.
const AgentsSkillsDir = ".agents/skills"

// harness is one row of the harness table: the project directories it loads
// skills from, the one it loads rules from (empty: it loads none), and whether
// it loads Claude Code plugins. home and homeRules are the same directories
// under the user's home, slash separated and relative to it: souk only reads
// them, to find what shadows a project resource. own is the project directory
// that belongs to the harness alone, empty when it has none: in a registry,
// discovery skips it.
type harness struct {
	name      string
	skills    []string
	rules     string
	plugins   bool
	home      []string
	homeRules string
	own       string
}

// harnessTable is every harness souk knows. Adding a harness is one row.
var harnessTable = []harness{
	{name: "claude", skills: []string{DefaultSkillsDir}, rules: DefaultRulesDir, plugins: true,
		home: []string{".claude/skills"}, homeRules: ".claude/rules", own: ".claude"},
	{name: "codex", skills: []string{AgentsSkillsDir},
		home: []string{".agents/skills"}, own: ".agents"},
	{name: "cursor", skills: []string{AgentsSkillsDir, DefaultSkillsDir, ".cursor/skills"},
		home: []string{".cursor/skills", ".agents/skills", ".claude/skills"}, own: ".cursor"},
	{name: "copilot", skills: []string{AgentsSkillsDir, DefaultSkillsDir, ".github/skills"},
		home: []string{".copilot/skills", ".agents/skills"}, own: ".github/skills"},
	{name: "opencode", skills: []string{AgentsSkillsDir, DefaultSkillsDir, ".opencode/skills"},
		home: []string{".config/opencode/skills", ".claude/skills", ".agents/skills"}, own: ".opencode"},
	{name: "gemini", skills: []string{AgentsSkillsDir, ".gemini/skills"},
		home: []string{".gemini/skills", ".agents/skills"}, own: ".gemini"},
	{name: "devin", skills: []string{AgentsSkillsDir, ".devin/skills"},
		home: []string{".config/devin/skills", ".agents/skills"}, own: ".devin"},
	{name: "amp", skills: []string{AgentsSkillsDir, DefaultSkillsDir},
		home: []string{".config/agents/skills", ".agents/skills", ".claude/skills"}},
}

func harnessNames() []string {
	var out []string
	for _, h := range harnessTable {
		out = append(out, h.name)
	}
	return out
}

func lookupHarness(name string) (harness, bool) {
	for _, h := range harnessTable {
		if h.name == name {
			return h, true
		}
	}
	return harness{}, false
}

// defaultHarnesses is what a machine without `.souk/local.yaml` uses: Claude
// Code alone, the souk 2.x behaviour.
func defaultHarnesses() []harness {
	h, _ := lookupHarness("claude")
	return []harness{h}
}

// loadHarnesses reads the machine's harnesses from `.souk/local.yaml`. An
// absent or empty file, or an empty list, is `[claude]`.
func loadHarnesses(root string) ([]harness, error) {
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(LocalName)))
	if os.IsNotExist(err) {
		return defaultHarnesses(), nil
	}
	if err != nil {
		return nil, errf(ExitConfig, "local-unreadable", "cannot read %s: %v", LocalName, err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, errf(ExitConfig, "invalid-yaml", "%s is not valid YAML: %v", LocalName, err)
	}
	if len(doc.Content) == 0 {
		return defaultHarnesses(), nil
	}
	top := doc.Content[0]
	if top.Kind != yaml.MappingNode {
		return nil, errf(ExitConfig, "invalid-local", "%s:%d: %s must be a mapping", LocalName, top.Line, LocalName)
	}
	var out []harness
	for i := 0; i+1 < len(top.Content); i += 2 {
		key, val := top.Content[i], top.Content[i+1]
		if key.Value != "harnesses" {
			return nil, errf(ExitConfig, "unknown-key", "%s:%d: unknown key %q; the only key is harnesses",
				LocalName, key.Line, key.Value)
		}
		if val.Kind != yaml.SequenceNode {
			return nil, errf(ExitConfig, "invalid-local", "%s:%d: harnesses must be a list of names: %s",
				LocalName, val.Line, strings.Join(harnessNames(), ", "))
		}
		for _, n := range val.Content {
			if n.Kind == yaml.MappingNode {
				h, err := customHarness(n)
				if err != nil {
					return nil, err
				}
				if slices.ContainsFunc(out, func(o harness) bool { return o.name == h.name }) {
					return nil, errf(ExitConfig, "invalid-local", "%s:%d: harness %q is declared twice", LocalName, n.Line, h.name)
				}
				out = append(out, h)
				continue
			}
			h, ok := lookupHarness(n.Value)
			if n.Kind != yaml.ScalarNode || !ok {
				return nil, errf(ExitConfig, "unknown-harness", "%s:%d: unknown harness %q; valid names are %s, or a custom mapping with name, skills and rules",
					LocalName, n.Line, n.Value, strings.Join(harnessNames(), ", "))
			}
			if !slices.ContainsFunc(out, func(o harness) bool { return o.name == h.name }) {
				out = append(out, h)
			}
		}
	}
	if len(out) == 0 {
		return defaultHarnesses(), nil
	}
	return out, nil
}

// customHarness reads a `{name, skills, rules}` mapping of `.souk/local.yaml`:
// a harness that names its own directories. Its name may not be one of the
// table's, and without `rules` it loads none.
func customHarness(n *yaml.Node) (harness, error) {
	var h harness
	for i := 0; i+1 < len(n.Content); i += 2 {
		key, val := n.Content[i], n.Content[i+1]
		var err error
		switch key.Value {
		case "name":
			h.name = val.Value
			if _, table := lookupHarness(h.name); table || val.Kind != yaml.ScalarNode || !resourceName.MatchString(h.name) {
				err = errf(ExitConfig, "invalid-local", "%s:%d: a custom harness needs a name of its own, not one of %s",
					LocalName, val.Line, strings.Join(harnessNames(), ", "))
			}
		case "skills":
			var dir string
			dir, err = managedDir(LocalName, key.Value, val)
			h.skills = []string{dir}
		case "rules":
			h.rules, err = managedDir(LocalName, key.Value, val)
		default:
			err = errf(ExitConfig, "unknown-key", "%s:%d: unknown key %q in a custom harness; allowed keys are name, skills, rules",
				LocalName, key.Line, key.Value)
		}
		if err != nil {
			return harness{}, err
		}
	}
	if h.name == "" || len(h.skills) == 0 {
		return harness{}, errf(ExitConfig, "invalid-local", "%s:%d: a custom harness needs name and skills", LocalName, n.Line)
	}
	return h, nil
}

// coveringDirs is the fewest skill directories such that every harness reads
// at least one of them. Among covers of the same size, the one holding
// `.agents/skills` wins, then the one holding `.claude/skills`.
func coveringDirs(hs []harness) []string {
	cands := []string{AgentsSkillsDir, DefaultSkillsDir}
	for _, h := range hs {
		for _, dir := range h.skills {
			if !slices.Contains(cands, dir) {
				cands = append(cands, dir)
			}
		}
	}
	covers := func(set []string) bool {
		for _, h := range hs {
			if !slices.ContainsFunc(h.skills, func(d string) bool { return slices.Contains(set, d) }) {
				return false
			}
		}
		return true
	}
	// Subsets are tried by size, and within a size in lexicographic order of
	// the candidates: the first cover found is the preferred one.
	var pick func(from, size int, set []string) []string
	pick = func(from, size int, set []string) []string {
		if len(set) == size {
			if covers(set) {
				return slices.Clone(set)
			}
			return nil
		}
		for i := from; i < len(cands); i++ {
			if got := pick(i+1, size, append(set, cands[i])); got != nil {
				return got
			}
		}
		return nil
	}
	for size := 1; size <= len(cands); size++ {
		if got := pick(0, size, nil); got != nil {
			return got
		}
	}
	return nil
}

// loads are the directories h loads a resource of that type from: in the
// project, or under the user's home when home is set.
func (h harness) loads(typ string, home bool) []string {
	skills, rules := h.skills, h.rules
	if home {
		skills, rules = h.home, h.homeRules
	}
	switch {
	case typ == TypeSkill:
		return skills
	case typ == TypePlugin && h.plugins && home:
		return skills
	case typ == TypePlugin && h.plugins:
		return []string{DefaultSkillsDir}
	case typ == TypeRule && rules != "":
		return []string{rules}
	}
	return nil
}

// typeDirs are the project directories a resource of that type is written
// into for the given harnesses: the covering skill directories for a skill,
// and for a plugin or a rule every directory a harness among them loads it
// from.
func typeDirs(typ string, hs []harness) []string {
	if typ == TypeSkill {
		return coveringDirs(hs)
	}
	var out []string
	for _, h := range hs {
		for _, dir := range h.loads(typ, false) {
			if !slices.Contains(out, dir) {
				out = append(out, dir)
			}
		}
	}
	return out
}

// writableDirs are the directories souk can write a type into for any
// combination of the harnesses in the table: what the `.gitignore` block, the
// lock's deletions and `unmanaged:` cover, whatever the machine.
func writableDirs(typ string) []string { return writable()[typ] }

var writable = sync.OnceValue(func() map[string][]string {
	out := map[string][]string{}
	for _, typ := range []string{TypeSkill, TypePlugin, TypeRule} {
		out[typ] = everyCombination(typ)
	}
	return out
})

func everyCombination(typ string) []string {
	var out []string
	n := len(harnessTable)
	for mask := 1; mask < 1<<n; mask++ {
		var hs []harness
		for i := range n {
			if mask&(1<<i) != 0 {
				hs = append(hs, harnessTable[i])
			}
		}
		for _, dir := range typeDirs(typ, hs) {
			if !slices.Contains(out, dir) {
				out = append(out, dir)
			}
		}
	}
	return out
}

// skipReason says why a harness does not get a resource of that type, empty
// when it does.
func skipReason(typ string, h harness) string {
	switch {
	case typ == TypeSkill || typ == TypeBundle || len(h.loads(typ, false)) > 0:
		return ""
	case typ == TypePlugin:
		return h.name + " does not load Claude Code plugins"
	}
	return h.name + " does not load rules"
}

// skipped are the lines saying which of the machine's harnesses a resource is
// skipped for, and why.
func (d *Descriptor) skipped(res Resource) []string {
	var out []string
	for _, h := range d.Harnesses {
		if why := skipReason(res.Type, h); why != "" {
			out = append(out, fmt.Sprintf("skipped %s %s for %s: %s", res.Type, res.Name, h.name, why))
		}
	}
	return out
}

// homeDirs are the directories under the user's home where the harnesses load
// a resource of that type from, each once.
func homeDirs(typ string, hs []harness) []string {
	var out []string
	for _, h := range hs {
		for _, dir := range h.loads(typ, true) {
			if !slices.Contains(out, dir) {
				out = append(out, dir)
			}
		}
	}
	return out
}

// everyDir are the directories souk can write a type into on this machine or
// any other: every one of the table, then those of the machine's custom
// harnesses.
func (d *Descriptor) everyDir(typ string) []string {
	return append(slices.Clone(writableDirs(typ)), d.customDirs(typ)...)
}

// customDirs are the directories this machine writes a type into that no
// harness of the table reads: those of its custom harnesses, which go into
// `.git/info/exclude` rather than `.gitignore`.
func (d *Descriptor) customDirs(typ string) []string {
	var out []string
	for _, dir := range typeDirs(typ, d.Harnesses) {
		if !slices.Contains(writableDirs(typ), dir) {
			out = append(out, dir)
		}
	}
	return out
}
