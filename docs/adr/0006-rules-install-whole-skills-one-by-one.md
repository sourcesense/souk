# Rules install whole, skills install one by one

Pointing the default registry at a real company skills repository showed
that the depth-1 folder convention did not describe a real registry. That repo nests a category
level under both convention directories - `skills/continuous-architecture/intake/SKILL.md`,
`rules/swift/testing.md` - so the depth-1 scan listed `continuous-architecture` and `other` as if
they were skills, with no description because they have no `SKILL.md`, and found no rules at all,
because `convention` rejects a directory for `rule`. Twenty-two published rules were invisible.

The obvious repair was to teach the scan to descend one more level and keep treating the two types
the same way. We did not, because the two types are not the same thing.

A **skill** is self-describing: its `SKILL.md` is an unambiguous marker and carries its own `name`,
so it can be found at any depth and installed on its own. Its grouping is editorial, and the repo
already publishes that grouping in `.claude-plugin/marketplace.json` - the same file Claude Code
reads. So souk reads it too: the marketplace's plugins are how skills are grouped for listing and
for a bulk `add`, and the directory layout means nothing. What the marketplace does not list falls
under a flat `altre` bucket, and a registry with no marketplace lists everything flat.

A **rule** has no marker and no name of its own: a rule file is any `.md`, and the individual files
of `rules/swift/` are meaningless apart. What the author designed as a unit is the directory. So the
directory *is* the rule: it is declared by folder name, installed whole at `.claude/rules/<name>/`,
and the files inside it have no standing in the domain. Claude Code reads `.claude/rules/`
recursively, so a nested tree loads exactly as a flat one does.

## Consequences

- A rule path in the descriptor must *not* end in `.md`; the validation in `descriptor.go` inverts.
  There is no migration: the old flat form simply stops validating.
- The three `code-style.md` that `rules/swift/`, `rules/android/` and `rules/workflow/` each publish
  no longer collide, because they never share a destination directory.
- A rule's description comes from a `README.md` at its root, which is excluded from materialisation.
  This is a constraint, not a preference: Claude Code loads every `.md` without a `paths:` key
  unconditionally, so an installed README would become a project-wide instruction.
- An orphan under `.claude/rules/` is an undeclared *directory*. A bare `.md` there is the project's
  own rule - souk never produces that shape - and `doctor` ignores it.
- A plugin is not a fourth resource: `add` expands it into an explicit list of skill paths, so the
  descriptor diff is reviewable and a skill added upstream to a plugin does not enter the project's
  context on the next `sync`.
- Plugin names and skill names share one namespace. An ambiguous `souk skills add X` is an error
  that asks to qualify, never a silent precedence.
- On a repo exposing no convention directories, skills are still discoverable by walking for
  `SKILL.md`, and rules still require an explicit `--include`: a directory of markdown is not a
  recognisable rule, and guessing at what enters Claude's context is the failure this ADR repairs.
