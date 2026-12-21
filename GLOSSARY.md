# souk

Package manager for a project's reusable resources. Descriptor and lockfile are committed; managed
resources stay out of git unless the project opts in, and the reconciliation command realigns them
with what the lock declares.

## Language

### Resources

**skill**:
A directory with a `SKILL.md` (frontmatter `name` + `description`) installed under the skill
directories covering the machine's harnesses (`.claude/skills/<name>/`, `.agents/skills/<name>/`, ...).
It is found wherever it sits in a registry, at any depth: the `SKILL.md` is the marker, not the path.
A skill inside a plugin can be taken alone, without the plugin's hooks or anything else it carries.
_Avoid_: package, agent

**plugin**:
A directory with a `.claude-plugin/plugin.json`, found wherever it sits in a registry, at any depth:
the `plugin.json` is the marker. It is installed under `.claude/skills/<name>/`, `<name>` being the
`plugin.json` name, as Claude Code reads it: the files Claude Code would not load stay in the
registry. Claude Code loads it natively with everything it carries: skills, hooks, mods, MCP
servers, agents, commands. Hooks and MCP servers reach a project only inside a plugin: neither is a
resource of its own.
_Avoid_: set, group, bundle, extension

**rule**:
A directory of markdown instructions under a registry's `rules/`, installed whole at
`.claude/rules/<name>/` and loaded natively by Claude Code, which reads that tree recursively, and
in the rules directory of a custom harness that names one. The
individual files have no name in the domain: they are content, like the files inside a skill. A
`README.md` at the directory's root carries the rule's description and is not installed, because
Claude Code would load it as an instruction that applies to everything.
_Avoid_: policy, instruction, prompt, rule file

**preset**:
A partial `souk.yaml`, expanded once and for all into the descriptor. It is found by name in a
registry, or reached directly at its own location, which may be any file anywhere: a gist, a repo of
any shape. `init` applies one even when none is named: the **default preset**, which souk itself
publishes.
_Avoid_: profile, bundle, project template

**registry**:
A git repo exposing skills, plugins, `rules/`, `presets/` and a directory by convention: a marker file or a
folder. The convention is the only way in: no index decides which resources exist or how they group.
_Avoid_: repository, catalogue, index

**directory**:
A list of registries offered for discovery. A project browses it and adds the registries it wants
one at a time; nothing in it reaches the descriptor until then. It differs from a preset, which is
expanded in one go.
_Avoid_: catalogue, suggested, marketplace, index

**path registry**:
A registry named by path rather than by git url (`source: ../acme-registry`), for one being
developed alongside the project or shared by a monorepo's packages. It is not a separate kind of
source, and it has no ref and no resolved revision. It is not where a project keeps its own
resources: that is `unmanaged`.
_Avoid_: local registry, adopt, local resource, override

### Harnesses

**harness**:
A coding-agent application that loads skills, rules and plugins from a project: Claude Code, Codex,
Cursor, Copilot. Each machine chooses its own harnesses; the project does not. A resource a harness
cannot load is skipped for that harness, and souk says so.
_Avoid_: target, agent, client, tool

### File status

**managed**:
Materialised by `souk` and left out of git unless the project or the entry opts in, and not owned: `sync` overwrites it without confirmation.
Deletable and rebuildable. Skills, plugins and rules.
_Avoid_: generated, cache, installed, vendored

**diverged**:
A managed resource whose materialised tree no longer matches the `digest` in the lock: someone
edited it in the project. `sync` overwrites it; `doctor` warns about it.
_Avoid_: altered, modified, dirty, tampered

**unmanaged**:
A resource the project writes and keeps for itself, named under `unmanaged:` in the descriptor as
`skills/<name>`, `plugins/<name>` or `rules/<name>`. souk never installs it, `--prune` never deletes it and `doctor`
never reports it: the declaration is the project saying that destination is its own. It has no
source, no lock entry and no digest.
_Avoid_: local, owned, adopted, ignored

**orphan**:
A resource present in a skill or rule directory of the machine's harnesses but absent from the
descriptor, `unmanaged:` included, that is, put or committed by hand and never declared. Legitimate
locally, reported by `doctor`, removed only on explicit request. A bare `.md` directly under a rules
directory is not one: souk never materialises that shape, so it is the project's own rule and souk
does not look at it.
_Avoid_: untracked, stale, drift

**leftover copy**:
A copy of a managed resource in a directory the machine no longer writes it into, left there by a
harness the machine dropped. `sync` deletes it when it matches the digest; an edited one is kept,
and `sync` and `doctor` report it.
_Avoid_: stale copy, orphan

### Resolution

**source**:
Where a resource comes from: a registry alias, a git URL or a local path. Every entry names one: the
binary knows no registry, and `default` is an alias like any other.
_Avoid_: remote, upstream, provider, short form

**ref**:
The git pointer required in the descriptor (branch, tag or sha). It is the only form of versioning.
_Avoid_: version, tag, range

**resolved**:
The commit sha a `ref` was resolved to, written in the lock. It is what makes `sync` deterministic.
_Avoid_: pin, revision, lock

**digest**:
A hash of a managed resource's materialised tree, used to detect that it was altered with respect to
what the source publishes at that `resolved`. It is what tells a hand-modified managed resource
apart from any other commit.
_Avoid_: checksum, hash, integrity

### Contributing

**contribution**:
The changes made to a diverged resource, sent back to the registry it came from as a branch for
review. It is not applied locally and its outcome is not tracked: the project sees it only when a
later `update` brings the merged change back.
_Avoid_: proposal, patch, upstream PR, push
