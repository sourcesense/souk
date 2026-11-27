# Plugins resolve like Claude Code, minus strict and remote sources

Status: superseded by [ADR-0012](0012-plugins-install-as-skills-directory-plugins.md).

Real registries such as `mattpocock/skills` and `DietrichGebert/ponytail` publish a
`marketplace.json` whose entries list no skills: each entry names its plugin through `source`,
and the plugin's own `.claude-plugin/plugin.json` lists the skills. Ponytail's plugin.json doesn't
list any either, so its skills are the `skills/` directory Claude Code scans by default.

souk resolves a plugin the way Claude Code does. A plugin's skills are the union of:

- the skills directly under `<source>/skills/`;
- the entry's `skills`;
- the plugin.json `skills`;
- `<source>` itself, when it is a skill and nothing else is.

A `skills` path is a path or an array of paths, each naming one skill or the skills directly
under it. An entry at the registry root that names its skills skips the default directory.

Two parts of Claude Code's semantics are left out:

- **`strict`** is not read. With `strict: false`, Claude Code refuses a plugin whose entry and
  plugin.json both declare skills. souk takes the union instead, because it groups skills and
  never loads a plugin, so a manifest Claude Code would refuse still says how the author grouped
  the skills.
- **Object sources** (github, url, git-subdir) are not followed. They point at another repo, and a
  registry is one repo: the convention decides what it publishes, and the marketplace only groups
  what the scan found.

## Consequences

- A skill several plugins own is listed under the first plugin the marketplace declares, and in
  the interactive picker under each of them, as one selection.
- A registry whose plugins live in other repos lists its skills under `altre`.
