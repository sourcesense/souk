> Superseded by [ADR-0007](0007-unmanaged-instead-of-a-local-registry.md).

# A local registry by path, instead of an `adopt` command

We needed a way to keep a not-yet-published resource inside the project. The first proposal was
`souk skills adopt`, which copied the files into `.souk/local/` and wrote a `source: local` entry:
a fourth kind of source, with an undefined `resolved`, a `digest` that would have raised a warning
on every legitimate change, and a third file status (committed *and* managed) outside the
managed/owned table. Since `source` already accepted a local path, we dropped `adopt` and used that
mechanism instead: the **local registry** is a project directory with the ordinary folder
convention, referenced as `source: ./local-registry`.

## Consequences

- No new kind of source: in the lock the entry has `path:` instead of `url:` and no `resolved`; the
  `digest` stays, and it distinguishes "local resource modified" from "resource copied by hand into
  `.claude/`".
- There is no privileged path: the local registry is written and read like any other registry, and
  whoever shares it across repos moves it to `../shared-registry` without changing anything.
- `doctor`, faced with an orphan skill, suggests moving it into the local registry and declaring it.
