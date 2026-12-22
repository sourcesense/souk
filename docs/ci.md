[<- README](../README.md)

# In CI

## `--json`

`--json` puts the exit code in the envelope alongside the diagnostics, so a wrapper never has to
parse text. The envelope is always the same five keys — `version`, `command`, `data`, `diagnostics`,
`exit_code` — and every human-facing line goes into `diagnostics`, never onto stdout.

```console
$ souk --json status --bogus
{"version":1,"command":"status","data":{},"diagnostics":[{"level":"error","code":"unexpected-argument","message":"status takes no arguments, got --bogus"}],"exit_code":2}
```

Every list in the envelope is a list even when it is empty — `[]`, never `null` — so a consumer can
range over it without a nil check. That holds for `diagnostics` and for every list field of every
command's `data` — including the listings, whose key is present in a project that declares nothing
and against a registry that publishes nothing:

```console
$ souk --json status
{"version":1,"command":"status","data":{"rows":[]},"diagnostics":[],"exit_code":0}
$ souk --json skills ls
{"version":1,"command":"skills ls","data":{"rows":[]},"diagnostics":[],"exit_code":0}
$ souk --json rules ls -a
{"version":1,"command":"rules ls","data":{"available":[]},"diagnostics":[],"exit_code":0}
```

Note the `command` of the last one: `-a` is a flag, not a command, so it does not appear there —
what tells the two shapes apart is `rows` versus `available`.

`data` is what differs per command:

| Command | `data` |
|---|---|
| `status`, `skills ls`, `rules ls` | `rows: [{resource, type, origin, state}]` |
| `skills ls -a`, `presets ls -a`, and the other `-a` listings | `available: [{name, type, registry, path, description}]` |
| `sync` (all modes) | `rows: [{resource, type, action}]`, `lock_written`, `dry_run` |
| `--help`, at any level | `command`, `summary`, `usage`, `flags`, `globals`, plus `subcommands` on a group and `commands` on the top-level screen |
| `bundles ls` | `bundles: [{name, source, description}]` |
| `skills add` / `rules add` / `bundles add` / `rm` | `entries: [name]`, `synced` |
| `skills info` / `rules info` | `name`, `type`, `source`, `path`, `description`, `installed`, plus `registry` and `ref` when the entry has them, and `state` when `installed` is true |
| `registry ls` | `registries: [{alias, source}]`, plus `ref` on an alias that declares a channel |
| `contribute` | `resources: [{type, name, outcome, branch, url, reason, code}]`, `dry_run`; `outcome` is `pushed`, `would-push`, `skipped` or `failed`, and `branch`, `url`, `reason` and `code` are present only when they apply |
| `update` | `sources: [{source, ref, from, to}]`, `affected: [{resource, type}]`, `rows`, `synced` |
| `version` | `version` |
| `doctor` | `{}` — everything doctor has to say is a diagnostic |

```console
$ souk --json sync
{"version":1,"command":"sync","data":{"rows":[{"resource":"changelog","type":"skill","action":"unchanged"},{"resource":"commit-style","type":"rule","action":"unchanged"},{"resource":"projects","type":"bundle","action":"unchanged"}],"lock_written":false,"dry_run":false},"diagnostics":[],"exit_code":0}
```

A bundle is one row of `rows`, named by the bundle and not by the files it wrote — neither the
aggregator, nor the marked block, nor a seeded resource has a row of its own.

```console
$ souk --json bundles ls
{"version":1,"command":"bundles ls","data":{"bundles":[{"name":"projects","source":"team-registry (alias default)","description":"Bootstrap and check a multi-project repository."}]},"diagnostics":[],"exit_code":0}
$ souk --json bundles ls -a
{"version":1,"command":"bundles ls","data":{"available":[{"name":"projects","type":"bundle","registry":"default","path":"bundles/projects","description":"Bootstrap and check a multi-project repository."},{"name":"release","type":"bundle","registry":"default","path":"bundles/release","description":"Cut a release from the current branch."}]},"diagnostics":[],"exit_code":0}
```

`--json` also removes every prompt: the interactive picker becomes an exit 2 whose `data` carries
the candidates, and `update`'s question is not asked.

## `sync --check` — is this branch coherent?

Read-only. It writes nothing, resolves no ref, and ignores orphans. Exit 1 when the lock does not
match the descriptor, when the lock is missing, or when the managed tree does not match the lock.

```console
$ souk sync --check
+ rule style
souk: error: souk.lock does not match souk.yaml: + rule style
$ echo $?
1
```

```console
$ souk sync --check
would create skill changelog
would create rule commit-style
would create skill release-notes
would create skill vendor-reviewer
souk: error: the managed tree does not match souk.lock: 4 resources to reconcile
```

It judges the tree on disk, and a fresh checkout has none of the managed resources that are not
committed, so there `--check` reports each as `would create`:

```console
$ souk sync --check
would create skill changelog
would create rule commit-style
souk: error: the managed tree does not match souk.lock: 2 resources to reconcile
```

The pull-request gate is therefore `sync --frozen` followed by a clean `git status`. `--frozen`
fails when the lock does not match the descriptor and writes the resources not committed, which
`.gitignore` hides; anything committed that it had to rewrite - an edited bundle script, a
committed resource out of step with the lock - is left as a change for `git status` to show:

```yaml
- run: souk sync --frozen
- run: test -z "$(git status --porcelain)"
```

```console
$ echo "# local" >> .souk/bundles/scripts/projects/check.sh && git commit -qam drift
$ souk sync --frozen
updated bundle projects
$ git status --short
 M .souk/bundles/scripts/projects/check.sh
```

On a working copy that has run `souk sync`, `--check` alone is the gate, and the one to run locally
before pushing.

### Bundles, and the one thing `--check` can never fail on

For a bundle, `--check` judges the managed zone and the two generated files: an edited
`.souk/bundles/includes/Taskfile.<name>.yaml`, an edited script, an aggregator out of step with
the descriptor, and a marked block that is missing or no longer points at the aggregator are all
exit 1, and the message names the file rather than only the bundle.

```console
$ echo "# local" >> .souk/bundles/scripts/projects/check.sh
$ souk sync --check
would update bundle projects
  .souk/bundles/scripts/projects/check.sh differs from what souk.lock pins
souk: error: the managed tree does not match souk.lock: 1 resource to reconcile
$ echo $?
1
```

**A seeded resource can never fail `--check`.** Nothing under `<resources_dir>/` is recorded in the
lock — no entry, no digest, no field — so editing one is invisible to every mode of `sync`, and a
project is free to edit its resources on the branch the gate protects:

```console
$ echo '{"projects":["api"]}' > resources/projects/projects.json
$ souk sync --check
Everything is up to date.
$ echo $?
0
```

That is true by construction rather than by convention: there is no digest for a later command to
get wrong.

A plain `souk sync` repairs everything `--check` reports, and `souk sync --restore` rebuilds the
managed zone, the aggregator and the block from the lock after `.souk/` has been deleted. Neither
touches `<resources_dir>/`, beyond seeding a file that is missing.

## `sync --frozen` — materialise exactly the lock

Writes. It materialises what the lock pins and nothing else: never re-resolves a ref, never rewrites
the lock, and fails with exit 1 rather than moving on if the lock does not already agree with the
descriptor. That failure happens before anything is applied, so it says only what disagrees:

```console
$ souk sync --frozen
+ skill release-notes
souk: error: souk.lock does not match souk.yaml: + skill release-notes
```

Use it in a job that needs the artefacts actually present and must not be at the mercy of a branch
that moved since the lock was written — a release build, a container image, an agent run. In a fresh
clone it writes every managed resource that is not committed, for the harnesses of the machine
(`[claude]` without a `.souk/local.yaml`):

```console
$ git clone -q souk-demo ci && cd ci
$ souk sync --frozen
created skill changelog
created rule commit-style
$ souk sync --check
Everything is up to date.
$ git status --short
```

### An environment without souk

A job that runs an agent but not souk - a cloud agent session, a hosted CI agent - sees only what
is committed. `commit: true` in `souk.yaml`, at the top or on an entry, commits those resources,
written on every machine for the harnesses in `commit_harnesses:` (`[claude]` when absent):

```yaml
commit: true
commit_harnesses: [claude, codex]   # .claude/skills/ and .agents/skills/ are committed
```

For a committed resource `sync --check` is the whole gate, as the tree is in the checkout.

Rule of thumb: **`--check` to validate, `--frozen` to build.** Neither prompts, and neither may make
the lock say something new.

A plain `sync` in CI prompts for nothing a bundle can produce — a seeded file is written when it is
missing and skipped when it is not, without a question — but `update` does ask, so a job that runs
it should run `souk --json update`, or hand it a pipe or `< /dev/null`.

## Exit codes

One contract, shared by every command.

| Code | Meaning | What to do |
|---|---|---|
| `0` | Success. | Nothing. Note that an `update` answered `n` is 0 too: it wrote nothing. |
| `1` | Out of sync, or `doctor` found errors. | Run `souk sync` and commit the result. In CI, fail the job: the branch is not reproducible as committed. |
| `2` | Configuration or invocation error — bad flag, invalid `souk.yaml`, unknown resource, no project root, a name collision, an ambiguous selection, a symlink in a source. | Fix the command or the descriptor. Retrying unchanged will not help. |
| `3` | Network or ref resolution failure. | Retry, check connectivity and credentials. Nothing is left half-written: the lock, the managed tree and `souk.yaml` are all as they were. |
| `4` | A conflict that needs a human. | Produced by `contribute` only: the diff of an edit does not apply to the head of the registry's `ref`. Run `souk update`, then redo the edit. |

### A failed add or preset apply leaves nothing behind

`skills add`, `rules add`, `bundles add` and `presets apply` write `souk.yaml` first and sync
second, but a sync that fails puts the descriptor back to the bytes it had before the command,
comments and formatting included — the whole expansion for `presets apply`, not one entry at a
time. The command reports the code the sync raised, 2 or 3 alike, so the fix is the one the error
names, never a repair of `souk.yaml`.

```console
$ souk skills add reviewer --source vendor --ref v9.9.9 --as old-reviewer
added skill old-reviewer to souk.yaml
souk: info: the sync failed: souk.yaml was restored to what it was before the command
souk: error: cannot restore old-reviewer: /Users/msourcenik/souk-demo/vendor-registry has no ref v9.9.9

$ echo $?
3
$ git diff --stat souk.yaml     # nothing
```

Use `--no-sync` when you want the two steps separated deliberately: it writes the descriptor, says
so, and leaves the sync — and therefore the files — to you.

```console
$ souk rules add commit-style --as style --no-sync
added rule style to souk.yaml
The tree was not touched: --no-sync. Run `souk sync`.
```

`--no-sync` means "do not touch the tree", not "do not check what I wrote". An entry that selects
nothing selects nothing whether or not the tree is touched, so it is refused here too — exit 2,
and `souk.yaml` back as it was — rather than left for the next `sync` to trip over. A bare name
the `default` registry does not publish:

```console
$ souk skills add java --no-sync
added skill java to souk.yaml
souk: info: the entry selects nothing: souk.yaml was restored to what it was before the command
souk: error: registry team-registry (alias default) does not contain the skill skills/java declared in souk.yaml
```

a literal path that the registry does not carry:

```console
$ souk skills add --source default --include skills/nothere --no-sync
added skill default skills/nothere to souk.yaml
souk: info: the entry selects nothing: souk.yaml was restored to what it was before the command
souk: error: registry team-registry (alias default) does not contain the skill skills/nothere declared in souk.yaml
```

and a glob with no match:

```console
$ souk skills add --source default --include 'skills/nope*' --no-sync
added skill default skills/nope* to souk.yaml
souk: info: the entry selects nothing: souk.yaml was restored to what it was before the command
souk: error: souk.yaml:8: include "skills/nope*" matches nothing in registry team-registry (alias default)
```

Only a source readable from disk is checked: answering for a git source would mean resolving a ref
and cloning it, which is exactly what `--no-sync` asked not to happen, so there the first `sync` is
still what refuses the entry.
