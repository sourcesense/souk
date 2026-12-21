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

// ignored is the exact path of every managed resource not committed, as a
// root-anchored `.gitignore` pattern, plus the machine's own `.souk/local.yaml`,
// sorted so the block is stable. It depends on the descriptor alone, never on
// the machine's harnesses.
func ignored(d *Descriptor, resources []Resource) []string {
	out := []string{"/" + LocalName}
	for _, r := range resources {
		if !r.Commit {
			out = append(out, ignorePatterns(d, r)...)
		}
	}
	slices.Sort(out)
	return out
}

// ignorePatterns are the lines of the managed block that name one resource:
// one per directory souk can write it into for any harness.
func ignorePatterns(d *Descriptor, r Resource) []string {
	var out []string
	for _, dir := range atDirs(writableDirs(r.Type), d.SkillsDir, d.RulesDir) {
		out = append(out, "/"+path.Join(dir, r.Name)+"/")
	}
	return out
}

// gitignorePlan is what `.gitignore` should become: the block between the
// markers rewritten with paths, or taken out when paths is empty. Everything
// outside the markers is kept byte for byte, and the file itself always stays.
func gitignorePlan(root string, paths []string) ([]byte, string, error) {
	b, err := os.ReadFile(filepath.Join(root, GitignoreName))
	exists := err == nil
	if err != nil && !os.IsNotExist(err) {
		return nil, "", errf(ExitConfig, "unreadable-gitignore", "cannot read %s: %v", GitignoreName, err)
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
	out, action, err := gitignorePlan(root, paths)
	if err != nil || action == ActionUnchanged {
		return err
	}
	return writeFileAtomic(filepath.Join(root, GitignoreName), out, 0o644)
}

// gitignoreBlock is the set of lines inside the managed block of `.gitignore`,
// empty when there is no file or no block.
func gitignoreBlock(root string) map[string]bool {
	out := map[string]bool{}
	b, err := os.ReadFile(filepath.Join(root, GitignoreName))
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
