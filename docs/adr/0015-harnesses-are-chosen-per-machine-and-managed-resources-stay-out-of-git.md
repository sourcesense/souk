# Harnesses are chosen per machine, and managed resources stay out of git

Supersedes [ADR-0004](0004-managed-resources-are-committed.md) and
[ADR-0014](0014-managed-resources-can-opt-out-of-the-commit.md). souk materialises resources for
any **harness**, not only Claude Code, and each machine chooses its own, one at a time, in
`.souk/local.yaml`, which is never committed. A harness's destinations depend on the harness, so
committing what one machine materialises would hand its choice to everyone else and duplicate every
skill once per directory. Managed resources therefore stay out of git by default, and the repository
carries only what is the same for everyone: the descriptor, the lock and the bundles.

## Considered Options

- **Harnesses declared in the committed descriptor.** Every machine would then materialise every
  harness the team named, and someone trying a different harness would have to change a shared file.
- **Committed resources for every declared harness.** Keeps a fresh clone complete for everyone, but
  the repository carries one copy of each skill per destination directory.
- **Drop `commit:` entirely.** The simplest model, but an environment without souk (a cloud agent
  session, a CI job running an agent) would get no resources at all.

- **A list of harnesses per machine.** Serves someone running two harnesses in one checkout, but every
  uncommitted skill may then have two copies that can be edited apart. A personal machine switches
  from one harness to another, and two worktrees can have one each.

## Consequences

- `commit:` stays, with the default inverted to `false`. A committed resource is written for the
  harnesses in `commit_harnesses:` in the descriptor, `[claude]` when absent, on every machine,
  whatever that machine's own harness is.
- `contribute` reads the copy written for the machine's harness and no other. An edit to a copy
  committed for another harness is sent after `souk harness use`.
- `skills_dir` and `rules_dir` leave the descriptor and the lock: destinations belong to the harness.
  A non-standard path is a `custom` harness in `.souk/local.yaml`.
- The `.gitignore` block depends on the descriptor alone, never on the local harness, so it does
  not change between machines.
- A fresh clone or a new worktree lacks the uncommitted resources until `souk sync` runs.
  ADR-0004's argument (nobody is there to run it) holds only where the project opts into `commit:`.
- Rules and plugins reach Claude Code only. A harness that cannot load a resource skips it, and souk
  says so in `sync` and in `doctor`.
