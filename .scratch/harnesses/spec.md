# souk 3.0.0: harnesses other than Claude Code

Status: needs-triage

Decisions are recorded in
[ADR-0015](../../docs/adr/0015-harnesses-are-chosen-per-machine-and-managed-resources-stay-out-of-git.md).
Vocabulary: **harness**, **managed**, **unmanaged**, **orphan**, **skill**, **plugin**, **rule**,
**bundle** (`GLOSSARY.md`).

## Problem Statement

souk materialises skills, plugins and rules for Claude Code alone, at `.claude/skills/` and
`.claude/rules/`. `skills_dir` / `rules_dir` move them for the whole team, through the committed
descriptor. A developer using Codex, Cursor or Copilot on the same project has no way to receive
the project's skills without imposing a destination on everyone, and committed managed resources
fill git with copies that only one harness reads.

## Solution

Each machine names its harnesses in `.souk/local.yaml`. `sync` materialises every resource each of
those harnesses can load, into the fewest directories that cover them, and skips the rest with a
line saying so. Managed resources stay out of git by default; `commit: true` writes a committed copy
for the harnesses in `commit_harnesses:`. Bundles are unchanged and committed.

## Harnesses

| Name | Skill directories it reads (project) | Skill directories it reads (home) | Rules | Plugins |
|---|---|---|---|---|
| `claude` | `.claude/skills` | `~/.claude/skills` | `.claude/rules` | yes |
| `codex` | `.agents/skills` | `~/.agents/skills` | skipped | skipped |
| `cursor` | `.agents/skills`, `.claude/skills`, `.cursor/skills` | `~/.cursor/skills`, `~/.agents/skills`, `~/.claude/skills` | skipped | skipped |
| `copilot` | `.agents/skills`, `.claude/skills`, `.github/skills` | `~/.copilot/skills`, `~/.agents/skills` | skipped | skipped |
| `opencode` | `.agents/skills`, `.claude/skills`, `.opencode/skills` | `~/.config/opencode/skills`, `~/.claude/skills`, `~/.agents/skills` | skipped | skipped |
| `gemini` | `.agents/skills`, `.gemini/skills` | `~/.gemini/skills`, `~/.agents/skills` | skipped | skipped |
| `devin` | `.agents/skills`, `.devin/skills` | `~/.config/devin/skills`, `~/.agents/skills` | skipped | skipped |
| `amp` | `.agents/skills`, `.claude/skills` | `~/.config/agents/skills`, `~/.agents/skills`, `~/.claude/skills` | skipped | skipped |

Sources: each harness's official skills documentation, December 2026. The table lives in one place
in the code; adding a harness is one row.

A `custom` harness names its own directories:

```yaml
harnesses:
  - codex
  - name: mine
    skills: tools/skills
    rules: tools/rules   # optional; without it, rules are skipped for this harness
```

## `.souk/local.yaml`

- Optional. Absent or empty means `harnesses: [claude]`, which is souk 2.x behaviour.
- Only key: `harnesses`, a list of names from the table or `custom` mappings. An unknown name or key
  is an error that lists the valid ones.
- `/.souk/local.yaml` is always a line of the `.gitignore` managed block.
- `souk harnesses ls` prints the machine's harnesses, the directories souk writes for each, and the
  resources skipped for each with the reason.
- `souk harnesses add <name>...` / `souk harnesses rm <name>...` edit the file, creating it when
  missing and deleting it when the list is back to `[claude]`. Neither runs `sync`; both say so.
  Completion offers the names of the table.

## Destinations

- A skill is written into the fewest directories that cover every harness it goes to. Candidates are
  the directories in the table. Ties go to `.agents/skills`, then `.claude/skills`. Examples:
  `[claude]` → `.claude/skills`; `[codex]` → `.agents/skills`; `[claude, opencode]` →
  `.claude/skills`; `[claude, codex]` → `.claude/skills` and `.agents/skills`; `[opencode]` →
  `.agents/skills`.
- A plugin is written only when `claude` is among the harnesses, at `.claude/skills/<name>/`.
- A rule is written only for `claude` (`.claude/rules/<name>/`) and for a `custom` harness with
  `rules:`.
- `sync` prints one line per resource and harness it skips: `skipped plugin pstack for codex: codex
  does not load Claude Code plugins`. A resource skipped for every harness on the machine is still
  resolved and locked, never written.
- `unmanaged: skills/<name>` protects `<name>` in every skill directory of every harness;
  `rules/<name>` and `plugins/<name>` likewise.

## Commit

- `commit:` at the top of the descriptor and on an entry keeps its meaning; the default becomes
  `false`.
- `commit_harnesses:` at the top of the descriptor lists the harnesses committed resources are
  written for, `[claude]` when absent. Names from the table only; `custom` is refused.
- A resource with `commit: true` is written, on every machine, into the directories covering
  `commit_harnesses`, by the same rule as above, whether or not the machine's own harnesses include
  them. Copies for the machine's other harnesses follow the normal rule and are ignored.
- The `.gitignore` managed block is computed from the descriptor alone:
  - for every resource not committed, its path in every directory souk can write for any harness in
    the table (`.claude/skills/<name>/`, `.agents/skills/<name>/`, `.claude/rules/<name>/`);
  - for every committed resource, its path in those directories outside the ones covering
    `commit_harnesses`;
  - `/.souk/local.yaml`.
- Destinations of a `custom` harness are written into a marked block of `.git/info/exclude`, which
  is local to the clone, and never into `.gitignore`.
- Bundles are always committed: `.souk/bundles/` and the `Taskfile.yaml` block are unchanged.

## Descriptor and lock

- `skills_dir` and `rules_dir` are removed from the descriptor and from `souk.schema.json`. A
  descriptor carrying them is refused with an error that shows the equivalent `custom` harness for
  `.souk/local.yaml`.
- The lock no longer records `skills_dir` / `rules_dir`. A 2.x lock carrying them is read, and the
  keys are dropped at the next write. Digests are unchanged: they cover the resource's tree, not
  its destination.
- The lock is identical on every machine, whatever its harnesses.

## `doctor`

- Divergence, orphans and shadowed resources are checked in the directories of the machine's
  harnesses, home directories included (table, home column).
- A resource not committed that git still tracks is a warning that prints the exact
  `git rm -r --cached <path>` command. `doctor --fix` runs it, as in 2.x; `sync` never touches the
  git index.
- Each resource skipped for a harness on this machine is an info line, never a warning.
- `textPatterns` (`.gitattributes`) covers every directory souk writes on this machine.

## Discovery

- Discovery in a registry skips `.agents/`, `.cursor/`, `.github/skills/`, `.opencode/`,
  `.gemini/`, `.devin/` as it skips `.claude/`: what a registry installs for itself is not registry
  content.

## Documentation

- README, `docs/getting-started.md`, `docs/file-formats.md`, `docs/commands.md`, `docs/ci.md`,
  `docs/limits.md` and `SPEC.md` describe the new default: managed resources out of git, `souk sync`
  after a clone, `commit:` / `commit_harnesses:` for environments without souk, harnesses chosen per
  machine. The "no multi-target" entry in `docs/limits.md` and `SPEC.md` section 10 is replaced by
  what is skipped per harness.
- `CHANGELOG.md` 3.0.0 lists the breaking changes: commit default, `skills_dir` / `rules_dir`
  removed.

## Acceptance scenarios

1. Fresh project, no `.souk/local.yaml`, one skill and one rule: `sync` writes
   `.claude/skills/<s>/` and `.claude/rules/<r>/`; `.gitignore` block lists both paths, the
   `.agents/skills/<s>/` path and `/.souk/local.yaml`; `git status` shows neither resource.
2. `souk harnesses add codex`, then `sync`: the skill also appears at `.agents/skills/<s>/`; the rule
   does not, and `sync` prints a skipped line for it; `souk.lock` and `.gitignore` are byte for byte
   unchanged.
3. `.souk/local.yaml` with `[opencode]` alone: the skill is written once, at `.agents/skills/<s>/`;
   nothing under `.claude/`.
4. `[claude, opencode]`: the skill is written once, at `.claude/skills/<s>/`.
5. A plugin with `[codex]`: nothing written, a skipped line in `sync`, an info line in `doctor`.
6. `commit: true` on the skill, `commit_harnesses: [claude, codex]`, a machine with `[cursor]`:
   `.claude/skills/<s>/` and `.agents/skills/<s>/` are written and not ignored; `.gitignore` is the
   same as on a machine with `[claude]`.
7. A 2.x project whose `.claude/skills/` is committed and whose descriptor has no `commit:`: after
   upgrading, `sync` adds the paths to the `.gitignore` block; `doctor` warns for each tracked one
   and prints `git rm -r --cached <path>`; the git index is untouched until `doctor --fix`.
8. A descriptor with `skills_dir: .agents/skills`: every command fails with an error showing the
   `custom` harness to put in `.souk/local.yaml`.
9. `harnesses: [kiro]` in `.souk/local.yaml`: every command fails, listing the valid names.
10. A `custom` harness with `skills: tools/skills`: the skill is written there; the path is in the
    marked block of `.git/info/exclude`, not in `.gitignore`.
11. `unmanaged: [skills/mine]` with `[claude, codex]`: `.claude/skills/mine/` and
    `.agents/skills/mine/` are never deleted by `sync --prune` and never reported as orphans.
12. A bundle with `[codex]`: `.souk/bundles/` and the `Taskfile.yaml` block are written and committed
    as in 2.x.
