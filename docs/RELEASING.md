# Releasing souk

A release is a `v*` tag pushed to GitHub. The tag runs the `release` workflow
(`.github/workflows/release.yml`), which publishes a GitHub Release with the binaries for darwin,
linux and windows and updates the formula in the public tap `sourcesense/homebrew-tap`.

## Cutting a release

1. Write the `CHANGELOG.md` section, commit it on `main`, tag and push (the `/release` command does
   all of this):
   ```sh
   git tag -a v2.0.1 -m "v2.0.1"
   git push origin main
   git push origin v2.0.1
   ```
2. Watch the `release` workflow in the Actions tab. It runs `task check`, then GoReleaser.

## What the workflow does

| Step | What it does |
| --- | --- |
| `task check` | gofmt, `go mod tidy -diff`, vet, tests. A failure stops the release. |
| GoReleaser build | Builds `souk` for `darwin`, `linux` and `windows` on `amd64` and `arm64`, with the version from the tag stamped in via `-ldflags -X github.com/sourcesense/souk/v2/internal/cli.Version=2.0.1`. |
| GoReleaser archives | One `tar.gz` per platform (`zip` on windows) and `checksums.txt`. |
| GitHub Release | Uploads the archives and checksums to the release for the tag, with a changelog from the commits. |
| Homebrew tap | Writes `Formula/souk.rb` in `sourcesense/homebrew-tap` with the new version, URLs and sha256, and commits `souk v2.0.1`. |

GoReleaser reads `.goreleaser.yaml` at the repo root.

## What the repository needs

- Secret `HOMEBREW_TAP_DEPLOY_KEY`: the private half of an ed25519 deploy key with write access on
  `sourcesense/homebrew-tap`. GoReleaser pushes the formula over ssh with it.
- The workflow's own `GITHUB_TOKEN` creates the release; the workflow grants it `contents: write`.

## Pull requests

The `check` workflow (`.github/workflows/check.yml`) runs `task check` on every pull request and on
every push to `main`.

## Trying a release locally

```sh
task snapshot
```

Runs `goreleaser release --snapshot --clean`: builds every archive and the formula into `./dist`
without publishing anything. The version is the next one with a `-SNAPSHOT-<commit>` suffix.

## After

```sh
brew update && brew upgrade souk
souk --version        # souk 2.0.1
```

Users install with `brew install sourcesense/tap/souk`, or download an archive from the GitHub
Release.

## Notes

- The binaries are not signed or notarized. If macOS blocks one,
  `xattr -d com.apple.quarantine $(which souk)` clears it.
