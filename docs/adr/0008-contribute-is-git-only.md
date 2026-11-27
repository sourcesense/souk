# `contribute` is git-only: souk pushes a branch, it does not open the pull request

ADR-0007 names the escape hatch out of a **diverged** resource: "publish the change to the registry
it comes from". `souk contribute` is that step. It clones the registry into a tempdir, pushes one
branch per resource and prints the URL where the pull request can be opened. It never talks to a
provider API.

The registry is a git repo and nothing more (see `registry` in `CONTEXT.md`); the company one is a
self-hosted git server over SSH. Git is the only channel every registry has, and the SSH credentials souk
already uses for `add` and `update` are the only ones `contribute` needs.

## Considered Options

- **Git plus the provider's API, opening the pull request with a title and a description.**
  Rejected for now: it needs an adapter per git host (GitHub, GitLab, each self-hosted server),
  each with its own token and its own failure modes, and it makes `contribute` useless on a registry souk has no adapter for.
  An adapter for a given host can be added on top later, without changing what `contribute` pushes.
- **Only contribute to registries souk has an adapter for.** Rejected: it ties a registry's
  eligibility to souk's release cycle instead of to a fact about the registry.

## Consequences

- The pull request's title and description are whatever the provider derives from the commit, so the
  commit message carries them: `<kind>/<name>: changes from <project>`, with `resolved` and the
  touched files in the body. `-m` replaces the title.
- Souk cannot see whether the pull request was opened, merged or rejected. That is what makes
  [ADR-0010](0010-a-contribution-has-no-local-lifecycle.md) possible.
- A push the registry refuses is exit 3 with a dedicated diagnostic. Souk never creates a fork, so a
  source the user cannot write to fails there rather than by an up-front permission check.
- Only a source named by an alias in `registries:` is contributable. A git URL declared directly on
  an entry, and a **path registry**, are not.
