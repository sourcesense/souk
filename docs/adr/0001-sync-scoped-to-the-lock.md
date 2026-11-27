# `sync` is scoped to the lock, not to the filesystem

The first version of the spec said both "`sync` cancella ogni risorsa managed non attesa" and
"`doctor` segnala come warning legittimo una skill copiata a mano" (SPEC, quoted verbatim):
incompatible, because that skill did not survive the first `sync`. We chose to limit `sync` to what
the lock knows: it re-materialises the tracked resources (overwriting local changes) and deletes
only the ones the descriptor no longer asks for. An **orphan** resource stays where it is; removing
it requires `souk sync --prune`.

## Consequences

- "Managed" stays literal on tracked resources: whoever modifies an installed skill loses the
  change at the next `sync`, and the right channel is the local registry (ADR-0003).
- `sync --check` does not judge orphans: it answers "does the filesystem match the lock?". The
  health of the project is `doctor`'s job, which belongs next to `sync --check` in CI if the company
  wants to block drift.
- Deleting files the tool never tracked is always an explicit action.
