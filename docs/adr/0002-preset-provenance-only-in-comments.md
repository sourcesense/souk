# A preset's provenance lives only in the descriptor's comments

The lockfile had a `presets` section, meant to enable `souk presets diff` and to answer "which
projects are still on the old preset?". But the lock is derived from the descriptor and is
regenerated when the two diverge, and presets - by the decision to expand them one-shot - have no
counterpart in the descriptor: any entry would have evaporated at the first `sync`, or would have
required treating part of the lock as opaque, non-reproducible state. We removed the section and
`presets diff` with it, leaving the per-entry comment (`# from preset go-service@3f9a1c`) as the
only trace.

## Consequences

- Realigning with upstream is done with `souk presets apply <name> --dry-run`: since `apply` is
  additive with skip+warning, the dry run *is* the diff. No functionality lost, one command fewer.
- After a re-application different entries carry different shas. That is correct: every line says
  when it came in.
- The company-wide question about preset versions is answered with a grep over the comments, not
  with a query on the lock.
