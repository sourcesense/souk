package cli

import (
	"cmp"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Discovery is how a resource is found without knowing its path: `ls -a`,
// `info` and the interactive picker of `add` all read a registry that
// no lock pins and nothing verifies, so they read through the discovery half of
// the cache (section 2) and never write.
//
// A conventional registry answers with a depth-1 scan of its convention
// directories. A repo that exposes none of them can only be walked for
// `SKILL.md`, the sole unambiguous marker: a rule is any `.md`, so on such a
// repo rules need an explicit `--include`.

// maxDiscoveryDepth bounds the walk of a non-conventional repo.
const maxDiscoveryDepth = 5

// discoverer scans sources for the read-only commands: one clone per source per
// invocation, cached across invocations for as long as the discovery TTL allows.
type discoverer struct {
	d      *Descriptor
	cache  cache
	clones []func()
}

func newDiscoverer(g Globals, d *Descriptor) *discoverer {
	return &discoverer{d: d, cache: newCache(g)}
}

func (dc *discoverer) close() {
	for _, rm := range dc.clones {
		rm()
	}
}

// registry is the scanned tree of a source: the directory itself for a path
// registry, and for a git one the discovery cache, or a shallow clone of the ref
// when the cache does not cover it. Nothing here is pinned to a revision: a
// listing is allowed to be as fresh as the ref, which is why the cached copy
// carries a TTL and no command that writes may read it.
func (dc *discoverer) registry(src Source, ref string) (*registry, error) {
	ref = gitRef(src, ref)
	root := filepath.Join(dc.d.Root, filepath.FromSlash(src.Dir))
	if !src.IsPath() {
		dir, ok := dc.cache.discovery(src, ref, DiscoveryTTL)
		if !ok {
			clone, rm, err := cloneRef(src.Fetch, ref)
			if err != nil {
				return nil, err
			}
			dc.clones = append(dc.clones, rm)
			dc.cache.putDiscovery(src, ref, clone)
			dir = clone
		}
		root = dir
	}
	return scanRegistry(root, src.String())
}

// conventional reports whether the registry exposes any of the four convention
// directories. Everything else is a third-party repo, discoverable for skills
// only and never listed by `ls -a`.
func (r *registry) conventional() bool { return len(r.dirs) > 0 }

// description is the registry metadata of a resource: the `description` key in
// the frontmatter of a skill's manifest or of the README at a rule's root, or
// the top-level one of a preset. It is empty when there is none.
func (r *registry) description(typ, p string) string {
	file := filepath.Join(r.root, filepath.FromSlash(p))
	switch typ {
	case TypeSkill:
		return frontmatterDescription(readAll(filepath.Join(file, SkillManifest)))
	case TypeRule, TypeBundle:
		return frontmatterDescription(readAll(filepath.Join(file, RuleManifest)))
	case TypePreset:
		return yamlDescription(readAll(file))
	case TypePlugin:
		pl, _ := r.pluginAt(p)
		return pl.desc
	default:
		return ""
	}
}

func readAll(p string) []byte {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	return b
}

// frontmatterDescription reads the description out of a leading `---` block.
func frontmatterDescription(b []byte) string {
	start, stop, ok := frontmatter(b)
	if !ok {
		return ""
	}
	return yamlDescription(b[start:stop])
}

func yamlDescription(b []byte) string {
	var v struct{ Description string }
	yaml.Unmarshal(b, &v)
	return v.Description
}

// listedDescription squeezes a description into one table cell: registry
// descriptions run to several lines and a few hundred characters, which no
// listing has room for.
const maxListedDescription = 72

func listedDescription(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	rs := []rune(s)
	if len(rs) <= maxListedDescription {
		return s
	}
	cut := string(rs[:maxListedDescription])
	if i := strings.LastIndex(cut, " "); i > maxListedDescription/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,.;:-") + "..."
}

// skillDirs walks a tree and marks every directory carrying a SKILL.md: the
// `skills/` of a conventional registry, where a publisher is free to file
// skills under categories, and the whole of a repo that exposes no convention
// directory at all. `.git/` and the dotdirs are skipped, a skill's own subtree
// is its content and is not descended, and the walk stops at maxDiscoveryDepth
// - capped says whether it had to.
func skillDirs(root string) (paths []string, capped bool) {
	filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil // an unreadable corner is a gap in a listing, not a failure
		}
		link := e.Type()&fs.ModeSymlink != 0
		if !e.IsDir() && !link {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if strings.HasPrefix(e.Name(), ".") {
			if link {
				return nil
			}
			return fs.SkipDir
		}
		if link {
			// WalkDir does not follow symlinks, so a symlinked skill would
			// vanish before anything could judge it. It is published, and a
			// materialised resource may hold no symlink, so it is turned up
			// here and refused where every other unusable resource is. A
			// dangling link has no target to stat and is turned up all the
			// same: it is a symlink in a registry either way.
			st, err := os.Stat(p)
			if err != nil || (st.IsDir() && hasManifest(p)) {
				paths = append(paths, rel)
			}
			return nil
		}
		if hasManifest(p) {
			paths = append(paths, rel)
			return fs.SkipDir
		}
		if strings.Count(rel, "/")+1 >= maxDiscoveryDepth {
			capped = true
			return fs.SkipDir
		}
		return nil
	})
	slices.Sort(paths)
	return paths, capped
}

// hasManifest reports whether a directory carries the file that marks a skill.
func hasManifest(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, SkillManifest))
	return err == nil && st.Mode().IsRegular()
}

// found is one resource a read command turned up, installed or not.
type found struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Registry    string `json:"registry,omitempty"`
	Plugin      string `json:"plugin,omitempty"`
	Path        string `json:"path"`
	Description string `json:"description,omitempty"`
}

// ungroupedPlugin is what a skill no plugin lists is filed under. It is a
// heading, not a name: nothing installs it, because it is the residue of a
// subtraction and its contents change whenever a registry catalogues one more
// skill upstream.
const ungroupedPlugin = "altre"

// Plain `ls` and `ls -a` are two shapes, so each always carries its own key.
type lsData struct {
	Rows []StatusRow `json:"rows"`
}

type lsAvailableData struct {
	Available []found `json:"available"`
}

type infoData struct {
	found
	Source    string `json:"source"`
	Ref       string `json:"ref,omitempty"`
	State     string `json:"state,omitempty"`
	Installed bool   `json:"installed"`
}

// discoveryData is what `add` reports when a selection is missing: the paths it
// found, so a non-interactive caller can repeat the command with --include.
type discoveryData struct {
	Source     string   `json:"source"`
	Candidates []string `json:"candidates"`
}

// lsProject is the half of `ls` every resource type shares: the one flag it
// takes, the project it reads, and the `-a` listing, which it answers itself.
// A nil descriptor means it has answered and the caller is done; otherwise the
// caller has only its own declared rows left to build.
func lsProject(g Globals, typ, section string, args []string, r *Reporter) (*Descriptor, error) {
	all := false
	for _, a := range args {
		switch a {
		case "-a", "--all":
			all = true
		default:
			return nil, errf(ExitConfig, "unexpected-argument", "%s ls does not accept %s", section, a)
		}
	}
	d, err := loadProject(g)
	if err != nil {
		return nil, err
	}
	if all {
		return nil, lsAvailable(g, d, typ, section, r)
	}
	return d, nil
}

func runLs(g Globals, typ, section string, args []string, r *Reporter) error {
	d, err := lsProject(g, typ, section, args, r)
	if d == nil {
		return err
	}
	lock, err := LoadLock(d.Root)
	if err != nil {
		return err
	}
	rows, err := d.StatusRows(lock)
	if err != nil {
		return err
	}
	rows = slices.DeleteFunc(rows, func(row StatusRow) bool { return row.Type != typ })
	r.SetData(lsData{Rows: rows})
	if n := d.Deferred(lock); n > 0 {
		r.Diag(Diagnostic{Level: LevelInfo, Code: "deferred-entries", Message: deferredMessage(n)})
	}
	if len(rows) == 0 {
		r.Printf("No %s declared in %s.", section, DescriptorName)
		return nil
	}
	table := make([][]string, 0, len(rows))
	for _, row := range rows {
		table = append(table, []string{row.Resource, row.Origin, row.State})
	}
	r.Table([]string{"NAME", "ORIGIN", "STATE"}, table)
	return nil
}

// lsAvailable lists what the configured conventional registries expose. A
// non-conventional one cannot be listed - only walked, one repo at a time - so
// it is reported as an informational line pointing at `add`.
func lsAvailable(g Globals, d *Descriptor, typ, section string, r *Reporter) error {
	rows, err := scanConfigured(g, d, typ, r, func(alias string, reg *registry) []found {
		out := catalogue(reg, alias, typ)
		out = slices.DeleteFunc(out, func(f found) bool { return !listable(reg, f, r) })
		// Within a registry a plugin is a block, the blocks in name order with
		// `altre` last. A registry with no plugins sorts by name alone.
		slices.SortStableFunc(out, func(a, b found) int {
			return cmp.Or(cmp.Compare(pluginRank(a.Plugin), pluginRank(b.Plugin)),
				cmp.Compare(a.Plugin, b.Plugin), cmp.Compare(a.Name, b.Name))
		})
		return out
	})
	if err != nil {
		return err
	}
	r.SetData(lsAvailableData{Available: rows})
	if len(rows) == 0 {
		r.Printf("No %s available in the configured conventional registries.", section)
		return nil
	}
	// The plugin column appears only where a plugin loads skills: on a
	// registry with none every skill would carry the same heading, which says
	// nothing.
	if slices.ContainsFunc(rows, func(f found) bool { return f.Plugin != "" }) {
		table := make([][]string, 0, len(rows))
		for _, row := range rows {
			table = append(table, []string{row.Name, row.Plugin, row.Registry, listedDescription(row.Description)})
		}
		r.Table([]string{"NAME", "PLUGIN", "REGISTRY", "DESCRIPTION"}, table)
		return nil
	}
	table := make([][]string, 0, len(rows))
	for _, row := range rows {
		table = append(table, []string{row.Name, row.Registry, listedDescription(row.Description)})
	}
	r.Table([]string{"NAME", "REGISTRY", "DESCRIPTION"}, table)
	return nil
}

func runInfo(g Globals, typ, section string, args []string, r *Reporter) error {
	if len(args) != 1 {
		return errf(ExitConfig, "invalid-invocation", "%s info takes one name", section)
	}
	name := args[0]
	d, err := loadProject(g)
	if err != nil {
		return err
	}
	dc := newDiscoverer(g, d)
	defer dc.close()
	lock, err := LoadLock(d.Root)
	if err != nil {
		return err
	}

	// A declared resource is described from its own entry: that is the source,
	// the ref and the path this project actually installs from. A glob entry is
	// resolved from the lock, so `info` sees what `status` and `ls` see.
	resources, err := d.ResourcesFromLock(lock)
	if err != nil {
		return err
	}
	for _, res := range resources {
		if res.Type != typ || !strings.EqualFold(res.Name, name) {
			continue
		}
		desc := ""
		if reg, err := dc.registry(res.Source, res.Ref); err == nil {
			desc = reg.description(typ, res.Path)
		}
		return reportInfo(r, declaredInfo(d, res, lock, desc))
	}
	// Otherwise it is looked up where `ls -a` would have found it.
	p := registryPath(typ, name)
	matches, err := scanConfigured(g, d, typ, r, func(alias string, reg *registry) []found {
		if !reg.has(typ, p) {
			return nil
		}
		return []found{{Name: name, Type: typ, Registry: alias, Path: p, Description: reg.description(typ, p)}}
	})
	if err != nil {
		return err
	}
	if len(matches) > 0 {
		src, err := d.source(matches[0].Registry, 0)
		if err != nil {
			return err
		}
		// The lock's silence covers two cases. A glob entry the lock does not
		// yet cover still declares what it selects, so it is described like a
		// literal one - state and all - and carries the diagnostic `status`
		// and `ls` carry. Only a resource no entry selects is undeclared.
		if res, ok := d.deferredResource(lock, typ, matches[0].Path, src); ok {
			if n := d.Deferred(lock); n > 0 {
				r.Diag(Diagnostic{Level: LevelInfo, Code: "deferred-entries", Message: deferredMessage(n)})
			}
			return reportInfo(r, declaredInfo(d, res, lock, matches[0].Description))
		}
		return reportInfo(r, infoData{found: matches[0], Source: lockSource(src), Ref: gitRef(src, "")})
	}
	return errf(ExitConfig, "unknown-resource",
		"no %s named %q is declared in %s or exposed by the configured conventional registries", typ, name, DescriptorName)
}

// declaredInfo describes a resource the project declares, from its own entry:
// the source, ref and path this project installs from, and the state the lock
// and the tree give it.
func declaredInfo(d *Descriptor, res Resource, lock *Lock, desc string) infoData {
	return infoData{
		found:     found{Name: res.Name, Type: res.Type, Registry: d.alias(res.Source), Path: res.Path, Description: desc},
		Source:    lockSource(res.Source),
		Ref:       gitRef(res.Source, res.Ref),
		State:     d.state(res, lock),
		Installed: true,
	}
}

// reportInfo prints one row per field, under the same names the --json payload
// uses: `source` is the source, spelled the way the lock spells it, and
// `registry` the alias the descriptor named it by, when it named one.
func reportInfo(r *Reporter, info infoData) error {
	r.SetData(info)
	rows := [][]string{
		{"name", info.Name},
		{"type", info.Type},
		{"source", info.Source},
	}
	if info.Registry != "" {
		rows = append(rows, []string{"registry", info.Registry})
	}
	if info.Ref != "" {
		rows = append(rows, []string{"ref", info.Ref})
	}
	rows = append(rows, []string{"path", info.Path})
	if info.Description != "" {
		rows = append(rows, []string{"description", info.Description})
	}
	state := "not declared in " + DescriptorName
	if info.Installed {
		state = info.State
	}
	rows = append(rows, []string{"state", state})
	for _, row := range rows {
		r.Printf("%-12s %s", row[0], row[1])
	}
	return nil
}

// catalogue is the depth-1 listing of one type in a conventional registry.
func catalogue(reg *registry, alias, typ string) []found {
	var out []found
	for _, p := range reg.paths[typ] {
		f := found{
			Name:        strings.TrimSuffix(defaultName(typ, p), ".yaml"),
			Type:        typ,
			Registry:    alias,
			Path:        p,
			Description: reg.description(typ, p),
		}
		if typ == TypeSkill && reg.grouping() {
			f.Plugin = reg.pluginOf(p)
		}
		if pl, ok := reg.pluginAt(p); ok && typ == TypePlugin {
			f.Name = pl.name
		}
		out = append(out, f)
	}
	return out
}

// pluginRank sorts `altre` after every plugin heading.
func pluginRank(name string) int {
	if name == ungroupedPlugin {
		return 1
	}
	return 0
}

// listable reports whether a resource a registry publishes is one a listing
// may advertise: a listing offers names to type, so a resource `add` or
// `presets apply` would refuse is warned about instead of being offered.
func listable(reg *registry, f found, r *Reporter) bool {
	if f.Type == TypePreset {
		return applicablePreset(reg, f, r)
	}
	return listableLink(reg, f.Type, f.Registry, f.Path, r)
}

// listableLink reports whether a resource a registry publishes can be
// installed at all. A registry-side entry that is a symlink - a rule's file or
// a skill's directory - is refused when the resource is
// materialised, so listing it would offer a name whose only use is exit 2: it
// is a warning rather than a row, exactly as an unapplicable preset is.
func listableLink(reg *registry, typ, alias, p string, r *Reporter) bool {
	full := filepath.Join(reg.root, filepath.FromSlash(p))
	st, err := os.Lstat(full)
	if err != nil || st.Mode()&fs.ModeSymlink == 0 {
		return true
	}
	target, _ := os.Readlink(full)
	r.Diag(Diagnostic{Level: LevelWarning, Code: "unsafe-" + typ, Message: fmt.Sprintf(
		"%s %s in registry %s is not listed: it is a symlink to %s, which a materialised resource may not hold",
		typ, defaultName(typ, p), alias, target)})
	return false
}

// scanConfigured runs collect over every configured registry that follows the
// convention - or, for plugins, that publishes one: a plugin.json is a marker
// as unambiguous as a SKILL.md - in alias order, and concatenates what it makes of each: a registry
// is a block of the listing, because a plugin belongs to the registry that
// declares it and interleaving two registries would group what is not one group.
// Ordering within a block is the collector's business. A source that follows no
// convention is not listable: it gets the informational line that points at
// `add`. A registry that cannot be read is a warning, so one broken alias does
// not hide the others.
func scanConfigured(g Globals, d *Descriptor, typ string, r *Reporter, collect func(string, *registry) []found) ([]found, error) {
	dc := newDiscoverer(g, d)
	defer dc.close()
	var out []found
	for _, alias := range slices.Sorted(maps.Keys(d.Registries)) {
		src, err := d.source(alias, 0)
		if err != nil {
			return nil, err
		}
		reg, err := dc.registry(src, "")
		if err != nil {
			r.Diag(Diagnostic{Level: LevelWarning, Code: "registry-unreadable",
				Message: fmt.Sprintf("registry %s cannot be read: %v", alias, err)})
			continue
		}
		if !reg.conventional() && (typ != TypePlugin || len(reg.plugins) == 0) {
			// Spell the source the way the lock and `status` do.
			r.Diag(Diagnostic{Level: LevelInfo, Code: "non-conventional-source", Message: fmt.Sprintf(
				"registry %s (%s) follows no folder convention, so it cannot be listed; run `souk skills add %s` to discover what it holds",
				alias, lockSource(src), d.Registries[alias].Source)})
			continue
		}
		out = append(out, collect(alias, reg)...)
	}
	return out, nil
}

// selectFrom is the discovery `add` runs when the invocation names a source and
// selects nothing from it: the candidates, then either a prompt or exit 2.
func selectFrom(g Globals, d *Descriptor, typ, source, ref string, r *Reporter) ([]string, error) {
	src, err := d.source(source, 0)
	if err != nil {
		return nil, err
	}
	dc := newDiscoverer(g, d)
	defer dc.close()
	reg, err := dc.registry(src, ref)
	if err != nil {
		return nil, err
	}
	candidates, err := exposed(reg, typ, r)
	if err != nil {
		return nil, err
	}
	if !interactive(g) {
		r.SetData(discoveryData{Source: src.String(), Candidates: candidates})
		return nil, errf(ExitConfig, "missing-selection",
			"%s exposes %d %ss and nothing selects one:\n  %s\nrepeat with --include <path>... or --all",
			src.String(), len(candidates), typ, strings.Join(candidates, "\n  "))
	}
	// One source needs no heading of its own: its plugins, or its
	// resources, are the top of the tree.
	tree := pickTree(d, typ, source, reg, candidates)
	var paths []string
	for _, n := range runPicker(r, fmt.Sprintf("%s in %s", pickTitle(typ), src.String()), tree.children) {
		paths = append(paths, n.path)
	}
	return paths, nil
}

// pickTitle heads the picker: "Skills", "Rules".
func pickTitle(typ string) string { return strings.ToUpper(typ[:1]) + typ[1:] + "s" }

// pickEverywhere is `add` with nothing named: the picker over every configured
// registry, and one entry per registry something was picked from.
func pickEverywhere(g Globals, d *Descriptor, typ string, r *Reporter) ([]Entry, error) {
	var roots []*pickNode
	var err error
	withSpinner(r, "reading the registries", func(quiet *Reporter) {
		_, err = scanConfigured(g, d, typ, quiet, func(alias string, reg *registry) []found {
			candidates := slices.DeleteFunc(slices.Clone(reg.paths[typ]), func(p string) bool {
				return !listableLink(reg, typ, alias, p, quiet)
			})
			if len(candidates) > 0 {
				roots = append(roots, pickTree(d, typ, alias, reg, candidates))
			}
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	if len(roots) == 0 {
		return nil, errf(ExitConfig, "empty-source", "the configured registries expose no %s", typ)
	}
	picked := runPicker(r, pickTitle(typ), roots)
	var out []Entry
	for _, root := range roots {
		var paths []string
		for _, n := range picked {
			if n.source == root.source {
				paths = append(paths, n.path)
			}
		}
		if len(paths) > 0 {
			out = append(out, Entry{Type: typ, Source: root.source, Include: paths})
		}
	}
	return out, nil
}

// exposed is what a source holds of a type: the depth-1 scan on a conventional
// registry, and the SKILL.md walk on anything else. It is the one list behind
// both the picker and `--all`, so the two always select the same thing.
func exposed(reg *registry, typ string, r *Reporter) ([]string, error) {
	var candidates []string
	switch {
	case reg.conventional() || typ == TypePlugin:
		candidates = slices.DeleteFunc(slices.Clone(reg.paths[typ]), func(p string) bool {
			return !listableLink(reg, typ, reg.name, p, r)
		})
	case typ != TypeSkill:
		return nil, errf(ExitConfig, "non-conventional-source",
			"%s follows no folder convention, and %s is the only unambiguous marker of a resource, so only skills can be discovered there; select the %ss with --include <path>...",
			reg.name, SkillManifest, typ)
	default:
		candidates = reg.paths[TypeSkill]
		if reg.capped {
			r.Diag(Diagnostic{Level: LevelInfo, Code: "discovery-depth-capped", Message: fmt.Sprintf(
				"the walk of %s stopped at depth %d; deeper directories were not looked at, so select them with --include <path>...",
				reg.name, maxDiscoveryDepth)})
		}
	}
	if len(candidates) == 0 {
		return nil, errf(ExitConfig, "empty-source", "%s exposes no %s", reg.name, typ)
	}
	return candidates, nil
}
