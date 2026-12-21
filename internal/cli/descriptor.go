package cli

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Resource types, used as the `type` column of status and as the section a
// descriptor entry was written under.
const (
	TypeSkill  = "skill"
	TypeRule   = "rule"
	TypeBundle = "bundle"
	// TypePlugin is a Claude Code plugin: found by its plugin.json, installed
	// under the skills directory beside the skills, and named by that manifest.
	TypePlugin = "plugin"
)

// DescriptorVersion is the only `version:` this build understands.
const DescriptorVersion = 1

// DefaultAlias is the alias `doctor --fix` rewrites a short-form entry onto,
// when the descriptor declares it. It is an ordinary alias.
const DefaultAlias = "default"

// aliasPlaceholder stands for the alias in a long form spelled for a reader
// whose descriptor declares no `default`.
const aliasPlaceholder = "<alias>"

// The key sets are the model: validation rejects everything outside them and
// souk.schema.json is generated from the very same lists (schema.go).
var (
	descriptorKeys = []string{"version", "resources_dir", "registries", "skills", "plugins", "rules", "bundles", "unmanaged", "commit", "commit_harnesses"}
	entryKeys      = []string{"source", "ref", "include", "exclude", "as", "commit"}
	// pluginEntryKeys are the keys of a `plugins:` entry: a skill entry's
	// without `as`, because a plugin's directory is the prefix Claude Code
	// gives its skills, which is the name in its plugin.json.
	pluginEntryKeys = []string{"source", "ref", "include", "exclude", "commit"}
	// bundleKeys are the keys of a `bundles:` entry. It is not the skill and
	// rule entry: a bundle is named in the descriptor rather than found by a
	// glob, and its `excludes` holds task names, not registry paths.
	bundleKeys = []string{"name", "source", "ref", "include", "as", "excludes"}
	// registryKeys are the keys of the long form of a `registries:` alias. The
	// short form is the source alone, which is what an alias with no channel
	// stays.
	registryKeys = []string{"source", "ref"}
	// retiredKeys are the keys of the rendering regime souk no longer has. They
	// are named rather than reported as unknown, because a descriptor carrying
	// one was valid until this build and its author needs to know where to go.
	retiredKeys = map[string]string{
		"scaffolds": "scaffolds are gone: declare `bundles:` instead",
		"vars":      "vars fed scaffold rendering, and bundles are not templated",
	}
	// retiredBundleKeys are the two scaffold entry keys a bundle entry is most
	// likely to be written with. Both are named rather than reported as
	// unknown, because each one asks a question the model now answers
	// elsewhere.
	retiredBundleKeys = map[string]string{
		"vars":        "bundles are not templated: nothing is rendered, and what has to vary is a Task variable",
		"on_conflict": "the two zones decide what is overwritten - the taskfile and the scripts are rewritten, the resources are seeded - and that is not negotiable per project",
	}
)

// resourceName is the shape a resource name (and therefore an `as` value) must have.
var resourceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// unmanagedRef is the shape an `unmanaged:` item must have: the `<dir>/<name>`
// a registry uses, restricted to the two types that have a managed destination.
// A bundle is not one of them - its zone under `.souk/` is generated, not a
// place a project writes. No glob is accepted: the list is what `--prune`
// spares, and a pattern would make what survives a deletion depend on a match
// rather than on a line someone wrote.
var unmanagedRef = regexp.MustCompile(`^(skills|plugins|rules)/[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Descriptor is souk.yaml after parsing and validation.
type Descriptor struct {
	Root         string
	ResourcesDir string
	Registries   map[string]Registry
	Skills       []Entry
	Plugins      []Entry
	Rules        []Entry
	Bundles      []Entry
	// Unmanaged are the resources the project writes and keeps for itself,
	// each one a `skills/<name>`, `plugins/<name>` or `rules/<name>` reference. They have no
	// source, no lock entry and no digest: the declaration says only that the
	// directory under `.claude/` is the project's own, so `sync --prune` spares
	// it and `doctor` stops calling it an orphan.
	Unmanaged []string
	// Commit is the top-level `commit:`, false when absent: whether the managed
	// resources are committed or listed in the `.gitignore` block.
	Commit bool
	// CommitHarnesses is the top-level `commit_harnesses:`, `[claude]` when
	// absent: the harnesses a committed resource is written for on every machine.
	CommitHarnesses []harness
	// Harnesses are this machine's, from `.souk/local.yaml`: not part of
	// souk.yaml, and never of the lock.
	Harnesses []harness
}

// Registry is one declared alias: where it points, and the ref every entry
// that names it tracks unless the entry pins its own. That ref is the
// registry's channel - `develop` on one alias and nothing on another is how a
// project reads an edge registry and a stable one side by side, in `ls` and
// `info` as much as in `sync`.
type Registry struct {
	Source string
	// Ref is the channel: a branch, a tag or a sha, empty for the remote HEAD
	// and always empty for a path registry, which has no revision.
	Ref string
	// Line is the souk.yaml line the alias sits on, so a refusal about an
	// alias no entry declares can cite where it is written.
	Line int
}

// Entry is one line of the `skills:` or `rules:` list, short or long form.
type Entry struct {
	Type string
	// Short is an entry that names no registry: a bare name in `skills:`,
	// `plugins:` or `rules:`, or a bundle without `source:`.
	Short   bool
	Name    string // a short-form skill, plugin or rule's name; a bundle's name
	Source  string
	Ref     string
	Include []string
	Exclude []string
	// Excludes is the bundle entry's list of task names to drop. It is written
	// into the generated aggregator and nowhere else, and an empty list is the
	// absent key: Task ignores a name it does not define.
	Excludes []string

	// Plugin is the plugin this entry was expanded from by `skills add`, for the
	// line the command prints. Nothing is written to the descriptor: an entry
	// holds the skill paths the plugin loads, not the plugin.
	Plugin string
	As     string
	// Commit is the entry's own `commit:`, nil when absent: it overrides the
	// descriptor's for every resource the entry selects.
	Commit *bool
	Line   int
}

// Resource is a managed resource the descriptor declares, after an entry has
// been resolved to concrete registry paths and destination names.
type Resource struct {
	Name   string
	Type   string
	Source Source
	Ref    string
	Path   string // registry-root-relative path of the resource
	As     bool   // the entry renamed it: the name is not the one upstream gave
	// Excludes is a bundle's list of task names the project keeps for itself.
	// It travels with the resource because the aggregator is generated from the
	// same list that decides what is installed.
	Excludes []string
	// Commit is false for a resource kept out of git through the `.gitignore`
	// block. Always true for a bundle, which is not a managed resource.
	Commit bool
}

// Source is a canonicalised source: either a git repo or a path registry.
type Source struct {
	Git   string // host[:port]/path, empty for a path source
	Fetch string // the url `git` is given, credentials included: never written down
	Dir   string // project-relative directory, empty for a git source
	Text  string // what the descriptor wrote, for diagnostics
	// Ref is the channel the registry alias declared, empty when the source
	// was written inline or the alias declared none. An entry's own `ref`
	// still wins over it; see gitRef.
	Ref string
}

// String names the source the way a diagnostic should: the canonical form, and
// the alias the descriptor wrote when it names something else. Text that only
// spells the same source differently - a `./` prefix, a trailing slash, a git
// url's scheme - is no alias, so it gets no parenthetical.
func (s Source) String() string {
	if s.Text != "" && canonicalSource(s.Text) != s.Ident() {
		return s.Ident() + " (alias " + s.Text + ")"
	}
	return s.Ident()
}

// canonicalSource is Ident() for a source string, before any alias lookup.
func canonicalSource(text string) string {
	if isPathSource(text) {
		return path.Clean(filepath.ToSlash(text))
	}
	return CanonicalGit(text)
}

// IsPath reports whether the source is a path registry.
func (s Source) IsPath() bool { return s.Git == "" }

// Ident is the canonical form used for every source comparison.
func (s Source) Ident() string {
	if s.IsPath() {
		return s.Dir
	}
	return s.Git
}

// LoadDescriptor reads and validates the descriptor at the project root.
func LoadDescriptor(root string) (*Descriptor, error) {
	b, err := os.ReadFile(filepath.Join(root, DescriptorName))
	if err != nil {
		return nil, errf(ExitConfig, "descriptor-unreadable", "cannot read %s: %v", DescriptorName, err)
	}
	return ParseDescriptor(b, root)
}

// ParseDescriptor validates the descriptor bytes against the model.
func ParseDescriptor(b []byte, root string) (*Descriptor, error) {
	d, err := parseDescriptor(b, root)
	if err != nil {
		return nil, err
	}
	for _, e := range d.entries() {
		if e.Short {
			return nil, shortFormError(e, d.shortFormAlias(), registryPath(e.Type, e.Name))
		}
	}
	res, err := d.Resources()
	if err != nil {
		return nil, err
	}
	if err := d.checkUnmanaged(res); err != nil {
		return nil, err
	}
	return d, nil
}

// parseDescriptor is the grammar alone, without the name-collision rule that
// spans the whole file: `presets apply` needs to see the descriptor its merge
// produced even when two entries resolve to one name (SPEC section 5).
func parseDescriptor(b []byte, root string) (*Descriptor, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, errf(ExitConfig, "invalid-yaml", "%s is not valid YAML: %v", DescriptorName, err)
	}
	if len(doc.Content) == 0 {
		return nil, errf(ExitConfig, "invalid-descriptor", "%s is empty", DescriptorName)
	}
	top := doc.Content[0]
	pairs, err := mapPairs(top, DescriptorName)
	if err != nil {
		return nil, err
	}

	d := &Descriptor{
		Root:            root,
		ResourcesDir:    DefaultResourcesDir,
		Registries:      map[string]Registry{},
		Commit:          false,
		CommitHarnesses: defaultHarnesses(),
	}
	// The version gate runs first: an unknown version must say "update souk"
	// rather than complain about keys this build happens not to know.
	for _, p := range pairs {
		if p.key.Value != "version" {
			continue
		}
		var version int
		if err := p.val.Decode(&version); err != nil || version != DescriptorVersion {
			return nil, errf(ExitConfig, "unsupported-version",
				"%s:%d: unrecognised version %q: update souk",
				DescriptorName, p.val.Line, p.val.Value)
		}
	}

	if err := refuseManagedDirs(pairs); err != nil {
		return nil, err
	}
	seenKeys := map[string]bool{}
	for _, p := range pairs {
		key, val := p.key.Value, p.val
		if seenKeys[key] {
			return nil, errf(ExitConfig, "duplicate-key",
				"%s:%d: key %q is declared twice", DescriptorName, p.key.Line, key)
		}
		seenKeys[key] = true
		switch key {
		case "version":
		case "resources_dir":
			d.ResourcesDir, err = managedDir(DescriptorName, key, val)
		case "registries":
			d.Registries, err = decodeRegistries(val, DescriptorName, false)
		case "skills":
			d.Skills, err = decodeEntries(val, TypeSkill)
		case "plugins":
			d.Plugins, err = decodeEntries(val, TypePlugin)
		case "rules":
			d.Rules, err = decodeEntries(val, TypeRule)
		case "bundles":
			d.Bundles, err = decodeBundles(val)
		case "unmanaged":
			d.Unmanaged, err = decodeUnmanaged(val)
		case "commit":
			if err = val.Decode(&d.Commit); err != nil {
				err = errf(ExitConfig, "invalid-descriptor", "%s:%d: commit must be true or false", DescriptorName, val.Line)
			}
		case "commit_harnesses":
			d.CommitHarnesses, err = decodeCommitHarnesses(val)
		default:
			if why, retired := retiredKeys[key]; retired {
				err = errf(ExitConfig, "retired-key", "%s:%d: %q is no longer a souk key: %s",
					DescriptorName, p.key.Line, key, why)
				break
			}
			err = errf(ExitConfig, "unknown-key", "%s:%d: unknown key %q; allowed keys are %s",
				DescriptorName, p.key.Line, key, strings.Join(descriptorKeys, ", "))
		}
		if err != nil {
			return nil, err
		}
	}
	if d.Harnesses, err = loadHarnesses(root); err != nil {
		return nil, err
	}
	return d, nil
}

// decodeCommitHarnesses reads `commit_harnesses:`: a list of names from the
// harness table, never a custom harness.
func decodeCommitHarnesses(val *yaml.Node) ([]harness, error) {
	bad := func(n *yaml.Node) error {
		return errf(ExitConfig, "invalid-descriptor", "%s:%d: commit_harnesses must list harnesses of the table: %s",
			DescriptorName, n.Line, strings.Join(harnessNames(), ", "))
	}
	if val.Kind != yaml.SequenceNode {
		return nil, bad(val)
	}
	var out []harness
	for _, n := range val.Content {
		h, ok := lookupHarness(n.Value)
		if n.Kind != yaml.ScalarNode || !ok {
			return nil, bad(n)
		}
		if !slices.ContainsFunc(out, func(o harness) bool { return o.name == h.name }) {
			out = append(out, h)
		}
	}
	if len(out) == 0 {
		return defaultHarnesses(), nil
	}
	return out, nil
}

// refuseManagedDirs refuses the souk 2.x `skills_dir` / `rules_dir`, showing
// the custom harness of `.souk/local.yaml` that writes where they did.
func refuseManagedDirs(pairs []nodePair) error {
	dirs := map[string]string{"skills_dir": DefaultSkillsDir, "rules_dir": DefaultRulesDir}
	line := 0
	for _, p := range pairs {
		if _, ok := dirs[p.key.Value]; !ok {
			continue
		}
		if line == 0 {
			line = p.key.Line
		}
		dirs[p.key.Value] = p.val.Value
	}
	if line == 0 {
		return nil
	}
	return errf(ExitConfig, "retired-key",
		"%s:%d: skills_dir and rules_dir are no longer souk keys: each machine names its harnesses in %s. "+
			"Remove them and put this in %s:\n\nharnesses:\n  - name: custom\n    skills: %s\n    rules: %s",
		DescriptorName, line, LocalName, LocalName, dirs["skills_dir"], dirs["rules_dir"])
}

type nodePair struct{ key, val *yaml.Node }

func mapPairs(n *yaml.Node, what string) ([]nodePair, error) {
	if n.Kind != yaml.MappingNode {
		return nil, errf(ExitConfig, "invalid-descriptor",
			"%s:%d: %s must be a mapping", DescriptorName, n.Line, what)
	}
	pairs := make([]nodePair, 0, len(n.Content)/2)
	for i := 0; i+1 < len(n.Content); i += 2 {
		pairs = append(pairs, nodePair{n.Content[i], n.Content[i+1]})
	}
	return pairs, nil
}

// decodeRegistries reads the `registries:` mapping in either form: an alias
// pointing at a bare source, or at a mapping that adds the channel the alias
// tracks. `preset` refuses that channel: which channel a project reads on is
// the project's own choice, the same reason `resources_dir` and the `default`
// alias are refused there.
func decodeRegistries(n *yaml.Node, file string, preset bool) (map[string]Registry, error) {
	pairs, err := mapPairs(n, "registries")
	if err != nil {
		return nil, errf(ExitConfig, "invalid-registries",
			"%s:%d: registries must be a map of alias to source", file, n.Line)
	}
	out := make(map[string]Registry, len(pairs))
	for _, p := range pairs {
		alias := p.key.Value
		if _, dup := out[alias]; dup {
			return nil, errf(ExitConfig, "duplicate-key",
				"%s:%d: registry alias %q is declared twice", file, p.key.Line, alias)
		}
		reg := Registry{Line: p.key.Line}
		switch p.val.Kind {
		case yaml.ScalarNode:
			if err := p.val.Decode(&reg.Source); err != nil {
				return nil, errf(ExitConfig, "invalid-registries",
					"%s:%d: registry %q must be a source, or a mapping of %s",
					file, p.val.Line, alias, strings.Join(registryKeys, ", "))
			}
		case yaml.MappingNode:
			inner, err := mapPairs(p.val, "registry "+alias)
			if err != nil {
				return nil, err
			}
			for _, kv := range inner {
				switch kv.key.Value {
				case "source":
					err = kv.val.Decode(&reg.Source)
				case "ref":
					if preset {
						return nil, errf(ExitConfig, "ref-in-preset",
							"%s:%d: registry %q declares a ref; the channel a registry is read on is the applying project's choice, so a preset declares the source alone",
							file, kv.key.Line, alias)
					}
					err = kv.val.Decode(&reg.Ref)
				default:
					err = errf(ExitConfig, "unknown-key",
						"%s:%d: unknown key %q in registry %q; allowed keys are %s",
						file, kv.key.Line, kv.key.Value, alias, strings.Join(registryKeys, ", "))
				}
				if err != nil {
					return nil, err
				}
			}
		default:
			return nil, errf(ExitConfig, "invalid-registries",
				"%s:%d: registry %q must be a source, or a mapping of %s",
				file, p.val.Line, alias, strings.Join(registryKeys, ", "))
		}
		if strings.TrimSpace(reg.Source) == "" {
			return nil, errf(ExitConfig, "invalid-registries",
				"%s:%d: registry %q declares no source", file, p.key.Line, alias)
		}
		if reg.Ref != "" && isPathSource(reg.Source) {
			return nil, errf(ExitConfig, "ref-on-path-source",
				"%s:%d: source %q is a path registry and has no ref", file, reg.Line, reg.Source)
		}
		out[alias] = reg
	}
	return out, nil
}

// managedDir validates a directory souk writes into, declared in file:
// relative to the project root and never escaping it.
func managedDir(file, key string, n *yaml.Node) (string, error) {
	var v string
	if err := n.Decode(&v); err != nil || v == "" {
		return "", errf(ExitConfig, "invalid-managed-dir",
			"%s:%d: %s must be a non-empty path relative to the project root", file, n.Line, key)
	}
	s := filepath.ToSlash(v)
	if filepath.IsAbs(v) || strings.HasPrefix(s, "/") {
		return "", errf(ExitConfig, "invalid-managed-dir",
			"%s:%d: %s %q is absolute; it must be relative to the project root",
			file, n.Line, key, v)
	}
	c := path.Clean(s)
	if c == ".." || strings.HasPrefix(c, "../") {
		return "", errf(ExitConfig, "invalid-managed-dir",
			"%s:%d: %s %q escapes the project root", file, n.Line, key, v)
	}
	return c, nil
}

// decodeUnmanaged reads the `unmanaged:` list: plain `skills/<name>` and
// `rules/<name>` references, no source and no mapping form. It is deliberately
// the narrowest shape in the descriptor - the list says which directories souk
// must not touch, so anything it cannot resolve to exactly one directory is
// refused rather than interpreted.
func decodeUnmanaged(n *yaml.Node) ([]string, error) {
	if n.Kind != yaml.SequenceNode {
		return nil, errf(ExitConfig, "invalid-descriptor",
			"%s:%d: unmanaged must be a list of skills/<name>, plugins/<name> or rules/<name>", DescriptorName, n.Line)
	}
	out := make([]string, 0, len(n.Content))
	for _, item := range n.Content {
		var ref string
		if item.Kind != yaml.ScalarNode || item.Decode(&ref) != nil || ref == "" {
			return nil, errf(ExitConfig, "invalid-unmanaged",
				"%s:%d: an unmanaged entry is a skills/<name>, plugins/<name> or rules/<name> reference", DescriptorName, item.Line)
		}
		ref = path.Clean(filepath.ToSlash(ref))
		if !unmanagedRef.MatchString(ref) {
			why := "it must be skills/<name>, plugins/<name> or rules/<name>"
			if isGlob(ref) {
				why = "a glob is not accepted here: `sync --prune` deletes what this list does not name, so every kept resource is named"
			}
			return nil, errf(ExitConfig, "invalid-unmanaged",
				"%s:%d: unmanaged %q is not a resource reference; %s", DescriptorName, item.Line, ref, why)
		}
		if slices.Contains(out, ref) {
			return nil, errf(ExitConfig, "duplicate-entry",
				"%s:%d: unmanaged %q is declared twice", DescriptorName, item.Line, ref)
		}
		out = append(out, ref)
	}
	return out, nil
}

// unmanagedType splits an `unmanaged:` reference into the resource type and the
// name, which is all the rest of the code needs from it.
func unmanagedType(ref string) (typ, name string) {
	dir, name, _ := strings.Cut(ref, "/")
	switch dir {
	case registryDirs[TypeRule]:
		return TypeRule, name
	case pluginsRef:
		return TypePlugin, name
	}
	return TypeSkill, name
}

// unmanagedDests is the set of destinations the project declared its own, in
// the same shape the lock's destinations come in, so the two are compared
// without either side knowing about the other.
func (d *Descriptor) unmanagedDests() map[string]bool {
	out := make(map[string]bool, len(d.Unmanaged))
	for _, ref := range d.Unmanaged {
		typ, name := unmanagedType(ref)
		for _, dir := range append(writableDirs(namespace(typ)), d.customDirs(namespace(typ))...) {
			out[filepath.Join(d.Root, filepath.FromSlash(dir), name)] = true
		}
	}
	return out
}

// pluginsRef is the directory part of `plugins/<name>`, the one place a
// plugin is named by a path-like reference.
const pluginsRef = "plugins"

// namespace is the destination directory a type shares its names with: a
// plugin is installed under the skills directory, so a plugin and a skill
// with one name are one directory.
func namespace(typ string) string {
	if typ == TypePlugin {
		return TypeSkill
	}
	return typ
}

// checkUnmanaged refuses a resource that is declared both ways. The two
// statements contradict each other on one directory - sync overwrites it, the
// unmanaged list says it is the project's - and there is no reading of the
// descriptor that honours both.
func (d *Descriptor) checkUnmanaged(res []Resource) error {
	for _, ref := range d.Unmanaged {
		typ, name := unmanagedType(ref)
		for _, r := range res {
			if namespace(r.Type) == namespace(typ) && strings.EqualFold(r.Name, name) {
				return errf(ExitConfig, "unmanaged-declared",
					"%s: %s %q is declared unmanaged and installed from %s; a resource is one or the other, so remove one of the two",
					DescriptorName, typ, name, r.Source)
			}
		}
	}
	return nil
}

func decodeEntries(n *yaml.Node, typ string) ([]Entry, error) {
	if n.Kind != yaml.SequenceNode {
		return nil, errf(ExitConfig, "invalid-descriptor",
			"%s:%d: %ss must be a list", DescriptorName, n.Line, typ)
	}
	out := make([]Entry, 0, len(n.Content))
	for _, item := range n.Content {
		e, err := decodeEntry(item, typ)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

func decodeEntry(n *yaml.Node, typ string) (Entry, error) {
	e := Entry{Type: typ, Line: n.Line}
	if n.Kind == yaml.ScalarNode {
		e.Short, e.Name = true, n.Value
		return e, nil
	}
	pairs, err := mapPairs(n, "a "+typ+" entry")
	if err != nil {
		return e, err
	}
	for _, p := range pairs {
		switch p.key.Value {
		case "source":
			err = p.val.Decode(&e.Source)
		case "ref":
			err = p.val.Decode(&e.Ref)
		case "include":
			err = p.val.Decode(&e.Include)
		case "exclude":
			err = p.val.Decode(&e.Exclude)
		case "as":
			if typ == TypePlugin {
				err = errf(ExitConfig, "as-on-plugin",
					"%s:%d: `as` is not accepted on a plugin entry: a plugin is installed under the name in its plugin.json, which is the prefix Claude Code gives its skills",
					DescriptorName, p.key.Line)
				break
			}
			err = p.val.Decode(&e.As)
		case "commit":
			e.Commit = new(bool)
			err = p.val.Decode(e.Commit)
		default:
			keys := entryKeys
			if typ == TypePlugin {
				keys = pluginEntryKeys
			}
			err = errf(ExitConfig, "unknown-key", "%s:%d: unknown key %q in a %s entry; allowed keys are %s",
				DescriptorName, p.key.Line, p.key.Value, typ, strings.Join(keys, ", "))
		}
		if err != nil {
			if _, ok := err.(*Error); !ok {
				err = errf(ExitConfig, "invalid-entry", "%s:%d: %s entry: %v", DescriptorName, p.val.Line, typ, err)
			}
			return e, err
		}
	}
	return e, nil
}

// decodeBundles reads the `bundles:` list.
func decodeBundles(n *yaml.Node) ([]Entry, error) {
	if n.Kind != yaml.SequenceNode {
		return nil, errf(ExitConfig, "invalid-descriptor",
			"%s:%d: bundles must be a list", DescriptorName, n.Line)
	}
	out := make([]Entry, 0, len(n.Content))
	for _, item := range n.Content {
		e, err := decodeBundle(item)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// decodeBundle reads one `bundles:` entry. A bundle carries its own name, so
// there is no short form to fall back on: a bare scalar is a mapping missing
// its keys, not a name.
func decodeBundle(n *yaml.Node) (Entry, error) {
	e := Entry{Type: TypeBundle, Line: n.Line}
	pairs, err := mapPairs(n, "a bundle entry")
	if err != nil {
		return e, err
	}
	for _, p := range pairs {
		switch p.key.Value {
		case "name":
			err = p.val.Decode(&e.Name)
		case "source":
			err = p.val.Decode(&e.Source)
		case "ref":
			err = p.val.Decode(&e.Ref)
		case "include":
			err = p.val.Decode(&e.Include)
		case "as":
			err = p.val.Decode(&e.As)
		case "excludes":
			err = p.val.Decode(&e.Excludes)
			if len(e.Excludes) == 0 {
				e.Excludes = nil // an empty list is the absent key
			}
		default:
			if why, retired := retiredBundleKeys[p.key.Value]; retired {
				err = errf(ExitConfig, "retired-key", "%s:%d: %q is not a bundle key: %s",
					DescriptorName, p.key.Line, p.key.Value, why)
				break
			}
			err = errf(ExitConfig, "unknown-key", "%s:%d: unknown key %q in a bundle entry; allowed keys are %s",
				DescriptorName, p.key.Line, p.key.Value, strings.Join(bundleKeys, ", "))
		}
		if err != nil {
			if _, ok := err.(*Error); !ok {
				err = errf(ExitConfig, "invalid-entry", "%s:%d: bundle entry: %v", DescriptorName, p.val.Line, err)
			}
			return e, err
		}
	}
	e.Short = e.Source == ""
	return e, nil
}

// resolveBundle turns a bundle entry into the one resource it declares. A
// bundle is one tree, so its include is one literal path and never a glob:
// there is nothing to defer and nothing for an expander to match.
func (d *Descriptor) resolveBundle(e Entry) ([]Resource, error) {
	if e.Name == "" {
		return nil, errf(ExitConfig, "invalid-entry",
			"%s:%d: a bundle entry needs a name", DescriptorName, e.Line)
	}
	if !resourceName.MatchString(e.Name) {
		return nil, errf(ExitConfig, "invalid-name",
			"%s:%d: %q is not a valid bundle name", DescriptorName, e.Line, e.Name)
	}
	if e.Source == "" {
		return nil, errf(ExitConfig, "invalid-entry",
			"%s:%d: a bundle entry needs a source", DescriptorName, e.Line)
	}
	src, err := d.source(e.Source, e.Line)
	if err != nil {
		return nil, err
	}
	if src.IsPath() && e.Ref != "" {
		return nil, errf(ExitConfig, "ref-on-path-source",
			"%s:%d: source %q is a path registry and has no ref", DescriptorName, e.Line, e.Source)
	}
	p := registryPath(TypeBundle, e.Name)
	if len(e.Include) > 0 {
		if len(e.Include) != 1 || hasGlob(e.Include) {
			return nil, errf(ExitConfig, "invalid-include",
				"%s:%d: a bundle is one tree, so include holds exactly one literal registry-root-relative path",
				DescriptorName, e.Line)
		}
		p = e.Include[0]
		if !strings.Contains(p, "/") {
			return nil, errf(ExitConfig, "bare-name-in-include",
				"%s:%d: %q is a bare name; include holds a registry-root-relative path, so write %q, or drop include and let the name select %q",
				DescriptorName, e.Line, p, registryPath(TypeBundle, p), registryPath(TypeBundle, e.Name))
		}
	}
	if e.As != "" && !resourceName.MatchString(e.As) {
		return nil, errf(ExitConfig, "invalid-name",
			"%s:%d: as %q is not a valid bundle name", DescriptorName, e.Line, e.As)
	}
	return []Resource{{Name: installedName(e), Type: TypeBundle, Source: src, Ref: e.Ref, Path: p,
		As: e.As != "", Excludes: e.Excludes}}, nil
}

// expander turns an entry's include globs into the registry resources they
// match. `sync` supplies one once it has scanned the registry; without one, an
// entry selecting with a glob is deferred, and so is every plugin entry whose
// name only a plugin.json knows.
type expander func(e Entry, src Source) ([]match, error)

// match is one registry resource an entry selects: its path, and for a plugin
// the name its plugin.json declares, which the path does not say.
type match struct{ path, name string }

// paths are the registry paths of the matches.
func paths(ms []match) []string {
	out := make([]string, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.path)
	}
	return out
}

// Resources resolves every entry that can be resolved without reading a
// registry and enforces the name-collision rule over the result. Entries whose
// include carries a glob are deferred: their names are only known once the
// registry tree is available.
func (d *Descriptor) Resources() ([]Resource, error) { return d.ResourcesWith(nil) }

// ResourcesFromLock resolves a glob entry from the names the last sync wrote
// down, so a command that reads no registry still sees what a subscription
// selects. An entry the lock does not cover stays deferred.
func (d *Descriptor) ResourcesFromLock(lock *Lock) ([]Resource, error) {
	return d.ResourcesWith(func(e Entry, src Source) ([]match, error) {
		return lockPaths(lock, e, src), nil
	})
}

// ResourcesOf is ResourcesFromLock when there is a lock, Resources when there
// is none.
func (d *Descriptor) ResourcesOf(lock *Lock) ([]Resource, error) {
	if lock == nil {
		return d.Resources()
	}
	return d.ResourcesFromLock(lock)
}

// ResourcesWith resolves every entry, deferred ones included, against the tree
// the expander knows.
func (d *Descriptor) ResourcesWith(exp expander) ([]Resource, error) {
	var out []Resource
	seen := map[string]Resource{}
	for _, e := range d.entries() {
		rs, err := d.resolve(e, exp)
		if err != nil {
			return nil, err
		}
		for _, r := range rs {
			r.Commit = r.Type == TypeBundle || d.Commit
			if e.Commit != nil && r.Type != TypeBundle {
				r.Commit = *e.Commit
			}
			k := namespace(r.Type) + "/" + strings.ToLower(r.Name)
			if prev, dup := seen[k]; dup {
				if prev.Type != r.Type {
					return nil, errf(ExitConfig, "name-collision",
						"%s %s %s and %s %s %s would both be installed at %s/%s; a plugin and a skill share that directory, so drop one of the two",
						prev.Type, prev.Source, prev.Path, r.Type, r.Source, r.Path, DefaultSkillsDir, r.Name)
				}
				// Two entries selecting one and the same registry resource are
				// still two names for one destination, so still exit 2 - but
				// there is nothing to rename apart, and the message must not
				// claim two sides where the descriptor has one resource.
				if prev.Source.Ident() == r.Source.Ident() && prev.Path == r.Path {
					return nil, errf(ExitConfig, "duplicate-entry",
						"%s name %q is declared twice by two entries that both select %s %s; remove one of the two entries",
						r.Type, r.Name, r.Source, r.Path)
				}
				return nil, errf(ExitConfig, "name-collision",
					"%s name %q is declared twice: %s %s and %s %s; rename one with `as`",
					r.Type, r.Name, prev.Source, prev.Path, r.Source, r.Path)
			}
			seen[k] = r
			out = append(out, r)
		}
	}
	return out, nil
}

// entries walks the managed-resource entries in declaration order.
func (d *Descriptor) entries() []Entry {
	return slices.Concat(d.Skills, d.Plugins, d.Rules, d.Bundles)
}

// Deferred reports the entries whose names are still unknown: an include with
// a glob that the lock does not resolve either, which is the state of a
// subscription before its first sync, and a plugin no sync has read the
// plugin.json of.
func (d *Descriptor) Deferred(lock *Lock) int {
	n := 0
	for _, e := range d.entries() {
		if e.Type != TypePlugin && !hasGlob(e.Include) {
			continue
		}
		src, err := d.source(e.Source, e.Line)
		if err != nil || len(lockPaths(lock, e, src)) == 0 {
			n++
		}
	}
	return n
}

// deferredResource resolves the resource an entry still deferred - a glob the
// lock does not cover - selects at one registry path a scan turned up. It is
// how a command that reads the registry anyway, `info`, answers about a
// resource that is declared but not yet synced. Matching runs through the
// normal resolution, so exclude and the name rules apply as they will at sync.
func (d *Descriptor) deferredResource(lock *Lock, typ, p string, src Source) (Resource, bool) {
	resources, err := d.ResourcesWith(func(e Entry, s Source) ([]match, error) {
		ms := lockPaths(lock, e, s)
		if e.Type == typ && s.Ident() == src.Ident() &&
			slices.ContainsFunc(e.Include, func(pat string) bool { return matchPath(pat, p) }) {
			ms = append(ms, match{path: p})
		}
		return ms, nil
	})
	if err != nil {
		return Resource{}, false
	}
	i := slices.IndexFunc(resources, func(r Resource) bool {
		return r.Type == typ && r.Path == p && r.Source.Ident() == src.Ident()
	})
	if i < 0 {
		return Resource{}, false
	}
	return resources[i], true
}

// deferredMessage keeps the glob diagnostic identical in status, ls and doctor.
func deferredMessage(n int) string {
	return fmt.Sprintf("%s declared with a glob or as a plugin; the selected resources are listed once `souk sync` has read the registry",
		plural(n, "entry"))
}

func (d *Descriptor) resolve(e Entry, exp expander) ([]Resource, error) {
	switch e.Type {
	case TypeBundle:
		return d.resolveBundle(e)
	case TypePlugin:
		return d.resolvePlugin(e, exp)
	}
	if e.Source == "" {
		return nil, errf(ExitConfig, "invalid-entry",
			"%s:%d: a long-form %s entry needs a source", DescriptorName, e.Line, e.Type)
	}
	src, err := d.source(e.Source, e.Line)
	if err != nil {
		return nil, err
	}
	if src.IsPath() && e.Ref != "" {
		return nil, errf(ExitConfig, "ref-on-path-source",
			"%s:%d: source %q is a path registry and has no ref", DescriptorName, e.Line, e.Source)
	}
	if len(e.Include) == 0 {
		return nil, errf(ExitConfig, "missing-include",
			"%s:%d: a long-form %s entry needs include with registry-root-relative paths",
			DescriptorName, e.Line, e.Type)
	}
	for _, list := range [][]string{e.Include, e.Exclude} {
		for _, p := range list {
			if err := checkPattern(e, p); err != nil {
				return nil, err
			}
		}
	}
	if e.As != "" && (hasGlob(e.Include) || len(e.Include) != 1) {
		return nil, errf(ExitConfig, "invalid-as",
			"%s:%d: as is allowed only on an entry whose include selects exactly one path",
			DescriptorName, e.Line)
	}
	if e.As != "" && !resourceName.MatchString(e.As) {
		return nil, errf(ExitConfig, "invalid-name",
			"%s:%d: as %q is not a valid %s name", DescriptorName, e.Line, e.As, e.Type)
	}
	// A literal include selects exactly the paths it lists; a glob selects what
	// the registry tree matches, which needs the tree.
	matched := e.Include
	if hasGlob(e.Include) {
		if exp == nil {
			return nil, nil // deferred until the registry tree is known
		}
		ms, err := exp(e, src)
		if err != nil {
			return nil, err
		}
		if matched = paths(ms); len(matched) == 0 {
			return nil, nil
		}
	}
	sel, err := excluded(e, matched)
	if err != nil {
		return nil, err
	}
	out := make([]Resource, 0, len(sel))
	for _, p := range sel {
		name := e.As
		if name == "" {
			name = defaultName(e.Type, p)
		}
		if !resourceName.MatchString(name) {
			return nil, errf(ExitConfig, "invalid-name",
				"%s:%d: path %q yields %q, which is not a valid %s name; use `as`",
				DescriptorName, e.Line, p, name, e.Type)
		}
		out = append(out, Resource{Name: name, Type: e.Type, Source: src, Ref: e.Ref, Path: p, As: e.As != ""})
	}
	return out, nil
}

// excluded applies exclude to the result of include, never to the registry
// tree, and refuses an entry it leaves with nothing.
func excluded(e Entry, matched []string) ([]string, error) {
	sel := slices.DeleteFunc(slices.Clone(matched), func(p string) bool {
		return slices.ContainsFunc(e.Exclude, func(pat string) bool { return matchPath(pat, p) })
	})
	slices.Sort(sel)
	sel = slices.Compact(sel)
	if len(sel) == 0 {
		return nil, errf(ExitConfig, "empty-include",
			"%s:%d: include selects nothing: exclude removes every path it lists",
			DescriptorName, e.Line)
	}
	return sel, nil
}

// resolvePlugin turns a plugin entry into the plugins it selects. A plugin is
// named by its plugin.json, not by its path, so nothing resolves without
// something that has read one: the registry during a sync, the lock
// afterwards. Until then the entry is deferred.
func (d *Descriptor) resolvePlugin(e Entry, exp expander) ([]Resource, error) {
	if e.Source == "" {
		return nil, errf(ExitConfig, "invalid-entry",
			"%s:%d: a long-form plugin entry needs a source", DescriptorName, e.Line)
	}
	src, err := d.source(e.Source, e.Line)
	if err != nil {
		return nil, err
	}
	if src.IsPath() && e.Ref != "" {
		return nil, errf(ExitConfig, "ref-on-path-source",
			"%s:%d: source %q is a path registry and has no ref", DescriptorName, e.Line, e.Source)
	}
	if len(e.Include) == 0 {
		return nil, errf(ExitConfig, "missing-include",
			"%s:%d: a long-form plugin entry needs include with registry-root-relative paths",
			DescriptorName, e.Line)
	}
	for _, p := range slices.Concat(e.Include, e.Exclude) {
		if err := checkPattern(e, p); err != nil {
			return nil, err
		}
	}
	if exp == nil {
		return nil, nil
	}
	ms, err := exp(e, src)
	if err != nil || len(ms) == 0 {
		return nil, err
	}
	sel, err := excluded(e, paths(ms))
	if err != nil {
		return nil, err
	}
	out := make([]Resource, 0, len(sel))
	for _, p := range sel {
		name := ms[slices.IndexFunc(ms, func(m match) bool { return m.path == p })].name
		if !resourceName.MatchString(name) {
			return nil, errf(ExitConfig, "invalid-name",
				"%s:%d: the plugin at %q is named %q, which is not a valid plugin name",
				DescriptorName, e.Line, p, name)
		}
		out = append(out, Resource{Name: name, Type: TypePlugin, Source: src, Ref: e.Ref, Path: p})
	}
	return out, nil
}

// checkPattern rejects what can never be a registry path. A path without a `/`
// is not refused here: on a repo that follows no convention it is a top-level
// directory, and only the registry can tell - see notInRegistry.
func checkPattern(e Entry, p string) error {
	if p == "" {
		return errf(ExitConfig, "invalid-include",
			"%s:%d: include/exclude may not contain an empty path", DescriptorName, e.Line)
	}
	if e.Type == TypeRule && strings.HasSuffix(p, ".md") {
		return errf(ExitConfig, "rule-path-is-a-directory",
			"%s:%d: rule path %q names a file; a rule is a directory installed whole, so write %q",
			DescriptorName, e.Line, p, strings.TrimSuffix(p, ".md"))
	}
	return nil
}

// registryPath is where the registry convention puts a resource of that name.
// For a skill it is a guess and nothing more: a skill is marked by its own
// `SKILL.md` and may sit under any number of category directories, so the path
// is only ever the one a flat registry would use, and the registry is what
// decides. It is right for the other three, whose convention is depth 1.
//
// A plugin has no convention directory: `plugins/<name>` is how `unmanaged:`
// names one, and that is the only use of it.
func registryPath(typ, name string) string {
	if typ == TypePlugin {
		return pluginsRef + "/" + name
	}
	return registryDirs[typ] + "/" + name
}

// defaultName is the last path component.
func defaultName(typ, p string) string {
	return path.Base(path.Clean(p))
}

func isGlob(p string) bool { return strings.ContainsAny(p, "*?[") }

func hasGlob(ps []string) bool {
	for _, p := range ps {
		if isGlob(p) {
			return true
		}
	}
	return false
}

// source turns what an entry wrote into a canonical source, resolving a
// registry alias first.
func (d *Descriptor) source(s string, line int) (Source, error) {
	text, channel := s, ""
	if reg, ok := d.Registries[s]; ok {
		// A discovery caller has no entry to cite; the alias's own line is
		// where the mistake is written and where the reader must go.
		if line == 0 {
			line = reg.Line
		}
		s, channel = reg.Source, reg.Ref
	} else if resourceName.MatchString(s) {
		// A bare word is no url and no path: it is an alias nobody declared,
		// `default` included.
		where := ""
		if line > 0 {
			where = fmt.Sprintf("%s:%d: ", DescriptorName, line)
		}
		return Source{}, errf(ExitConfig, "undeclared-alias",
			"%ssource %q is not a registry alias declared in registries; declare it, or write a git url or a ./path",
			where, s)
	}
	if isPathSource(s) {
		if isAbsSource(s) {
			// A source typed on the command line is written nowhere in the
			// descriptor, so it is cited bare rather than at a `:0` line.
			where := ""
			if line > 0 {
				where = fmt.Sprintf("%s:%d: ", DescriptorName, line)
			}
			return Source{}, errf(ExitConfig, "absolute-source",
				"%ssource %q is an absolute path; a path source must be relative to the project root",
				where, s)
		}
		return Source{Dir: canonicalSource(s), Text: text}, nil
	}
	return Source{Git: CanonicalGit(s), Fetch: gitURL(s), Text: text, Ref: channel}, nil
}

// gitURL is the source as `git` must receive it. A bare `host/org/repo` - the
// form the spec, the README and the `init` placeholder all write - is no url
// `git clone` accepts, so it is read as `https://host/org/repo`. Anything that
// already carries a scheme, credentials or the scp-like `host:path` is handed
// over exactly as written: it is already a url, and rewriting it would change
// the protocol the user chose.
func gitURL(s string) string {
	s = strings.TrimSpace(s)
	head, _, _ := strings.Cut(s, "/")
	if strings.ContainsAny(head, ":@") {
		return s
	}
	return "https://" + s
}

// isPathSource reports whether a source string names a directory rather than a
// git repo: only an explicitly rooted or relative path is one.
func isPathSource(s string) bool {
	sl := filepath.ToSlash(s)
	return strings.HasPrefix(sl, "./") || strings.HasPrefix(sl, "../") ||
		sl == "." || sl == ".." || strings.HasPrefix(sl, "/") || filepath.IsAbs(s)
}

// CanonicalGit reduces a git source to host[:port]/path: scheme and credentials
// dropped, scp-like form rewritten, host lowercased, trailing .git and / gone.
// Everything after the host stays case-sensitive.
func CanonicalGit(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.Index(s, "@"); i >= 0 && (strings.Index(s, "/") < 0 || i < strings.Index(s, "/")) {
		s = s[i+1:]
	}
	// scp-like host:org/repo -> host/org/repo; a numeric port is kept.
	if i := strings.Index(s, ":"); i >= 0 && strings.Index(s, "/") > i {
		if rest := s[i+1:]; !isPort(rest) {
			s = s[:i] + "/" + rest
		}
	}
	host, rest := s, ""
	if i := strings.Index(s, "/"); i >= 0 {
		host, rest = s[:i], s[i:]
	}
	s = strings.ToLower(host) + rest
	s = strings.TrimRight(s, "/")
	s = strings.TrimSuffix(s, ".git")
	return strings.TrimRight(s, "/")
}

// isPort reports whether what follows a colon starts with a port number.
func isPort(rest string) bool {
	end := strings.Index(rest, "/")
	if end < 0 {
		end = len(rest)
	}
	n, err := strconv.Atoi(rest[:end])
	return err == nil && n > 0
}

// alias is the registry alias an entry named its source by, empty when the
// entry wrote the source itself. It is the `registry` a read command reports.
func (d *Descriptor) alias(s Source) string {
	if _, ok := d.Registries[s.Text]; ok {
		return s.Text
	}
	return ""
}

// shortFormAlias is the alias a short-form entry resolved on: `default` when
// the descriptor declares it, a placeholder otherwise.
func (d *Descriptor) shortFormAlias() string {
	if _, ok := d.Registries[DefaultAlias]; ok {
		return DefaultAlias
	}
	return aliasPlaceholder
}

// shortFormError refuses a short-form entry: every entry names its registry,
// so the message spells the long form the entry should be written in.
func shortFormError(e Entry, alias, p string) error {
	if e.Type == TypeBundle {
		return errf(ExitConfig, "short-form-entry",
			"%s:%d: bundle entry %q names no registry; write its source:\n"+
				"           - name: %s\n"+
				"             source: %s\n"+
				"         -> souk doctor --fix          (rewrites every short-form entry)",
			DescriptorName, e.Line, e.Name, e.Name, alias)
	}
	return errf(ExitConfig, "short-form-entry",
		"%s:%d: short-form %s entry %q names no registry; write it in the long form:\n"+
			"           - source: %s\n"+
			"             include: [%s]\n"+
			"         -> souk doctor --fix          (rewrites every short-form entry)",
		DescriptorName, e.Line, e.Type, e.Name, alias, p)
}
