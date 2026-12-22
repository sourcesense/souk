package cli

import (
	"os"
	"path/filepath"
	"slices"
)

// Resource states reported by status (SPEC section 7).
const (
	StateOK        = "ok"
	StateMissing   = "missing"
	StateDrifted   = "drifted"
	StateUnmanaged = "unmanaged"
)

// StatusRow is one line of `souk status`, and one element of its --json data.
type StatusRow struct {
	Resource string `json:"resource"`
	Type     string `json:"type"`
	Origin   string `json:"origin"`
	State    string `json:"state"`
}

type statusData struct {
	Rows []StatusRow `json:"rows"`
}

func runStatus(g Globals, args []string, r *Reporter) error {
	if len(args) > 0 {
		return errf(ExitConfig, "unexpected-argument", "status takes no arguments, got %s", args[0])
	}
	dir, err := startDir(g)
	if err != nil {
		return err
	}
	root, err := FindRoot(dir)
	if err != nil {
		return err
	}
	d, err := LoadDescriptor(root)
	if err != nil {
		return err
	}
	lock, err := LoadLock(root)
	if err != nil {
		return err
	}
	rows, err := d.StatusRows(lock)
	if err != nil {
		return err
	}
	r.SetData(statusData{Rows: rows})
	if n := d.Deferred(lock); n > 0 {
		r.Diag(Diagnostic{Level: LevelInfo, Code: "deferred-entries", Message: deferredMessage(n)})
	}
	if len(rows) == 0 {
		r.Printf("No resources declared in %s.", DescriptorName)
		return nil
	}
	table := make([][]string, 0, len(rows))
	for _, row := range rows {
		table = append(table, []string{row.Resource, row.Type, row.Origin, row.State})
	}
	r.Table([]string{"RESOURCE", "TYPE", "ORIGIN", "STATE"}, table)
	return nil
}

// StatusRows renders the descriptor: one row per declared resource, managed or
// unmanaged. An orphan is in neither list, so it produces no row and there is
// no `orphan` state.
func (d *Descriptor) StatusRows(lock *Lock) ([]StatusRow, error) {
	resources, err := d.ResourcesFromLock(lock)
	if err != nil {
		return nil, err
	}
	rows := make([]StatusRow, 0, len(resources))
	for _, res := range resources {
		rows = append(rows, StatusRow{
			Resource: res.Name,
			Type:     res.Type,
			Origin:   origin(res.Source, res.Ref, lock),
			State:    d.state(res, lock),
		})
	}
	for _, ref := range d.Unmanaged {
		typ, name := unmanagedType(ref)
		rows = append(rows, StatusRow{
			Resource: name,
			Type:     typ,
			Origin:   "-",
			State:    d.unmanagedState(typ, name),
		})
	}
	return rows, nil
}

// unmanagedState is the state column for a resource souk does not install:
// there is no source to compare it against and no digest to drift from, so the
// only question left is whether a directory the descriptor names is there.
func (d *Descriptor) unmanagedState(typ, name string) string {
	for _, dir := range d.dirs(typ) {
		if _, err := os.Stat(filepath.Join(d.Root, filepath.FromSlash(dir), name)); err == nil {
			return StateUnmanaged
		}
	}
	return StateMissing
}

// origin is `<ref>@<resolved abbreviato>` for a git source the lock pins, the
// bare ref while the lock does not know it yet, and the directory for a path
// source, which has neither a ref nor a resolved revision. The directory is
// spelled the way the lock spells it, because the column is what a user
// compares against the lock's `dir`.
func origin(s Source, ref string, lock *Lock) string {
	if s.IsPath() {
		return lockDir(s.Dir)
	}
	ref = gitRef(s, ref)
	resolved := lock.resolved(s.Git, ref)
	if resolved == "" {
		return ref
	}
	return ref + "@" + abbrev(resolved)
}

// state compares the destination with what the lock says was materialised
// there: absent is `missing`, a digest that no longer matches is `drifted`.
// Without a lock entry there is nothing to compare against, so a present
// destination is `ok`.
func (d *Descriptor) state(res Resource, lock *Lock) string {
	missing, drifted := d.copyStates(res, lock)
	switch {
	case len(missing) > 0:
		return StateMissing
	case len(drifted) > 0:
		return StateDrifted
	}
	return StateOK
}

// copyStates are the destinations of a resource, project relative, that are
// absent and those whose digest differs from the lock's.
func (d *Descriptor) copyStates(res Resource, lock *Lock) (missing, drifted []string) {
	e, pinned := lock.entry(res.Type, res.Name)
	for _, dest := range d.dests(res) {
		cur, err := readAt(d, res, dest)
		switch {
		case err != nil:
			missing = append(missing, rel(d.Root, dest))
		case pinned && e.Digest != "" && e.Digest != cur.digest():
			drifted = append(drifted, rel(d.Root, dest))
		}
	}
	return missing, drifted
}

// activeIn says whether the copy written for the machine's harness is one of the
// project-relative paths.
func (d *Descriptor) activeIn(res Resource, paths []string) bool {
	dest := d.activeDest(res)
	return dest != "" && slices.Contains(paths, rel(d.Root, dest))
}
