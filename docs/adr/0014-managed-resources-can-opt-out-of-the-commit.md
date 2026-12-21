# Managed resources can opt out of the commit

Superseded by [ADR-0015](0015-harnesses-are-chosen-per-machine-and-managed-resources-stay-out-of-git.md).

Partially supersedes [ADR-0004](0004-managed-resources-are-committed.md). Managed resources stay
committed by default, but a project can keep them out of git with `commit: false` at the top of the
descriptor, and a single entry can override the project's choice with its own `commit:`. Two cases
need it: a repository that redistributes code and does not want to redistribute third-party skills
under their licences, and a project that used private skills which must not become public with it.
The choice is per entry because both cases mix resources that may be published with resources that
may not.

## Consequences

- souk writes a managed block between `# souk:begin` and `# souk:end` in `.gitignore`, listing the
  exact paths of the resources not committed, rewritten at every `sync`. It is the second user file
  souk writes, after `Taskfile.yaml`, and is recorded in `docs/limits.md`.
- A fresh clone or a new worktree lacks the ignored resources until `souk sync` restores them, which
  needs the network. ADR-0004's argument still holds for everything left committed.
- `doctor` checks that each managed resource's git status matches its `commit:`: an ignored
  resource that is tracked is fixed with `git rm --cached`, a committed one that is ignored by the
  managed block is an inconsistency to report. `.claude/skills/` being gitignored is no longer an
  error by itself.
