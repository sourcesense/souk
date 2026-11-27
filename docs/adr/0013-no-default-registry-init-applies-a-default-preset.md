# No default registry: `init` applies a default preset

souk is open source, so the binary carries no registry of its own. The `default` alias is an
ordinary alias with no reserved meaning, and short-form entries are refused: every entry names an
alias or a source. A bare `souk init` applies the **default preset**, a raw file souk publishes in
its own repository at the tag matching the binary's version (`main` for an untagged build). The
preset configures public registries and installs nothing. `--preset` replaces it,
`SOUK_DEFAULT_PRESET` replaces it for every init on a machine (that is how a company points its
people at its own preset), and `--no-preset` writes an empty descriptor.

## Considered Options

- **A public default registry compiled into the binary.** Rejected: it ties every user to one
  registry for resolution, the same coupling the company default had.
- **`default` kept and made optional.** Rejected: a reserved alias that may be missing makes
  short-form entries resolve or fail depending on how the project was initialised.

## Consequences

- A preset is reached by name in a registry, or directly at its own location: a git source with a
  path (`<git-url>//<path>@<ref>`) or an https URL of a raw file, anywhere. The default preset is
  one of these, so its provenance comment is written like any other.
- Existing descriptors with short-form entries, bundles without `source:` included, break once;
  `doctor --fix` rewrites them into the long form against `default` when the descriptor declares it.
- `init` takes a location as its first preset: a new project declares no registry for a name to be
  looked up in. It writes `souk.lock` only when a preset installs something.
- `init --source` and `SOUK_DEFAULT_REGISTRY` are removed.
