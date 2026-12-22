package cli

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// `contribute` turns the edits a project made to a managed resource into a
// branch on the registry the resource came from (ADR-0008, ADR-0009). It reads
// the project and writes nothing in it: every write is in a temp directory that
// is gone when the command returns (ADR-0010).

// contribution is one diverged resource, built and committed on a clone of its
// registry but not yet pushed.
type contribution struct {
	res    Resource
	clone  string // the clone the branch was committed in
	branch string
	stat   string // the summary line: files, insertions, deletions
	url    string // the registry's remote, credentials removed
	pr     string // where to open the pull request
	patch  string // the diff the commit applies, paths as in the registry
	note   string // what the contribution leaves out, a bundle's seeded files
	moved  string // set when the registry's ref is ahead of the lock's resolved
	orphan bool   // a new resource from an orphan, not an edit to a managed one
	ident  []string
	// The commit message: the title, an optional description, then the tail
	// souk always writes, the resolved revision and the touched files.
	title, desc, tail string
}

func (c contribution) message() string {
	if c.desc == "" {
		return c.title + "\n\n" + c.tail
	}
	return c.title + "\n\n" + c.desc + "\n\n" + c.tail
}

// contributeRow is one resource of the run, and one element of its --json data.
// Outcome is pushed, would-push (--dry-run), skipped or failed; Reason and Code
// say why for the last two.
type contributeRow struct {
	Type    string `json:"type"`
	Name    string `json:"name"`
	Branch  string `json:"branch,omitempty"`
	URL     string `json:"url,omitempty"`
	Outcome string `json:"outcome"`
	Reason  string `json:"reason,omitempty"`
	Code    string `json:"code,omitempty"`
}

type contributeData struct {
	Resources []contributeRow `json:"resources"`
	DryRun    bool            `json:"dry_run"`
}

const syncWarning = "Your local edits are overwritten by the next `souk sync` until the contribution is merged."

func (c contribution) row(outcome string) contributeRow {
	return contributeRow{Type: c.res.Type, Name: c.res.Name, Branch: c.branch, URL: c.pr, Outcome: outcome}
}

func runContribute(g Globals, args []string, r *Reporter) error {
	yes, dryRun := false, false
	title, regPath, registry := "", "", ""
	var names []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--yes":
			yes = true
		case a == "--dry-run":
			dryRun = true
		case a == "-m":
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" {
				return errf(ExitConfig, "missing-message", "-m needs the commit title as its value")
			}
			i++
			title = args[i]
		case a == "--path" || a == "--registry":
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" {
				return errf(ExitConfig, "missing-value", "%s needs a value", a)
			}
			i++
			if a == "--registry" {
				registry = args[i]
				continue
			}
			p, err := registryPathFlag(args[i])
			if err != nil {
				return err
			}
			regPath = p
		case strings.HasPrefix(a, "-"):
			return errf(ExitConfig, "unexpected-argument", "contribute does not accept %s", a)
		default:
			names = append(names, a)
		}
	}
	data := contributeData{DryRun: dryRun}
	defer func() { r.SetData(data) }()
	d, err := loadProject(g)
	if err != nil {
		return err
	}
	s, done, err := newSyncer(g, d, r)
	if err != nil {
		return err
	}
	defer done()

	candidates, orphaned, skipped, clean, err := selectContributions(d, s.prev, names)
	if err != nil {
		return err
	}
	if (regPath != "" || registry != "") && len(orphaned) == 0 {
		return errf(ExitConfig, "unexpected-argument", "--path and --registry apply only to an orphan named on the command line")
	}
	if regPath != "" && len(orphaned) > 1 {
		return errf(ExitConfig, "unexpected-argument", "--path names one directory: contribute one orphan at a time with it")
	}
	// Each orphan's registry is settled before anything is built: a question
	// never interrupts the spinner.
	aliases := make([]string, len(orphaned))
	for i := range orphaned {
		if aliases[i], err = pickRegistry(g, r, d, orphaned[i], registry); err != nil {
			return err
		}
		orphaned[i].Path = registryPath(orphaned[i].Type, orphaned[i].Name)
		if regPath != "" {
			orphaned[i].Path = regPath
		}
	}
	for _, res := range clean {
		r.Printf("%s %s is not diverged: nothing to contribute.", res.Type, res.Name)
	}
	if len(skipped) > 0 {
		r.Printf("Not contributable, skipped:")
		for _, sk := range skipped {
			r.Printf("- %s %s: %s", sk.res.Type, sk.res.Name, sk.reason)
			data.Resources = append(data.Resources, contributeRow{Type: sk.res.Type, Name: sk.res.Name, Outcome: "skipped", Reason: sk.reason})
		}
	}
	if len(candidates) == 0 && len(orphaned) == 0 {
		if len(clean) == 0 {
			r.Printf("Nothing to contribute: no managed resource differs from the lock.")
		}
		return nil
	}
	// A push to the company registry is never the default of a run nobody can
	// answer: saying it out loud is what --yes is for.
	if !dryRun && !yes && !interactive(g) {
		return errf(ExitConfig, "confirmation-needed",
			"contribute pushes to the registry and cannot ask without a terminal: pass --yes to confirm")
	}

	scratch, err := os.MkdirTemp("", "souk-contribute-")
	if err != nil {
		return errf(ExitConfig, "contribute-failed", "cannot create a temp directory: %v", err)
	}
	defer os.RemoveAll(scratch)
	project := projectName(d.Root)

	// Resources are independent: one that cannot be built or pushed is reported
	// and never stops the others.
	var built []contribution
	var failed []failure
	var rms []func()
	defer func() {
		for _, rm := range rms {
			rm()
		}
	}()
	build := func(*Reporter) {
		for i, res := range orphaned {
			c, rm, err := s.orphanContribution(res, aliases[i], project, title)
			if rm != nil {
				rms = append(rms, rm)
			}
			if err != nil {
				failed = append(failed, failure{res, err})
				continue
			}
			built = append(built, c)
		}
		for i, res := range candidates {
			c, rm, err := s.contribution(res, project, title, filepath.Join(scratch, strconv.Itoa(i)))
			if rm != nil {
				rms = append(rms, rm)
			}
			if err != nil {
				failed = append(failed, failure{res, err})
				continue
			}
			built = append(built, c)
		}
	}
	// A terminal, and nobody said --yes: the contribute screen asks.
	screen := !dryRun && !yes
	if screen {
		withSpinner(r, "Preparing "+plural(len(candidates)+len(orphaned), "contribution"), build)
	} else {
		build(r)
	}

	for _, c := range built {
		r.Printf("%s/%s: %s", c.res.Type, c.res.Name, c.stat)
		for _, line := range []string{c.moved, c.note} {
			if line != "" {
				r.Printf("%s/%s: %s", c.res.Type, c.res.Name, line)
			}
		}
	}
	if dryRun {
		for _, c := range built {
			r.Printf("%s/%s: would push branch %s to %s", c.res.Type, c.res.Name, c.branch, c.url)
			data.Resources = append(data.Resources, c.row("would-push"))
		}
		r.Printf("Nothing was pushed: --dry-run.")
	} else {
		if slices.ContainsFunc(built, func(c contribution) bool { return !c.orphan }) {
			r.Printf("%s", syncWarning)
		}
		push := func(c contribution) error {
			if err := pushBranch(c.clone, c.branch); err != nil {
				return errf(ExitNetwork, "push-rejected", "the registry %s rejected the push of %s: %v", c.url, c.branch, err)
			}
			return nil
		}
		var done []contribution
		// a screen with no row to pick would only be left
		if screen && len(built) > 0 {
			m := newContributeUI(contribItems(built, failed, skipped), func(it *contribItem) error {
				if it.edited() {
					if err := it.c.amend(); err != nil {
						return err
					}
				}
				return push(*it.c)
			})
			if err := runContributeUI(r, m); err != nil {
				return errf(ExitConfig, "contribute-failed", "%v", err)
			}
			if m.quit {
				// what failed to build is still reported, with its exit code
				r.Printf("Nothing was contributed.")
			}
			for _, it := range m.items {
				switch it.state {
				case pushDone:
					done = append(done, *it.c)
				case pushFailed:
					failed = append(failed, failure{it.res, it.err})
				}
			}
		} else {
			for _, c := range built {
				if err := push(c); err != nil {
					failed = append(failed, failure{c.res, err})
					continue
				}
				done = append(done, c)
			}
		}
		for _, c := range done {
			r.Printf("%s/%s: %s (branch %s)", c.res.Type, c.res.Name, c.pr, c.branch)
			data.Resources = append(data.Resources, c.row("pushed"))
		}
	}
	if len(failed) == 0 {
		return nil
	}
	r.Printf("Not pushed:")
	worst := asError(failed[0].err)
	for _, f := range failed {
		e := asError(f.err)
		r.Printf("- %s/%s: %s", f.res.Type, f.res.Name, redact(e.Message))
		data.Resources = append(data.Resources, contributeRow{Type: f.res.Type, Name: f.res.Name,
			Outcome: "failed", Reason: redact(e.Message), Code: e.DiagCode})
		if e.Code > worst.Code {
			worst = e
		}
	}
	worst = errf(worst.Code, worst.DiagCode, "%s", redact(worst.Message))
	if len(failed) > 1 {
		worst.Message = fmt.Sprintf("%s (%d resources not pushed, listed above)", worst.Message, len(failed))
	}
	return worst
}

// pushBranch pushes a branch to origin with the credentials git already has. A
// refusal carries what the registry said ("remote:" lines: a hook's reason), so
// the whole of git's output is kept, not only its last error line.
func pushBranch(clone, branch string) error {
	cmd := exec.Command("git", "push", "--quiet", "origin", branch)
	cmd.Dir = clone
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=true", "GCM_INTERACTIVE=never")
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	msg := strings.Join(strings.Fields(string(out)), " ")
	if msg == "" {
		msg = err.Error()
	}
	return fmt.Errorf("%s", msg)
}

// failure is a resource that was refused or could not be pushed.
type failure struct {
	res Resource
	err error
}

func asError(err error) *Error {
	if e, ok := err.(*Error); ok {
		return e
	}
	return errf(ExitConfig, "contribute-failed", "%v", err)
}

// userinfo matches the credentials of a URL inside free text.
var userinfo = regexp.MustCompile(`://[^/@\s'"]+@`)

// redact removes any credential embedded in a URL from a message git wrote.
func redact(msg string) string { return userinfo.ReplaceAllString(msg, "://") }

// skip is a diverged resource that cannot be contributed, with the reason.
type skip struct {
	res    Resource
	reason string
}

// notContributable is why a resource cannot be sent to a registry, empty when
// it can: only a source named by a registries: alias is a registry souk writes
// to (ADR-0008), and only the copy written for the machine's harness is read.
func notContributable(d *Descriptor, lock *Lock, res Resource) string {
	switch {
	case res.Source.IsPath():
		return "it comes from a path registry: edit that registry directly"
	case d.alias(res.Source) == "":
		return "its source is a git URL declared on the entry, not a registries: alias"
	}
	if edited := driftedCopies(d, lock, res); len(edited) > 0 && !d.activeIn(res, edited) {
		return fmt.Sprintf("the edit is in %s, which is not the copy written for %s: run `souk harness use <name>` with a harness it is written for",
			strings.Join(edited, ", "), d.Harness.name)
	}
	return ""
}

// driftedCopies are the copies of a resource that differ from the lock's
// digest, none without a lock.
func driftedCopies(d *Descriptor, lock *Lock, res Resource) []string {
	if lock == nil {
		return nil
	}
	_, drifted := d.copyStates(res, lock)
	return drifted
}

// selectContributions splits the run into the resources to contribute, the
// diverged ones that cannot be (skipped) and the named ones that are not
// diverged (clean). A diverged resource is the state `doctor` reports as
// digest-drifted, judged by the same comparison. Names are resolved across
// skills, rules and bundles; an unknown, ambiguous or ineligible name is exit 2.
func selectContributions(d *Descriptor, lock *Lock, names []string) (todo, orphaned []Resource, skipped []skip, clean []Resource, err error) {
	resources, err := d.ResourcesOf(lock)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	diverged := func(res Resource) bool { return len(driftedCopies(d, lock, res)) > 0 }

	if len(names) == 0 {
		for _, res := range resources {
			if !diverged(res) {
				continue
			}
			if why := notContributable(d, lock, res); why != "" {
				skipped = append(skipped, skip{res, why})
			} else {
				todo = append(todo, res)
			}
		}
		return todo, nil, skipped, nil, nil
	}

	var picked []Resource
	for _, name := range names {
		var found []Resource
		for _, res := range resources {
			if strings.EqualFold(res.Name, name) {
				found = append(found, res)
			}
		}
		switch {
		case len(found) > 1:
			types := make([]string, len(found))
			for i, res := range found {
				types[i] = res.Type
			}
			return nil, nil, nil, nil, errf(ExitConfig, "ambiguous-name",
				"%q is ambiguous: it is the name of a %s", name, strings.Join(types, " and a "))
		case len(found) == 0:
			for _, ref := range d.Unmanaged {
				if _, n := unmanagedType(ref); strings.EqualFold(n, name) {
					return nil, nil, nil, nil, errf(ExitConfig, "not-contributable",
						"%q is unmanaged: it is the project's own and is never contributed", name)
				}
			}
			if o, ok := orphanNamed(d, lock, resources, name); ok {
				if !slices.ContainsFunc(orphaned, func(p Resource) bool { return p.Type == o.Type && p.Name == o.Name }) {
					orphaned = append(orphaned, o)
				}
				continue
			}
			return nil, nil, nil, nil, errf(ExitConfig, "unknown-resource",
				"no managed resource named %q is declared in %s, and no orphan has that name", name, DescriptorName)
		}
		if !slices.ContainsFunc(picked, func(p Resource) bool { return p.Type == found[0].Type && p.Name == found[0].Name }) {
			picked = append(picked, found[0])
		}
	}
	for _, res := range picked {
		if why := notContributable(d, lock, res); why != "" {
			return nil, nil, nil, nil, errf(ExitConfig, "not-contributable", "%s %s is not contributable: %s", res.Type, res.Name, why)
		}
		if diverged(res) {
			todo = append(todo, res)
		} else {
			clean = append(clean, res)
		}
	}
	return todo, orphaned, nil, clean, nil
}

// contribution builds the branch for one resource: the diff between the tree
// `sync` would materialise from `resolved` and the project's tree, applied to a
// shallow clone of the registry's ref and committed there. scratch is a
// directory of its own; the returned function deletes the clone.
func (s *syncer) contribution(res Resource, project, title, scratch string) (contribution, func(), error) {
	entry, _ := s.prev.entry(res.Type, res.Name)
	pristine, err := s.tree(res, entry)
	if err != nil {
		return contribution{}, nil, err
	}
	current, err := readResource(s.d, res)
	if err != nil {
		return contribution{}, nil, err
	}
	if res.Type == TypeBundle {
		// The lock's digest covers the managed zone alone, so that is all there
		// is to compare; the seeded files have no digest and stay out.
		pristine, _ = bundleZones(pristine, res.Name)
		pristine, current = upstreamManaged(pristine, res.Name), upstreamManaged(current, res.Name)
	}
	upstream := res.Name
	if res.As {
		upstream = defaultName(res.Type, res.Path)
		if a, b := skillName(pristine), skillName(current); a != b {
			return contribution{}, nil, errf(ExitConfig, "name-line-edited",
				"skill %s is installed as %q: its name: line cannot be contributed, restore it to %q",
				upstream, res.Name, a)
		}
	}
	clone, rm, err := cloneRef(res.Source.Fetch, gitRef(res.Source, res.Ref))
	if err != nil {
		return contribution{}, nil, err
	}
	if res.As {
		// The registry's tree carries the upstream name: neither the rewrite
		// sync made nor the project's copy of it may reach the diff.
		if up, err := os.ReadFile(filepath.Join(clone, filepath.FromSlash(res.Path), SkillManifest)); err == nil {
			if name, ok := skillNameOf(up); ok {
				pristine, current = withSkillName(pristine, name), withSkillName(current, name)
			}
		}
		res.Name = upstream
	}
	kind, remote, branch, err := contributionBranch(clone, res)
	if err != nil {
		return contribution{}, rm, err
	}
	patch, _, _, err := diffTrees(scratch, res.Path, pristine, current)
	if err != nil {
		return contribution{}, rm, err
	}
	patchFile := filepath.Join(scratch, "contribution.patch")
	if err := os.WriteFile(patchFile, []byte(patch), 0o644); err != nil {
		return contribution{}, rm, errf(ExitConfig, "contribute-failed", "cannot write %s: %v", patchFile, err)
	}
	ref, where := gitRef(res.Source, res.Ref), CanonicalGit(res.Source.Fetch)
	if ref == DefaultRef {
		ref = "the default branch"
	}
	// The pristine blobs, from the scratch repo's commit, let the apply fall
	// back to a three-way merge: an edit the registry already has, merged from
	// an earlier contribution, then applies as nothing instead of failing.
	if _, err := git(clone, "fetch", "--quiet", "--no-tags", scratch, "HEAD"); err != nil {
		return contribution{}, rm, errf(ExitConfig, "contribute-failed", "cannot prepare the clone: %v", err)
	}
	if _, err := git(clone, "apply", "--3way", "--index", patchFile); err != nil {
		return contribution{}, rm, errf(ExitConflict, "diff-does-not-apply",
			"the edit to %s %s does not apply to %s of %s: run `souk update` and redo it: %v",
			res.Type, res.Name, ref, where, err)
	}
	// What the commit holds: the edit less what the registry already has.
	patch, stat, files, err := stagedDiff(clone)
	if err != nil {
		return contribution{}, rm, err
	}
	if len(files) == 0 {
		return contribution{}, rm, errf(ExitConfig, "already-upstream",
			"the edit to %s %s is already in %s of %s: run `souk update` to bring the project level",
			res.Type, res.Name, ref, where)
	}
	if title == "" {
		title = fmt.Sprintf("%s/%s: changes from %s", kind, res.Name, project)
	}
	c := newContribution(res, clone, branch, remote, patch, stat, title, fmt.Sprintf("resolved: %s\n\n", entry.Resolved), files)
	if head, err := git(clone, "rev-parse", "HEAD"); err == nil && entry.Resolved != "" && head != entry.Resolved {
		c.moved = fmt.Sprintf("%s of %s is at %s, the lock at %s: the edit is applied on top of it; `souk update` brings the project level",
			ref, where, abbrev(head), abbrev(entry.Resolved))
	}
	if res.Type == TypeBundle {
		// The zone, never its files: souk does not read what the project owns.
		c.note = fmt.Sprintf("%s/%s/ is not contributable: seeded files have no digest, so souk cannot tell what changed in them",
			s.d.ResourcesDir, res.Name)
	}
	if err := s.commitBranch(&c); err != nil {
		return contribution{}, rm, err
	}
	return c, rm, nil
}

// contributionBranch is the branch a resource is contributed on, with its kind
// (skills, rules...) and the registry's remote; a branch the registry already
// has is refused.
func contributionBranch(clone string, res Resource) (kind, remote, branch string, err error) {
	kind = res.Type + "s"
	remote = remoteURL(res.Source.Fetch)
	branch = "souk/" + kind + "/" + res.Name
	return kind, remote, branch, branchFree(clone, branch, remote)
}

// newContribution is the contribution of what is staged in the clone: its
// commit's tail is head, then the files it touches.
func newContribution(res Resource, clone, branch, remote, patch, stat, title, head string, files []string) contribution {
	tail := head + "files:\n"
	for _, f := range files {
		tail += "- " + f + "\n"
	}
	return contribution{res: res, clone: clone, branch: branch, stat: stat, url: remote, pr: pullRequestURL(remote, branch),
		patch: patch, title: title, tail: tail}
}

// branchFree refuses a branch that exists on the registry: it is a
// contribution already under review, never touched, and pushing over it would
// fail late and less clearly.
func branchFree(clone, branch, remote string) error {
	if out, err := git(clone, "ls-remote", "--heads", "origin", "refs/heads/"+branch); err != nil {
		return errf(ExitNetwork, "branch-check-failed", "cannot look for %s on %s: %s",
			branch, remote, redact(err.Error()))
	} else if out != "" {
		return errf(ExitConfig, "branch-exists",
			"%s already exists on %s: merge or delete it, then contribute again", branch, remote)
	}
	return nil
}

// commitBranch commits what is staged in c's clone on a new branch, as the
// identity of the project's git config.
func (s *syncer) commitBranch(c *contribution) error {
	// The clone is in a temp directory, so it does not see the project's own
	// .git/config: the identity is read from the project and handed over.
	for _, key := range []string{"user.name", "user.email"} {
		if v, err := git(s.d.Root, "config", key); err == nil && v != "" {
			c.ident = append(c.ident, "-c", key+"="+v)
		}
	}
	commit := append(slices.Clone(c.ident), "commit", "--quiet", "-m", c.message())
	for _, args := range [][]string{
		{"checkout", "--quiet", "-b", c.branch},
		commit,
	} {
		if _, err := git(c.clone, args...); err != nil {
			return errf(ExitConfig, "commit-failed", "cannot commit %s: %v", c.branch, err)
		}
	}
	return nil
}

// amend rewrites the commit's message with the one the screen edited.
func (c contribution) amend() error {
	if _, err := git(c.clone, append(slices.Clone(c.ident), "commit", "--amend", "--quiet", "-m", c.message())...); err != nil {
		return errf(ExitConfig, "commit-failed", "cannot commit %s: %v", c.branch, err)
	}
	return nil
}

// diffTrees writes both trees, one after the other, into a scratch repo under
// the resource's registry path and lets git produce the diff: the patch that
// applies to the registry, the summary line and the touched files.
func diffTrees(dir, registryPath string, before, after tree) (patch, stat string, files []string, err error) {
	fail := func(err error) (string, string, []string, error) {
		return "", "", nil, errf(ExitConfig, "contribute-failed", "cannot diff the resource: %v", err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fail(err)
	}
	if _, err := git(dir, "init", "--quiet"); err != nil {
		return fail(err)
	}
	// The previous tree's files are taken out one by one: a plugin's registry
	// path may be `.`, and removing it would take the scratch repo with it.
	var prev tree
	put := func(t tree) error {
		for _, f := range prev {
			if err := os.Remove(filepath.Join(dir, filepath.FromSlash(registryPath), filepath.FromSlash(f.path))); err != nil {
				return err
			}
		}
		prev = t
		for _, f := range t {
			if err := writeFileAtomic(filepath.Join(dir, filepath.FromSlash(registryPath), filepath.FromSlash(f.path)),
				f.data, fileMode(f.exec)); err != nil {
				return err
			}
		}
		_, err := git(dir, "add", "-A")
		return err
	}
	if err := put(before); err != nil {
		return fail(err)
	}
	if _, err := git(dir, "-c", "user.name=souk", "-c", "user.email=souk@localhost",
		"commit", "--quiet", "--allow-empty", "-m", "pristine"); err != nil {
		return fail(err)
	}
	if err := put(after); err != nil {
		return fail(err)
	}
	return stagedDiff(dir)
}

// stagedDiff is what the index of the repo at dir changes: the patch, with the
// full blob ids a three-way apply needs, the summary line and the files.
func stagedDiff(dir string) (patch, stat string, files []string, err error) {
	fail := func(err error) (string, string, []string, error) {
		return "", "", nil, errf(ExitConfig, "contribute-failed", "cannot diff the resource: %v", err)
	}
	if patch, err = gitRaw(dir, "diff", "--cached", "--binary", "--full-index"); err != nil {
		return fail(err)
	}
	numstat, err := git(dir, "diff", "--cached", "--numstat")
	if err != nil {
		return fail(err)
	}
	ins, del := 0, 0
	for _, line := range strings.Split(numstat, "\n") {
		cols := strings.Split(line, "\t")
		if len(cols) != 3 {
			continue
		}
		a, _ := strconv.Atoi(cols[0]) // "-" for a binary file counts nothing
		b, _ := strconv.Atoi(cols[1])
		ins, del = ins+a, del+b
		files = append(files, cols[2])
	}
	stat = fmt.Sprintf("%s changed, %s(+), %s(-)", plural(len(files), "file"),
		plural(ins, "insertion"), plural(del, "deletion"))
	return patch, stat, files, nil
}

// gitRaw is git() without the trimming: a patch ends with a newline that
// `git apply` needs.
func gitRaw(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	return string(out), err
}

// projectName is the name the commit title gives the project: the repository
// its `origin` remote names, the directory's own name when there is none.
func projectName(root string) string {
	if u, err := git(root, "remote", "get-url", "origin"); err == nil && u != "" {
		name := strings.TrimSuffix(path.Base(strings.TrimRight(filepath.ToSlash(u), "/")), ".git")
		if i := strings.LastIndex(name, ":"); i >= 0 {
			name = name[i+1:]
		}
		if name != "" && name != "." && name != "/" {
			return name
		}
	}
	return filepath.Base(root)
}

// remoteURL is the registry's remote as it may be printed: a token embedded in
// the declared url never reaches the output.
func remoteURL(fetch string) string {
	if u, err := url.Parse(fetch); err == nil && u.Scheme != "" {
		u.User = nil
		return u.String()
	}
	return fetch
}

// pullRequestURL is the page that opens a pull request for the branch on a
// recognised provider (GitHub), the remote itself otherwise. No API is called
// (ADR-0008): the URL is derived from the remote's spelling.
func pullRequestURL(remote, branch string) string {
	repo := ""
	if rest, ok := strings.CutPrefix(remote, "git@github.com:"); ok {
		repo = rest
	} else if u, err := url.Parse(remote); err == nil && u.Hostname() == "github.com" &&
		(u.Scheme == "https" || u.Scheme == "http" || u.Scheme == "ssh" || u.Scheme == "git") {
		repo = strings.TrimPrefix(u.Path, "/")
	}
	repo = strings.TrimSuffix(strings.Trim(repo, "/"), ".git")
	if strings.Count(repo, "/") != 1 {
		return remote
	}
	return "https://github.com/" + repo + "/pull/new/" + branch
}

// skillNameOf is the value of the frontmatter `name:` line of a skill manifest.
func skillNameOf(b []byte) (string, bool) {
	start, stop, ok := frontmatter(b)
	if !ok {
		return "", false
	}
	for i := start; i < stop; {
		e := lineEnd(b, i)
		if key(b[i:e]) == "name" {
			return strings.TrimSpace(string(b[i:e])[len("name:"):]), true
		}
		i = e
	}
	return "", false
}

// skillName is the `name:` of a tree's manifest, "" when it has none.
func skillName(t tree) string {
	for _, f := range t {
		if f.path == SkillManifest {
			n, _ := skillNameOf(f.data)
			return n
		}
	}
	return ""
}

// withSkillName returns t with the manifest's `name:` line set to name.
func withSkillName(t tree, name string) tree {
	out := slices.Clone(t)
	for i := range out {
		if out[i].path == SkillManifest {
			out[i].data = renameSkill(out[i].data, name)
		}
	}
	return out
}
