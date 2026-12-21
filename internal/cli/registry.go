package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// TypePreset completes the folder convention: presets are scanned like the
// other three, and consumed by a later command.
const TypePreset = "preset"

// registryDirs is the folder convention (SPEC section 4): the depth-1
// directories a registry may expose, by resource type. A registry may expose
// only some of them.
var registryDirs = map[string]string{
	TypeSkill:  "skills",
	TypeRule:   "rules",
	TypeBundle: "bundles",
	TypePreset: "presets",
}

// registry is a scanned path registry: the registry-root-relative paths it
// exposes, by resource type, plus what each plugin it publishes declares.
//
// Presets and rules are found at depth 1 of their convention
// directory. Skills are not: a skill is marked by its own `SKILL.md` and a
// registry is free to file it under categories, so `skills/` is walked rather
// than listed.
type registry struct {
	root    string // filesystem path of the registry root
	name    string // what the descriptor called it, for diagnostics
	paths   map[string][]string
	dirs    map[string]bool // which convention directories the registry exposes
	plugins []regPlugin     // by name, then path
	capped  bool            // the walk of a non-conventional repo stopped at maxDiscoveryDepth
	pinned  string          // the revision souk.lock pins it at, empty when resolved from the remote
}

func scanRegistry(root, name string) (*registry, error) {
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return nil, errf(ExitConfig, "registry-not-found",
			"path registry %s is not a directory", name)
	}
	r := &registry{root: root, name: name, paths: map[string][]string{}, dirs: map[string]bool{}}
	for typ, dir := range registryDirs {
		if _, err := os.Stat(filepath.Join(root, dir)); err != nil {
			continue // a registry may expose only some of the four
		}
		r.dirs[typ] = true
		if typ == TypeSkill {
			found, _ := skillDirs(filepath.Join(root, dir))
			for _, p := range found {
				r.paths[typ] = append(r.paths[typ], dir+"/"+p)
			}
			slices.Sort(r.paths[typ])
			continue
		}
		entries, err := os.ReadDir(filepath.Join(root, dir))
		if err != nil {
			continue
		}
		for _, e := range entries {
			// os.Stat follows a symlink, so a symlinked directory is scanned
			// as the resource it names instead of vanishing before any
			// filter. A dangling link has no target to stat, so it is scanned
			// as the shape its own directory implies: it is a symlink in a
			// registry resource either way, and must be judged as one.
			st, err := os.Stat(filepath.Join(root, dir, e.Name()))
			isDir := err == nil && st.IsDir()
			if err != nil && e.Type()&fs.ModeSymlink != 0 {
				isDir = typ != TypePreset
			}
			if !convention(typ, filepath.Join(root, dir, e.Name()), e.Name(), isDir) {
				continue
			}
			r.paths[typ] = append(r.paths[typ], dir+"/"+e.Name())
		}
		slices.Sort(r.paths[typ])
	}
	// A repo exposing no convention directory is walked for SKILL.md, so what
	// discovery offers is also what an include is matched against.
	if !r.conventional() {
		r.paths[TypeSkill], r.capped = skillDirs(root)
		slices.Sort(r.paths[TypeSkill])
	}
	// A plugin is marked by its plugin.json wherever it sits, and the skills it
	// loads are skills wherever they sit: one inside a plugin can be taken
	// alone, so the plugins' skills join whatever the scan found.
	r.plugins = scanPlugins(root)
	for _, pl := range r.plugins {
		r.paths[TypePlugin] = append(r.paths[TypePlugin], pl.path)
		r.paths[TypeSkill] = append(r.paths[TypeSkill], pl.skills...)
	}
	slices.Sort(r.paths[TypePlugin])
	slices.Sort(r.paths[TypeSkill])
	r.paths[TypeSkill] = slices.Compact(r.paths[TypeSkill])
	return r, nil
}

// harnessDirs are the directories each harness of the table owns in a
// project. In a registry they hold what it installs for itself, which is never
// registry content.
func harnessDirs() []string {
	var out []string
	for _, h := range harnessTable {
		if h.own != "" {
			out = append(out, h.own)
		}
	}
	return out
}

// underHarnessDir reports whether a slash-separated path lies in a harness
// directory.
func underHarnessDir(p string) bool {
	p = "/" + p + "/"
	return slices.ContainsFunc(harnessDirs(), func(d string) bool { return strings.Contains(p, "/"+d+"/") })
}

// convention reports whether an entry of the type's directory is a resource of
// that type: a directory for rules, a single file for presets, and for a
// bundle a directory carrying the taskfile that is the whole point of one.
// Skills do not pass through here - they are walked for, not listed.
//
// A symlinked entry is left to pass: it is refused where every other unusable
// resource is, and dropping it here would turn a listing's warning into a
// silence.
func convention(typ, full, name string, isDir bool) bool {
	if typ == TypePreset {
		return !isDir && strings.HasSuffix(name, ".yaml")
	}
	if typ == TypeBundle && isDir && !isSymlink(full) {
		return bundleHasTaskfile(full)
	}
	return isDir
}

func isSymlink(p string) bool {
	st, err := os.Lstat(p)
	return err == nil && st.Mode()&fs.ModeSymlink != 0
}

// match selects the scanned paths of a type that a pattern matches. A pattern
// without a `/` also matches on the resource name alone, so `include: ["*"]`
// selects everything the registry exposes of that type.
func (r *registry) match(typ, pat string) []string {
	var out []string
	for _, p := range r.paths[typ] {
		if matchPath(pat, p) {
			out = append(out, p)
		}
	}
	return out
}

// has reports whether the registry carries a resource of that type at p, with
// the shape the type requires. p may point outside the convention directories
// (sub-registry), in which case only the shape is checked.
func (r *registry) has(typ, p string) bool {
	full := filepath.Join(r.root, filepath.FromSlash(p))
	if typ == TypePlugin && !isSymlink(full) {
		return hasPluginManifest(full)
	}
	st, err := os.Stat(full)
	if err != nil {
		// A dangling symlink is published but unusable: the registry does
		// carry it, so `add` refuses it as the symlink it is rather than as a
		// name that was never published.
		li, _ := os.Lstat(full)
		return li != nil && li.Mode()&fs.ModeSymlink != 0
	}
	return st.IsDir()
}

// matchPath is how an include/exclude pattern is compared with a registry
// path, wherever the paths come from: the tree a sync scanned, or the ones the
// lock wrote down. A pattern without a separator also matches the last
// component, so a bare glob selects by name.
func matchPath(pat, p string) bool {
	if ok, _ := path.Match(pat, p); ok {
		return true
	}
	if strings.Contains(pat, "/") {
		return false
	}
	ok, _ := path.Match(pat, path.Base(p))
	return ok
}

// pluginManifest is the file that makes a directory a Claude Code plugin, and
// the only file souk reads in one. A marketplace.json is never read: it is an
// index, and the convention is the only way into a registry.
const pluginManifest = ".claude-plugin/plugin.json"

// regPlugin is one plugin a registry publishes.
type regPlugin struct {
	path   string   // registry-root-relative, `.` for a plugin at the root
	name   string   // the plugin.json name, which is where it is installed
	desc   string   // the plugin.json description
	skills []string // the registry paths of the skills it loads
	deps   []string // the plugin.json names of the plugins it depends on
}

// manifest is what souk reads in a plugin.json: the name and description, the
// skills it adds to the default directory, the plugins it depends on, and
// every key at all, for the `./` paths they name.
type manifest struct {
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	Skills       json.RawMessage `json:"skills"`
	Dependencies json.RawMessage `json:"dependencies"`
}

// dependencies are the plugin names a plugin.json depends on. Claude Code
// does not load a plugin whose dependency is missing. Only plain names are
// read: an entry of any other shape is skipped.
func (m manifest) dependencies() []string {
	var raw []json.RawMessage
	_ = json.Unmarshal(m.Dependencies, &raw)
	var out []string
	for _, x := range raw {
		var name string
		if json.Unmarshal(x, &name) == nil && name != "" {
			out = append(out, name)
		}
	}
	return out
}

// hasPluginManifest reports whether a directory carries the file that marks a
// plugin.
func hasPluginManifest(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(pluginManifest)))
	return err == nil && st.Mode().IsRegular()
}

// readManifest reads a plugin's plugin.json, parsed and raw; an unreadable or
// invalid one reads as empty.
func readManifest(dir string) (manifest, []byte) {
	b, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(pluginManifest)))
	var m manifest
	_ = json.Unmarshal(b, &m)
	return m, b
}

// scanPlugins walks a registry for plugin.json at any depth. The dotdirs are
// skipped - `.git`, and `.claude-plugin` itself - and a plugin's own subtree is
// walked on, because a plugin may carry others. A symlinked directory carrying
// a manifest is turned up, to be refused where every other symlink is.
func scanPlugins(root string) []regPlugin {
	var out []regPlugin
	filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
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
		if rel != "." && strings.HasPrefix(e.Name(), ".") {
			if link {
				return nil
			}
			return fs.SkipDir
		}
		if !hasPluginManifest(p) {
			return nil
		}
		m, _ := readManifest(p)
		pl := regPlugin{path: rel, name: m.Name, desc: m.Description, deps: m.dependencies()}
		if !link {
			for _, s := range loadedSkills(p, m) {
				pl.skills = append(pl.skills, path.Join(rel, s))
			}
		}
		out = append(out, pl)
		return nil
	})
	slices.SortFunc(out, func(a, b regPlugin) int { return cmp.Or(cmp.Compare(a.name, b.name), cmp.Compare(a.path, b.path)) })
	return out
}

// loadedSkills are the skills a plugin loads, relative to its root: the ones
// directly under its `skills/` directory, plus the ones its `skills` key names
// - a path or an array of paths, each one skill or the skills directly under
// it. The key adds to the default directory, it does not replace it.
func loadedSkills(root string, m manifest) []string {
	var out []string
	for _, dir := range append([]string{"skills"}, pathList(m.Skills)...) {
		dir, ok := inside(dir)
		if !ok {
			continue
		}
		full := filepath.Join(root, filepath.FromSlash(dir))
		if hasManifest(full) {
			out = append(out, dir)
			continue
		}
		entries, _ := os.ReadDir(full)
		for _, e := range entries {
			if e.IsDir() && hasManifest(filepath.Join(full, e.Name())) {
				out = append(out, path.Join(dir, e.Name()))
			}
		}
	}
	// What a registry installs or keeps for itself is never registry content,
	// even when a plugin.json points into a harness directory.
	out = slices.DeleteFunc(out, underHarnessDir)
	slices.Sort(out)
	return slices.Compact(out)
}

// inside cleans a path a plugin.json names and reports whether it is one
// under the plugin's root: the root itself is not, nor anything above it.
func inside(p string) (string, bool) {
	c := path.Clean(strings.TrimPrefix(p, "./"))
	if c == "." || c == ".." || strings.HasPrefix(c, "../") || path.IsAbs(c) {
		return "", false
	}
	return c, true
}

// pathList reads a `skills` field, which is one path or an array of them.
func pathList(raw json.RawMessage) []string {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{one}
	}
	var many []string
	_ = json.Unmarshal(raw, &many)
	return many
}

// pluginComponents are what Claude Code reads from a plugin's root by default:
// the component directories, `scripts/` because hooks call into it by
// documented convention, and the configuration files. `skills/` is not here:
// it is installed one loaded skill at a time.
var pluginComponents = []string{
	".claude-plugin", "commands", "agents", "hooks", "output-styles", "workflows", "themes", "monitors", "bin", "scripts",
	".mcp.json", ".lsp.json", "settings.json",
	"package.json", "package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock", "bun.lockb",
}

// pluginSet is what a plugin installs, relative to its root: the default
// components, the skills it loads, and every `./` path any key of its
// plugin.json names, at any nesting, as long as it stays under the root. The
// `skills` key is the exception: its paths are skill directories, already
// resolved one skill at a time.
func pluginSet(root string) []string {
	m, raw := readManifest(root)
	set := slices.Clone(pluginComponents)
	set = append(set, loadedSkills(root, m)...)
	var doc map[string]any
	_ = json.Unmarshal(raw, &doc)
	delete(doc, "skills")
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case string:
			if strings.HasPrefix(v, "./") {
				if p, ok := inside(v); ok {
					set = append(set, p)
				}
			}
		case []any:
			for _, x := range v {
				walk(x)
			}
		case map[string]any:
			for _, x := range v {
				walk(x)
			}
		}
	}
	walk(doc)
	slices.Sort(set)
	return slices.Compact(set)
}

// pluginsNamed are the plugins a registry publishes under one name.
func (r *registry) pluginsNamed(name string) []regPlugin {
	var out []regPlugin
	for _, pl := range r.plugins {
		if pl.name == name {
			out = append(out, pl)
		}
	}
	return out
}

// pluginAt is the plugin at a registry path.
func (r *registry) pluginAt(p string) (regPlugin, bool) {
	i := slices.IndexFunc(r.plugins, func(pl regPlugin) bool { return pl.path == p })
	if i < 0 {
		return regPlugin{}, false
	}
	return r.plugins[i], true
}

// plugin returns the skill paths the first plugin of that name loads, and
// whether the registry publishes one that loads any.
func (r *registry) plugin(name string) ([]string, bool) {
	for _, pl := range r.pluginsNamed(name) {
		if len(pl.skills) > 0 {
			return pl.skills, true
		}
	}
	return nil, false
}

// grouping reports whether any plugin of the registry loads a skill: without
// one there is nothing to group skills under.
func (r *registry) grouping() bool {
	return slices.ContainsFunc(r.plugins, func(pl regPlugin) bool { return len(pl.skills) > 0 })
}

// pluginOf is the plugin a skill is filed under: the first, in name order, of
// the plugins that load it, and `altre` when none does.
func (r *registry) pluginOf(skill string) string {
	for _, pl := range r.plugins {
		if slices.Contains(pl.skills, skill) {
			return pl.name
		}
	}
	return ungroupedPlugin
}

// selection matches an entry's include against the scanned tree. A pattern
// that selects nothing is an error.
func (r *registry) selection(e Entry) ([]match, error) {
	var out []match
	for _, pat := range e.Include {
		m := r.match(e.Type, pat)
		if len(m) == 0 {
			if e.Type == TypePlugin && !isGlob(pat) {
				return nil, notInRegistry(e.Type, pat, r)
			}
			return nil, emptyInclude(e, pat, r)
		}
		for _, p := range m {
			pl, _ := r.pluginAt(p)
			out = append(out, match{path: p, name: pl.name})
		}
	}
	return out, nil
}

// updateHint is what a not-found error adds when the registry was read at the
// lock's pin: what was published after it is reached only by `souk update`.
func (r *registry) updateHint() string {
	if r.pinned == "" {
		return ""
	}
	return fmt.Sprintf("; %s pins it at %s, run `souk update` if it was published later", LockName, abbrev(r.pinned))
}

// pluginPath is the path of the one plugin a registry publishes under a name.
func (r *registry) pluginPath(name string) (string, error) {
	pls := r.pluginsNamed(name)
	switch len(pls) {
	case 0:
		return "", errf(ExitConfig, "resource-not-in-registry",
			"registry %s publishes no plugin named %q%s", r.name, name, r.updateHint())
	case 1:
		return pls[0].path, nil
	}
	var at []string
	for _, pl := range pls {
		at = append(at, pl.path)
	}
	return "", errf(ExitConfig, "ambiguous-name",
		"registry %s publishes %d plugins named %q, at %s; select one with --include <path>",
		r.name, len(pls), name, strings.Join(at, ", "))
}
