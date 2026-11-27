package cli

import (
	"slices"
	"strings"

	"github.com/charmbracelet/huh"
)

// `update` is the only way a project moves off a pinned commit: it re-resolves
// the refs, rewrites the lock and syncs. What it re-resolves is a **source**,
// never a resource - a `(url, ref)` pair identifies the whole repo - so a name
// only selects which pair moves, and everything else pinned by that pair moves
// with it, whatever its type. The command says so instead of letting it
// surprise anyone.

// srcKey identifies one `(url, ref)` pair, the unit `update` re-resolves.
func srcKey(src Source, ref string) string { return src.Ident() + "\x00" + gitRef(src, ref) }

// updateSource is one re-resolved pair in the --json payload.
type updateSource struct {
	Source string `json:"source"`
	Ref    string `json:"ref"`
	From   string `json:"from,omitempty"`
	To     string `json:"to"`
}

// affected is one resource that moves as a consequence.
type affected struct {
	Resource string `json:"resource"`
	Type     string `json:"type"`
}

type updateData struct {
	Sources  []updateSource `json:"sources"`
	Affected []affected     `json:"affected"`
	Rows     []SyncRow      `json:"rows"`
	Synced   bool           `json:"synced"`
}

// runUpdate serves both `souk update` and the per-type `souk <type> update`;
// typ is empty for the first, which looks a name up across all three types.
func runUpdate(g Globals, typ string, args []string, r *Reporter) error {
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			return errf(ExitConfig, "invalid-flag", "update does not accept %s", a)
		}
	}
	names := args
	d, err := loadProject(g)
	if err != nil {
		return err
	}
	s, done, err := newSyncer(g, d, r)
	if err != nil {
		return err
	}
	defer done()
	bs, err := s.bindings()
	if err != nil {
		return err
	}
	targets, selected, err := selectTargets(bs, typ, names)
	if err != nil {
		return err
	}

	// Everything the selected pairs pin moves, across all three types.
	var moved []affected
	for _, b := range bs {
		if selected[srcKey(b.Source, b.Ref)] {
			moved = append(moved, affected{b.Name, b.Type})
		}
	}

	sources := make([]updateSource, 0, len(targets))
	for _, t := range targets {
		ref := gitRef(t.Source, t.Ref)
		to, err := resolveRef(t.Source.Fetch, ref)
		if err != nil {
			return err
		}
		s.revs[srcKey(t.Source, t.Ref)] = to
		sources = append(sources, updateSource{t.Source.Ident(), ref, s.prev.resolved(t.Source.Ident(), ref), to})
	}
	data := updateData{Sources: sources, Affected: moved}
	if len(sources) == 0 {
		r.Printf("Nothing to re-resolve: no git source is selected.")
	}
	for _, u := range sources {
		if u.From == u.To {
			r.Printf("%s %s is already at %s", u.Source, u.Ref, abbrev(u.To))
		} else {
			r.Printf("%s %s: %s -> %s", u.Source, u.Ref, abbrev(u.From), abbrev(u.To))
		}
	}
	if len(moved) > 0 {
		r.Printf("This moves %s:", plural(len(moved), "resource"))
		for _, m := range moved {
			r.Printf("  %s %s", m.Type, m.Resource)
		}
	}
	// A name selects a source, not a set: the surprise is worth a question. A
	// bare `update` already asked for everything, and --json or a pipe never
	// prompts.
	if len(names) > 0 && len(moved) > 1 && interactive(g) && !confirm(r, "Update them all?") {
		r.Printf("Nothing was updated.")
		r.SetData(data)
		return nil
	}
	if err := s.run(); err != nil {
		return err
	}
	data.Rows, data.Synced = s.rows, true
	r.SetData(data)
	return nil
}

// selectTargets is the set of `(url, ref)` pairs to re-resolve - one binding
// per pair, plus the set of their keys: every git pair the descriptor declares
// when no name is given, and the pair a named resource belongs to otherwise. A
// path source is committed with the project, has no ref and is never
// re-resolved.
func selectTargets(bs []Resource, typ string, names []string) ([]Resource, map[string]bool, error) {
	var out []Resource
	seen := map[string]bool{}
	add := func(b Resource) {
		if b.Source.IsPath() {
			return
		}
		if k := srcKey(b.Source, b.Ref); !seen[k] {
			seen[k] = true
			out = append(out, b)
		}
	}
	if len(names) == 0 {
		for _, b := range bs {
			if typ == "" || b.Type == typ {
				add(b)
			}
		}
		return out, seen, nil
	}
	for _, name := range names {
		var types []string
		found := false
		for _, b := range bs {
			if !strings.EqualFold(b.Name, name) {
				continue
			}
			if typ != "" && b.Type != typ {
				continue
			}
			found = true
			if !slices.Contains(types, b.Type) {
				types = append(types, b.Type)
			}
			add(b)
		}
		if len(types) > 1 {
			slices.Sort(types)
			hints := make([]string, 0, len(types))
			for _, t := range types {
				hints = append(hints, "`souk "+t+"s update "+name+"`")
			}
			return nil, nil, errf(ExitConfig, "ambiguous-name",
				"%q is the name of a %s: say which one with %s",
				name, strings.Join(types, " and a "), strings.Join(hints, " / "))
		}
		if !found {
			what := "resource"
			if typ != "" {
				what = typ
			}
			return nil, nil, errf(ExitConfig, "unknown-resource",
				"no %s named %q is declared in %s", what, name, DescriptorName)
		}
	}
	return out, seen, nil
}

// bindings lists every declared resource with the source that pins it.
func (s *syncer) bindings() ([]Resource, error) {
	return s.d.ResourcesWith(s.expand)
}

// confirm asks a yes/no question, defaulting to no. Only an interactive session
// reaches it: --json and a pipe never prompt.
func confirm(r *Reporter, question string) bool {
	var yes bool
	if ask(r, huh.NewConfirm().Title(question).Value(&yes)) {
		return false // a closed stdin, an esc or a ctrl+c keep the default
	}
	return yes
}

// abbrev prints a revision the way git does.
func abbrev(sha string) string {
	if sha == "" {
		return "(unpinned)"
	}
	return sha[:min(7, len(sha))]
}
