[<- README](../README.md)

# File formats

## souk.yaml

The descriptor. Hand-written, or written for you by `add` / `registry add` / `presets apply`, which
preserve your comments and formatting. Committed. Unknown keys are rejected:

```console
$ souk status
souk: error: souk.yaml:3: unknown key "nonsense"; allowed keys are version, resources_dir, registries, skills, plugins, rules, bundles, unmanaged, commit, commit_harnesses
```

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/sourcesense/souk/main/souk.schema.json
version: 1                      # the only version this build understands

# Where a bundle seeds the files the project is then free to edit, relative to
# the project root; optional, this is the default. It is not a managed
# destination: skills, plugins and rules go where the machine's harnesses read
# them (.souk/local.yaml).
resources_dir: resources

# Managed resources stay out of git unless this says otherwise: sync lists their
# paths in a marked block in .gitignore. `commit: true` commits every one;
# `commit:` on a skill, plugin or rule entry overrides it. Optional, default false.
commit: false

# The harnesses a committed resource is written for, on every machine. Names
# from the harness table; optional, default [claude].
commit_harnesses: [claude, codex]

registries:
  # Every alias is an ordinary name; `default` is one like any other.
  default: github.com/acme/claude-registry
  # A path registry is relative to the project root; an absolute path is an
  # error.
  house: ../acme-registry
  vendor: git@github.com:acme/vendor-registry.git

  # Long form: the source plus the registry's channel - the ref every entry
  # naming this alias tracks unless it pins its own. A branch, a tag or a sha,
  # the same values an entry's `ref` takes, and it reaches everything that
  # reads the registry: `skills ls -a`, `info`, `presets`, `sync`. Without it
  # the alias is read at the remote HEAD, as it always was. A path registry is
  # committed with the project and has no revision, so a ref on one is an error.
  edge:
    source: github.com/acme/claude-registry
    ref: develop

skills:
  # Every entry names its registry with `source:`. `include` holds
  # registry-root-relative paths or globs - on a conventional registry never a
  # bare name; on a repo with no convention a top-level skill is just
  # `archify`. `exclude` is applied to what `include` selected, not to the tree.
  - source: default
    include: [skills/changelog]
    commit: true                # committed, for the harnesses in commit_harnesses

  - source: house
    include: [skills/*]
    exclude: [skills/experimental-*]

  # `as` renames the destination, and is how two registries publishing the same
  # name stop colliding. It needs a selection of exactly one path.
  - source: vendor
    ref: v2.3.0                 # branch, tag or sha; default is the remote HEAD
    include: [skills/reviewer]
    as: vendor-reviewer

plugins:
  # The plugin's directory in the registry, `.` for a plugin at the registry's
  # root. A plugin installs under .claude/skills by the `name` in its
  # plugin.json, so it takes no `as`.
  - source: default
    include: [plugins/quality]
  - source: vendor
    include: [.]

rules:
  - source: default
    include: [rules/commit-style] # -> .claude/rules/commit-style/
  - source: house
    include: [rules/security]    # a rule path names the directory, never a file

bundles:
  # A bundle entry is always a mapping of at least `name` and `source`, and
  # takes the bundle at bundles/<name>. A bundle is named, never globbed, so
  # `include`, when it is needed at all, holds exactly one
  # registry-root-relative path.
  - name: projects
    source: default

  - name: release
    source: vendor              # a path registry is committed with the project
    ref: v1.4.0                 #   and has no revision, so it takes no ref
    as: cut                     # installs as Taskfile.cut.yaml, scripts/cut/,
                                #   resources/cut/, and names the include
    excludes: [release:version] # task names the project keeps for itself

unmanaged:
  # Resources the project writes and keeps for itself. No source, no lock
  # entry, no digest: the line says only that the directory is the project's.
  # `skills/<name>`, `plugins/<name>` or `rules/<name>`, one per line and
  # never a glob.
  - skills/my-hack
  - plugins/house-hooks
  - rules/house-style
```

```console
$ souk status
souk: error: souk.yaml:15: a bundle entry must be a mapping
```

A bundle entry accepts exactly `name`, `source`, `ref`, `include`, `as` and `excludes`. `name` is
the bundle's identity in the registry, and `as` is the name it is installed under: the include key
in the aggregator, `Taskfile.<name>.yaml`, `scripts/<name>/`, `<resources_dir>/<name>/` and all
three variables follow `as`. The same bundle declared twice under two `as` names installs twice and
collides over nothing. Two keys the retired design used to carry are refused by name, because what
they configured no longer exists:

```console
$ souk status
souk: error: souk.yaml:16: "vars" is not a bundle key: bundles are not templated: nothing is rendered, and what has to vary is a Task variable

$ souk status
souk: error: souk.yaml:16: "on_conflict" is not a bundle key: the two zones decide what is overwritten - the taskfile and the scripts are rewritten, the resources are seeded - and that is not negotiable per project
```

and so is the old section name:

```console
$ souk status
souk: error: souk.yaml:14: "scaffolds" is no longer a souk key: scaffolds are gone: declare `bundles:` instead
```

`souk.schema.json` in this repo is the JSON Schema the header comment points at - every release
is served from that URL on the `main` branch, which carries no version, so the comment stays valid for the life of
the descriptor. An editor with yaml-language-server validates the file as you type.

**What is committed** is decided by the descriptor alone, so `.gitignore` is the same on every
machine whatever its harnesses. `sync` keeps a block between `# souk:begin` and `# souk:end` in
`.gitignore` that lists:

- for every resource not committed, its path in every directory souk can write for any harness:
  `/.claude/skills/<name>/`, `/.agents/skills/<name>/`, `/.claude/rules/<name>/`;
- for every committed resource, its path in those directories outside the ones covering
  `commit_harnesses`;
- `/.souk/local.yaml`.

A committed resource is written into the directories covering `commit_harnesses` on every machine,
whether or not the machine's own harnesses include them, so an environment that never runs souk
finds it in the clone. Bundles are always committed: `.souk/bundles/` and the `Taskfile.yaml` block
take no `commit:`.

```yaml
commit_harnesses: [claude, codex]
skills:
  - source: default
    include: [skills/changelog]
    commit: true                # written to .claude/skills/ and .agents/skills/, both committed
```

`commit_harnesses` takes names from the harness table only; a `custom` harness is refused:

```console
$ souk status
souk: error: souk.yaml:2: commit_harnesses must list harnesses of the table: claude, codex, cursor, copilot, opencode, gemini, devin, amp
```

**Changing `resources_dir` is not a move at all.** No lock entry records a seeded file, so souk has
nothing to move: the next `sync` seeds the missing files at the new destination and leaves every
file at the old one exactly where it is. They are the project's, they may have been edited, and
souk does not delete what it does not own. Move or delete the old tree yourself.

**`unmanaged:` is the third status**, next to managed and orphan. A managed resource is installed
from a registry and overwritten at every sync; an orphan is under a managed destination and in no
list, which `doctor` reports because it is usually drift nobody meant. Between the two sits the
skill this project wrote, that no registry publishes and that nobody else needs: naming it under
`unmanaged:` says so once, and from then on souk leaves it alone - `sync` never writes it, `sync
--prune` never deletes it, `doctor` never mentions it, and `status` shows it with state
`unmanaged`.

It takes `skills/<name>`, `plugins/<name>` and `rules/<name>`, and nothing else. A
bundle cannot be unmanaged: its installed zone under `.souk/bundles/` is generated, and the files
it seeds are already the project's. A glob is refused, because the list is exactly what `sync
--prune` spares and a pattern would make survival depend on a match rather than on a line somebody
wrote.

Declaring one resource both ways is a configuration error: sync overwrites the destination and the
unmanaged list says it is the project's, and no reading of the descriptor honours both.

```console
$ souk status
souk: error: souk.yaml: skill "alpha" is declared unmanaged and installed from github.com/acme/claude-registry; a resource is one or the other, so remove one of the two
```

`skills/<name>` protects `<name>` in every skill directory of every harness on the machine, and
`rules/<name>` and `plugins/<name>` likewise.

When the day comes that other projects want it, the move is the ordinary one: push the directory to
a registry, declare it under `skills:`, drop the `unmanaged:` line. Until then nothing is copied and
nothing is committed twice.

## .souk/local.yaml

The machine's **harnesses**: the coding-agent applications souk writes resources for. Optional and never
committed (`/.souk/local.yaml` is always a line of the `.gitignore` block); absent or empty means
`harnesses: [claude]`. `souk harnesses add|rm` edit it; its only key is `harnesses`.

```yaml
harnesses:
  - claude
  - codex
  - name: mine                  # a custom harness names its own directories
    skills: tools/skills
    rules: tools/rules          # optional; without it, rules are skipped for this harness
```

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

`sync` writes into the project directories; `doctor` reads the home ones to report a resource
installed at user level too.

- A skill is written into the fewest directories that cover every harness of the machine, ties
  going to `.agents/skills`, then `.claude/skills`: `[claude]` writes `.claude/skills`, `[codex]`
  and `[opencode]` write `.agents/skills`, `[claude, opencode]` writes `.claude/skills`,
  `[claude, codex]` writes both.
- A plugin is written only for `claude`, at `.claude/skills/<name>/`.
- A rule is written only for `claude`, at `.claude/rules/<name>/`, and for a custom harness with
  `rules:`.

Every resource a harness skips is one line of `sync`, and an info line of `doctor`. A resource
skipped by every harness of the machine is still resolved and locked, never written:

```console
$ souk sync
updated skill changelog
skipped plugin polaris-quality for codex: codex does not load Claude Code plugins
skipped rule commit-style for codex: codex does not load rules
```

A custom harness's paths depend on the machine, so they go into a marked block of
`.git/info/exclude`, which is local to the clone, never into `.gitignore`:

```console
$ souk sync
updated block .git/info/exclude
updated skill changelog
updated rule commit-style
skipped plugin polaris-quality for mine: mine does not load Claude Code plugins

$ tail -4 .git/info/exclude
# souk:begin - generated by souk, do not edit
/tools/rules/commit-style/
/tools/skills/changelog/
# souk:end
```

A name outside the table is refused by every command, with the valid ones:

```console
$ souk status
souk: error: .souk/local.yaml:1: unknown harness "kiro"; valid names are claude, codex, cursor, copilot, opencode, gemini, devin, amp, or a custom mapping with name, skills and rules
```

## A registry

Any git repo, or a directory reachable by a relative path, that exposes some of four directories at
its root, and plugins wherever it keeps them. There is no index: the layout and the marker files are
the contract.

```
registry/
  plugins/
    polaris-quality/      # a plugin is a DIRECTORY with .claude-plugin/plugin.json,
      .claude-plugin/     #   at any depth
        plugin.json       #   name, description
      hooks/hooks.json
      scripts/gate.sh
      skills/gate/SKILL.md
  skills/
    changelog/            # a skill is a DIRECTORY with a SKILL.md at its top
      SKILL.md            #   frontmatter: name, description
      reference.md        #   plus whatever resources it needs
    backend/              # a category: no SKILL.md, so not a skill itself
      migrations/SKILL.md #   the skill is found at whatever depth it sits
  rules/
    commit-style/         # a rule is a DIRECTORY, installed whole
      README.md           #   its description, and the one file not installed
      subjects.md
  bundles/
    projects/             # a bundle is a directory with a Taskfile.yaml at its
                          #   top: see below
  presets/
    backend.yaml          # a preset is a single .yaml file
```

A rule's description lives in the `README.md` at its root: `ls -a` reads it, and that
one file is left behind on materialisation - Claude Code loads every `.md` without a `paths:` key
unconditionally, so installing it would turn the description into a project-wide instruction. Every
other file of a rule is copied byte for byte. A skill's `name:` is rewritten on materialisation only when `as`
renames it; everything else goes across byte for byte. A registry skill whose frontmatter `name`
already disagrees with its own directory is *not* quietly corrected — Claude Code would load it
under the name it declares, so `sync` copies it as it is and `doctor` reports it:

```console
$ souk doctor
souk: error: skill "changelog": SKILL.md declares name "WRONGNAME", which is not the directory name: Claude Code loads it under the name it declares
1 error, 0 warnings
souk: error: 1 error to fix
```

`rules/`, `bundles/` and `presets/` are read at depth 1. `skills/` is not: the marker of a skill
is its own `SKILL.md`, so a registry is free to file skills under category directories and souk
walks for them instead of listing. The `backend/` above is not a skill; `migrations` is, and it
installs at `.claude/skills/migrations/` like any other.

A repo that exposes none of these four directories can still be a source, but it can only be
*discovered* for skills, by the same walk. Rules and bundles on such a repo need an explicit
`--include`: a directory of markdown is not a recognisable rule, and guessing at what enters
Claude's context is not something souk does.

The walk skips `.git/`, the other dot directories and the registry's own harness directories -
`.claude/`, `.agents/`, `.cursor/`, `.github/skills/`, `.opencode/`, `.gemini/`, `.devin/`: what a
registry installs or keeps for itself is never registry content, even when a `plugin.json` names a
path inside it.

### directory.yaml

A registry may publish a directory at its root: `directory.yaml`, a list of other registries it
proposes for discovery. It is read only by the registries tab of [the browser](commands.md#souk-the-browser),
which lists the entries of every configured registry's directory and adds one at a time, as
`souk registry add <alias> <source>` does.

```yaml
- alias: tools                                 # the alias it proposes; editable when the project already declares it
  source: https://github.com/acme/tools.git    # written to souk.yaml as it is
  description: the team's shared tools         # optional, shown beside the entry
```

| Key | Required | Meaning |
|---|---|---|
| `alias` | yes | the proposed alias, a valid registry alias |
| `source` | yes | the registry's git url or path, written to `registries:` verbatim |
| `description` | no | one line shown in the tab |

An entry has no `ref`: the registry is declared on its default branch. Any other key, an entry
without an alias or a source, or a file that is not a list makes the whole file malformed: the tab
reports it in place of its entries, and the browser still opens.

## Plugins

A **plugin** is a directory carrying `.claude-plugin/plugin.json`, wherever it sits in a registry,
the registry's root included. It is a resource: `souk plugins add` installs it under
`.claude/skills/<name>/`, `<name>` being the `name` in its `plugin.json`, when `claude` is among the
machine's harnesses; every other harness skips it. Claude Code loads a
directory there that carries a `plugin.json` as a plugin at session start, with everything it
carries: skills, hooks, mods, MCP servers, agents, commands. Nothing is written to
`.claude/settings.json` or `.mcp.json`.

```yaml
plugins:
  - source: vendor
    include: [tools/quality]    # by its directory in the registry
```

What is installed is the plugin as Claude Code reads it, with the relative paths of the source:

- `.claude-plugin/` whole;
- `commands/`, `agents/`, `hooks/`, `output-styles/`, `workflows/`, `themes/`, `monitors/`, `bin/`
  and `scripts/`, each whole when present;
- the skills the plugin loads under `skills/`, one by one;
- `.mcp.json`, `.lsp.json`, `settings.json`, `package.json` and its lockfile;
- every path, file or directory, that any key of `plugin.json` names with a leading `./`, at any
  nesting, as long as it stays inside the plugin.

Everything else - a README, docs, the skills the plugin does not load, `rules/`, `presets/`, other
plugins nested inside it - stays in the registry, so a plugin at a registry's root installs the
plugin and not the repo. Files keep their executable bit. The digest covers the installed tree, so
an edited plugin is diverged exactly as a skill is: `sync` restores it, `doctor` warns about it and
`souk contribute` sends the edit back.

A plugin and a skill share the skills directory, so a plugin and a skill with one name are exit 2
in `add` and in `sync`, never an overwrite:

```console
$ souk sync
souk: error: skill ./team-registry skills/polaris-quality and plugin ./team-registry plugins/polaris-quality would both be installed at .claude/skills/polaris-quality; a plugin and a skill share that directory, so drop one of the two
```

`as` is refused on a plugin entry: the directory is the prefix Claude Code gives the plugin's skills,
and it has to be the `plugin.json` name.

**Dependencies.** A `plugin.json` `dependencies` key is an array of plugin names; Claude Code does
not load a plugin whose dependency is missing. `souk plugins add` writes each dependency as an
entry of its own on the same registry, `plugins rm` refuses one another installed plugin still
needs, and `doctor` reports a dependency not installed beside its plugin. `sync` and a preset
install what the descriptor declares and nothing more: a preset that carries a plugin carries its
dependencies too. Only plain names are read.

**The skills a plugin loads** are the ones directly under its `skills/` directory, plus the ones its
`plugin.json` `skills` key names - a path or an array of paths, each one skill or the skills
directly under it. The key adds to the default directory. These skills are skills like any other:
one can be taken alone with `souk skills add`, flat and without the plugin's hooks, and the skills
listing groups a registry's skills under the plugin that loads them, the rest under `altre`:

```console
$ souk skills ls -a
╭────────────┬─────────────────┬──────────┬───────────────────────────────────────────╮
│ NAME       │ PLUGIN          │ REGISTRY │ DESCRIPTION                               │
├────────────┼─────────────────┼──────────┼───────────────────────────────────────────┤
│ changelog  │ release-tools   │ default  │ Writes the changelog entry for a release. │
│ gate       │ polaris-quality │ default  │ Runs the quality gate.                    │
│ scratch    │ altre           │ default  │ A skill no plugin loads.                  │
╰────────────┴─────────────────┴──────────┴───────────────────────────────────────────╯

$ souk skills add release-tools
added plugin release-tools (2 skills) to souk.yaml
```

`souk skills add <plugin>` declares the plugin's skills one entry each, not the plugin: none of its
hooks come along. `altre` is a heading, not a name: it collects the skills no plugin loads, and
`souk skills add altre` does not exist. The `PLUGIN` column appears only where a plugin loads a
skill; elsewhere every skill is listed flat.

Every `-a` listing is ordered `(registry, plugin, name)`. A registry comes first because a plugin
belongs to the registry that publishes it, and interleaving two registries' plugins would group
what is not one group. Within a registry the plugins come in name order and `altre` is last. A skill
two plugins load is listed under the first. Plugin names and skill names share one namespace under
`souk skills add`, so a name that is both is exit 2 asking you to qualify.

`.claude-plugin/marketplace.json` is not read: the `plugin.json` is the marker, and the file Claude
Code looks for.

**No symlinks.** Nothing souk copies may carry one, whatever it points at — not a skill, not a
rule, not a bundle. The refusal happens when the source is read, so a link inside the registry
stops the run instead of reaching `.claude/`, `.souk/` or the resources directory:

```console
$ ln -s ../../../../etc/hosts team-registry/skills/changelog/notes.md
$ souk sync
souk: error: skill "changelog" carries the symlink notes.md -> ../../../../etc/hosts, which a materialised resource may not hold
```

A skill directory that is a link, a rule directory that is one, and a bundle directory that is one
are refused the same way. Because `add` syncs, the descriptor edit is rolled back with it:

```console
$ mkdir team-registry/shared && echo body > team-registry/shared/x.md
$ ln -s ../shared team-registry/rules/aliased
$ souk rules add aliased
added rule aliased to souk.yaml
souk: info: the sync failed: souk.yaml was restored to what it was before the command
souk: error: rule "aliased" carries the symlink aliased -> ../shared, which a materialised resource may not hold
```

Because the refusal is certain, the listings do not advertise the name at all: `rules ls -a`,
`skills ls -a`, `bundles ls -a` and the `add` picker leave a symlinked resource out and
say why, exactly as `presets ls -a` leaves out a preset `apply` would refuse. Every type is a directory, and a
symlinked one is dropped the same way whichever it is. Typing the name anyway still
gets the exit-2 refusal above.

```console
$ souk rules ls -a
souk: warning: rule aliased in registry default is not listed: it is a symlink to ../shared, which a materialised resource may not hold
╭──────────────┬──────────┬───────────────────────────────────────╮
│ NAME         │ REGISTRY │ DESCRIPTION                           │
├──────────────┼──────────┼───────────────────────────────────────┤
│ commit-style │ default  │ How this team writes commit messages. │
╰──────────────┴──────────┴───────────────────────────────────────╯

$ ln -s ../../elsewhere/linkedskill team-registry/skills/linkedskill
$ souk skills ls -a
souk: warning: skill linkedskill in registry default is not listed: it is a symlink to ../../elsewhere/linkedskill, which a materialised resource may not hold
╭───────────────┬──────────┬──────────────────────────────────────────────────────────╮
│ NAME          │ REGISTRY │ DESCRIPTION                                              │
├───────────────┼──────────┼──────────────────────────────────────────────────────────┤
│ changelog     │ default  │ Write a release changelog from the merged pull requests. │
│ release-notes │ default  │ Turn a tag range into release notes.                     │
╰───────────────┴──────────┴──────────────────────────────────────────────────────────╯

$ ln -s ../../elsewhere/checklist team-registry/bundles/checklist
$ souk bundles ls -a
souk: warning: bundle checklist in registry default is not listed: it is a symlink to ../../elsewhere/checklist, which a materialised resource may not hold
╭──────────┬──────────┬─────────────────────────────────────────────────╮
│ NAME     │ REGISTRY │ DESCRIPTION                                     │
├──────────┼──────────┼─────────────────────────────────────────────────┤
│ projects │ default  │ Bootstrap and check a multi-project repository. │
╰──────────┴──────────┴─────────────────────────────────────────────────╯
```

Typing a symlinked bundle's name gets the refusal the listing was hiding, and the descriptor edit
is rolled back with the sync:

```console
$ souk bundles add checklist --source default
added bundle checklist to souk.yaml
souk: info: the sync failed: souk.yaml was restored to what it was before the command
souk: error: bundle "checklist" carries the symlink checklist -> ../../elsewhere/checklist, which a materialised resource may not hold
```

The picker `add` shows when nothing selects a resource is the same list, so it does not offer the
name either:

```console
$ souk rules add --source default
souk: warning: rule aliased in registry team-registry (alias default) is not listed: it is a symlink to ../shared, which a materialised resource may not hold
souk: error: team-registry (alias default) exposes 1 rules and nothing selects one:
  rules/commit-style
repeat with --include <path>... or --all
```

`--all` is not a listing, though: it declares `rules/*`, the link is inside the glob, and the sync
refuses as above.

**A link whose target is missing is a link all the same.** It is judged by the directory it sits
in — `skills/`, `rules/` and `bundles/` all hold directories — so a broken link is
warned out of the listings and refused by name, instead of quietly not existing:

```console
$ ln -s ../../elsewhere/gone team-registry/skills/gonelink
$ souk skills ls -a
souk: warning: skill gonelink in registry default is not listed: it is a symlink to ../../elsewhere/gone, which a materialised resource may not hold
╭───────────────┬──────────┬──────────────────────────────────────────────────────────╮
│ NAME          │ REGISTRY │ DESCRIPTION                                              │
├───────────────┼──────────┼──────────────────────────────────────────────────────────┤
│ changelog     │ default  │ Write a release changelog from the merged pull requests. │
│ release-notes │ default  │ Turn a tag range into release notes.                     │
╰───────────────┴──────────┴──────────────────────────────────────────────────────────╯

$ souk skills add gonelink
added skill gonelink to souk.yaml
souk: info: the sync failed: souk.yaml was restored to what it was before the command
souk: error: skill "gonelink" carries the symlink gonelink -> ../../elsewhere/gone, which a materialised resource may not hold
```

That is the message to act on: the registry does publish the name, it publishes it as a link. A
glob that selects it is exit 2 too, rather than narrowing to the resources that happen to resolve.

`doctor` reports the same thing for a resource the descriptor declares, so a registry that grows a
link — dangling or not — is caught without a sync.

**Path registry.** A registry can be reached by path (`source: ../acme-registry`) rather than by
git url. It is for a registry being developed next to the project, or one shared by the packages of
a monorepo: a source, not a destination, so `sync` never touches it. It has no `ref` and no
`resolved`, so it is not a place to keep a resource *versioned* - that is what a git registry is
for, and a resource only this project will ever use is declared `unmanaged` instead of being copied
anywhere.

## A bundle

One Taskfile, plus the scripts it calls and the resources it seeds. Nothing is rendered: files are
copied byte for byte, and what has to vary is a Task variable resolved at run time.

```
bundles/projects/
  Taskfile.yaml           # required: the file that makes this directory a bundle
  README.md               # its description, and the one file not installed
  scripts/
    check.sh              # execute bit preserved
  resources/
    projects.json         # seeded into the project, then the project's
```

Two zones, told apart by **position**, with one fixed regime each:

| In the bundle | In the project | Regime |
|---|---|---|
| `Taskfile.yaml` | `.souk/bundles/includes/Taskfile.<name>.yaml` | Managed: rewritten at every sync |
| `scripts/` | `.souk/bundles/scripts/<name>/` | Managed: rewritten at every sync |
| `resources/` | `<resources_dir>/<name>/` | Seed: written only when the file is missing |
| `README.md` | — | Not installed: it is the description |

There is no third regime, no per-entry override and no descriptor key that changes any of this:
where a file sits is the whole decision. Anything else at the bundle's root — a `LICENSE`, a
`docs/` directory — is installed nowhere. A bundle with no `scripts/`, no `resources/` or neither
installs cleanly and says nothing; one with no `Taskfile.yaml` at its root is not a bundle, is not
listed by `bundles ls -a`, and is refused by name.

`.souk/` carries the rule `.claude/` already carries — **do not edit what is under it, the next
sync rewrites it** — and everything outside it belongs to the project. Both zones are namespaced by
`<name>`, so two bundles installed together never write the same path in either of them.

A bundle's description is the `description:` in the frontmatter of its `README.md`, the rule rules
already follow. A bundle without one is listed with an empty description rather than refused.

### The seed zone, and what it costs

A resource is written **when it is missing**, which is what makes it the project's: `sync --check`
can never call an edited resource drift, because no digest covers the zone at all. Three
consequences follow, and they are consequences of the design rather than bugs:

- a file **added upstream** arrives at the next sync, beside the ones already there;
- a file the project **deleted on purpose comes back** at the next sync — souk cannot tell a
  deliberate deletion from a file that was never seeded;
- a file **renamed upstream** arrives **beside** the old one, and the old one stays forever.

Tracking seeded files in the lock would answer all three, and would put souk in the position of
reporting on files the project owns. It does not.

`souk bundles rm` follows the same rule: it takes back the taskfile and the scripts, and says which
files it deliberately left alone.

```console
$ souk bundles rm projects
removed bundle projects from souk.yaml
deleted aggregator .souk/bundles/Taskfile.yaml
deleted block Taskfile.yaml
deleted bundle projects
souk: info: resources/projects/ was left in place: 1 file the project owns (projects.json)
```

## What souk generates for bundles

Two files, on top of the copies.

**`.souk/bundles/Taskfile.yaml`** — the aggregator. Wholly owned by souk and regenerated whole from
the descriptor at every sync, so a hand edit never survives one. It has exactly one `includes:`
entry per declared bundle, in descriptor order, and none for a bundle that is no longer declared:

```yaml
version: '3'

# Generated by souk. Do not edit: rewritten at every sync.
includes:
  projects:
    taskfile: ./includes/Taskfile.projects.yaml
    dir: "./"
    flatten: true
    vars:
      SCRIPTS_DIR:
        sh: realpath "{{.ROOT_DIR}}/.souk/bundles/scripts/projects"
      RESOURCES_DIR:
        sh: realpath "{{.ROOT_DIR}}/resources/projects"
      PROJECT_ROOT:
        sh: realpath "{{.ROOT_DIR}}"
```

`RESOURCES_DIR` follows the project's `resources_dir`: with `resources_dir: vendor/souk` the line
above reads `realpath "{{.ROOT_DIR}}/vendor/souk/projects"`. An entry's `excludes` is written here,
under that bundle's include and nowhere else:

```yaml
  release:
    taskfile: ./includes/Taskfile.release.yaml
    dir: "./"
    flatten: true
    excludes:
      - "projects:list"
```

**The project's `Taskfile.yaml`** — the one file souk *modifies* rather than owns. It gets a marked
block, and nothing else:

```yaml
version: '3'

includes:
  # souk:begin - generated by souk, do not edit
  souk:
    taskfile: ./.souk/bundles/Taskfile.yaml
    flatten: true
  # souk:end
```

- If the block is there, souk rewrites it in place; if not, it is appended under `includes:`; if
  there is no `includes:` mapping, souk creates one.
- If there is no `Taskfile.yaml` at all, souk creates it with `version: '3'` and the block.
- Everything outside the markers survives byte for byte — comments, key order, quoting, blank
  lines, the trailing newline — because the splice is guided by the parse tree rather than by a
  regex.
- Deleting the block by hand gets it back at the next sync, with no prompt: souk cannot tell
  "deleted on purpose" from "never written".
- When the last bundle leaves the descriptor, the block goes and `.souk/bundles/` is removed. A
  `Taskfile.yaml` souk itself created is left behind, now the project's.

The block is three lines and never changes shape, whatever happens to the bundles: adding, removing
or renaming one changes `.souk/`, never the project's `Taskfile.yaml`.

## The variable contract

Every bundle taskfile is written against three variables, all absolute, all passed by the generated
include, and there are no others:

| Variable | Value |
|---|---|
| `SCRIPTS_DIR` | `<project>/.souk/bundles/scripts/<name>` |
| `RESOURCES_DIR` | `<project>/<resources_dir>/<name>` |
| `PROJECT_ROOT` | The absolute root of the repository that holds the bundle |

They are `sh: realpath …` expressions rather than literals, so they resolve at run time and are the
same three paths wherever `task` is invoked from. A bundle never assumes where it was installed and
never reaches its own files by a relative path:

```yaml
version: '3'

tasks:
  projects:check:
    desc: Check every declared project
    cmds:
      - "{{.SCRIPTS_DIR}}/check.sh {{.RESOURCES_DIR}}/projects.json"
```

`PROJECT_ROOT` is not redundant with Task's own `ROOT_DIR`: `ROOT_DIR` is the directory of the
*root* taskfile, which a bundle included from somewhere else cannot count on.

Because both includes are `flatten: true`, the bundle's task names reach the project root
unprefixed — `projects:check`, not `souk:projects:check` — so a bundle author writes the long name
out inside the bundle's own taskfile. The cost of flattening is that **two definitions of one task
name is an error, not an override**: Task then refuses to run anything at all. `excludes` is the
answer, and `souk doctor` catches the collision before `task` does.

## A preset

A partial `souk.yaml`, published as `presets/<name>.yaml`, expanded into the descriptor once.
Nothing survives the expansion but a provenance comment per entry, which is why no preset ever
reaches the lockfile.

```yaml
version: 1
description: The baseline every backend service starts from.   # shown by ls -a / info

# Every alias the entries below name has to be declared here: a preset is
# self-contained, and one naming an alias it does not declare is exit 2 as soon
# as it is read, by `presets info` as by `presets apply`. Every entry names its
# registry, bundles included. A source that is a git URL or a path declares
# nothing: it carries its own origin.
registries:
  house: github.com/acme/claude-registry

skills:
  - source: house
    include: [skills/release-notes]

rules:
  - source: house
    include: [rules/commit-style]
    as: house-commit-style

bundles:
  - name: release
    source: house
```

`resources_dir`, `commit` and `commit_harnesses` are deliberately not among the allowed keys: where
a project installs and what it commits is the project's choice. A registry's `ref` is refused for the same reason:

```console
$ souk presets info backend
souk: error: presets/backend.yaml:5: registry "house" declares a ref; the channel a registry is read on is the applying project's choice, so a preset declares the source alone
```

A preset that requires an alias the project already reads on a channel applies without complaint:
only the source has to agree, and a preset that declares none is not asking for `HEAD`, it is
saying nothing about the channel.

```console
$ souk presets info backend
souk: error: presets/backend.yaml:3: unknown key "resources_dir" in a preset; the allowed keys are version, description, registries, skills, plugins, rules, bundles
```

After `presets apply backend`, the descriptor carries the provenance:

```yaml
registries:
  default: ./team-registry
  # from preset backend@2dde19f
  house: ./team-registry

skills:
  - source: default
    include: [skills/changelog]
  # from preset backend@2dde19f
  - source: house
    include:
      - skills/release-notes

bundles:
  # from preset backend@2dde19f
  - name: release
    source: house
```

## souk.lock

Generated by `sync`. **Commit it. Never edit it by hand** — it is rewritten wholesale from the
descriptor on every sync, so an edit is either overwritten or turns into a spurious diff.

It pins:

- `sources` — every `(url, ref)` pair with the commit sha the ref resolved to. This is what makes a
  sync deterministic; a path registry appears as a `dir` with no revision, since it is committed
  with the project.
- one entry per skill, plugin, rule and bundle — the destination name, the source, the resolved revision,
  the path inside the registry, and the `digest` of the materialised tree. The digest is what tells
  a hand-edited resource from an intact one.

A bundle's digest covers **only its managed zone** — `includes/Taskfile.<name>.yaml` and
`scripts/<name>/`. Nothing under `<resources_dir>/` is recorded in the lock in any form, which is
why an edited resource can never be reported as drift. `resources_dir` itself is not pinned either:
it is not a managed destination, so there is no tree to move when it changes.

The lock records no destination, so it is the same on every machine, whatever its harnesses.

Credentials never reach the lock: URLs are canonicalised to `host/path` first, which is why a
`file://` source appears as a bare path.

```console
$ cat souk.lock
version: 1
generated_by: souk dev
sources:
    - dir: ./team-registry
    - url: /private/tmp/souk-demo/vendor-registry
      ref: HEAD
      resolved: b2552ae3ab7ccb0517eafaa27cba6443b1163a9e
skills:
    - name: changelog
      source: ./team-registry
      path: skills/changelog
      digest: sha256:e05a779656d3a7d17334cd238694e9612f1a8300af28c2103908aa6fd748d5ba
    - name: vendor-reviewer
      source: /private/tmp/souk-demo/vendor-registry
      resolved: b2552ae3ab7ccb0517eafaa27cba6443b1163a9e
      path: skills/reviewer
      digest: sha256:17c96b467e5c52ab1421dc1d7e79e65d960879f55b8d6db5075361de20b88a8e
rules:
    - name: commit-style
      source: ./team-registry
      path: rules/commit-style
      digest: sha256:1cabcb1360ef7c583f094cb1023abe08161b217a38fccd5da85f662a66b60084
bundles:
    - name: projects
      source: ./team-registry
      path: bundles/projects
      digest: sha256:b8818ec192f8ca04e682259f83ac0b95847acfad2f3c93edf7c0753d378792d5
```
