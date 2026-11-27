# Plugins install as skills-directory plugins

Status: accepted. Supersedes [ADR-0011](0011-plugins-resolve-like-claude-code.md).

A plugin is a resource: a directory with a `.claude-plugin/plugin.json`, found at any depth in a
registry, materialised under `.claude/skills/<name>/` and committed like a skill, with a lock entry
and a digest. Claude Code loads a directory there that carries a `plugin.json` as a plugin at
session start, with no install step and no marketplace, so the plugin works in a fresh clone or a
new worktree without running anything, which is [ADR-0004](0004-managed-resources-are-committed.md)'s
thesis. Verified on Claude Code 2.1.312 for a plugin's skills, its hooks (with `${CLAUDE_PLUGIN_ROOT}`
resolving to the in-repo path) and its mods, once the workspace trust dialog is accepted.

Hooks and MCP servers reach a project only inside a plugin. souk writes no hook and no MCP server
into `.claude/settings.json` or `.mcp.json`: those are the project's files, JSON has no comment to
mark a managed block, and Claude Code merges plugin hooks with the project's own, so a plugin's
hooks never need to be there.

## Consequences

- souk no longer reads `.claude-plugin/marketplace.json`. The `plugin.json` is the only marker, and
  it is the file Claude Code looks for.
- What is materialised is the plugin as Claude Code reads it: `.claude-plugin/`, the default
  component directories whole (`skills/` limited to the skills the plugin loads, `commands/`,
  `agents/`, `hooks/`, `output-styles/`, `workflows/`, `themes/`, `monitors/`, `bin/`, plus
  `scripts/` by documented convention), the default files (`.mcp.json`, `.lsp.json`,
  `settings.json`, `package.json` and its lockfile), and every `./` path any `plugin.json` key
  names. A plugin whose registry root is the plugin, such as `mattpocock/skills`, does not drag
  the whole repo in.
- A script a hook calls from outside that set is not installed. `doctor` reports a
  `${CLAUDE_PLUGIN_ROOT}/<path>` named in `hooks.json` or `.mcp.json` that is missing from the
  materialised tree, and the limit is recorded in [docs/limits.md](../limits.md).
- `<name>` is the `plugin.json` name, the prefix Claude Code gives the plugin's skills. `as` is not
  accepted on a plugin, and a plugin and a skill with the same name are an error in `add` and
  `sync`.
- A skill inside a plugin can still be taken alone: it installs flat, without the plugin's hooks.
  Having both the plugin and one of its skills installed is a `doctor` warning, because Claude
  Code loads that skill twice.
- The descriptor gets a `plugins:` section with the keys of `skills:` minus `as`; `unmanaged:`
  accepts `plugins/<name>`; a preset may declare plugins; `contribute` works on a diverged plugin
  unchanged, because the materialised tree keeps the source's relative paths.
- The skills picker groups a registry's skills under the plugin that loads them, read from each
  `plugin.json`, and the rest under `altre`. `souk plugins add` has its own flat picker, so the
  command says whether the hooks come along.
- Rules stay a separate type: Claude Code loads no rules from a plugin.
- Every plugin is subject to the workspace trust dialog, and each MCP server it carries asks for
  its own approval. souk does not answer either.
