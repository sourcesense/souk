package cli

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// Actions a sync reports per resource.
const (
	ActionCreated   = "created"
	ActionUpdated   = "updated"
	ActionDeleted   = "deleted"
	ActionUnchanged = "unchanged"
)

// The two files a sync writes that are no resource: the aggregator souk owns
// and the marked block it splices into the project's taskfile. Neither is in
// the lock - both are a pure function of the descriptor - and a plan names them
// by their path, because what the user has to look at is the file.
const (
	typeAggregator = "aggregator"
	typeBlock      = "block"
)

// SyncRow is one line of the plan `sync` reports, and one element of its --json data.
type SyncRow struct {
	Resource string `json:"resource"`
	Type     string `json:"type"`
	Action   string `json:"action"`
}

type syncData struct {
	Rows        []SyncRow `json:"rows"`
	LockWritten bool      `json:"lock_written"`
	DryRun      bool      `json:"dry_run"`
}

// syncMode is which of the six shapes of `sync` this invocation is. They differ
// on three axes: what may be written, whether the lock may move, and whether
// orphans are in scope.
type syncMode struct {
	dryRun  bool // print the plan, write nothing
	check   bool // judge coherence: no writes, no network, no orphans
	frozen  bool // materialise exactly the lock, never resolve, never rewrite it
	restore bool // the managed tree only
	prune   bool // delete the orphans too
}

// pending is one materialised tree waiting to be written: the plan is complete
// before anything touches the filesystem, so --dry-run can print it.
type pending struct {
	dest string
	tree tree
	// seed writes a file only when it is missing: the regime of a bundle's
	// resources, which the project owns from the moment they land.
	seed bool
	// prune is the directory under dest a file the tree no longer carries is
	// deleted from. A seeded destination has none: souk never deletes there.
	prune string
}

// syncer holds the one-invocation state of a sync: the descriptor, the
// revisions and registries resolved so far, and the plan being built.
type syncer struct {
	d      *Descriptor
	g      Globals
	r      *Reporter
	prev   *Lock // the lock as it was on disk: the memory of what was tracked
	cache  cache
	mode   syncMode
	regs   map[string]*registry
	revs   map[string]string // (canonical source, ref) -> resolved
	clones []func()          // temp clones to delete when the sync is done
	rows   []SyncRow
	notes  []string
	writes []pending
	// bundles says whether the descriptor still declares one: it decides
	// whether the marked block and `.souk/bundles` are installed or taken back.
	bundles bool
	// ignored is what the `.gitignore` block lists: the managed resources
	// not committed.
	ignored []string
	// exclude is the clone's `.git/info/exclude`, empty outside a git
	// repository, and excluded what its block lists: the destinations of the
	// machine's custom harness, which no other clone shares.
	exclude  string
	excluded []string
	deletes  []managed
	// leftovers are the copies a dropped harness left that match the lock: each
	// is deleted, and named by its path.
	leftovers []managed

	// Restoring a resource is the only step that may need the network, so a
	// failure there is collected rather than raised: the sync ends naming every
	// resource it could not restore, not just the first.
	unrestorable []string
	netErr       error
}

func runSync(g Globals, args []string, r *Reporter) error {
	var mode syncMode
	for _, arg := range args {
		switch arg {
		case "--dry-run":
			mode.dryRun = true
		case "--check":
			mode.check = true
		case "--frozen":
			mode.frozen = true
		case "--restore":
			mode.restore = true
		case "--prune":
			mode.prune = true
		default:
			return errf(ExitConfig, "unexpected-argument", "sync does not accept %s", arg)
		}
	}
	// --check does not write by definition, so pairing it with a mode that does
	// is a contradiction rather than a preference.
	if mode.check && (mode.frozen || mode.restore || mode.prune) {
		return errf(ExitConfig, "incompatible-flags",
			"--check writes nothing: run the other modes separately")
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
	// Step 1: the previous lock is read before anything is written.
	s, done, err := newSyncer(g, d, r)
	if err != nil {
		return err
	}
	defer done()
	s.mode = mode
	return s.run()
}

// newSyncer reads the project's current lock and builds a syncer over it,
// alongside the cleanup that deletes the temp clones it makes.
func newSyncer(g Globals, d *Descriptor, r *Reporter) (*syncer, func(), error) {
	prev, err := LoadLock(d.Root)
	if err != nil {
		return nil, nil, err
	}
	s := &syncer{d: d, g: g, r: r, prev: prev, cache: newCache(g),
		regs: map[string]*registry{}, revs: map[string]string{}}
	return s, func() {
		for _, rm := range s.clones {
			rm()
		}
	}, nil
}

func (s *syncer) run() error {
	// A lock that does not exist cannot be coherent with anything: out of sync,
	// not a bad invocation.
	if s.mode.check && s.prev == nil {
		return errf(ExitOutOfSync, "out-of-sync",
			"%s does not exist: nothing says what %s should have materialised", LockName, DescriptorName)
	}
	// A glob include is resolved here: matching it needs the registry tree.
	resources, err := s.d.ResourcesWith(s.expand)
	if err != nil {
		return err
	}
	s.ignored = ignored(s.d, resources)
	exclude, prefix := excludeFile(s.d.Root)
	if exclude != "" {
		s.exclude, s.excluded = exclude, excludedPaths(s.d, resources, prefix)
	}
	// A copy left by a harness the machine dropped is deleted when it is what
	// the lock says, and kept - still excluded from git - when it is not.
	for _, c := range leftoverCopies(s.d, s.prev, resources, excludedEntries(exclude, prefix)) {
		p := rel(s.d.Root, c.dest)
		if !c.drifted {
			s.leftovers = append(s.leftovers, managed{name: p, typ: c.res.Type, dest: c.dest})
			continue
		}
		s.notes = append(s.notes, fmt.Sprintf("kept %s %s: it differs from the digest %s records, so sync leaves it in place",
			c.res.Type, p, LockName))
		if s.exclude != "" && !slices.Contains(writableDirs(c.res.Type), path.Dir(p)) {
			s.excluded = append(s.excluded, ignoreLine(path.Join(prefix, path.Dir(p)), c.res.Name))
			slices.Sort(s.excluded)
		}
	}
	// Step 2: the new lock is a pure function of the descriptor - nothing is
	// carried over from the previous one, which is only read.
	lock := &Lock{Version: LockVersion, GeneratedBy: "souk " + Version}
	for _, res := range resources {
		if line := s.d.skipped(res); line != "" {
			s.notes = append(s.notes, line)
		}
		entry, err := s.materialise(res)
		if err != nil {
			if codeOf(err) != ExitNetwork {
				return err
			}
			s.unrestorable = append(s.unrestorable, res.Name)
			if s.netErr == nil {
				s.netErr = err
			}
			continue
		}
		lock.addSource(res.Source, res.Ref, entry.Resolved)
		switch res.Type {
		case TypeRule:
			lock.Rules = append(lock.Rules, entry)
		case TypeBundle:
			lock.Bundles = append(lock.Bundles, entry)
		case TypePlugin:
			lock.Plugins = append(lock.Plugins, entry)
		default:
			lock.Skills = append(lock.Skills, entry)
		}
	}
	if len(s.unrestorable) > 0 {
		return errf(ExitNetwork, "unrestorable", "cannot restore %s: %v",
			strings.Join(s.unrestorable, ", "), s.netErr)
	}
	lock.sortEntries()

	// The aggregator is generated from the descriptor, not from the lock: it is
	// souk's own file, and every sync that writes rewrites it whole.
	bundles := bundlesOf(resources)
	s.writes = append(s.writes, s.d.aggregatorWrites(bundles)...)
	s.bundles = len(lock.Bundles) > 0

	// Step 2, for the two CI modes: the lock the descriptor asks for is not the
	// one on disk, and neither mode is allowed to move it.
	if s.mode.check || s.mode.frozen {
		if diff := lockDiff(s.prev, lock); len(diff) > 0 {
			for _, line := range diff {
				s.r.Printf("%s", line)
			}
			s.r.SetData(syncData{Rows: s.rows, DryRun: s.mode.dryRun || s.mode.check})
			return errf(ExitOutOfSync, "lock-out-of-date", "%s does not match %s: %s",
				LockName, DescriptorName, strings.Join(diff, "; "))
		}
	}

	// The two generated files are judged against what a sync would write: they
	// are in no lock, so nothing else would ever call them drift.
	if err := s.generated(bundles); err != nil {
		return err
	}

	// Step 3: what the previous lock tracked and the new one does not, in every
	// directory souk could have written it into.
	s.deletes = append(obsolete(s.prev, lock, s.d), s.leftovers...)
	// Deleting what the tool never tracked is an explicit action, never a
	// consequence of a plain sync.
	if s.mode.prune {
		s.deletes = append(s.deletes, orphans(s.d, lockDests(s.d, s.prev, lock))...)
	}
	for _, m := range s.deletes {
		s.rows = append(s.rows, SyncRow{m.name, m.typ, ActionDeleted})
	}

	if s.mode.check {
		s.report(false)
		if n := changedRows(s.rows); n > 0 {
			return errf(ExitOutOfSync, "out-of-sync",
				"the managed tree does not match %s: %s", LockName, plural(n, "resource")+" to reconcile")
		}
		return nil
	}
	if s.mode.dryRun {
		differs, err := lock.Differs(s.d.Root)
		if err != nil {
			return err
		}
		s.report(differs)
		s.r.Printf("Nothing was written: --dry-run.")
		return nil
	}
	if err := s.apply(); err != nil {
		return err
	}
	// --frozen materialises the lock and refuses to move it: step 6 writes nothing.
	if s.mode.frozen {
		s.report(false)
		return nil
	}

	// Step 6: the lock goes last, so an interruption leaves the previous one,
	// which still describes correctly what was tracked.
	written, err := lock.Write(s.d.Root)
	if err != nil {
		return err
	}
	s.report(written)
	return nil
}

// generated judges the aggregator and the marked block, and records what a sync
// would do to them. A file already saying what it should is left out of the
// plan: an unchanged row is not a change, and reporting one would make every
// sync look like work.
func (s *syncer) generated(bundles []Resource) error {
	if action := s.d.aggregatorState(bundles); action != ActionUnchanged {
		s.rows = append(s.rows, SyncRow{path.Join(BundlesDir, AggregatorName), typeAggregator, action})
	}
	_, action, err := blockPlan(s.d.Root, len(bundles) > 0)
	if err != nil {
		return err
	}
	if action != ActionUnchanged {
		s.rows = append(s.rows, SyncRow{ProjectTaskfile, typeBlock, action})
	}
	_, action, err = gitignorePlan(s.d.Root, s.ignored)
	if err != nil {
		return err
	}
	if action != ActionUnchanged {
		s.rows = append(s.rows, SyncRow{GitignoreName, typeBlock, action})
	}
	if s.exclude == "" {
		return nil
	}
	_, action, err = blockFilePlan(s.exclude, excludeName, s.excluded)
	if err != nil {
		return err
	}
	if action != ActionUnchanged {
		s.rows = append(s.rows, SyncRow{excludeName, typeBlock, action})
	}
	return nil
}

// apply performs the plan: the deletions of step 3 first, then the writes of
// step 4. Every write is atomic per file, never per tree, so an interruption
// leaves a subset applied that the next sync completes.
func (s *syncer) apply() error {
	for _, m := range s.deletes {
		for _, p := range append([]string{m.dest}, m.also...) {
			if err := os.RemoveAll(p); err != nil {
				return errf(ExitConfig, "write-failed", "cannot delete %s: %v", p, err)
			}
		}
	}
	for _, w := range s.writes {
		if err := write(w); err != nil {
			return err
		}
	}
	// Step 5: the one file souk modifies rather than owns. When the last bundle
	// has left the descriptor the block goes and `.souk/bundles` goes with it -
	// souk takes back what it owns, and leaves the taskfile it may have created
	// to the project.
	if !s.bundles {
		bundles := filepath.Join(s.d.Root, filepath.FromSlash(BundlesDir))
		if err := os.RemoveAll(bundles); err != nil {
			return errf(ExitConfig, "write-failed", "cannot delete %s: %v", bundles, err)
		}
	}
	if err := syncBlock(s.d.Root, s.bundles); err != nil {
		return err
	}
	if err := syncGitignore(s.d.Root, s.ignored); err != nil {
		return err
	}
	if s.exclude == "" {
		return nil
	}
	return syncBlockFile(s.exclude, excludeName, s.excluded)
}

// leftoverCopy is a copy of a tracked resource in a directory this machine no
// longer writes it into: what a harness the machine dropped left behind.
type leftoverCopy struct {
	res  Resource
	dest string
	// drifted says the copy differs from the digest the lock records: it is
	// someone's work, so it is reported and never deleted.
	drifted bool
}

// leftoverCopies are the copies of the resources the lock tracks that sit in a
// directory souk can write them into - one of the table's, or one of a custom
// harness the exclude block still lists, given as project-relative
// `<dir>/<name>` paths - but that this machine no longer writes. A name the
// project declared unmanaged is never one, nor a path another resource lives at.
func leftoverCopies(d *Descriptor, lock *Lock, resources []Resource, excluded []string) []leftoverCopy {
	own := map[string]bool{}
	for _, ref := range d.Unmanaged {
		typ, name := unmanagedType(ref)
		own[namespace(typ)+"\x00"+name] = true
	}
	live := map[string]bool{}
	names := map[string]int{}
	for _, res := range resources {
		names[res.Name]++
		for _, dest := range d.dests(res) {
			live[dest] = true
		}
	}
	var out []leftoverCopy
	for _, res := range resources {
		e, ok := lock.entry(res.Type, res.Name)
		if !ok || e.Digest == "" || res.Type == TypeBundle || own[namespace(res.Type)+"\x00"+res.Name] {
			continue
		}
		dirs := d.everyDir(res.Type)
		table := len(dirs)
		for _, p := range excluded {
			if path.Base(p) == res.Name && !slices.Contains(dirs, path.Dir(p)) {
				dirs = append(dirs, path.Dir(p))
			}
		}
		for i, dir := range dirs {
			dest := filepath.Join(d.Root, filepath.FromSlash(dir), res.Name)
			if live[dest] {
				continue
			}
			cur, err := readTree(dest)
			if err != nil {
				continue
			}
			drifted := cur.digest() != e.Digest
			// The exclude block does not say which type a path was written
			// for: a name two types share is only claimed when it matches.
			if drifted && i >= table && names[res.Name] > 1 {
				continue
			}
			out = append(out, leftoverCopy{res: res, dest: dest, drifted: drifted})
		}
	}
	return out
}

// obsolete is the deletion set: what the previous lock tracked at a destination
// the new lock does not occupy, one entry per resource with every such copy.
// A missing previous lock tracks nothing, so nothing is deleted - removing an
// orphan is the job of --prune. What the project declared its own is never one.
func obsolete(prev, next *Lock, d *Descriptor) []managed {
	own := d.unmanagedDests()
	keep := map[string]bool{}
	for _, m := range next.managedResources(d) {
		keep[m.dest] = true
	}
	var out []managed
	at := map[string]int{}
	for _, m := range prev.managedResources(d) {
		if keep[m.dest] || own[m.dest] {
			continue
		}
		key := m.typ + "\x00" + m.name
		if i, ok := at[key]; ok {
			out[i].also = append(out[i].also, m.dest)
			continue
		}
		at[key] = len(out)
		out = append(out, m)
	}
	return out
}

func (s *syncer) report(lockWritten bool) {
	sort.SliceStable(s.rows, func(i, j int) bool { return s.rows[i].Resource < s.rows[j].Resource })
	s.r.SetData(syncData{Rows: s.rows, LockWritten: lockWritten, DryRun: s.mode.dryRun || s.mode.check})
	// --dry-run and --check write nothing, so their plan is stated as intent:
	// the past tense the actions carry would claim work that never happened.
	preview := s.mode.dryRun || s.mode.check
	for _, row := range s.rows {
		if row.Action == ActionUnchanged {
			continue
		}
		verb := row.Action
		if preview {
			verb = "would " + strings.TrimSuffix(row.Action, "d")
		}
		s.r.Printf("%s %s %s", verb, row.Type, row.Resource)
	}
	// The rows name a resource; a bundle's managed zone is several files, and
	// the one that diverged is what the user has to look at.
	for _, n := range s.notes {
		s.r.Printf("%s", n)
	}
	if n := changedRows(s.rows); n > 0 {
		return
	}
	// The lock is a committed file, so rewriting it is a change the user has to
	// see even when the tree it describes was already in place.
	if lockWritten {
		verb := "updated"
		if preview {
			verb = "would update"
		}
		s.r.Printf("%s %s", verb, LockName)
	}
	if s.mode.restore {
		s.r.Printf("Nothing to restore.")
		return
	}
	if !lockWritten {
		s.r.Printf("Everything is up to date.")
	}
}

// changedRows counts the rows that are not a no-op: what a sync would write, and
// what --check judges the tree on.
func changedRows(rows []SyncRow) int {
	n := 0
	for _, row := range rows {
		if row.Action != ActionUnchanged {
			n++
		}
	}
	return n
}

// destinations lists what occupies a managed destination of that type: the
// skill directories, or the rule `.md` files. The scan of the rules
// destination is recursive like Claude Code's own: souk materialises its rules
// flat, so anything in a subdirectory is by construction not its own.
// destinations lists what souk could have put under a type's managed directory:
// a directory, for both types. A bare `.md` sitting in the rules directory is
// not one - souk never materialises that shape, so it is the project's own rule
// and none of souk's business.
func destinations(d *Descriptor, typ string) []managed {
	var out []managed
	for _, dir := range d.dirs(typ) {
		root := filepath.Join(d.Root, filepath.FromSlash(dir))
		entries, _ := os.ReadDir(root)
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			m := managed{name: e.Name(), typ: typ, dest: filepath.Join(root, e.Name())}
			// A directory carrying a plugin.json is a plugin to Claude Code, and so
			// to souk: the type an orphan is reported and declared unmanaged as.
			if typ == TypeSkill && hasPluginManifest(m.dest) {
				m.typ = TypePlugin
			}
			out = append(out, m)
		}
	}
	return out
}

// orphans are the destinations known does not cover: a skill or rule directory
// copied by hand, or left behind by a lock someone deleted. What the descriptor
// declares `unmanaged` is not one: it is the project saying that directory is
// its own, which is the whole difference between a resource souk forgot about
// and one it was told to leave alone.
func orphans(d *Descriptor, known map[string]bool) []managed {
	own := d.unmanagedDests()
	var out []managed
	for _, typ := range []string{TypeSkill, TypeRule} {
		for _, m := range destinations(d, typ) {
			if !known[m.dest] && !own[m.dest] {
				out = append(out, m)
			}
		}
	}
	return out
}

// materialise reads one resource from its registry and plans the write to its
// managed destination, returning the lock entry describing it. Step 4: a
// destination whose digest already matches is a no-op, a divergent or missing
// one is overwritten with no confirmation.
func (s *syncer) materialise(res Resource) (LockEntry, error) {
	entry := LockEntry{Name: res.Name, Source: lockSource(res.Source), Path: res.Path}
	resolved, err := s.resolve(res.Source, res.Ref)
	if err != nil {
		return entry, err
	}
	entry.Resolved = resolved

	dests := s.d.dests(res)
	// Skipped for this machine's harness: still resolved and locked, so
	// the lock is the same everywhere, and never written.
	if len(dests) == 0 {
		if entry.Digest = s.pinned(res, entry); entry.Digest == "" {
			t, err := s.tree(res, entry)
			if err != nil {
				return entry, err
			}
			entry.Digest = digestOf(res, t)
		}
		s.rows = append(s.rows, SyncRow{res.Name, res.Type, ActionUnchanged})
		return entry, nil
	}
	curs := make([]tree, len(dests))
	curErrs := make([]error, len(dests))
	for i, dest := range dests {
		curs[i], curErrs[i] = readAt(s.d, res, dest)
	}
	// aligned says every destination carries digest; anyPresent that one of
	// them carries something at all.
	aligned := func(digest string) bool {
		for i := range dests {
			if curErrs[i] != nil || curs[i].digest() != digest {
				return false
			}
		}
		return true
	}
	anyPresent := slices.ContainsFunc(curErrs, func(err error) bool { return err == nil })
	// A destination that already carries the tree the previous lock hashed at
	// exactly this pin is aligned, and an aligned tree never touches the
	// network: the pin is a sha, so the tree behind it cannot have changed.
	// A bundle is the exception in the modes that write the project's own
	// files: its digest does not see the seed zone, so an aligned managed zone
	// says nothing about the resources that are still owed. --frozen is not one
	// of them - it materialises exactly the lock, and the lock is the managed
	// zone.
	if pinned := s.pinned(res, entry); pinned != "" && aligned(pinned) &&
		(res.Type != TypeBundle || s.mode.check || s.mode.dryRun || s.mode.frozen) {
		entry.Digest = pinned
		s.rows = append(s.rows, SyncRow{res.Name, res.Type, ActionUnchanged})
		return entry, nil
	}
	// --check judges, it does not fetch: a git resource that is not already
	// aligned at the pin the lock records is divergent, whatever the remote
	// holds now. A path registry is committed, so reading it costs nothing.
	if s.mode.check && !res.Source.IsPath() {
		action := ActionCreated
		if anyPresent {
			action = ActionUpdated
		}
		s.rows = append(s.rows, SyncRow{res.Name, res.Type, action})
		return entry, nil
	}
	t, err := s.tree(res, entry)
	if err != nil {
		return entry, err
	}
	entry.Digest = digestOf(res, t)

	// A copy that is there but differs is an update; copies that are only
	// missing - a harness just switched to - are created.
	differs := false
	for i := range dests {
		if curErrs[i] == nil && curs[i].digest() != entry.Digest {
			differs = true
		}
	}
	action := ActionCreated
	switch {
	case !anyPresent:
	case aligned(entry.Digest):
		action = ActionUnchanged
		// A bundle whose managed zone is aligned is still planned: the digest
		// does not see the seed zone, and a resource is judged missing or not
		// one file at a time, when it is written.
		if res.Type != TypeBundle {
			s.rows = append(s.rows, SyncRow{res.Name, res.Type, action})
			return entry, nil
		}
	case differs:
		action = ActionUpdated
	}
	if res.Type == TypeBundle {
		// The row names the bundle; a managed zone is several files, and a
		// check owes the user the one that diverged.
		if s.mode.check && action != ActionUnchanged {
			zone, _ := bundleZones(t, res.Name)
			s.notes = append(s.notes, driftNotes(curs[0], zone)...)
		}
		s.writes = append(s.writes, s.d.bundleWrites(res, t, action == ActionUnchanged)...)
	} else {
		for i, dest := range dests {
			if curErrs[i] != nil || curs[i].digest() != entry.Digest {
				s.writes = append(s.writes, pending{dest: dest, tree: t, prune: dest})
			}
		}
	}
	s.rows = append(s.rows, SyncRow{res.Name, res.Type, action})
	return entry, nil
}

// pinned is the digest the previous lock recorded for this resource at exactly
// this pin: same git source, same resolved, same registry path, same
// destination name. It is empty for a path source, whose only pin is the digest
// itself, and for anything the previous lock does not cover.
func (s *syncer) pinned(res Resource, entry LockEntry) string {
	if res.Source.IsPath() || entry.Resolved == "" {
		return ""
	}
	prev, ok := s.prev.entry(res.Type, res.Name)
	if !ok || prev.Source != entry.Source || prev.Resolved != entry.Resolved || prev.Path != entry.Path {
		return ""
	}
	return prev.Digest
}

// tree is the materialised tree of a resource that has to be restored: from the
// content cache when it covers this exact pin, and from the source otherwise,
// which for a git source is the one moment a sync needs the network.
func (s *syncer) tree(res Resource, entry LockEntry) (tree, error) {
	pinned := s.pinned(res, entry)
	cached := !res.Source.IsPath()
	if cached {
		if data, ok := s.cache.content(res.Source, entry.Resolved, res.Path); ok {
			t, err := materialise(data, res)
			// The content half is verifiable, so it is verified: the lock
			// already carries the digest this entry must yield.
			if err == nil && (pinned == "" || pinned == digestOf(res, t)) {
				return t, nil
			}
			s.cache.dropContent(res.Source, entry.Resolved, res.Path)
		}
	}
	reg, err := s.registry(res.Source, res.Ref)
	if err != nil {
		return nil, err
	}
	if !reg.has(res.Type, res.Path) {
		return nil, notInRegistry(res.Type, res.Path, reg)
	}
	if cached {
		if err := lfsPull(reg.root, res.Path); err != nil {
			return nil, errf(ExitNetwork, "lfs-failed", "cannot fetch the LFS files of %s %s from %s: %v",
				res.Type, res.Path, CanonicalGit(res.Source.Fetch), err)
		}
	}
	src := filepath.Join(reg.root, filepath.FromSlash(res.Path))
	t, err := materialise(src, res)
	if err != nil {
		return nil, err
	}
	if cached && res.Type == TypePlugin {
		// A plugin's registry path may be the root of the repo, and the cache
		// copies a directory whole: what is cached is the materialised plugin,
		// which reads back as itself.
		s.putTree(res, entry, t)
	} else if cached {
		s.cache.putContent(res.Source, entry.Resolved, res.Path, src)
	}
	return t, nil
}

// putTree caches a materialised tree through a scratch directory.
func (s *syncer) putTree(res Resource, entry LockEntry, t tree) {
	dir, err := os.MkdirTemp("", "souk-plugin-*")
	if err != nil {
		return
	}
	defer os.RemoveAll(dir)
	if write(pending{dest: dir, tree: t}) == nil {
		s.cache.putContent(res.Source, entry.Resolved, res.Path, dir)
	}
}

// emptyInclude is the diagnostic of a glob that selects nothing, shared with
// the check `add` makes before it hands the entry to a later sync.
func emptyInclude(e Entry, pat string, reg *registry) error {
	return errf(ExitConfig, "empty-include",
		"%s:%d: include %q matches nothing in registry %s",
		DescriptorName, e.Line, pat, reg.name)
}

// notInRegistry is also where a bare name meant as a path is caught: on a
// conventional registry a `/`-less path is never a resource, and the fix is the
// convention path.
func notInRegistry(typ, p string, reg *registry) error {
	if reg.conventional() && !strings.Contains(p, "/") {
		return errf(ExitConfig, "bare-name-in-include",
			"%q is a bare name; registry %s follows the folder convention and include holds registry-root-relative paths, so write %q",
			p, reg.name, registryPath(typ, p))
	}
	return errf(ExitConfig, "resource-not-in-registry",
		"registry %s does not contain the %s %s declared in %s%s", reg.name, typ, p, DescriptorName, reg.updateHint())
}

// expand matches an entry's include globs against the scanned registry tree.
// Matching a glob needs the whole tree, so an entry that selects with one
// always reads its registry - for a git source, that is a clone.
func (s *syncer) expand(e Entry, src Source) ([]match, error) {
	// A plugin's literal paths are no glob, but its names are in the plugin.json:
	// the lock has them as long as it records every path the entry names.
	if e.Type == TypePlugin && !hasGlob(e.Include) {
		if ms := lockPaths(s.prev, e, src); len(ms) == len(e.Include) {
			return ms, nil
		}
	}
	reg, err := s.registry(src, e.Ref)
	if err != nil {
		return nil, err
	}
	return reg.selection(e)
}

// registry scans a source once per invocation: the directory itself for a path
// registry, and a shallow clone at the resolved revision for a git one, read
// and deleted before the sync returns.
func (s *syncer) registry(src Source, ref string) (*registry, error) {
	resolved, err := s.resolve(src, ref)
	if err != nil {
		return nil, err
	}
	key := src.Ident() + "\x00" + resolved
	if reg, ok := s.regs[key]; ok {
		return reg, nil
	}
	root := filepath.Join(s.d.Root, filepath.FromSlash(src.Dir))
	if !src.IsPath() {
		dir, rm, err := cloneAt(src.Fetch, gitRef(src, ref), resolved)
		if err != nil {
			return nil, err
		}
		s.clones = append(s.clones, rm)
		root = dir
	}
	reg, err := scanRegistry(root, src.String())
	if err != nil {
		return nil, err
	}
	if resolved != "" && s.prev.resolved(src.Ident(), gitRef(src, ref)) == resolved {
		reg.pinned = resolved
	}
	s.regs[key] = reg
	return reg, nil
}

// resolve is step 2 for a git source: the revision the previous lock already
// pins is reused - only `update` re-resolves a ref that is pinned - and a new
// entry, or an absent lock, asks the remote, which without network is exit 3.
func (s *syncer) resolve(src Source, ref string) (string, error) {
	if src.IsPath() {
		return "", nil
	}
	ref = gitRef(src, ref)
	key := src.Ident() + "\x00" + ref
	if resolved, ok := s.revs[key]; ok {
		return resolved, nil
	}
	resolved := s.prev.resolved(src.Ident(), ref)
	if resolved == "" {
		// Neither CI mode resolves: a pin the lock does not carry is a lock to
		// bring up to date, not a remote to ask.
		if s.mode.check || s.mode.frozen {
			return "", errf(ExitOutOfSync, "lock-out-of-date",
				"%s does not pin %s at %s: run `souk sync`", LockName, src.Ident(), ref)
		}
		var err error
		if resolved, err = resolveRef(src.Fetch, ref); err != nil {
			return "", err
		}
	}
	s.revs[key] = resolved
	return resolved, nil
}

// BundlesDir is the tree souk owns for bundles, under the project root: the
// generated aggregator, the installed bundle taskfiles and their scripts. It
// carries the rule `.claude/` already carries - do not edit what is under it.
const BundlesDir = ".souk/bundles"

// treeRoot is the directory a resource's materialised tree at dest is rooted
// at: dest itself for a skill or a rule, and `.souk/bundles` for a bundle, whose
// managed zone is two directories deep under one root.
func (d *Descriptor) treeRoot(res Resource, dest string) string {
	if res.Type == TypeBundle {
		return filepath.Join(d.Root, filepath.FromSlash(BundlesDir))
	}
	return dest
}

// dirs are the project-relative directories a type is materialised into on
// this machine, for its harness. A bundle has none: its tree lives under
// BundlesDir.
func (d *Descriptor) dirs(typ string) []string {
	return typeDirs(typ, []harness{d.Harness})
}

// dests are where a resource is materialised: a directory for a skill or a
// plugin, a single `.md` file for a rule, in each of its type's directories, the
// machine's harness's first and then those covering commit_harnesses; the
// installed taskfile for a bundle - the file that stands for it, the way the
// directory stands for a skill.
func (d *Descriptor) dests(res Resource) []string {
	if res.Type == TypeBundle {
		return []string{filepath.Join(d.Root, filepath.FromSlash(BundlesDir), "includes", "Taskfile."+res.Name+".yaml")}
	}
	dirs := d.dirs(res.Type)
	if res.Commit {
		for _, dir := range typeDirs(res.Type, d.CommitHarnesses) {
			if !slices.Contains(dirs, dir) {
				dirs = append(dirs, dir)
			}
		}
	}
	var out []string
	for _, dir := range dirs {
		out = append(out, filepath.Join(d.Root, filepath.FromSlash(dir), res.Name))
	}
	return out
}

// activeDest is the copy of a resource written for the machine's harness: the one a
// contribution is made from. It is empty when that harness skips the resource,
// whatever copies commit_harnesses adds.
func (d *Descriptor) activeDest(res Resource) string {
	if res.Type != TypeBundle && len(d.dirs(res.Type)) == 0 {
		return ""
	}
	return d.dests(res)[0]
}

// readResource reads the resource's first destination: the copy a contribution
// and a manifest are read from. A resource this machine does not write has none.
func readResource(d *Descriptor, res Resource) (tree, error) {
	dests := d.dests(res)
	if len(dests) == 0 {
		return nil, os.ErrNotExist
	}
	return readAt(d, res, dests[0])
}

// readAt reads what is already at one destination as a materialised tree, so
// its digest can be compared with the one the source yields. For a bundle that
// is the managed zone alone, which is all the lock ever knows about.
func readAt(d *Descriptor, res Resource, dest string) (tree, error) {
	if res.Type == TypeBundle {
		return readBundleManaged(d.treeRoot(res, dest), res.Name)
	}
	return readTree(dest)
}

// digestOf is the digest the lock records for a materialised tree: the whole
// tree, except for a bundle, whose digest covers the managed zone alone so
// that an edited resource can never be called drift.
func digestOf(res Resource, t tree) string {
	if res.Type == TypeBundle {
		managed, _ := bundleZones(t, res.Name)
		return managed.digest()
	}
	return t.digest()
}

// write performs one planned write: temp file + rename, atomic per file, never
// per tree. A seeded file is written only when it is missing, and under the
// pruned directory a file the tree no longer carries is removed afterwards, so
// a resource that lost a file upstream does not keep it.
func write(w pending) error {
	for _, f := range w.tree {
		p := filepath.Join(w.dest, filepath.FromSlash(f.path))
		if w.seed {
			if _, err := os.Lstat(p); err == nil {
				continue // the project's from the moment it landed
			}
		}
		if identical(p, f.data, fileMode(f.exec)) {
			continue // rewriting it would change nothing but its timestamp
		}
		if err := writeFileAtomic(p, f.data, fileMode(f.exec)); err != nil {
			return err
		}
	}
	if w.prune != "" {
		if err := removeStale(w.dest, w.prune, w.tree); err != nil {
			return err
		}
	}
	return nil
}

// identical reports whether the file already carries exactly these bytes and
// this mode. A write that would change nothing is not performed, so a sync that
// reconciles nothing leaves every timestamp where it found it.
func identical(p string, data []byte, perm os.FileMode) bool {
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm() != perm {
		return false
	}
	cur, err := os.ReadFile(p)
	return err == nil && bytes.Equal(cur, data)
}

// fileMode is the mode a materialised file is written with: the execute bit is
// the only one a source carries over.
func fileMode(exec bool) os.FileMode {
	if exec {
		return 0o755
	}
	return 0o644
}

// removeStale deletes, under dir, every file the tree does not carry. Paths are
// compared relative to root, which dir sits inside: a bundle prunes its own
// scripts directory without ever looking at what another bundle put beside it.
func removeStale(root, dir string, t tree) error {
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return nil
	}
	keep := map[string]bool{}
	for _, f := range t {
		keep[f.path] = true
	}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if keep[filepath.ToSlash(rel)] {
			return nil
		}
		return os.Remove(p)
	})
	if err != nil {
		return errf(ExitConfig, "write-failed", "cannot clean %s: %v", dir, err)
	}
	return nil
}

// writeFileAtomic replaces a file through a temp file in the same directory, so
// an interruption never leaves a half-written one.
func writeFileAtomic(dest string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return errf(ExitConfig, "write-failed", "cannot create %s: %v", dir, err)
	}
	f, err := os.CreateTemp(dir, ".souk-*")
	if err != nil {
		return errf(ExitConfig, "write-failed", "cannot write in %s: %v", dir, err)
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return errf(ExitConfig, "write-failed", "cannot write %s: %v", dest, err)
	}
	if err := f.Close(); err != nil {
		return errf(ExitConfig, "write-failed", "cannot write %s: %v", dest, err)
	}
	if err := os.Chmod(tmp, perm); err != nil {
		return errf(ExitConfig, "write-failed", "cannot set the mode of %s: %v", dest, err)
	}
	if err := os.Rename(tmp, dest); err != nil {
		return errf(ExitConfig, "write-failed", "cannot replace %s: %v", dest, err)
	}
	return nil
}
