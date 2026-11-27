# A contribution is a diff against the pristine materialisation

What `sync` writes into the project is not what the registry publishes. A rule loses its
`description` frontmatter key and its root `README.md`; a skill installed with `as` has one line of
its frontmatter rewritten; the **digest** is defined on that materialised tree. To send a **diverged**
resource back, `contribute` does not copy the local tree over the upstream directory. It
materialises the tree again as `sync` would at the lock's `resolved`, diffs that against what is in
the project, and applies the diff to a clone of the registry's `ref`.

Whatever materialisation changed is identical on both sides of the diff, so it never appears in it.

## Considered Options

- **Replace the upstream directory with the local tree.** Rejected: it needs an inverse for every
  transformation the materialiser applies (`as`, `description`, the missing `README.md`), and
  every transformation added later needs its inverse too, or `contribute` silently deletes
  registry content.

## Consequences

- The diff applies to the head of `ref` directly or by a three-way merge against the pristine
  blobs. A diff that applies is sent even if `ref` has moved since `resolved`, with a warning that
  names both revisions; the commit holds only what the head does not have yet. A conflict is exit 4
  and asks for an `update` first; souk resolves no conflict.
- An edit the head already has in full, an earlier contribution merged, is not pushed: exit 2,
  asking for an `update`.
- An edit to the `name:` line of a skill installed with `as` is refused: it would change the
  resource's identity upstream, and it is not distinguishable from the rewrite the tool made.
- A file the project added or deleted inside a **diverged** resource travels as an addition or a
  deletion, like any other change.
- The bundle's managed zone goes through the same path. Seeded files are not contributable: they
  have no digest, so souk cannot tell what changed in them against the registry.
