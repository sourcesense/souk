# Helm-style values, instead of a vars schema

> **Superseded by [the bundles design](../proposals/bundles.md).** Scaffolds no longer exist, and
> with them the whole question this ADR answered: a bundle is copied byte for byte, nothing is
> rendered, and what has to vary is a Task variable resolved at run time. `values.yaml`, the
> `.tmpl` suffix, `missingkey=error` and the `Values` / `Scaffold` / `Project` template roots are
> all gone. What follows is kept as the record of a decision that held while templating did, and
> describes a tool that no longer exists.

A scaffold used to publish a `scaffold.yaml`: a **schema** declaring its own variables with
`prompt`, `required`, `default` and `enum`, plus a `description` and the path of a `post_apply`
hook. From there followed an interactive prompt in `sync`, a `scaffolds[].vars` field in the lock to
remember the answers, and an `--allow-scripts` flag to authorise the hook.

The schema had two flaws. The prompt made the render **non-reproducible**: two developers running
`sync` on the same committed descriptor could answer differently and get different files, and in CI
there is no prompt at all. And remembering the answers broke the lockfile's main invariant -
`scaffolds[].vars` was the only field not derivable from the descriptor, and it dragged along an
exception to step 2 of `sync`, one to `doctor`'s check and a caveat on `scaffolds rm`.

We adopted Helm's model: a scaffold publishes a `values.yaml` of **values** only, the project
overrides them in `souk.yaml`, the templates read them under `.Values`. No schema, no prompt, no
hook.

## Consequences

- **The render is a function of the committed descriptor.** No interactivity in any command: `sync`
  in CI and `sync` on the laptop produce the same bytes.
- **The default replaces the schema.** A key absent from `values.yaml` is in effect required - strict
  rendering (`missingkey=error`) makes it fail - and a key that is present documents the expected
  type, which the type-conflict error in the merge is founded on. It is less expressive than `enum`,
  and it costs one file fewer to learn.
- **The lockfile goes back to being a pure function of descriptor + resolved revisions, with no
  exceptions.** `scaffolds[].vars` disappears and with it four special rules scattered across three
  sections of the spec. `scaffolds diff` recomputes the values instead of remembering them, at the
  price of no longer being available after `scaffolds rm`.
- **`souk` no longer executes code.** Without `post_apply`, `--allow-scripts` and the idempotency
  constraint on scripts fall away; installing a scaffold from a third-party registry is no more
  dangerous than a `git clone`. A scaffold that needs a follow-up step writes it in the files it
  brings.
- **We take the Helm convention whole**: nested maps and real types, deep merge on maps and
  replacement on lists, `--var` interpreting the value as a YAML scalar, built-ins in separate
  capitalised roots (`.Scaffold`, `.Project`) next to `.Values`. Whoever knows Helm learns nothing
  new; the one deliberate divergence is hard failure instead of permissiveness, because here the
  wrong file gets committed and nobody reads it back.
