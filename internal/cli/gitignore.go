package cli

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// GitignoreName is the second user file souk writes (ADR-0014): the managed
// block in it lists the resources kept out of git.
const GitignoreName = ".gitignore"

// excludeName is how `.git/info/exclude` is named in a plan and a message.
const excludeName = ".git/info/exclude"

// ignored is the exact path of every managed resource not committed, and of
// every committed one outside the directories covering commit_harnesses, as a
// root-anchored `.gitignore` pattern, plus the machine's own `.souk/local.yaml`,
// sorted so the block is stable. It depends on the descriptor alone, never on
// the machine's harnesses.
func ignored(d *Descriptor, resources []Resource) []string {
	out := []string{"/" + LocalName}
	for _, r := range resources {
		out = append(out, ignorePatterns(d, r)...)
	}
	slices.Sort(out)
	return out
}

// ignorePatterns are the lines of the managed block that name one resource:
// one per directory souk can write it into for any harness, except those
// covering commit_harnesses when it is committed.
func ignorePatterns(d *Descriptor, r Resource) []string {
	var out []string
	for _, dir := range writableDirs(r.Type) {
		if !r.Commit || !slices.Contains(typeDirs(r.Type, d.CommitHarnesses), dir) {
			out = append(out, ignoreLine(dir, r.Name))
		}
	}
	return out
}

// ignoreLine is the root-anchored ignore-file line naming the resource name
// under dir.
func ignoreLine(dir, name string) string {
	return "/" + path.Join(dir, name) + "/"
}

// committedPatterns name a committed resource's paths in the directories
// covering commit_harnesses: the ones the managed block must never list.
func committedPatterns(d *Descriptor, r Resource) []string {
	var out []string
	for _, dir := range typeDirs(r.Type, d.CommitHarnesses) {
		out = append(out, ignoreLine(dir, r.Name))
	}
	return out
}

// excludedPaths are the lines of the marked block of `.git/info/exclude`: every
// resource's path in the directories of the machine's custom harnesses,
// anchored at the work tree, whose top prefix is the project's path in.
func excludedPaths(d *Descriptor, resources []Resource, prefix string) []string {
	var out []string
	for _, r := range resources {
		for _, dir := range d.customDirs(r.Type) {
			out = append(out, ignoreLine(path.Join(prefix, dir), r.Name))
		}
	}
	slices.Sort(out)
	return out
}

// excludeFile is the clone's `.git/info/exclude`, as git names it (a worktree
// shares its main checkout's), and the project's path inside the work tree.
// Outside a git repository there is none.
func excludeFile(root string) (file, prefix string) {
	file, err := git(root, "rev-parse", "--git-path", "info/exclude")
	if err != nil {
		return "", ""
	}
	prefix, _ = git(root, "rev-parse", "--show-prefix")
	if !filepath.IsAbs(file) {
		file = filepath.Join(root, file)
	}
	return file, prefix
}

// gitignorePlan is what `.gitignore` should become.
func gitignorePlan(root string, paths []string) ([]byte, string, error) {
	return blockFilePlan(filepath.Join(root, GitignoreName), GitignoreName, paths)
}

// blockFilePlan is what an ignore file should become: the block between the
// markers rewritten with paths, or taken out when paths is empty. Everything
// outside the markers is kept byte for byte, and the file itself always stays.
func blockFilePlan(file, name string, paths []string) ([]byte, string, error) {
	b, err := os.ReadFile(file)
	exists := err == nil
	if err != nil && !os.IsNotExist(err) {
		return nil, "", errf(ExitConfig, "unreadable-gitignore", "cannot read %s: %v", name, err)
	}
	text := string(b)
	var block string
	if len(paths) > 0 {
		block = blockBegin + "\n" + strings.Join(paths, "\n") + "\n" + blockEnd + "\n"
	}
	before, after, had := cutBlock(text)
	var out string
	switch {
	case had:
		out = before + block + after
	case block == "":
		return nil, ActionUnchanged, nil
	case text != "" && !strings.HasSuffix(text, "\n"):
		out = text + "\n" + block
	default:
		out = text + block
	}
	switch {
	case out == text:
		return nil, ActionUnchanged, nil
	case !exists:
		return []byte(out), ActionCreated, nil
	}
	return []byte(out), ActionUpdated, nil
}

// cutBlock splits text around the managed block, the marker lines and their
// newlines included. The markers are matched as whole lines.
func cutBlock(text string) (before, after string, ok bool) {
	from, pos := -1, 0
	for _, l := range strings.SplitAfter(text, "\n") {
		switch strings.TrimSpace(l) {
		case blockBegin:
			from = pos
		case blockEnd:
			if from >= 0 {
				return text[:from], text[pos+len(l):], true
			}
		}
		pos += len(l)
	}
	return "", "", false
}

// syncGitignore performs the plan.
func syncGitignore(root string, paths []string) error {
	return syncBlockFile(filepath.Join(root, GitignoreName), GitignoreName, paths)
}

// syncBlockFile performs the plan of an ignore file.
func syncBlockFile(file, name string, paths []string) error {
	out, action, err := blockFilePlan(file, name, paths)
	if err != nil || action == ActionUnchanged {
		return err
	}
	return writeFileAtomic(file, out, 0o644)
}

// excludedEntries are the paths the marked block of `.git/info/exclude` lists
// under the project, project relative and without the trailing slash: where
// the machine's custom harnesses wrote, as of the last sync.
func excludedEntries(file, prefix string) []string {
	var out []string
	if file == "" {
		return nil
	}
	for l := range blockLines(file) {
		p, ok := strings.CutPrefix(strings.Trim(l, "/"), prefix)
		if ok && p != "" && path.Clean(p) == p && strings.Contains(p, "/") && !strings.HasPrefix(p, "../") {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

// gitignoreBlock is the set of lines inside the managed block of `.gitignore`,
// empty when there is no file or no block.
func gitignoreBlock(root string) map[string]bool {
	return blockLines(filepath.Join(root, GitignoreName))
}

// blockLines is the set of lines inside the marked block of an ignore file,
// empty when there is no file or no block.
func blockLines(file string) map[string]bool {
	out := map[string]bool{}
	b, err := os.ReadFile(file)
	if err != nil {
		return out
	}
	text := string(b)
	before, after, ok := cutBlock(text)
	if !ok {
		return out
	}
	for _, l := range strings.Split(text[len(before):len(text)-len(after)], "\n") {
		if l = strings.TrimSpace(l); l != "" && l != blockBegin && l != blockEnd {
			out[l] = true
		}
	}
	return out
}
