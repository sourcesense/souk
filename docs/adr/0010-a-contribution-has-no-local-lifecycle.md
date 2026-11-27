# A contribution has no local lifecycle

After `souk contribute` the resource is still **diverged**: the next `sync` overwrites the edit
without confirmation, exactly as it would have before. `contribute` changes nothing in the project -
not the tree, not the lock, not the descriptor - and warns before pushing that the local edit is
lost at the next `sync` until the contribution is merged and an `update` brings it back.

The alternative was to record the contribution in the lock as pending and have `sync` spare the
resource until it is merged. Rejected: it adds state to the lock and a lifecycle (open, merged,
rejected, abandoned) that souk cannot follow, because [ADR-0008](0008-contribute-is-git-only.md)
leaves it blind to the pull request. A `sync` that spares a resource for a contribution nobody
merged would hold the project on a stale digest indefinitely.

## Consequences

- Restoring the local edit after an unwanted `sync` is the project's job: the branch `contribute`
  pushed still has it.
- `contribute` reads the filesystem, not git history, so it works on uncommitted edits and never
  touches the project's repo. Every write happens in the registry's tempdir clone.
- Re-running `contribute` on the same resource is exit 2 while its branch exists on the registry:
  souk does not overwrite a branch somebody may be reviewing.
