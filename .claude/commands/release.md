---
description: Cut a new souk release - pick the semver bump from the changes since the last tag, write the CHANGELOG, commit, tag and push (the tag runs the GitHub release workflow)
argument-hint: "[patch|minor|major]"
allowed-tools: Bash(git:*), Read, Edit, AskUserQuestion
---

Cut a new release of souk. Stop at the first failed step and report why.

Pushing a `v*` tag runs `.github/workflows/release.yml`: GoReleaser publishes the GitHub Release (darwin, linux, windows) and updates the formula in `sourcesense/homebrew-tap`. See `docs/RELEASING.md`.

## 1. Preflight

- `git branch --show-current` must be `main`. Otherwise stop.
- `git status --porcelain` must show no staged or modified tracked files (untracked files are fine). Otherwise stop.
- `git fetch origin --tags`, then `git rev-list --count HEAD..origin/main` must be `0`. Otherwise stop: main is behind origin.

## 2. Changes since the last tag

- Last tag: `git describe --tags --abbrev=0`. Tags mix `1.2.0` and `v1.3.0` styles; read the version as semver, ignoring the `v`.
- No commits in `git log <tag>..HEAD`: stop, nothing to release.
- Read `git log <tag>..HEAD --format='%h %s%n%b'`, `git diff --stat <tag>..HEAD`, and the `## Unreleased` section of `CHANGELOG.md`.

## 3. Propose the version

Classify the changes:

- **major**: breaking change to the CLI (removed or renamed command or flag, changed exit codes), to `souk.yaml` / `souk.lock` formats, or to the schema.
- **minor**: new commands, flags, resource types or user-visible behaviour, backward compatible.
- **patch**: bug fixes, docs, refactors, tests only.

If `$ARGUMENTS` names a bump, use it. Otherwise ask with AskUserQuestion: the three next versions (`patch`, `minor`, `major` computed from the last tag) as options, the recommended one first with "(Recommended)" and a one-line reason drawn from the commits.

New tag: `v<X.Y.Z>`.

## 4. Changelog

Edit `CHANGELOG.md`:

- Rename `## Unreleased` to `## X.Y.Z - <today YYYY-MM-DD>` and add a fresh empty `## Unreleased` above it.
- Make the section cover every user-visible change in `git log <tag>..HEAD`: add what is missing, under `### Added`, `### Changed`, `### Fixed`, `### Removed` (only headings that have entries). Match the existing style: terse bullets, commands in backticks, sub-bullets for detail.
- With no `## Unreleased` section, write the `## X.Y.Z - <date>` section from the commits, under the `Derived from git history between tags.` line.

Show the new section and ask for confirmation before committing.

## 5. Commit, tag, push

```bash
git add CHANGELOG.md
git commit -m "changelog: X.Y.Z"
git tag -a vX.Y.Z -m "vX.Y.Z"
git push origin main
git push origin vX.Y.Z
```

Report the tag, the commit hash, the CHANGELOG section and the Actions URL of the release run (`https://github.com/sourcesense/souk/actions/workflows/release.yml`).
