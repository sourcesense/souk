# `unmanaged:` instead of a local registry

ADR-0003 answered "how does a project keep a resource it cannot publish yet?" with the **local
registry**: a directory inside the project, declared `source: ./local-registry`, holding the
editable copy. That answer was right while the managed tree was gitignored - the copy in the
registry was *the* committed copy, and it cost nothing.

ADR-0004 committed the managed tree, and the cost appeared: the same content now lives twice in the
repo, at `./local-registry/skills/x/` and at `.claude/skills/x/`, both committed, kept in step by a
`sync`. For a resource nobody outside the project will ever consume, that is duplication buying a
lock entry and a digest nobody reads.

We removed the pattern and named the status it was standing in for. A project's own resource is
declared **`unmanaged:`** - `skills/<name>` or `rules/<name>`, no source, no lock entry, no digest.
`sync` does not write it, `sync --prune` does not delete it, `doctor` does not call it an orphan,
and `status` shows it with state `unmanaged`.

## Considered Options

- **Keep the local registry and document it better.** Rejected: the duplication is structural, not
  a documentation problem.
- **Remove path sources from the model.** Rejected: `source: <path>` is not the local registry. It
  also carries a registry being developed next to the project, a monorepo's shared registry, and
  souk's own test suite, which builds every fixture on `registries: default: ./local-registry`.
  Removing it buys nothing and costs a rewrite of the suite.
- **Accept globs in `unmanaged:`** (`skills/local-*`). Rejected: the list is exactly what `--prune`
  spares, and a pattern makes surviving a deletion depend on a match rather than on a line somebody
  wrote.

## Consequences

- ADR-0003 is superseded. A **path registry** stays, as a way of naming a registry, and stops being
  presented as the place a project keeps its own things.
- The escape hatch out of a drifted managed resource changes: publish the change to the registry it
  comes from - [`souk contribute`](../commands.md)
  does that ([ADR-0008](0008-contribute-is-git-only.md)) - or drop the entry and declare the
  destination `unmanaged`. `doctor`'s messages say that now, and none mentions a local registry.
- Declaring a resource both ways is exit 2: the two statements contradict each other over one
  directory.
- The third file status is real and has a name, which is what ADR-0003 refused to introduce for
  `adopt`. The difference is that it costs nothing in the lock: `unmanaged` is a list of
  destinations souk does not touch, not a kind of source with an undefined `resolved`.
- Promotion stays the ordinary path: push the directory to a registry, declare it under `skills:`,
  drop the `unmanaged:` line.
