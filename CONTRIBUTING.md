# Contributing to souk

## Issues

Bugs and feature requests go to [GitHub Issues](https://github.com/sourcesense/souk/issues). A bug
report carries the `souk --version` output, the command run, and what it printed.

## Pull requests

1. Fork the repository and branch from `main`.
2. Build with Go 1.26 or later and [Task](https://taskfile.dev): `task build`.
3. Add or change tests in `internal/cli` with the code they cover.
4. Run `task check` (gofmt, `go mod tidy`, `go vet`, tests). The same check runs on every pull
   request.
5. Update the docs under `docs/` and `README.md` when a command or a file format changes.

The domain vocabulary is in `GLOSSARY.md`; design decisions are recorded in `docs/adr/`.

## Licence

Contributions are accepted under the [Apache License 2.0](LICENSE).
