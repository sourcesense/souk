package cli

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/charmbracelet/huh"
)

// An orphan is contributed as a new resource of a git registry the descriptor
// declares. Nothing in the project changes: the orphan stays one until the
// merged change is added like any other resource (ADR-0010).

// orphanNamed is the orphan the project holds under name, if any.
func orphanNamed(d *Descriptor, lock *Lock, resources []Resource, name string) (Resource, bool) {
	known := map[string]bool{}
	if lock != nil {
		known = lockDests(d.Root, lock)
	}
	for _, res := range resources {
		known[d.dest(res)] = true
	}
	for _, o := range orphans(d, known) {
		if strings.EqualFold(o.name, name) {
			return Resource{Name: o.name, Type: o.typ}, true
		}
	}
	return Resource{}, false
}

// gitRegistries are the aliases of `registries:` that name a git repo: the
// only registries souk writes to (ADR-0008).
func gitRegistries(d *Descriptor) []string {
	var out []string
	for alias, reg := range d.Registries {
		if !isPathSource(reg.Source) {
			out = append(out, alias)
		}
	}
	slices.Sort(out)
	return out
}

// pickRegistry is the alias an orphan is published to: the one --registry
// names, the only git registry there is, or the one the user picks.
func pickRegistry(g Globals, r *Reporter, d *Descriptor, res Resource, named string) (string, error) {
	aliases := gitRegistries(d)
	switch {
	case len(aliases) == 0:
		return "", errf(ExitConfig, "no-git-registry",
			"%s declares no git registry to publish %s %s to", DescriptorName, res.Type, res.Name)
	case named != "":
		if !slices.Contains(aliases, named) {
			return "", errf(ExitConfig, "unknown-registry",
				"--registry %s is not a git registry declared in %s: one of %s", named, DescriptorName, strings.Join(aliases, ", "))
		}
		return named, nil
	case len(aliases) == 1:
		return aliases[0], nil
	case !interactive(g):
		return "", errf(ExitConfig, "registry-needed",
			"%s declares %d git registries and cannot ask without a terminal: pass --registry with one of %s",
			DescriptorName, len(aliases), strings.Join(aliases, ", "))
	}
	pick := aliases[0]
	field := huh.NewSelect[string]().
		Title(fmt.Sprintf("Publish %s %s to which registry?", res.Type, res.Name)).
		Options(huh.NewOptions(aliases...)...).
		Value(&pick)
	if ask(r, field) {
		return "", errf(ExitConfig, "registry-not-chosen", "no registry chosen for %s %s: nothing was contributed", res.Type, res.Name)
	}
	return pick, nil
}

// registryPathFlag checks a --path value: a directory inside the registry.
func registryPathFlag(p string) (string, error) {
	clean := path.Clean(filepath.ToSlash(p))
	if path.IsAbs(clean) || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", errf(ExitConfig, "invalid-path", "--path %s is not a directory inside the registry", p)
	}
	return clean, nil
}

// orphanContribution builds the branch that adds an orphan to a registry at
// res.Path: a shallow clone of the registry's ref, the orphan's tree copied in
// and committed. A path the registry already has is refused, never merged into.
func (s *syncer) orphanContribution(res Resource, alias, project, title string) (contribution, func(), error) {
	src, err := s.d.source(alias, 0)
	if err != nil {
		return contribution{}, nil, err
	}
	res.Source = src
	current, err := readResource(s.d, res)
	if err != nil {
		return contribution{}, nil, errf(ExitConfig, "contribute-failed", "cannot read %s %s: %v", res.Type, res.Name, err)
	}
	ref := gitRef(src, "")
	clone, rm, err := cloneRef(src.Fetch, ref)
	if err != nil {
		return contribution{}, nil, err
	}
	kind := res.Type + "s"
	remote := remoteURL(src.Fetch)
	branch := "souk/" + kind + "/" + res.Name
	if err := branchFree(clone, branch, remote); err != nil {
		return contribution{}, rm, err
	}
	if _, err := os.Lstat(filepath.Join(clone, filepath.FromSlash(res.Path))); err == nil {
		return contribution{}, rm, errf(ExitConfig, "path-exists",
			"%s already exists in %s (registry %s): pass --path to publish %s %s elsewhere",
			res.Path, CanonicalGit(src.Fetch), alias, res.Type, res.Name)
	}
	for _, f := range current {
		if err := writeFileAtomic(filepath.Join(clone, filepath.FromSlash(res.Path), filepath.FromSlash(f.path)),
			f.data, fileMode(f.exec)); err != nil {
			return contribution{}, rm, errf(ExitConfig, "contribute-failed", "cannot copy %s %s: %v", res.Type, res.Name, err)
		}
	}
	if _, err := git(clone, "add", "-A", "--", res.Path); err != nil {
		return contribution{}, rm, errf(ExitConfig, "contribute-failed", "cannot stage %s %s: %v", res.Type, res.Name, err)
	}
	patch, stat, files, err := stagedDiff(clone)
	if err != nil {
		return contribution{}, rm, err
	}
	if len(files) == 0 {
		return contribution{}, rm, errf(ExitConfig, "empty-orphan", "%s %s holds no file to publish", res.Type, res.Name)
	}
	if title == "" {
		title = fmt.Sprintf("%s/%s: new from %s", kind, res.Name, project)
	}
	tail := "files:\n"
	for _, f := range files {
		tail += "- " + f + "\n"
	}
	c := contribution{res: res, clone: clone, branch: branch, stat: stat, url: remote, pr: pullRequestURL(remote, branch),
		patch: patch, title: title, tail: tail, orphan: true,
		note: fmt.Sprintf("new at %s of registry %s; it stays an orphan until the merged change is added", res.Path, alias)}
	if err := s.commitBranch(&c); err != nil {
		return contribution{}, rm, err
	}
	return c, rm, nil
}
