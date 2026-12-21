package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// A preset is a partial souk.yaml published in a registry (SPEC section 5). It
// carries declarations, not files: `apply` expands it into the descriptor once
// and nothing survives the expansion but a provenance comment per entry, which
// is why no preset ever reaches the lockfile.

// presetKeys are the keys a preset may declare. skills_dir, rules_dir and
// resources_dir are deliberately not among them: where a project installs its
// managed resources, and where a bundle seeds what the project then owns, is
// the project's choice, not a preset's.
var presetKeys = []string{"version", "description", "registries", "skills", "plugins", "rules", "bundles"}

// Preset is presets/<name>.yaml after parsing.
type Preset struct {
	Name        string
	Sha         string // the revision the provenance comment records
	Registry    string // the alias it was found in
	Description string
	Registries  map[string]string
	Skills      []Entry
	Plugins     []Entry
	Rules       []Entry
	Bundles     []Entry
}

// presetFile is where the folder convention puts a preset.
func presetFile(name string) string { return registryDirs[TypePreset] + "/" + name + ".yaml" }

// parsePreset validates a preset against the grammar of the descriptor, minus
// the keys a preset may not have and plus the rule that is its own: every
// entry names an alias the preset declares.
func parsePreset(name, file string, b []byte) (*Preset, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, errf(ExitConfig, "invalid-yaml", "%s is not valid YAML: %v", file, err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errf(ExitConfig, "invalid-preset", "%s is not a mapping", file)
	}
	pairs, err := mapPairs(doc.Content[0], file)
	if err != nil {
		return nil, inPreset(file, err)
	}
	p := &Preset{Name: name, Registries: map[string]string{}}
	seen := map[string]bool{}
	for _, pair := range pairs {
		key, val := pair.key.Value, pair.val
		if seen[key] {
			return nil, errf(ExitConfig, "duplicate-key", "%s:%d: key %q is declared twice", file, pair.key.Line, key)
		}
		seen[key] = true
		switch key {
		case "version":
			var version int
			if err := val.Decode(&version); err != nil || version != DescriptorVersion {
				return nil, errf(ExitConfig, "unsupported-version",
					"%s:%d: unrecognised version %q: update souk", file, val.Line, val.Value)
			}
		case "description":
			err = val.Decode(&p.Description)
		case "registries":
			var regs map[string]Registry
			if regs, err = decodeRegistries(val, file, true); err == nil {
				for alias, reg := range regs {
					p.Registries[alias] = reg.Source
				}
			}
		case "skills":
			p.Skills, err = decodeEntries(val, TypeSkill)
		case "plugins":
			p.Plugins, err = decodeEntries(val, TypePlugin)
		case "rules":
			p.Rules, err = decodeEntries(val, TypeRule)
		case "bundles":
			p.Bundles, err = decodeBundles(val)
		default:
			if why, retired := retiredKeys[key]; retired {
				err = errf(ExitConfig, "retired-key", "%s:%d: %q is no longer a souk key: %s",
					file, pair.key.Line, key, why)
				break
			}
			err = errf(ExitConfig, "unknown-key", "%s:%d: unknown key %q in a preset; the allowed keys are %s",
				file, pair.key.Line, key, strings.Join(presetKeys, ", "))
		}
		if err != nil {
			return nil, inPreset(file, err)
		}
	}
	for _, e := range slices.Concat(p.Skills, p.Plugins, p.Rules, p.Bundles) {
		if e.Short {
			return nil, inPreset(file, shortFormError(e, aliasPlaceholder, registryPath(e.Type, e.Name)))
		}
		if err := p.declares(e.Source, file, e.Line, strings.TrimSpace(e.Type+" "+entrySelection(e))); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// entrySelection is what an entry selects: the registry paths for a skill, a plugin or a
// rule, the name for a bundle, which is selected by name and not by path.
func entrySelection(e Entry) string {
	return strings.TrimSpace(e.Name + " " + strings.Join(e.Include, " "))
}

// declares enforces the referential closure of a preset (SPEC section 5): an
// entry may only name an alias the preset itself declares, or the preset binds
// to whatever the applying project happens to mean by that name - and, more
// often, is inapplicable there. A source that is a git URL or a path is not a
// bare name, names no alias, and carries its own origin.
func (p *Preset) declares(source, file string, line int, entry string) error {
	if !resourceName.MatchString(source) {
		return nil
	}
	if _, ok := p.Registries[source]; ok {
		return nil
	}
	return errf(ExitConfig, "undeclared-alias",
		"%s:%d: %s names the registry alias %q, which the preset does not declare in registries: a preset is self-contained",
		file, line, entry, source)
}

// applicablePreset reports whether a preset a registry publishes can be applied
// at all. `ls -a` advertises what a project could apply, so a preset no `apply`
// would accept is a warning rather than a row, and one broken preset does not
// hide the others.
func applicablePreset(reg *registry, f found, r *Reporter) bool {
	b, err := os.ReadFile(filepath.Join(reg.root, filepath.FromSlash(f.Path)))
	if err == nil {
		_, err = parsePreset(f.Name, presetFile(f.Name), b)
	}
	if err == nil {
		return true
	}
	r.Diag(Diagnostic{Level: LevelWarning, Code: "unapplicable-preset", Message: fmt.Sprintf(
		"preset %s in registry %s is not listed: %v", f.Name, f.Registry, err)})
	return false
}

// inPreset retells an error the shared descriptor grammar raised as one about
// the preset file it was actually reading.
func inPreset(file string, err error) error {
	if e, ok := err.(*Error); ok {
		e.Message = strings.ReplaceAll(e.Message, DescriptorName, file)
	}
	return err
}

// findPreset looks a preset up in the configured registries, in alias order.
func findPreset(g Globals, d *Descriptor, r *Reporter, name string) (*Preset, error) {
	if repo, file, ref, ok := gitLocation(name); ok {
		return gitPreset(repo, file, ref)
	}
	if strings.HasPrefix(name, "https://") {
		return httpsPreset(name)
	}
	if !resourceName.MatchString(name) {
		return nil, errf(ExitConfig, "invalid-name",
			"%q is not a valid preset name, a <git-url>//<path>[@<ref>] location or an https:// URL", name)
	}
	dc := newDiscoverer(g, d)
	defer dc.close()
	var chosen *Preset
	var found []string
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
		b, err := os.ReadFile(filepath.Join(reg.root, filepath.FromSlash(presetFile(name))))
		if err != nil {
			continue
		}
		found = append(found, alias)
		if chosen != nil {
			continue
		}
		if chosen, err = parsePreset(name, presetFile(name), b); err != nil {
			return nil, err
		}
		if chosen.Sha, err = presetSha(src, b); err != nil {
			return nil, err
		}
		chosen.Registry = alias
	}
	if chosen == nil {
		return nil, errf(ExitConfig, "unknown-preset",
			"no preset named %q is exposed by the configured conventional registries", name)
	}
	if len(found) > 1 {
		r.Diag(Diagnostic{Level: LevelWarning, Code: "ambiguous-preset", Message: fmt.Sprintf(
			"preset %s is published by %s; %s wins", name, strings.Join(found, ", "), chosen.Registry)})
	}
	return chosen, nil
}

// presetSha is the revision the provenance comment records: the commit the
// registry ref resolves to, and for a path registry - which has no revision -
// the digest of the preset itself, which answers the same question.
func presetSha(src Source, body []byte) (string, error) {
	if src.IsPath() {
		sum := sha256.Sum256(body)
		return hex.EncodeToString(sum[:])[:7], nil
	}
	sha, err := resolveRef(src.Fetch, gitRef(src, ""))
	if err != nil {
		return "", err
	}
	return sha[:min(7, len(sha))], nil
}

// presetData is the --json payload of `presets apply`.
type presetData struct {
	Presets []string `json:"presets"`
	Added   []string `json:"added"`
	Skipped []string `json:"skipped"`
	DryRun  bool     `json:"dry_run,omitempty"`
	Synced  bool     `json:"synced"`
}

func runPresets(g Globals, args []string, r *Reporter) error {
	if len(args) == 0 {
		return errf(ExitConfig, "no-subcommand", "presets needs a subcommand") // see typeCommand
	}
	sub, rest := args[0], args[1:]
	r.SetCommand("presets " + sub)
	switch sub {
	case "apply":
		return runPresetsApply(g, rest, r)
	case "info":
		return runPresetsInfo(g, rest, r)
	case "ls":
		// `ls -a` is the only listing that means anything: nothing is installed.
		if slices.Contains(rest, "-a") || slices.Contains(rest, "--all") {
			d, err := loadProject(g)
			if err != nil {
				return err
			}
			return lsAvailable(g, d, TypePreset, "presets", r)
		}
		return refused("ls", "no preset is ever installed: `souk presets ls -a` lists what the registries publish, and `souk skills ls` what this project declares")
	case "rm":
		return refused("rm", "a preset leaves nothing to remove: drop what it wrote with `souk skills rm` / `souk rules rm`")
	case "update":
		return refused("update", "a preset is one-shot: re-apply it with `souk presets apply <name>`")
	case "diff":
		return refused("diff", "a preset has no trace in the lock to compare against: `souk presets apply <name> --dry-run` is the diff")
	default:
		return errf(ExitConfig, "unknown-subcommand", "unknown presets subcommand %q", sub)
	}
}

func refused(verb, why string) error {
	return errf(ExitConfig, "unsupported-verb", "presets %s does not exist: %s", verb, why)
}

func runPresetsApply(g Globals, args []string, r *Reporter) error {
	var names []string
	var dryRun, noSync bool
	for _, a := range args {
		switch a {
		case "--dry-run":
			dryRun = true
		case "--no-sync":
			noSync = true
		default:
			if strings.HasPrefix(a, "-") {
				return errf(ExitConfig, "invalid-flag", "presets apply does not accept %s", a)
			}
			names = append(names, a)
		}
	}
	if len(names) == 0 {
		return errf(ExitConfig, "missing-argument", "presets apply needs the name of a preset")
	}
	return applyPresets(g, names, dryRun, noSync, false, r)
}

// applyPresets merges the presets into the descriptor, in order, and syncs.
// With lazySync the sync runs only when the result declares a resource: init
// writes no lock for a project that installs nothing.
func applyPresets(g Globals, names []string, dryRun, noSync, lazySync bool, r *Reporter) error {
	d, err := loadProject(g)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(d.Root, DescriptorName))
	if err != nil {
		return errf(ExitConfig, "descriptor-unreadable", "cannot read %s: %v", DescriptorName, err)
	}
	before := b // what a failed sync puts back
	data := presetData{Presets: names, DryRun: dryRun}
	var collision error
	// Applying several presets is not commutative: each one merges into what
	// the previous ones left, and the earlier entry wins every collision.
	for _, name := range names {
		p, err := findPreset(g, d, r, name)
		if err != nil {
			return err
		}
		a := &presetApply{d: d, p: p, b: b, r: r}
		if err := a.run(); err != nil {
			return err
		}
		b = a.b
		if d, err = parseDescriptor(b, d.Root); err != nil {
			return withPresetHint(err, name)
		}
		// A duplicate name is not apply's to refuse: SPEC section 5 defines
		// collision here on the literal entry, and leaves the name to the
		// sync that follows, which has the message for it. Every other
		// resolution error is still the preset's fault.
		if _, err := d.Resources(); err != nil {
			e, ok := err.(*Error)
			if !ok || (e.DiagCode != "name-collision" && e.DiagCode != "duplicate-entry") {
				return withPresetHint(err, name)
			}
			collision = err
		}
		data.Added = append(data.Added, a.added...)
		data.Skipped = append(data.Skipped, a.skipped...)
	}
	verb, tail := "added", ""
	if dryRun {
		verb, tail = "would add", " (--dry-run)"
	}
	for _, w := range data.Added {
		r.Printf("%s %s to %s%s", verb, w, DescriptorName, tail)
	}
	if dryRun {
		// The dry-run is the diff, so it previews the collision the sync
		// would raise instead of becoming it.
		if collision != nil {
			r.Diag(Diagnostic{Level: LevelWarning, Code: "would-collide", Message: fmt.Sprintf(
				"%s: `souk sync` would refuse the descriptor this apply produces", collision)})
		}
		r.Printf("--dry-run: %s was not touched.", DescriptorName)
		r.SetData(data)
		return nil
	}
	if err := writeFileAtomic(filepath.Join(d.Root, DescriptorName), b, 0o644); err != nil {
		return err
	}
	if noSync {
		r.Printf("The tree was not touched: --no-sync. Run `souk sync`.")
		r.SetData(data)
		return nil
	}
	if lazySync && len(d.entries()) == 0 {
		r.SetData(data)
		return nil
	}
	if err := runSync(g, nil, r); err != nil {
		// The whole expansion goes back, not the entry that failed: a
		// descriptor the sync cannot satisfy is broken for every later command.
		restoreDescriptor(r, d.Root, before, "the sync failed")
		return err
	}
	data.Synced = true
	r.SetData(data)
	return nil
}

// withPresetHint says which preset made the descriptor unloadable: the merge is
// additive, so the only way there is a collision between what the preset brings
// and what the project already declares.
func withPresetHint(err error, name string) error {
	if e, ok := err.(*Error); ok {
		e.Message += fmt.Sprintf("; it appeared applying the preset %s, whose entries you can now edit by hand", name)
	}
	return err
}

// presetApply merges one preset into the descriptor bytes. Every write reopens
// the editor on the bytes the previous one produced, so no splice ever works on
// line numbers another splice has moved.
type presetApply struct {
	d       *Descriptor
	p       *Preset
	b       []byte
	r       *Reporter
	added   []string
	skipped []string
}

func (a *presetApply) run() error {
	if err := a.registries(); err != nil {
		return err
	}
	if err := a.entries("skills", a.p.Skills, a.d.Skills); err != nil {
		return err
	}
	if err := a.entries("plugins", a.p.Plugins, a.d.Plugins); err != nil {
		return err
	}
	if err := a.entries("rules", a.p.Rules, a.d.Rules); err != nil {
		return err
	}
	return a.bundles()
}

// bundles writes the bundles of a preset. A bundle is named rather than
// selected, so the collision the merge has to answer is on the name the entry
// installs under, and the project's own entry wins it.
func (a *presetApply) bundles() error {
	for _, e := range a.p.Bundles {
		if slices.ContainsFunc(a.d.Bundles, func(x Entry) bool { return installedName(x) == installedName(e) }) {
			a.skip("bundle %s is already declared in %s: the existing entry wins", installedName(e), DescriptorName)
			continue
		}
		lines, err := bundleLines(e)
		if err != nil {
			return err
		}
		if err := a.edit(func(ed *editor) error {
			return ed.appendItem("bundles", append([]string{a.comment()}, lines...))
		}); err != nil {
			return err
		}
		a.note("bundle " + installedName(e))
	}
	return nil
}

// installedName is the name a bundle entry installs under: `as` when it renames
// it, the registry-side name otherwise.
func installedName(e Entry) string {
	if e.As != "" {
		return e.As
	}
	return e.Name
}

// comment is the provenance line every written entry carries: per entry and not
// in one block at the top, because the merge policy interleaves the preset's
// entries with the project's own.
func (a *presetApply) comment() string {
	if a.p.Sha == "" {
		return "# from preset " + a.p.Name
	}
	return fmt.Sprintf("# from preset %s@%s", a.p.Name, a.p.Sha)
}

func (a *presetApply) edit(f func(*editor) error) error {
	e, err := newEditor(a.b)
	if err != nil {
		return err
	}
	if err := f(e); err != nil {
		return err
	}
	a.b = e.bytes()
	return nil
}

func (a *presetApply) note(what string) { a.added = append(a.added, what) }

func (a *presetApply) skip(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	a.skipped = append(a.skipped, msg)
	a.r.Diag(Diagnostic{Level: LevelWarning, Code: "preset-collision", Message: msg})
}

// registries is the referential closure of a preset: the aliases its entries
// name. An alias on the same source, however spelled, is a silent no-op, a different url behind the same
// name is exit 2 - nothing else could be right, since both are in use.
func (a *presetApply) registries() error {
	for _, alias := range slices.Sorted(maps.Keys(a.p.Registries)) {
		url := a.p.Registries[alias]
		if cur, ok := a.d.Registries[alias]; ok {
			// Only the source has to agree. A channel on the project's alias
			// is the project's own, and a preset that declares none is not
			// asking for HEAD - it is saying nothing about the channel.
			if canonicalSource(cur.Source) == canonicalSource(url) {
				continue
			}
			return errf(ExitConfig, "alias-in-use",
				"preset %s declares registry %s as %s, and %s already has it as %s; rename one of the two aliases",
				a.p.Name, alias, url, DescriptorName, registryText(cur))
		}
		if err := a.edit(func(e *editor) error {
			return e.setNested("registries", []string{alias}, scalar(url), a.comment())
		}); err != nil {
			return err
		}
		a.note("registry " + alias)
	}
	return nil
}

// entries writes the skills, plugins and rules of a preset. Collision is defined on the
// literal entry - (source, ref, path, as) - and not on the resource name: no
// glob is expanded here, so the names an entry produces are not known. A path
// the project already declares under the same (source, ref, as) is dropped from
// the entry with a warning, and an entry left with nothing is skipped whole.
func (a *presetApply) entries(section string, preset, current []Entry) error {
	for _, e := range preset {
		var write []string
		for _, p := range e.Include {
			if declaredPath(current, e, p) {
				a.skip("%s %s %s is already declared in %s: the existing entry wins", e.Type, e.Source, p, DescriptorName)
				continue
			}
			write = append(write, p)
		}
		if len(write) == 0 {
			continue
		}
		e.Include = write
		lines, err := entryLines(e)
		if err != nil {
			return err
		}
		if err := a.edit(func(ed *editor) error {
			return ed.appendItem(section, append([]string{a.comment()}, lines...))
		}); err != nil {
			return err
		}
		a.note(fmt.Sprintf("%s %s %s", e.Type, e.Source, strings.Join(write, " ")))
	}
	return nil
}

// declaredPath reports whether the descriptor already selects p through an
// entry the preset's would be indistinguishable from.
func declaredPath(current []Entry, e Entry, p string) bool {
	for _, x := range current {
		if canonicalSource(x.Source) != canonicalSource(e.Source) || x.Ref != e.Ref || x.As != e.As {
			continue
		}
		if slices.Contains(x.Include, p) {
			return true
		}
	}
	return false
}

// presetInfoData is the --json payload of `presets info`.
type presetInfoData struct {
	Name        string   `json:"name"`
	Registry    string   `json:"registry,omitempty"`
	Sha         string   `json:"sha,omitempty"`
	Description string   `json:"description,omitempty"`
	Requires    []string `json:"requires"`
	Expands     []string `json:"expands"`
}

func runPresetsInfo(g Globals, args []string, r *Reporter) error {
	if len(args) != 1 {
		return errf(ExitConfig, "invalid-invocation", "presets info takes one name")
	}
	d, err := loadProject(g)
	if err != nil {
		return err
	}
	p, err := findPreset(g, d, r, args[0])
	if err != nil {
		return err
	}
	info := presetInfoData{Name: p.Name, Registry: p.Registry, Sha: p.Sha, Description: p.Description}
	for _, alias := range slices.Sorted(maps.Keys(p.Registries)) {
		info.Requires = append(info.Requires, alias+" -> "+p.Registries[alias])
	}
	for _, e := range slices.Concat(p.Skills, p.Plugins, p.Rules, p.Bundles) {
		info.Expands = append(info.Expands, strings.TrimSpace(fmt.Sprintf("%s %s %s", e.Type, e.Source, entrySelection(e))))
	}
	r.SetData(info)
	r.Printf("%-12s %s", "name", p.Name)
	// a preset by location has no registry, and one behind https no sha
	for _, row := range [][2]string{{"registry", p.Registry}, {"sha", p.Sha}, {"description", p.Description}} {
		if row[1] != "" {
			r.Printf("%-12s %s", row[0], row[1])
		}
	}
	group := func(label string, rows []string) {
		for _, row := range rows {
			r.Printf("%-12s %s", label, row)
			label = ""
		}
	}
	group("requires", info.Requires)
	group("expands", info.Expands)
	return nil
}
