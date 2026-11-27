# souk verification map

Source for verifying user-facing behaviour of the `souk` CLI. Scenario ids (C1..C45) live in `.scratch/contribute/acceptance.md`.

## Baseline preconditions

- `RUN=$(scripts/setup.sh | sed -n 's/^RUN=//p'); . $RUN/env.sh` then `scripts/doctor.sh $RUN` prints `DOCTOR OK`.
- One `$RUN` per drive; never the repo's own souk.yaml or the real registry.

## Driving conventions

- Literal commands and flags. stdin `</dev/null` for non-interactive, tmux for the prompt.
- Snapshot project and registry before and after; the project diff must be empty.

## Proof and skip reporting

- Capture command, env overrides, exit code, stdout, stderr, registry refs, `$TMPDIR` listing.
- A flag or ticket not in the current build is reported unreachable with the attempted command; never verified through another path.

## Features

- [contribute](./contribute.md) covers pushing diverged managed resources back to their registry.
- [doctor](./doctor.md) covers the divergent-digest warning that names `souk contribute`.
