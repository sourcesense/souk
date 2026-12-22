[<- README](../README.md)

# Commands

The top-level usage screen is printed by `souk help`, `souk -h`, `souk --help` and by an unknown
command. Every command and subcommand has its own `--help` (below). A bad flag or argument *of a
command* prints the error alone, not the screen (`souk: error: sync does not accept --bogus`). An
unrecognised word in the command's own position — a stray global flag included — is an unknown
command, so it does print the screen: `souk --bogusflag status` is
`souk: error: unknown command --bogusflag` followed by the usage, exit 2.

```console
$ souk help
Usage: souk [global flags] <command> [arguments]

Commands:
  bundles     add, remove or list declared bundles
  completion  print the shell completion script for zsh, bash or fish
  contribute  send the edits made to managed resources back to their registry
  doctor      report what is wrong with the project, and --fix what is mechanical
  harness     show or switch this machine's harness
  init        create souk.yaml in the current project and apply the default preset
  plugins     add, remove or list declared plugins
  presets     apply a preset, or list what the registries publish
  registry    list, add or remove registry aliases
  rules       add, remove or update declared rules
  skills      add, remove or update declared skills
  status      show the declared resources and their state
  sync        reconcile the project with souk.yaml and souk.lock
  update      re-resolve the refs, rewrite the lock and sync
  version     print the version, also available as --version
  help        print this message

Global flags:
  -C <dir>       project root (default: the nearest ancestor with souk.yaml)
  --json         machine-readable output; never prompts
  --no-cache     ignore the discovery and content caches
  --force        allow destructive operations
  --version      print the version and exit
  -h, --help     print the help of the command and exit
  -v, --verbose  more output
  -q, --quiet    less output
```

`--help` goes three levels deep, and every flag a command parses is a flag its help publishes:

```console
$ souk skills add --help
souk skills add - declare one or more skills and sync

Usage: souk skills add [flags] [<name|url>...]

Flags:
  --source <alias|url|path>  the registry to take it from; a name needs one
  --ref <branch|tag|sha>     the git ref to pin the entry to
  --as <name>                install it under another name; selects exactly one resource
  --include <path>           select a path in the source; repeatable
  --all                      select everything the source publishes of this type
  --no-sync                  write souk.yaml and skip the implicit sync
```

It answers as soon as the command and the subcommand are resolved — before any validation, before
anything is read or written — so an invocation that is malformed *and* asks for help gets the help,
exit 0. A group with no subcommand (`souk skills`) is the same question and gets the same answer.
`souk help` is the top-level screen and takes no arguments: the help of a command is `--help`, one
spelling for one question.

Global flags may appear anywhere on the command line, before or after the command name.

| Global flag | Meaning |
|---|---|
| `-C <dir>` | Force the project root. Otherwise it is the nearest ancestor with an `souk.yaml`, like git with `.git`. |
| `--json` | One JSON envelope on stdout instead of text. Never prompts. |
| `--no-cache` | Ignore both caches and read every source afresh. |
| `--force` | Allow a destructive operation. No command in this build requires it: the bundle zones decide what may be overwritten, and the answer is not negotiable per invocation. |
| `-v` / `--verbose`, `-q` / `--quiet` | More / less output. `-q` silences the primary output entirely. |
| `--version` | Print the version and exit 0, wherever it appears, without running the command. Same as `souk version`. |
| `-h` / `--help` | Print the help of the command and subcommand resolved so far, and exit 0, without running anything. Not silenced by `-q`. |

**The cache** lives at `$XDG_CACHE_HOME/souk`, or `~/.cache/souk` when that variable is unset,
and never inside the project. It has two halves, with two trust regimes:

- `content/` — materialised resources, keyed by an immutable revision. No expiry, because there is
  nothing to go stale: `sync` re-checks every read against the digest the lock carries, and drops
  the entry when it does not match.
- `discovery/` — what a read-only command (`ls -a`, `info`) cloned in order to list a
  registry. Nothing has an expected digest for it, so it expires after 15 minutes and no command
  that writes may read it. The worst it can produce is a stale listing.

Deleting the directory is always safe and never changes an outcome: it costs a fetch. `--no-cache`
is the same thing for one invocation.

## souk (the browser)

`souk` with no command, on a terminal and inside a project, opens the browser: one tab per
resource type and one for the registries. Off a terminal, under `--json`, or outside a project, it
prints the usage screen, exit 2.

```console
$ souk
[skills]  plugins   rules   bundles   presets   registries

In souk.yaml
  changelog  main@1a2b3c4  ok

Offered by the registries
  ▾ acme
›   pr-review  will install
  ▾ default
    changelog  installed
    release-notes
the description of the row under the cursor

tab/shift+tab switch  ↑/↓ move  ←/→ fold  / filter  i install  d remove  q quit and do it  esc cancel
```

| Tab | In souk.yaml | Offered by the registries |
|---|---|---|
| skills, plugins, rules, bundles | the declared resources, with origin and state as in `status` | what every configured registry publishes of the type, as `ls -a` lists it, the declared ones marked `installed` |
| presets | the presets souk.yaml records a `# from preset` comment for | the presets every configured registry publishes |
| registries | the aliases, with source and ref | the entries of every configured registry's [`directory.yaml`](file-formats.md#directoryyaml), each with its source, the registry proposing it and its description; one whose source is already declared is marked `declared as <alias>`, a malformed directory is reported in their place |

The registries are read once, behind a spinner, when the browser opens; one that cannot be read is
a warning printed after it closes.

| Key | Action | The command it runs |
|---|---|---|
| `i` on an offered skill, plugin or rule | install it | `souk <type>s add --source <alias> --include <path>` |
| `i` on an offered bundle | install it | `souk bundles add <name> --source <alias>` |
| `i` on an offered preset | apply it | `souk presets apply <name>` |
| `d` on a declared skill, plugin, rule or bundle | remove it | `souk <type>s rm <name>` |
| `i` on a directory entry | declare the registry under the alias it proposes | `souk registry add <alias> <source>` |

`↑` from the top of the offers moves to what souk.yaml declares, `↓` from its bottom moves back. An
action is marked on its row (`will install`, `will apply`, `will remove`, `will add`) and pressing its key again
takes it back. When souk.yaml already declares the alias a directory entry proposes, or another
action already asks for it, `i` opens the alias for editing: `enter` asks for the registry under the
edited alias (marked `will add as <alias>`) and refuses one still taken, `esc` leaves it asking
nothing. Nothing is written while the browser is open: `q` quits and then prints each command
and runs it, in the order asked, exactly as typed on the command line, its sync included; the first
that fails stops the rest, which are still printed, each followed by `(not run)`. A directory
entry whose source is a declared registry's, however it is spelled (`https://` or `git@`, with or without `.git` or a trailing `/`), is marked
`declared as <alias>`. `esc` and `ctrl+c` quit doing nothing, and the project is left exactly
as it was.

```console
$ souk          # i on pr-review, then q
souk skills add --source acme --include skills/pr-review
added skill acme skills/pr-review to souk.yaml
...
```

`souk <type> add` with nothing named opens the browser on that type's tab to pick from, with no
actions (see
[`souk skills …`](#souk-skills----souk-rules-) and [`souk bundles …`](#souk-bundles-)).

## souk init [--preset &lt;ref&gt;] [--no-preset]

Create `souk.yaml` in the current directory and apply one preset. Adopts nothing already sitting
under `.claude/`. Exit 2 if a descriptor already exists at or above the directory.

The preset applied is, in order:

- `--preset <ref>` (repeatable): a `<git-url>//<path>@<ref>` location, an `https://` URL or, after
  the first, a name. Several presets apply in order, so a name resolves against the registries the
  presets before it declared. A name first is refused before anything is written: a new project
  declares no registry to look it up in.
- `SOUK_DEFAULT_PRESET`, a location: set it once in the shell profile to give a machine its
  own preset. A company points it at the preset its registry publishes.
- The **default preset**: `https://raw.githubusercontent.com/sourcesense/souk/<tag>/presets/default.yaml`,
  `<tag>` being the binary's version (`v2.0.0` for 2.0.0), `main` for an untagged build. It declares
  public registries and installs nothing.

`--no-preset` applies none and writes `registries: {}`; it refuses `--preset`.

```console
$ souk init
Created souk.yaml
Found 0 skills and 0 rules already under .claude/skills and .claude/rules; souk does not adopt them.
Run `souk doctor` to see what to do with them.
added registry diagram-design to souk.yaml
added registry humanizer to souk.yaml
added registry mattpocock to souk.yaml
added registry plannotator to souk.yaml
added registry ponytail to souk.yaml
added registry pstack to souk.yaml
```

`souk.lock` is written only when a preset installs something, so this init leaves none.

Each registry carries the provenance comment of an https preset:

```yaml
registries:
  # from preset https://raw.githubusercontent.com/sourcesense/souk/v2.0.0/presets/default.yaml
  diagram-design: github.com/cathrynlavery/diagram-design
```

A preset that does not apply takes the whole init with it: the `souk.yaml` this run wrote is
removed, so the corrected command is not refused as already-initialised.

```console
$ souk init --preset https://raw.githubusercontent.com/sourcesense/souk/main/presets/typo.yaml
Created souk.yaml
Found 0 skills and 0 rules already under .claude/skills and .claude/rules; souk does not adopt them.
Run `souk doctor` to see what to do with them.
souk: warning: nothing was applied, so the souk.yaml this init wrote was removed
souk: error: no preset at https://raw.githubusercontent.com/sourcesense/souk/main/presets/typo.yaml: 404 Not Found
exit=2

$ souk init --preset backend
souk: error: a new project declares no registry, so the preset "backend" has nowhere to be looked up; give its location:
         -> a file in a git repository: <git-url>//<path>@<ref>
         -> a raw file: https://...
exit=2
```

## souk status

One row per declared resource: name, type, origin, state.

- `ok` — present and matching the lock's digest.
- `missing` — declared, not on disk.
- `drifted` — present but the digest no longer matches the lock. For a bundle the digest covers the
  managed zone only — `.souk/bundles/includes/Taskfile.<name>.yaml` and
  `.souk/bundles/scripts/<name>/` — so an edited resource under `<resources_dir>/` never shows here.

The ORIGIN column is the directory for a path source, spelled as the lock spells it, and
`<ref>@<short sha>` for a git source the lock pins:

```console
$ souk status
╭─────────────────┬────────┬─────────────────┬───────╮
│ RESOURCE        │ TYPE   │ ORIGIN          │ STATE │
├─────────────────┼────────┼─────────────────┼───────┤
│ changelog       │ skill  │ ./team-registry │ ok    │
│ vendor-reviewer │ skill  │ HEAD@7d3244b    │ ok    │
│ commit-style    │ rule   │ ./team-registry │ ok    │
│ projects        │ bundle │ ./team-registry │ ok    │
╰─────────────────┴────────┴─────────────────┴───────╯
```

**An entry selected by a glob is listed once a sync has recorded it.** The names come from
`souk.lock`, so before the first sync there is nothing to list and `status` says so:

```console
$ souk status
souk: info: 1 entry declared with a glob or as a plugin; the selected resources are listed once `souk sync` has read the registry
No resources declared in souk.yaml.

$ souk sync
created skill changelog
created skill release-notes

$ souk status
╭───────────────┬───────┬─────────────────┬───────╮
│ RESOURCE      │ TYPE  │ ORIGIN          │ STATE │
├───────────────┼───────┼─────────────────┼───────┤
│ changelog     │ skill │ ./team-registry │ ok    │
│ release-notes │ skill │ ./team-registry │ ok    │
╰───────────────┴───────┴─────────────────┴───────╯
```

## souk sync [flags]

The reconciliation command, and the only writer of the managed destinations. It reads the previous
lock, resolves the descriptor, materialises what is missing or divergent, deletes what the lock
used to track and the descriptor no longer declares, seeds each bundle's resources, regenerates
the bundle aggregator, splices the marked blocks into the project's `Taskfile.yaml`, `.gitignore`
and `.git/info/exclude`, and writes the lock last.

It writes for the harness of the machine (`.souk/local.yaml`, `claude` without it; see
[`souk harness`](#souk-harness-lsuse)): each skill into the directory that harness reads, plugins
and rules for Claude Code only. Every resource the harness skips is one line:

```console
$ souk sync
updated skill changelog
skipped plugin polaris-quality for codex: codex does not load Claude Code plugins
skipped rule commit-style for codex: codex does not load rules
```

The `.gitignore` block lists the managed resources not committed, in every directory souk can write
for any harness, and `/.souk/local.yaml`; it depends on `souk.yaml` alone, and the lock records no
destination, so neither changes between machines. `sync` never touches the git index: a resource
git still tracks is `doctor`'s to report.

| Flag | Meaning |
|---|---|
| `--dry-run` | Print the plan, write nothing. |
| `--check` | Judge coherence only. See [CI](ci.md). |
| `--frozen` | Materialise exactly what the lock pins; never resolve a ref, never rewrite the lock. See [CI](ci.md). |
| `--restore` | Rebuild every managed resource from the lock, drift included — the managed zone of each bundle, the aggregator and the marked block with it. What to reach for after deleting `.claude/` or `.souk/`, or after losing a hand-edit fight. It seeds a missing resource and touches nothing else under `<resources_dir>/`. |
| `--prune` | Also delete orphans: skill, plugin and rule directories in the directories of the machine's harness that nothing declares. Never happens without this flag. |

`--check` cannot be combined with a mode that writes - `--frozen`, `--prune` or `--restore`:

```console
$ souk sync --check --frozen
souk: error: --check writes nothing: run the other modes separately
```

`--dry-run` writes nothing either, so it is the one mode `--check` does not contradict:
`sync --check --dry-run` is accepted and judges coherence exactly as `--check` alone does.

A sync whose only change is bookkeeping says so, and rewrites nothing else:

```console
$ souk sync
updated souk.lock
```

`--restore` on a managed tree that is already intact stops with nothing to do, exit 0:

```console
$ souk sync --restore
Nothing to restore.
```

and on a tree that is gone, rebuilds it from the lock alone:

```console
$ rm -rf .claude
$ souk sync --restore
created skill changelog
created rule commit-style
created skill release-notes
created skill vendor-reviewer
```

A sync that only touches path registries never uses the network. A git resource is fetched only
when neither the tree on disk nor the content cache already matches the digest the lock pins.

### Bundles

A bundle sync writes in three places, and says so in three lines: the bundle's own files, the
aggregator souk generates from the descriptor, and the marked block souk splices into the
project's `Taskfile.yaml`.

```console
$ souk sync
created aggregator .souk/bundles/Taskfile.yaml
created block Taskfile.yaml
created bundle projects
```

The managed zone — `.souk/bundles/includes/Taskfile.<name>.yaml` and
`.souk/bundles/scripts/<name>/` — is rewritten at every sync, discarding a local edit without
asking. The seed zone — `<resources_dir>/<name>/` — is written **per file, only when the file is
missing**, so nothing there is ever overwritten and nothing there is ever deleted.

That asymmetry is what removes the question a sync used to have to ask: souk never has to decide
whether it may overwrite a file the project owns, because it never owns a file the project edits.
There is no prompt, no policy and no flag, and a sync is the same on a terminal as in a pipe.

```console
$ echo '{"projects":["api"]}' > resources/projects/projects.json
$ souk sync
Everything is up to date.
```

Note the wording. Because no digest covers the seed zone, a sync reports on the managed zone
alone: a file it re-seeded — one the project deleted, or one added upstream — is written without a
row of its own. See [the seed zone, and what it costs](file-formats.md#the-seed-zone-and-what-it-costs).

Removing the last bundle from the descriptor takes the whole apparatus back out: the aggregator,
`.souk/bundles/`, and the block in the project's `Taskfile.yaml`. The file itself stays, even when
souk created it.

## souk update [&lt;name&gt;...]

Re-resolve refs, rewrite the lock, sync. The unit of re-resolution is a **source** — a `(url, ref)`
pair — not a resource, so naming one resource moves everything else pinned by the same pair.
`update` says which. With no names it re-resolves every git source. Path registries have no ref and
are never re-resolved.

```console
$ souk update
/Users/msourcenik/souk-demo/vendor-registry HEAD: 7d3244b -> 6738cac
This moves 1 resource:
  skill vendor-reviewer
updated skill vendor-reviewer
```

When a name was given *and* more than one resource moves, an interactive session asks first. It
defaults to no:

```console
$ souk update vendor-reviewer
/Users/msourcenik/souk-demo/vendor-registry HEAD is already at 6738cac
This moves 2 resources:
  skill vendor-reviewer
  skill vendor-release-notes
┃ Update them all?
┃
┃   Yes     No

←/→ toggle • enter submit • y Yes • n No
Nothing was updated.
```

`←`/`→` move between the two answers and enter submits the highlighted one, which is `No` until you
move off it; `y` and `n` answer and submit in one key. `esc` and `ctrl+c` refuse the question, which
is the same as answering `No`.

Declining writes nothing and is exit 0: the ref was resolved only to print the line above the
question, and the lock is not rewritten, no resource is re-materialised, and no sync runs. Nothing
partial is left behind, so the answer to a decline is to run it again with the wider set in mind,
or to accept that the whole `(url, ref)` pair moves together.

With nothing to move at all:

```console
$ souk rules update
Nothing to re-resolve: no git source is selected.
Everything is up to date.
```

## souk contribute [--yes] [--dry-run] [-m &lt;title&gt;] [--registry &lt;alias&gt;] [--path &lt;path&gt;] [&lt;name&gt;...]

Send the edits made to managed resources back to the registry they come from. A resource is
**diverged** when its materialised tree differs from the digest the lock records: the same test
`doctor` uses for its divergent-digest warning. Each diverged resource whose source is a registry
named in `registries:` becomes one **contribution**: a branch `souk/<skills|rules|bundles>/<name>`
with a single commit, pushed to the registry with plain `git push`. souk never opens the pull
request and never forks; it prints the URL where you can: GitHub's new pull request page for the branch when the remote is on
github.com, the remote URL otherwise, with the branch name beside it.

Names select among the diverged resources and are resolved like `update` resolves them: a name that
exists as both a skill and a rule is exit 2. Without names, every diverged resource is taken.

The contribution is the diff between the tree souk would materialise from the lock's `resolved` and
the tree in the project, applied to a shallow clone of the registry's `ref`, directly or by a
three-way merge. When `ref` has moved past `resolved`, the summary says so for the resource and
points to `souk update`; the commit holds only what the head does not have yet, so an edit merged
from an earlier contribution is left out, and an edit the head has in full is not pushed (exit 2). A
conflict is exit 4. It holds only your edits,
a skill installed with `as` goes to its original path and name, and the registry's own `description`
and `README.md` of a rule survive. Added and deleted files travel as such. Nothing is written to the
project, the lock or the descriptor, and uncommitted edits, a dirty tree and a detached head are
fine.

| Flag | Meaning |
|---|---|
| `--yes` | Push every contribution without opening the screen. The summary and the warning are still printed. |
| `-m <title>` | Replace the commit title, `<kind>/<name>: changes from <project>`. The body keeps the `resolved` and the touched files. On the screen it is every contribution's starting title. |
| `--dry-run` | Do everything up to applying the diff to the clone, print the summaries and the branches, push nothing. It never asks. |
| `--registry <alias>` | The git registry a named orphan is published to. Needed without a terminal when `registries:` declares more than one git registry. |
| `--path <path>` | Where a named orphan goes in the registry, instead of `skills/<name>`, `plugins/<name>` or `rules/<name>`. One orphan per run. |

A name that is no managed resource but an **orphan**, a directory under `.claude/skills/` or
`.claude/rules/` the descriptor does not declare, is published as a new resource. Its tree is copied
as it is into a shallow clone of a git registry of `registries:`, at `skills/<name>`,
`plugins/<name>` (a directory with `.claude-plugin/plugin.json`) or `rules/<name>`, or at `--path`,
and committed on `souk/<skills|plugins|rules>/<name>` with the title
`<kind>/<name>: new from <project>` and the files in the body. With one git registry it is used;
with more than one souk asks which, or takes `--registry`; without a terminal and without
`--registry` it is exit 2. A path the registry already has at its `ref` is exit 2 (`path-exists`),
and nothing is pushed. Orphans are only taken when named.

The descriptor, the lock and the project are not written: the orphan stays an orphan, and `doctor`
keeps reporting it, until the merged change is added with `souk skills|plugins|rules add`.
`--dry-run`, `--yes`, `-m`, the screen and `--json` work as for any contribution.

On a terminal, without `--yes`, `--json` or `--dry-run`, contribute builds every contribution behind
a spinner and opens the **contribute screen**: the contributions on the left, all picked, each with
its summary line, and on the right the commit message and the diff of the one under the cursor, with
the paths it has in the registry. Resources that cannot be contributed are rows too, greyed, with the
reason on the right.

| Key | Action |
|---|---|
| `↑`/`↓` | Move between contributions |
| `space` / `ctrl+a` | Pick or unpick one / all |
| `pgup`/`pgdn` | Scroll the diff |
| `tab` | Open the diff full screen, below 100 columns; `esc` goes back |
| `e` | Edit the commit message: a title and a free description, which goes between the title and the `resolved`/`files` block. `tab` moves between them, `ctrl+s` or `esc` saves, an empty title goes back to the starting one. An edited contribution is marked `*`. |
| `enter` | Push the picked contributions; each row shows the pull-request URL or the error |
| `q` / `esc` / `ctrl+c` | Leave without pushing anything: `Nothing was contributed.`, exit 0 |

Once the screen closes, the same lines a `--yes` run prints are on stdout:

```console
$ souk contribute
skill/alpha: 1 file changed, 1 insertion(+), 1 deletion(-)
Your local edits are overwritten by the next `souk sync` until the contribution is merged.
skill/alpha: https://github.com/acme/registry/pull/new/souk/skills/alpha (branch souk/skills/alpha)
```

The author and committer are your git identity; no tool attribution is added. The registry's
credentials are the ones `update` already uses and never reach the lock or the output.

A resource that cannot be contributed is listed, not failed: a git URL declared directly on the
entry, a path registry, an `unmanaged` resource, and a bundle's seeded files, which have no digest.
Naming one of them is exit 2 with the reason.

The edit is read from the copy written for the machine's harness. A committed resource can have
another copy, for `commit_harnesses`; an edit there alone is listed as not contributable until
`souk harness use <name>` switches to a harness that copy is written for. A bundle contributes its managed zone, mapped back to
the bundle's layout in the registry.

Resources are pushed independently. The run lists the ones not pushed and exits with the worst code:

| Exit | When |
|---|---|
| `0` | Done, or nothing is diverged. Declining the prompt is 0 too: nothing was pushed. |
| `2` | Invocation or configuration error: an ambiguous or ineligible name, the branch already exists on the registry, an edit to the `name:` line of a skill installed with `as`, no terminal and no `--yes`. |
| `3` | The registry could not be reached, or rejected the push (a dedicated `push-rejected` diagnostic). Resources pushed before it are reported. |
| `4` | The diff does not apply to the head of the `ref`. Run `souk update`, then redo the edit. A `ref` that moved while the diff still applies is not an error. |

After the push the resource is still diverged: the next `sync` overwrites the edit until the
contribution is merged and `souk update` brings it back ([ADR-0010](adr/0010-a-contribution-has-no-local-lifecycle.md)).
The decision to push over git only is [ADR-0008](adr/0008-contribute-is-git-only.md). Under `--json`
the command never asks, so without `--yes` or `--dry-run` it is exit 2; `data` is
`{"resources": [{type, name, outcome, branch, url, reason, code}], "dry_run"}`.

## souk skills … / souk rules …

Both take the same five subcommands.

| Subcommand | Purpose |
|---|---|
| `ls` | What this project declares, with origin and state. |
| `ls -a` (`--all`) | What the configured registries publish. |
| `info <name>` | One resource in detail: source, ref, registry path, description, state. |
| `add <name>...` | Add to the descriptor, then sync. Several names in one command land in the descriptor in the order given, under a single section. |
| `rm <name>...` | Remove from the descriptor, then sync — which deletes the files. |
| `update [<name>...]` | Same as `souk update`, restricted to this type. |

`ls -a` covers only the conventional registries. A configured source that follows no folder
convention cannot be listed — only walked, one repo at a time — so it is an informational line
pointing at `add`, once per command, and the other registries are listed as usual:

```console
souk: info: registry loose (../loose-repo) follows no folder convention, so it cannot be listed; run `souk skills add ../loose-repo` to discover what it holds
```

```console
$ souk skills info vendor-reviewer
name         vendor-reviewer
type         skill
source       /Users/msourcenik/souk-demo/vendor-registry
registry     vendor
ref          HEAD
path         skills/reviewer
description  Review a diff for correctness and style.
state        ok
```

`source` is spelled the way the lock spells it — canonicalised, so a `file://` URL comes back as a
bare path — and `registry` and `ref` appear only when the entry has them: a resource taken from a
path registry shows neither a ref nor, when it names the source inline, an alias.

`state` is read from `souk.lock`, the same place `status` and `ls` read it, so a resource that
entered through a glob entry (`include: [skills/*]`) is described exactly as a literally named one
is — `ok`, `modified`, whatever the lock and the tree say — and `--json` reports
`"installed": true` for it. Before the first sync the lock covers nothing, but the entry still
declares what it selects: the glob is resolved against the registry for this one answer, so it
gets the state a literal entry would (`missing`, until `sync` installs it) and the same
`deferred-entries` note `status` and `ls` print:

```console
$ souk skills info golang-review
souk: info: 1 entry declared with a glob or as a plugin; the selected resources are listed once `souk sync` has read the registry
name         golang-review
type         skill
source       ../reg
registry     default
path         skills/golang-review
description  Review go code
state        missing
```

A resource no entry selects — one the registries merely publish and the project has not added — is
still described, from the registry, but in place of a state it says so (and `--json` drops the
`state` key and reports `"installed": false`):

```console
$ souk skills info other-review
name         other-review
type         skill
source       ../reg
registry     default
path         skills/other-review
description  Review other code
state        not declared in souk.yaml
```

`add` flags:

| Flag | Meaning |
|---|---|
| `--source <alias\|url\|path>` | Where to take it from. A positional URL or path works too. Default: the `default` alias. |
| `--ref <branch\|tag\|sha>` | Git ref. Rejected on a path registry, which has no ref. |
| `--include <path>` | A registry-root-relative path or glob. Repeatable. Required for rules and bundles on a source that follows no folder convention. A bundle takes exactly one, and never a glob. |
| `--all` | Select everything the source exposes of this type. Mutually exclusive with `--include`. |
| `--as <name>` | Install under a different name. Only on a selection of exactly one path — it is how you resolve a name collision between two registries. |
| `--no-sync` | Edit `souk.yaml` and stop — but still refuse an entry whose selection is empty. |

`rm` also takes `--no-sync`.

Every entry is written in the long form: `source:` plus `include:`.

**Naming nothing** opens an interactive picker: a tree of every configured registry, its plugins
and their skills (`souk skills add`, `souk rules add`), or of one source's plugins and skills when
`--source` or a url names it. With no source either, the picker is the type's tab of
[the browser](#souk-the-browser): tab and shift+tab show the other tabs, which pick nothing. The plugin headings are read from each plugin's `plugin.json`, in
name order, and the skills no plugin loads come last under `altre`. Picking a plugin heading here
picks its skills one by one, installed flat without the plugin's hooks: the whole plugin is
`souk plugins add`.

```console
$ souk skills add
Skills
› [ ] ▾ default  0/30
    [ ] ▸ mattpocock-skills  0/27
    [ ] ▸ altre  0/3
  [-] ▾ pony  2/6
    [-] ▾ ponytail  2/6
      [x] ponytail
      [ ] ponytail-audit
      [x] ponytail-review
      ...
the description of the row under the cursor
space pick  ←/→ fold  / filter  ctrl+a all  enter confirm  esc cancel
```

| Key | Does |
|---|---|
| up / down | move |
| right | open a registry or a plugin |
| left | close it, or go up to the parent |
| space | pick the row: a plugin or a registry picks every skill under it, and a second space unpicks them |
| `/` | filter by name; matches open up, enter goes back to the tree on the first match |
| ctrl+a | pick everything the tree shows, folded plugins included |
| enter | confirm |
| esc, ctrl+c | cancel |

Registries start open and plugins folded. `[-]` marks a plugin or registry picked in part. A skill
listed under two plugins is one pick, ticked under both. A skill already declared shows as
`installed` and cannot be picked. Confirming with nothing picked cancels, and so do `esc` and
`ctrl+c`: nothing is written and the exit code is 0. Picking from several registries writes one
long-form entry per registry. Before the tree opens, the registries are read behind a spinner, and
one that cannot be read is a warning and is left out.

What the picker writes is always the literal paths you ticked, on a conventional registry as on any
other source. Only `--all` writes a glob, and only where a glob would match.

Under `--json`, or with stdin not a terminal, there is no picker: it is exit 2, and the candidates
come back so you can repeat the command with `--include` or `--all`.

```console
$ : | souk skills add --source loose
souk: error: ../loose-repo (alias loose) exposes 1 skills and nothing selects one:
  tools/reviewer
repeat with --include <path>... or --all

$ souk --json skills add --source loose
{"version":1,"command":"skills add","data":{"source":"../loose-repo (alias loose)","candidates":["tools/reviewer"]},"diagnostics":[{"level":"error","code":"missing-selection","message":"../loose-repo (alias loose) exposes 1 skills and nothing selects one:\n  tools/reviewer\nrepeat with --include <path>... or --all"}],"exit_code":2}
```

`--all` selects exactly what the picker would list, but the two kinds of source record that
selection differently. On a **conventional registry** it writes the glob, not the paths it found:

```console
$ souk skills add --source local --all
added skill local skills/* to souk.yaml
created skill golang-review
created skill reviewer

$ cat souk.yaml
version: 1
registries:
  default: github.com/sourcesense/claude-registry
  local: ../reg

skills:
  - source: local
    include:
      - skills/*
```

A glob entry is a subscription: "all the ones there are", not "these two". When upstream publishes
`skills/changelog`, the next `update` picks it up without touching `souk.yaml`:

```console
$ souk skills update
Nothing to re-resolve: no git source is selected.
created skill changelog
```

On a **repo with no `skills/` directory** a glob would be matched against a convention the repo
does not follow and would select nothing, so `--all` writes the literal paths it found — a fixed
selection, which the next `update` does not extend:

```console
$ souk skills add --source loose --all
added skill loose tools/reviewer to souk.yaml
created skill reviewer
```

**Names are compared case-insensitively**, because two destinations differing only by case collide
on a case-insensitive filesystem. Re-adding a declared name under another casing is a no-op, and
exit 0 rather than an error:

```console
$ souk skills add Changelog
skill Changelog is already declared in souk.yaml
```

What decides the no-op is what the entry **resolves to**, not how it is written, so spelling the
source out over an entry that already resolves to it is the same no-op — through the alias or
through the path the alias stands for:

```console
$ souk skills add changelog --source default
skill default skills/changelog is already declared in souk.yaml

$ souk skills add changelog --source ./team-registry
skill ./team-registry skills/changelog is already declared in souk.yaml
```

A **glob entry resolves too**, so a project subscribed to the whole registry already declares
every name in it, and adding one by hand is the same no-op rather than a second entry the next
`sync` would refuse as a duplicate:

```console
$ tail -4 souk.yaml
skills:
  - source: default
    include:
      - skills/*

$ souk skills add changelog
skill changelog is already declared in souk.yaml

$ souk skills add Changelog
skill Changelog is already declared in souk.yaml
```

A glob that does *not* select the name lets the add through, and the new entry sits beside the
subscription:

```console
$ tail -4 souk.yaml
skills:
  - source: default
    include:
      - skills/change*

$ souk skills add release-notes
added skill release-notes to souk.yaml
created skill changelog
created skill release-notes
```

The glob is expanded without the network — from `souk.lock` when the last sync covered the entry,
otherwise by reading a path registry off the disk. A git source neither of those answers for is
still let through, and the sync that follows is what refuses the pair.

Two registries publishing the same name collide, and the message names both sides:

```console
$ souk skills add release-notes --source vendor
souk: error: skill name "release-notes" is declared twice: team-registry (alias house) skills/release-notes and /Users/msourcenik/souk-demo/vendor-registry (alias vendor) skills/release-notes; rename one with `as`; repeat the add with `--as <name>`
```

Two entries hand-written into `souk.yaml` that select one and the same registry resource are
still two names for one destination, so still an error — but there is nothing to rename apart, and
the message says so:

```yaml
skills:
  - source: default
    include: [skills/changelog]
  - source: default
    include:
      - skills/changelog
```

```console
$ souk sync
souk: error: skill name "changelog" is declared twice by two entries that both select team-registry (alias default) skills/changelog; remove one of the two entries
```

## souk plugins …

A plugin is installed whole, under `.claude/skills/<name>/`, `<name>` being the `name` in its
`plugin.json` (see [File formats](file-formats.md#plugins) for what is installed), when the
machine's harness is `claude`; every other harness skips it, and `sync` says so. Three
subcommands; `souk update` moves plugins with everything else.

| Subcommand | Purpose |
|---|---|
| `ls` | The plugins this project declares, with origin and state. |
| `ls -a` (`--all`) | Every plugin the configured registries publish, with its `plugin.json` description. |
| `add <name>...` | Add to the descriptor, together with the plugins it depends on, then sync. A name is a `plugin.json` name on the registry `--source` names. |
| `rm <name>...` | Remove from the descriptor, then sync — which deletes the plugin, and its hooks stop running. Refused while another installed plugin depends on it. |

`add` takes `--source`, `--ref`, `--include`, `--all` and `--no-sync`, as for skills, and no
`--as`. Two registries publishing plugins with one name are told apart with `--source` and
`--include`, which names the plugin's directory (`.` for a plugin at the registry's root):

```console
$ souk plugins add polaris-quality --source default
added plugin default plugins/polaris-quality to souk.yaml
updated block .gitignore
created plugin polaris-quality

$ souk plugins add --source vendor --include tools/quality
```

A plugin whose `plugin.json` lists `dependencies` brings them along: each one, transitively, is
written as an entry of its own, on the same registry and ref as the plugin that needs it, short
form when that plugin's entry is. A dependency the registry does not publish refuses the whole
`add`. `rm` refuses a plugin another installed plugin depends on, unless both go in one command:

```console
$ souk plugins add session-toolbox
added plugin session-toolbox to souk.yaml
added plugin file-openers to souk.yaml

$ souk plugins rm file-openers
souk: error: plugin "file-openers" is required by plugin "session-toolbox", which stays installed
         -> souk plugins rm session-toolbox file-openers   (remove both)
```

Naming nothing opens a flat picker on the plugins tab of [the browser](#souk-the-browser): one row
per plugin, with its name and description, under each registry. Space picks a plugin, enter
confirms. Under `--json`, or with stdin not a terminal, it is
exit 2, and `add --source <registry>` returns the candidates as for the other types.

```console
$ souk plugins ls -a
╭─────────────────┬──────────┬───────────────────────────────────────╮
│ NAME            │ REGISTRY │ DESCRIPTION                           │
├─────────────────┼──────────┼───────────────────────────────────────┤
│ polaris-quality │ default  │ Runs the quality gate before a commit │
╰─────────────────┴──────────┴───────────────────────────────────────╯
```

`status`, `ls` and `doctor` report a plugin with type `plugin`, in text and in `--json`.

## souk bundles …

Four subcommands, in symmetry with `skills` and `rules`. There is no `info` and no `diff`.

| Subcommand | Purpose |
|---|---|
| `ls` | The bundles this project declares, with their source and description. |
| `ls -a` (`--all`) | What the configured registries publish. |
| `add <name>...` | Add to the descriptor, then sync. With no name, on a terminal, it opens [the browser](#souk-the-browser) on the bundles tab, where `space` picks and `enter` declares the picked bundles. |
| `rm <name>...` | Remove from the descriptor, then sync. |
| `update [<name>...]` | Same as `souk update`, restricted to bundles. |

```console
$ souk bundles ls -a
╭──────────┬──────────┬─────────────────────────────────────────────────╮
│ NAME     │ REGISTRY │ DESCRIPTION                                     │
├──────────┼──────────┼─────────────────────────────────────────────────┤
│ projects │ default  │ Bootstrap and check a multi-project repository. │
│ release  │ default  │ Cut a release from the current branch.          │
╰──────────┴──────────┴─────────────────────────────────────────────────╯

$ souk bundles ls
╭──────────┬───────────────────────────────┬─────────────────────────────────────────────────╮
│ NAME     │ SOURCE                        │ DESCRIPTION                                     │
├──────────┼───────────────────────────────┼─────────────────────────────────────────────────┤
│ projects │ team-registry (alias default) │ Bootstrap and check a multi-project repository. │
╰──────────┴───────────────────────────────┴─────────────────────────────────────────────────╯
```

A bundle is recognised in a registry by the `Taskfile.yaml` at its root: a directory under
`bundles/` without one is not listed and cannot be added. Its description is the `description:` in
the frontmatter of its `README.md`, the same rule rules follow; a bundle without one is listed
with an empty description rather than left out.

Unlike `skills ls`, a plain `bundles ls` reads the descriptor rather than the lock, so a bundle
appears the moment it is declared. It shows no STATE column — `souk status` is where a bundle's
state lives, and a bundle is one row there like any other resource.

- **`add <name>...`** takes `--source`, `--ref`, `--include`, `--as` and `--no-sync`. It refuses
  `--all`: a bundle is declared by name, never globbed, and for the same reason `--include` holds
  exactly one registry-root-relative path.

  ```console
  $ souk bundles add projects --source default
  added bundle projects to souk.yaml
  created aggregator .souk/bundles/Taskfile.yaml
  created block Taskfile.yaml
  created bundle projects

  $ souk bundles add --all
  souk: error: bundles add does not take --all: a bundle is declared by name

  $ souk bundles add projects --include bundles/projects --include bundles/release
  souk: error: a bundle is one tree, so include holds exactly one registry-root-relative path
  ```

  `--as` renames everything the installed name decides: `Taskfile.<as>.yaml`, `scripts/<as>/`,
  `<resources_dir>/<as>/`, the key of the aggregator's include and the three variables. `name`
  stays the bundle's identity in the registry.

  A failed add leaves the descriptor exactly as it found it, as every `add` does.

- **`rm <name>...`** removes the declaration and the files souk owns — the installed taskfile, the
  scripts, the include in the aggregator — and **leaves `<resources_dir>/<name>/` alone**, saying
  which files it left there. Those files were seeded to be edited; souk keeps no record of what
  the project did with them and deletes none of them.

  ```console
  $ souk bundles rm projects
  removed bundle projects from souk.yaml
  deleted aggregator .souk/bundles/Taskfile.yaml
  deleted block Taskfile.yaml
  deleted bundle projects
  souk: info: resources/projects/ was left in place: 1 file the project owns (projects.json)
  ```

  Removing the last bundle takes the block out of the project's `Taskfile.yaml` and deletes
  `.souk/bundles/`. Removing one of several rewrites the aggregator without it and leaves both
  alone.

### Task names, and `excludes`

Both includes souk writes are `flatten: true`, so a bundle's tasks reach the project root
unprefixed — `projects:check`, not `souk:projects:check`.

```console
$ task -l
task: Available tasks for this project:
* projects:check:       Check every declared project
* projects:list:        List the declared projects
```

The cost of flattening is that one task name defined twice is an error rather than an override,
and Task then refuses to run **anything**:

```console
$ task -l
task: Found multiple tasks (projects:list) included by "projects""
```

The answer is `excludes` on the bundle entry, which souk writes into that bundle's include in the
generated aggregator and nowhere else — never into the project's `Taskfile.yaml`:

```yaml
bundles:
  - name: release
    source: default
    excludes: [projects:list]
```

`souk doctor` catches the collision before `task` does, and its message names the two bundles and
the task rather than the include. A name in `excludes` that no task defines is accepted silently,
matching Task's own behaviour.

## souk presets …

- **`apply <ref>...`** expands a preset into `souk.yaml` and syncs. Takes `--dry-run` and
  `--no-sync`. Applying several is not commutative: each merges into what the previous ones left,
  and on any collision the entry already in the descriptor wins, with a warning.
- **`ls -a`** lists what the registries publish. A plain `ls` is refused: nothing is ever installed.
- **`info <ref>`** shows what a preset would bring.

A `<ref>` takes three forms:

- a name, looked up as `presets/<name>.yaml` in the configured registries;
- `<git-url>//<path>@<ref>`: the file at `<path>` in that repository at `<ref>`, HEAD when `@<ref>`
  is absent, read through the same authenticated clone souk uses for registries. The repository may
  have any shape;
- an `https://` URL of a raw `.yaml` file, such as a gist.

The rules for a preset's content are the same in all three. Each entry a git location writes
carries `# from preset <git-url>//<path>@<resolved sha>`, and each one an https URL writes
`# from preset <url>`. `info` on a location shows no `registry` row, and on an https URL no `sha`
row either:

```console
$ souk presets apply github.com/acme/handbook//presets/backend.yaml@v3
added registry house to souk.yaml
added skill house skills/release-notes to souk.yaml
created skill release-notes

$ souk presets info https://gist.githubusercontent.com/acme/0a1b/raw/backend.yaml
name         https://gist.githubusercontent.com/acme/0a1b/raw/backend.yaml
description  The baseline every backend service starts from.
requires     house -> ./team-registry
expands      skill house skills/release-notes
```

`presets rm`, `presets update` and `presets diff` do not exist and say why — a preset is a one-shot
macro with no trace in the lock. Re-apply it to pick up changes; remove what it wrote with
`skills rm` / `rules rm`.

```console
$ souk presets ls
souk: error: presets ls does not exist: no preset is ever installed: `souk presets ls -a` lists what the registries publish, and `souk skills ls` what this project declares

$ souk presets rm backend
souk: error: presets rm does not exist: a preset leaves nothing to remove: drop what it wrote with `souk skills rm` / `souk rules rm`
```

```console
$ souk presets info backend
name         backend
registry     default
sha          2dde19f
description  The baseline every backend service starts from.
requires     house -> ./team-registry
expands      skill house skills/release-notes
             bundle house projects

$ souk presets apply backend --dry-run
would add registry house to souk.yaml (--dry-run)
would add skill house skills/release-notes to souk.yaml (--dry-run)
would add bundle projects to souk.yaml (--dry-run)
--dry-run: souk.yaml was not touched.

$ souk presets apply backend
added registry house to souk.yaml
added skill house skills/release-notes to souk.yaml
added bundle projects to souk.yaml
created aggregator .souk/bundles/Taskfile.yaml
created block Taskfile.yaml
created bundle projects
created skill release-notes
```

**A preset must be self-contained**: every alias its entries name has to be declared in its own
`registries:`. One that is not is exit 2 as soon as it is read, and `presets ls -a` leaves it out
of the listing rather than advertise it.

```console
$ souk presets info loose
souk: error: presets/loose.yaml:4: skill skills/release-notes names the registry alias "house", which the preset does not declare in registries: a preset is self-contained

$ souk presets ls -a
souk: warning: preset loose in registry default is not listed: presets/loose.yaml:4: skill skills/release-notes names the registry alias "house", which the preset does not declare in registries: a preset is self-contained
╭─────────┬──────────┬─────────────────────────────────────────────────╮
│ NAME    │ REGISTRY │ DESCRIPTION                                     │
├─────────┼──────────┼─────────────────────────────────────────────────┤
│ backend │ default  │ The baseline every backend service starts from. │
╰─────────┴──────────┴─────────────────────────────────────────────────╯
```

A bundle entry names its registry with `source:`, in a preset as in `souk.yaml`; one without it
is refused with the source it should carry:

```console
$ souk presets info loosebundle
souk: error: presets/loosebundle.yaml:4: bundle entry "release" names no registry; write its source:
           - name: release
             source: <alias>
         -> souk doctor --fix          (rewrites every short-form entry)
```

`resources_dir`, `commit` and `commit_harnesses` are refused in a preset: where a project installs
and what it commits is the project's choice.

```console
$ souk presets info backend
souk: error: presets/backend.yaml:3: unknown key "resources_dir" in a preset; the allowed keys are version, description, registries, skills, plugins, rules, bundles
```

What a preset cannot know is whether the *project* already has a resource of that name. `--dry-run`
previews that collision before you commit to it, and a real apply rolls the descriptor back:

```console
$ souk presets apply backend --dry-run
would add registry house to souk.yaml (--dry-run)
would add skill house skills/release-notes to souk.yaml (--dry-run)
souk: warning: skill name "release-notes" is declared twice: /Users/msourcenik/souk-demo/vendor-registry (alias vendor) skills/release-notes and team-registry (alias house) skills/release-notes; rename one with `as`: `souk sync` would refuse the descriptor this apply produces
--dry-run: souk.yaml was not touched.
```

## souk registry &lt;ls|add|rm&gt;

`registry add <alias> <source> [--ref <branch|tag|sha>]` and `registry rm <alias>` edit the
`registries:` map; `registry ls` prints it. `default` is an ordinary alias: a descriptor may
declare it or not, and an entry names it like any other.

```console
$ souk registry ls
╭─────────┬────────────────────────────────────────────────────┬─────╮
│ ALIAS   │ SOURCE                                             │ REF │
├─────────┼────────────────────────────────────────────────────┼─────┤
│ default │ ./team-registry                                    │     │
│ vendor  │ file:///Users/msourcenik/souk-demo/vendor-registry │     │
╰─────────┴────────────────────────────────────────────────────┴─────╯
```

**`--ref` is the registry's channel.** An alias can declare the ref every entry that names it
tracks, which is how a project reads an edge registry and a stable one side by side: the channel
reaches everything that reads the registry - `skills ls -a`, `info`, `presets`, `sync` and the
lock - and not just the entries written after it. An entry that pins its own `ref` still wins;
an alias with no channel is read at the remote HEAD, as it always was.

```console
$ souk registry add edge github.com/acme/claude-registry --ref develop
added registry edge -> github.com/acme/claude-registry @ develop

$ souk registry ls
╭─────────┬─────────────────────────────────┬─────────╮
│ ALIAS   │ SOURCE                          │ REF     │
├─────────┼─────────────────────────────────┼─────────┤
│ default │ ./team-registry                 │         │
│ edge    │ github.com/acme/claude-registry │ develop │
╰─────────┴─────────────────────────────────┴─────────╯
```

The alias is written in the long form, and one without a channel keeps the one-line short form:

```yaml
registries:
  default: ./team-registry
  edge:
    source: github.com/acme/claude-registry
    ref: develop
```

Re-pointing an alias at another channel is the alias already being in use, exactly as another url
is - to every entry that names it, another channel is another registry. A path registry is
committed with the project and has no revision, so it has no channel either:

```console
$ souk registry add edge github.com/acme/claude-registry --ref main
souk: error: registry edge already points at github.com/acme/claude-registry @ develop; remove it first or edit souk.yaml

$ souk registry add local ./other --ref develop
souk: error: source "./other" is a path registry and has no ref
```

Removing an alias an entry still uses is refused, and so is rebinding one:

```console
$ souk registry rm vendor
souk: error: registry vendor is still the source of souk.yaml:11; remove those entries first

$ souk registry add vendor ./other
souk: error: registry vendor already points at file:///Users/msourcenik/souk-demo/vendor-registry; remove it first or edit souk.yaml
```

**A path registry must be relative to the project root.** The descriptor is committed and shared,
so an absolute path cannot mean the same thing on the next machine. `registry add` accepts one
without complaint — the refusal arrives the first time something resolves against the alias:

```console
$ souk registry add abs /tmp/vendor-registry
added registry abs -> /tmp/vendor-registry
$ souk skills ls -a
souk: error: souk.yaml:6: source "/tmp/vendor-registry" is an absolute path; a path source must be relative to the project root
```

The line the error cites is the line to go and fix. Here nothing declares the alias yet, so it is
the `registries:` key itself, on line 6. `skills add`, `rules add` and `bundles add` resolve the
source before they write, so they cite that same key and leave `souk.yaml` untouched, rather than
citing an entry the rollback is about to remove:

```console
$ souk skills add release-notes --source abs
souk: error: souk.yaml:6: source "/tmp/vendor-registry" is an absolute path; a path source must be relative to the project root
```

A source typed straight on the command line (`--source /tmp/vendor-registry`) is written nowhere,
so its refusal cites no line at all. Once an *entry* names the alias, the entry is the site of
the mistake and gets cited instead:

```console
$ souk status
souk: error: souk.yaml:10: source "/tmp/vendor-registry" is an absolute path; a path source must be relative to the project root
$ sed -n 10p souk.yaml
  - source: abs
```

Declared or not, the alias is not harmless: any command that walks every registry (`skills ls -a`,
`rules ls -a`, `presets ls -a`) trips over it, and once an entry names it every command that reads the
descriptor fails, `registry ls` and `status` included. A registry outside the project tree is what
`../` is for; something you cannot reach relatively is not a path registry, so publish it as a git
repo.

### A registry on GitHub (or any git host)

Anything that is not an explicitly rooted or relative path (`./`, `../`, `/`) is treated as a git
source. A URL `git clone` accepts is handed to `git` as written - `https://…`, `ssh://…` or the
scp-like `git@host:org/repo`, credentials and all. A bare `github.com/org/repo` is read as
`https://github.com/org/repo`, so the short spelling the descriptor and these examples use works
as typed; write the URL out when you want another protocol.

Three ways to use one, from the most reusable to the most local:

```sh
# 1. As the project's `default` alias.
souk registry add default https://github.com/anthropics/skills
souk skills add pdf --source default

# 2. Under another alias.
souk registry add anthropic https://github.com/anthropics/skills
souk skills add pdf --source anthropic

# 3. Inline, with no alias at all: the entry carries its own origin.
souk skills add pdf --source https://github.com/anthropics/skills
```

```console
$ souk registry add default https://github.com/anthropics/skills
added registry default -> https://github.com/anthropics/skills

$ souk skills add pdf --source default
added skill default skills/pdf to souk.yaml
created skill pdf

$ souk skills info pdf
name         pdf
type         skill
source       github.com/anthropics/skills
registry     default
ref          HEAD
path         skills/pdf
description  Use this skill whenever the user wants to do anything with PDF files. This includes reading or extracting text/tables from PDFs, combining or merging multiple PDFs into one, splitting PDFs apart, rotating pages, adding watermarks, creating new PDFs, filling PDF forms, encrypting/decrypting PDFs, extracting images, and OCR on scanned PDFs to make them searchable. If the user mentions a .pdf file or asks to produce one, use this skill.
state        ok
```

The `source` line is the canonical `host/path` the lock records, whichever of the three spellings
above the descriptor carries; `registry` is the alias the entry names, absent for an inline source.

`--ref <branch|tag|sha>` pins the entry; without it the source is read at `HEAD` and `souk update`
is what moves it. A private repo needs no configuration of its own: the clone runs as you, so
whatever `git` already uses for that host — an SSH key, a credential helper — is what authenticates
it. Do not embed a token in the URL; the descriptor is committed.

If the repo exposes `skills/`, `rules/`, `bundles/` or `presets/` at its root, it is a
conventional registry and short names work. If it does not, only skills can be discovered (by
walking it for `SKILL.md`), and everything else needs an explicit `--include <path>` — a
registry-root-relative path such as `tools/reviewer`, never a bare resource name.


## souk harness &lt;ls|use&gt;

A **harness** is a coding-agent application souk writes resources for: Claude Code, Codex,
Cursor, Copilot and the others of the table. Each machine has one, named in `.souk/local.yaml`, a
file that is never committed; without it the harness is `claude`. `harness use <name>` switches, and
`harness ls` prints what `sync` writes for each. The names are those of the harness table: `claude`,
`codex`, `cursor`, `copilot`, `opencode`, `gemini`, `devin`, `amp`. Shell completion offers them.

```console
$ souk harness use codex
Harness: codex. Run souk sync to apply.

$ cat .souk/local.yaml
harness: codex
```

`use claude` deletes `.souk/local.yaml`. `use` does not run `sync`: the resources on disk change on
the next `souk sync`. That sync deletes each copy in a directory the machine no longer writes when it
matches the digest in `souk.lock`; an edited copy stays where it is, and `sync` prints a `kept ...`
line for it. `souk.lock` and `.gitignore` do not change.

A name outside the table is refused, with the valid ones:

```console
$ souk harness use kiro
souk: error: unknown harness "kiro"; valid names are claude, codex, cursor, copilot, opencode, gemini, devin, amp
```

A custom harness is defined in `.souk/local.yaml` alone, so `use` refuses to replace it:

```console
$ souk harness use codex
souk: error: .souk/local.yaml defines the custom harness "mine", which switching to codex would delete: edit the file by hand
```

`harness ls` prints every harness with the directories souk writes for it. The machine's is marked
with `*` and followed by the resources it skips, with the reason:

```console
$ souk harness ls
  claude: .claude/skills, .claude/rules
* codex: .agents/skills
    skipped plugin polaris-quality: codex does not load Claude Code plugins
    skipped rule commit-style: codex does not load rules
  cursor: .agents/skills
  copilot: .agents/skills
  opencode: .agents/skills
  gemini: .agents/skills
  devin: .agents/skills
  amp: .agents/skills
```

With `--json` the payload is `{"harnesses": [{"name", "active", "dirs", "skipped": [{"type", "name",
"reason"}]}]}`.

## souk version

Prints `souk 1.0.0` — the same string the lockfile records as `generated_by`, so you can tell
whether the lock in front of you came from this binary. Also spelled `souk --version`, which is a
global flag: it wins wherever it appears, so `souk sync --frozen --version` prints the version and
exits 0 without syncing. Neither needs a project: they never look for `souk.yaml`. Under `--json` the envelope's `data` is
`{"version":"1.0.0"}`.

## souk completion &lt;zsh|bash|fish&gt;

Prints the completion script for one shell on stdout:

```sh
eval "$(souk completion bash)"      # ~/.bashrc
source <(souk completion zsh)       # ~/.zshrc, after compinit
souk completion fish | source       # ~/.config/fish/config.fish
```

For zsh the script can also be saved as `_souk` in a directory on `$fpath`.

The script completes the commands, the subcommands of every group, each command's flags and the
global flags. The arguments of `souk update`, of `skills|rules|plugins|bundles rm`, of
`skills|rules|bundles update` and of `skills|rules info` complete the names of that type that
`souk.yaml` declares (a glob entry contributes the names the lock records), and
`registry rm` completes the declared aliases. Names come from the project the shell is in, or the
one `-C` names; outside a project only commands and flags complete. A flag's value and `-C`'s
directory fall back to the shell's file completion. Neither the script nor the completion reads a
registry or the network. Under `--json` the envelope's `data` is `{"shell": ..., "script": ...}`.
Any other shell is exit 2.

## souk doctor [--fix] [--unmanage-orphans]

Everything that is wrong with the project and is not `sync`'s job. It checks the directories of
the machine's harness, and it is the only command that reads the home directories that harness
loads skills from (`~/.claude/skills`, `~/.agents/skills`, ...), and it only reads. Exit 1
when it found errors, 0 when it found only warnings.

A declared resource whose tree differs from its digest is a warning that names the ways out:
`souk sync --restore` to restore it, `souk contribute` to keep the edit by pushing it to the
registry, or dropping the entry and declaring the destination `unmanaged`. When the edited copy is
one committed for another harness, the warning names `souk harness use` in place of `contribute`.

It reports: orphans in the skill and rule directories of the machine's harness; resources declared `unmanaged` with nothing at
their destination; declared resources that are missing or drifted;
resources a path registry no longer carries; names that collide with a user-level resource in the
home directories of the machine's harness; names that differ only by case; a missing, uncommitted or stale lock; skills without
a `SKILL.md` or with incomplete frontmatter; a skill whose manifest `name` is not its directory
name; a resource whose `description` is empty, and a registry rule with no frontmatter
`description` at all, which is what `rules ls -a` prints; over-long manifests and descriptions;
symlinks, in a materialised tree or in what a path registry ships; a `${CLAUDE_PLUGIN_ROOT}/<path>`
that an installed plugin's `hooks/hooks.json` or `.mcp.json` names and its installed tree does not
carry; a plugin whose `plugin.json` `dependencies` names a plugin not installed beside it, which
Claude Code does not load (an error); a plugin installed together with one of its own skills
installed alone, which Claude Code loads twice; unreachable registries - every alias in `registries:`, not only the ones an entry names; a resource
git still tracks at a path kept out of git (not committed, or committed but outside the directories
covering `commit_harnesses`); a copy left in a directory the machine no longer writes, after a
harness change; a committed resource the souk block in `.gitignore`
still lists; a missing `-text` `.gitattributes` entry when git is set to
convert newlines; and `core.filemode=false` with executable managed files.

An orphan, with the two ways out:

```console
$ souk doctor
souk: warning: skill "leftover" is under .claude/skills but not declared in souk.yaml
         -> declare it as the project's own, and souk leaves it alone:
              unmanaged:
                - skills/leftover
         -> souk sync --prune          (delete it)
0 errors, 1 warning
```

`--fix` on a terminal asks, for each orphan, whether to declare it unmanaged; a yes adds it to
`unmanaged:`. `--unmanage-orphans` declares every orphan without asking and touches nothing else;
with `--fix` too, the other repairs run as well. Off a
terminal, or with `--json`, `--fix` reports the orphans and leaves them as they are.

```console
$ souk doctor --unmanage-orphans
declared skills/leftover unmanaged
0 errors, 0 warnings
```

A registry is probed because it is *configured*, not because something uses it. `registry add`
writes an alias and nothing else — there is no entry yet — so a typo'd URL or a directory that is
not there would otherwise stay invisible until an exit-2 sync months later:

```console
$ souk registry add acme ../acme-registry
added registry acme -> ../acme-registry

$ souk doctor
souk: warning: registry ../acme-registry (alias acme) is not a readable directory
0 errors, 1 warning
```

A path alias is a directory to stat and a git alias a ref to resolve, and an alias that entries do
use is still reported once, not twice.

Each resource the machine's harness skips is an info line, never a warning (`-q` hides it):

```console
$ souk doctor
souk: info: skipped plugin polaris-quality for codex: codex does not load Claude Code plugins
souk: info: skipped rule commit-style for codex: codex does not load rules
0 errors, 0 warnings
```

A skill the user installed in a home directory the machine's harness reads is a warning,
because the harness loads both:

```console
$ souk doctor
souk: info: skipped rule commit-style for codex: codex does not load rules
souk: warning: skill "changelog" is installed at user level too
           project: .agents/skills/changelog, .claude/skills/changelog
           user:    /tmp/home/.agents/skills/changelog
         -> rename the project one with `as`; souk does not touch the user's home
0 errors, 1 warning
```

### What doctor checks about bundles

A project that declares no bundle gets none of these.

1. **The declared bundle exists in its registry and has a `Taskfile.yaml` at its root** — an error,
   because a directory without one is not a bundle.
2. **No symlink anywhere in it**, as everywhere else.
3. **`.souk/bundles/` matches the lock** — a warning naming the diverging file, since `sync`
   rewrites the managed zone mechanically.
4. **The marked block is in the project's `Taskfile.yaml` and points at the aggregator** — a
   warning carrying the fix, for the same reason.
5. **No two installed bundles define the same task name.** Task refuses to run *everything* in
   that case and its own message names the include, so souk reads the `tasks:` keys of the
   installed taskfiles and names the two bundles and the task instead. A name an entry's
   `excludes` drops does not count towards a collision. This check is real work, which is why it
   is here and not in `sync`.

```console
$ souk doctor
souk: error: bundles "projects" and "release" both define the task "projects:list", and Task then refuses to run anything at all
         -> keep one of the two, in souk.yaml:
              - name: release
                excludes: [projects:list]
1 error, 0 warnings
souk: error: 1 error to fix
```

**Nothing under `<resources_dir>/` is inspected**, and no diagnostic ever names a file there. Those
files are the project's from the moment they land. `--fix` gains nothing destructive from bundles
either: it never deletes or rewrites a seeded resource.

`--fix` handles only what is mechanical, and only what the run actually raised: it runs
`git rm -r --cached` on a resource not committed that git still tracks (the files stay on disk),
rewrites the souk block in `.gitignore` when it lists a committed resource, and adds the `-text`
patterns to `.gitattributes` for every directory souk writes on this machine. A project whose
`.claude/skills/` went into git before meets the first one:

```console
$ souk doctor
souk: warning: skill "changelog" is not committed but git tracks .claude/skills/changelog, so the next commit still carries it
         -> git rm -r --cached .claude/skills/changelog
         -> souk doctor --fix          (runs it, the files stay on disk)
0 errors, 1 warning

$ souk doctor --fix
untracked .claude/skills/changelog
0 errors, 0 warnings
```

On a project doctor is already happy with, `--fix` is a no-op and touches no file:

```console
$ souk doctor --fix
0 errors, 0 warnings
```
