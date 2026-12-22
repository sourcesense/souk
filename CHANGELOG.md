# Changelog

Derived from git history between tags.

## Unreleased

## 3.0.0 - 2026-12-22

souk writes skills for harnesses other than Claude Code, chosen per machine, and managed resources stay out of git. Decision: ADR-0015.

### Breaking
- `commit:` defaults to `false`: managed skills, plugins and rules are no longer committed unless `souk.yaml` says `commit: true`, at the top or on an entry. `sync` lists them in the `.gitignore` block; a fresh clone or a new worktree runs `souk sync` once.
  - A project whose managed tree is already in git: `souk doctor` warns for each tracked resource and prints the `git rm -r --cached <path>` command; `doctor --fix` runs it. `sync` never touches the git index.
  - CI: `souk sync --check` on a fresh checkout reports the resources not committed as missing. Gate with `souk sync --frozen` followed by a clean `git status`, or commit the resources.
- `skills_dir` and `rules_dir` are removed from `souk.yaml` and `souk.schema.json`. A descriptor carrying them is refused with the equivalent `custom` harness to put in `.souk/local.yaml`.
- `souk.lock` no longer records `skills_dir` / `rules_dir`. A 2.x lock is read, and the keys are dropped at the next write; digests are unchanged.
- Go module path is `github.com/sourcesense/souk/v3`.

### Added
- Harnesses: `claude`, `codex`, `cursor`, `copilot`, `opencode`, `gemini`, `devin`, `amp`, and a `custom` mapping with its own `skills:` and optional `rules:` directories. Each machine names one, as `harness:` in `.souk/local.yaml`, never committed; absent means `claude`.
  - `sync` writes each skill into the directory that harness reads (`.claude/skills` or `.agents/skills`). Plugins and rules reach Claude Code only, plus rules for a `custom` harness with `rules:`; every skip is one `skipped ...` line.
  - A `custom` harness's paths go into a marked block of `.git/info/exclude`.
- `souk harness use <name>` switches the machine's harness in `.souk/local.yaml`, without syncing; it refuses to replace a `custom` mapping. `souk harness ls` lists every harness and its directories, marks the machine's and shows what it skips. Completion offers the names.
- After a harness change, `sync` deletes each copy in a directory the machine no longer writes when it matches the lock's digest; an edited copy is kept, with a `kept ...` line, and stays out of git. `doctor` warns about both.
- `commit_harnesses:` in `souk.yaml`: the harnesses committed resources are written for, on every machine, `[claude]` when absent.

### Changed
- The `.gitignore` block lists each resource not committed in every directory any harness can read, plus `/.souk/local.yaml`. It depends on `souk.yaml` alone and is the same on every machine.
- `doctor` checks divergence, orphans and shadowed resources in the directories of the machine's harness, home directories included, and names only the copies missing; each skipped resource is an info line. It warns, with the `git rm -r --cached <path>` command, about a committed resource tracked outside the directories covering `commit_harnesses`. The `.gitattributes` `-text` patterns cover every directory souk writes on the machine.
- `contribute` sends the copy written for the machine's harness. An edit only in a copy committed for another harness is listed as not contributable, and `doctor` names `souk harness use` for it.
- `unmanaged:` protects a name in every skill or rule directory of every harness.
- Discovery in a registry skips `.agents/`, `.cursor/`, `.github/skills/`, `.opencode/`, `.gemini/` and `.devin/`, as it skips `.claude/`.

### Fixed
- `presets apply` compares sources in canonical form: a preset naming `https://github.com/org/repo` no longer collides with a project's alias on `github.com/org/repo`, and an entry already declared under another spelling is not written twice.

### Migrating from 2.x
1. Run `souk sync`: it rewrites the `.gitignore` block and the lock.
2. Run `souk doctor`; when it warns that git tracks managed resources, run `souk doctor --fix` (or the `git rm -r --cached` it prints) and commit. To keep committing them instead, add `commit: true` to `souk.yaml`.
3. Replace `skills_dir` / `rules_dir` with a `custom` harness in `.souk/local.yaml`, as the error shows.
4. In CI, run `souk sync --frozen` before anything that reads the resources.

## 2.1.0 - 2026-12-04

### Added
- `souk` with no command, on a terminal inside a project, opens a browser with six tabs: skills, plugins, rules, bundles, presets, registries. Each tab lists what `souk.yaml` declares and what the registries offer.
  - `i` queues an install (or a preset apply), `d` a removal; on quit the queued commands are printed as `souk ...` and run, stopping at the first failure. `esc` discards them.
  - The registries tab lists the entries of each registry's `directory.yaml` and adds one as `registry add`, with the alias editable when it is taken.
- `directory.yaml` at a registry's root: a list of `alias`, `source`, `description` entries, read only by the browser's registries tab. Format in `docs/file-formats.md`.
- `souk completion zsh|bash|fish`: commands, flags, and the names declared in `souk.yaml` for `rm`, `update`, `info` and `registry rm`.
- `doctor --fix` on a terminal asks, for each orphan, whether to declare it unmanaged. `doctor --unmanage-orphans` declares every orphan unmanaged without asking and touches nothing else; with `--fix` both apply.
- `contribute <orphan>` publishes an orphan as a new resource in a git registry of `souk.yaml`, at `skills/<name>`, `plugins/<name>` or `rules/<name>`, or at `--path`. `--registry <alias>` picks the registry when there is more than one (asked on a terminal). It refuses a path that already exists in the registry; `souk.yaml` is not changed.

### Changed
- `skills add`, `rules add`, `plugins add` and `bundles add` with no names open the browser on that type's tab to pick from.

## 2.0.0 - 2026-11-27

souk is open source, published at `github.com/sourcesense/souk` under Apache-2.0.

### Breaking
- The binary carries no registry. `default` is an ordinary alias, declared in `souk.yaml` like any other; a bare word that is not a declared alias is refused.
- Short-form entries (`- changelog`, a plugin's bare name, a bundle without `source:`) are refused by every command except `doctor`, with the long form in the message. `doctor` reports each one and, when `default` is declared, `doctor --fix` rewrites it onto it: `source: default` plus `include: [<path>]`, or `source: default` added to a bundle. `bundles add` needs `--source`.
- `souk init` applies the default preset: `presets/default.yaml` of souk's repository at the binary's tag (`main` for an untagged build). `--preset` (repeatable, the first one a location) and `SOUK_DEFAULT_PRESET` (a location) replace it; `--no-preset` writes `registries: {}`. `souk.lock` is written only when a preset installs something.
- `init --source` and `SOUK_DEFAULT_REGISTRY` are gone.
- `skills add <name>` needs `--source`; the skill is found at any depth, case-insensitively.
- Go module path is `github.com/sourcesense/souk/v2`. The schema URL is `https://raw.githubusercontent.com/sourcesense/souk/main/souk.schema.json`.
- Install from the public Homebrew tap `sourcesense/homebrew-tap` (`brew install sourcesense/tap/souk`) or from GitHub Releases.

### Added
- Presets by location: `presets apply` and `init --preset` read a preset from `<git-url>//<path>@<ref>` or from an `https://` URL of a raw `.yaml` file. Written entries carry `# from preset <git-url>//<path>@<resolved sha>` or `# from preset <url>`.
- `commit:` in `souk.yaml`: `commit: false` at the top keeps managed resources out of git, `commit:` on a skill, plugin or rule entry overrides it. `sync` keeps the paths not committed in a `# souk:begin` / `# souk:end` block of `.gitignore`, and removes only the block when it empties.
- `doctor` checks each resource's git state against its `commit:`: a tracked resource with `commit: false` and a committed resource listed in the souk block of `.gitignore` are warnings, both repaired by `--fix`.
- A preset may declare the `default` alias.
- Releases are built by GoReleaser on GitHub Actions: archives for darwin, linux and windows, and the tap formula. `task snapshot` builds them locally.
- `LICENSE` (Apache-2.0) and `CONTRIBUTING.md`; issues live in GitHub Issues.

### Changed
- Discovery skips a registry's own `.claude/`, including paths a `plugin.json` `skills` key names there.
- A gitignored `.claude/skills/` is no longer a `doctor` diagnostic.
- Internal URLs are gone from the README and docs.

### Migrating from 1.x
1. Move to the public tap: `brew untap sourcesense/tap`, then `brew install sourcesense/tap/souk`.
2. Company users: your company registry publishes `presets/sourcesense.yaml`. Set `SOUK_DEFAULT_PRESET` to its git location, `<company-registry-git-url>//presets/sourcesense.yaml`, so every `souk init` applies it.
3. In each existing project, run `souk doctor --fix` to rewrite short-form entries in the long form, then commit `souk.yaml`.

## 1.4.1 - 2026-11-05

### Fixed
- A bundle without `scripts/` or `resources/` no longer breaks every task of the project: the aggregator resolved `SCRIPTS_DIR` and `RESOURCES_DIR` with `realpath`, which fails on a missing path. A missing directory now resolves to the same absolute path, under the resolved project root.

## 1.4.0 - 2026-11-02

### Added
- Plugins as a resource (ADR-0012): a directory with `.claude-plugin/plugin.json`, at any depth in a registry, installs under `.claude/skills/<name>/` named after its `plugin.json`, committed and managed like a skill. Claude Code loads it with its skills, hooks, mods and MCP servers.
  - `souk plugins ls [-a] | add | rm`; `add` with nothing named opens a flat picker of every registry's plugins.
  - Only what Claude Code reads is installed: `.claude-plugin/`, the component directories, `scripts/`, the skills the plugin loads, `.mcp.json`, `.lsp.json`, `settings.json`, `package.json` and its lockfile, and every `./` path `plugin.json` names.
  - `souk.yaml` `plugins:` (no `as`), `unmanaged: plugins/<name>`, presets with `plugins:`, schema updated.
  - `doctor` warns about a `${CLAUDE_PLUGIN_ROOT}` path missing from an installed plugin and about a plugin installed together with one of its own skills; a hand-copied plugin is an orphan.
  - `status`, `update`, `sync --check` and `contribute` cover plugins; a plugin and a skill with one name are exit 2.
  - Plugin `dependencies`: `plugins add` writes each dependency as its own entry on the same registry, `plugins rm` refuses a plugin another installed plugin depends on, `doctor` errors on a dependency that is not installed.
- A resource not found in a registry read at the lock's pin suggests `souk update`.

### Changed
- `marketplace.json` is no longer read: skills are grouped under the plugin that loads them, read from each `plugin.json`, in name order, with `altre` last. A plugin's `skills` key adds to its `skills/` directory.
- Skills inside a plugin are discoverable and installable alone.

## 1.3.0 - 2026-10-21

### Added
- Interactive tree picker for `add` (bubbletea): `souk skills add` / `souk rules add` with no arguments browse every configured registry as registry > plugin > skill.
  - Arrows move and fold, space picks a skill or a whole plugin/registry (`[-]` for partial), `/` filters by name, `ctrl+a` picks everything shown, enter confirms, esc cancels.
  - Already declared skills show as `installed` and cannot be picked; the description of the row under the cursor shows below the tree.
  - Registries load behind a spinner; an unreadable one is a warning and is left out.
  - Writes one long-form entry per registry picked from.
  - `add --source X` with no selection uses the same tree for that source.
- ADR-0011: plugins resolve like Claude Code, without `strict` and remote sources.

### Changed
- Plugin grouping follows each marketplace entry's `source` to the plugin's `.claude-plugin/plugin.json`: its `skills` (path or array), the default `skills/` directory, and a single-skill source. Registries like `mattpocock/skills` and `ponytail` now list their plugins.
- A skill several plugins own is listed under the first plugin the marketplace declares.
- `add` usage reads `[<name|url>...]`; `docs/commands.md`, `SPEC.md` and `CONTEXT.md` describe the picker and the plugin resolution.

## 1.2.0 - 2026-09-30

### Added
- `souk contribute`: send a diverged resource back to its registry as a branch, with a pull-request URL (GitHub URL supported).
  - Covers skills (as-installed skills go to their upstream path and name), rules (`souk/rules/<name>`) and a bundle's managed scripts (seeded files are left alone).
  - `names` filter the run; skipped and non-diverged resources are reported.
  - `-m` replaces the commit title.
  - `--dry-run` and `--json` list branches, URLs and outcomes.
  - Commits use the project's own git identity.
  - Refuses an existing branch; reports rejected pushes and partial results; handles a moved registry ref (clean and conflicting).
- `doctor` warns on a divergent digest and names `souk contribute`.
- `verify` skill for driving `souk contribute` against a throwaway registry.
- dark-factory spec-to-prod workflow, contribute spec, acceptance scenarios and tickets.

### Changed
- README documents contribute output, pull-request URL, skipped resources and the doctor warning.

## 1.1.2 - 2026-09-29

### Fixed
- Top-level skill paths without "/" are allowed on non-conventional registries.

## 1.1.1 - 2026-09-29

### Added
- `unmanaged:` resources, replacing local-registry as the project-owned mechanism.

### Changed
- Tests cleaned up; README edits.

## 1.1.0 - 2026-09-17

### Added
- Bundles:
  - Declare a bundle; it shows in `status`.
  - `sync` installs a bundle's two zones (managed and seeded).
  - `sync` generates the bundle aggregator and splices a marked block into the project's Taskfile.
  - `souk bundles ls`, `add` and `rm`.
  - Drift detection over the managed zone, with `--check` and `--restore`.
  - `doctor` checks bundles.
- A registry alias can declare the channel it is read on.

### Changed
- Scaffolds retired in favour of bundles; docs describe bundles.

### Fixed
- `--frozen` materialises a bundle's managed zone from the lock alone.

### Internal
- Tests for generated wiring against a real `task` binary, `as`, unknown entries and the closed variable contract.
- Review refactors: stdlib sorted keys and map merging, shared `ls` parsing across resource types.

## 1.0.1 - 2026-09-15

### Added
- `--help` answered at every level; listings ordered by plugin.
- Logo.

### Changed
- Default registry changed.
- Rules install whole; listings and the descriptor render readably.
- `search` dropped.
- Interactive prompts drawn with charmbracelet/huh; `esc` aborts a prompt.
- Bare `host/org/repo` git source read as an https URL.
- One buffered reader shared across prompts.
- README restructured into linked docs; release URLs point at internal infrastructure.
- `task check` gates `go.mod` tidiness.

### Fixed
- README corrected where it disagreed with the binary.
- Jenkins: Go build cache permissions (GOPATH relocated); `gofmt` restricted to Go source dirs.

## 1.0.0 - 2026-09-11

- First release. Acceptance checklist closed; tickets that built it archived.
