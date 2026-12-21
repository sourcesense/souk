# Managed resources are committed

Superseded by [ADR-0015](0015-harnesses-are-chosen-per-machine-and-managed-resources-stay-out-of-git.md).

The spec started out with skills and rules gitignored: the tool was the only channel, and a fresh
clone or a new worktree was rebuilt with `souk sync`. In practice there is nobody to run that
`sync`: worktrees are created by an agent or by `git` by hand, a `post-checkout` hook is not
committable, and tying the sync to Claude Code's startup had already been ruled out (decision #13).
We inverted the choice: **skills and rules are committed**, while staying managed, that is,
overwritable by `sync` without confirmation. This is vendoring, not ownership.

## Considered Options

- **Stay gitignored + a shared per-repo cache + an automatic trigger.** Rejected: the trigger either
  covers only the worktrees the user creates, or contradicts decision #13.
- **Make the behaviour configurable (`vendor: true`).** Rejected: two modes to maintain, and the
  tool's load-bearing distinction demoted to an option.

## Consequences

- The persistent cache goes away. `sync` reads from the committed tree, and the network is needed
  only by `add`/`update`, which use an **ephemeral** shallow clone in a tempdir. `.souk/`, the
  `--offline` flag and the managed block in `.gitignore` die with it: the only managed block left is
  the one in `CLAUDE.md`.
- The "fresh clone = dead imports in `CLAUDE.md`" tradeoff disappears: the rules are always there.
- Git no longer enforces that the tool is the only channel, because a skill can be committed by
  hand. What keeps that up are two `doctor` warnings: **orphan** (under `.claude/` but outside the
  descriptor) and **divergent digest** (in the descriptor, but altered in the repo's history). The
  digest changes job - it no longer detects tampering with the cache - and becomes more important
  than before, because it is the only thing that tells an altered managed skill apart from any
  other commit.
- `doctor` gains the inverted check: `.claude/skills/` being gitignored is an error, and that is how
  a project to migrate is recognised. The `--fix` is not destructive, so it does not require
  `--force`.
- `sync --check` survives and changes question: no longer "does the filesystem match the lock?" but
  "are descriptor, lock and committed tree consistent?". It covers the case `git diff` does not see,
  that is, a resource declared in `souk.yaml` and never synced.
- The local registry (ADR-0003) stays, but it is no longer "the committed resource": it is now the
  only place a resource is **editable**, because it is a source and not a `sync` destination.
- Accepted cost: `souk update` produces wide diffs. Bearable because updating is rare and
  centralised; it is compressed with `.gitattributes`
  (`.claude/skills/** -diff linguist-generated`).

## Update (decisions 11 and 31)

Two of the consequences above were corrected while revising the spec:

- "`sync` reads from the committed tree, and the network is needed only by `add`/`update`" does not
  hold: with the managed tree committed the source is the only authoritative copy, so restoring a
  missing resource, or one with a divergent digest, **requires the network**. `sync` stays a no-op
  offline in the normal case (tree aligned with the lock) and is exit 3 when it has to restore and
  cannot reach the source.
- "The persistent cache goes away" holds for the materialisation path, which stays stateless. What
  remains is a **discovery-only** cache (`search`, `ls -a`, `presets ls -a`/`info`), outside the
  project, which no writing command reads.

## Update (native rules in Claude Code)

`CLAUDE.md`'s managed block no longer exists: Claude Code loads the `.md` files under
`.claude/rules/` **natively** (recursive scan, optional `paths` frontmatter to limit a rule to the
files it matches), so there is no `@import` to keep in sync with the descriptor.

- "The only managed block left is the one in `CLAUDE.md`" (above) is to be read as: **none is
  left** in `CLAUDE.md`. Outside `.claude/` the only writes are `doctor --fix` removing the
  `.gitignore` entries, that is, the inverted check described above, and — see the update
  below — the block bundles splice into the project's `Taskfile.yaml`.
- "The 'fresh clone = dead imports in `CLAUDE.md`' tradeoff disappears" stays true, but for a
  stronger reason: there are no imports to break. The point is that committed rules are visible to
  Claude Code in a fresh clone or a new worktree without running anything - which is exactly this
  ADR's thesis.
- A rule's frontmatter is not all registry metadata: `paths` is a **native** key and is preserved
  verbatim on materialisation. Only `description`, which serves `search` and `rules info`, is
  removed. The `digest` is defined on the materialised tree, so it stays consistent.
- The two `doctor` checks on the `CLAUDE.md` integration (missing or corrupted block, import
  pointing at a non-existent rule) fall away, and with them the non-gitignore half of
  `doctor --fix`.

## Update (bundles)

The design this ADR describes for skills and rules now covers **bundles** too, and extends it in
two places. *Superseded by [the bundles design](../proposals/bundles.md)* only where it says souk
writes into no user file:

- A bundle's managed zone lives under `.souk/bundles/`, which carries exactly the rule `.claude/`
  carries: committed, rewritten at every sync, never edited by hand.
- A bundle's **resources** are seeded into `<resources_dir>/<name>/` — written when missing, then
  the project's. They are committed like everything else, and unlike everything else no lock entry
  or digest records them, so souk never reports on them.
- **One user file is written after all**: the project's own `Taskfile.yaml` gets a three-line block
  between `# souk:begin` and `# souk:end`. It is the single exception, spliced through the parse
  tree so that everything outside the markers survives byte for byte, and it is recorded as an
  accepted limit in [docs/limits.md](../limits.md).

## Update (opt-out)

Committing stays the default; [ADR-0014](0014-managed-resources-can-opt-out-of-the-commit.md) lets a
project or a single entry keep managed resources out of git.
