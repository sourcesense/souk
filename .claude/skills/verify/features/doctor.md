# doctor

`souk doctor` reports, among other things, a warning for a managed resource whose files differ from the digest in souk.lock; the warning names `souk contribute`.

## Sub-features

- `doctor-drift` digest-drifted warning names `souk contribute` and the resource (C41, C2).

## How to get to it (user POV)

- `souk doctor` in the project after hand-editing a materialised resource.

## Driving it with the souk CLI

Preconditions: `DOCTOR OK`; one file under `.claude/skills/alpha/` edited.

- **Warn.** `$SOUK -C $RUN/project doctor </dev/null 2>err; echo $?`. stderr has `skill "alpha" differs from the digest souk.lock records` and the text `souk contribute`; `--json` lists a `digest-drifted` diagnostic for alpha.
- **Baseline.** Unedited project: no drift warning; the "souk.lock is not committed" warning is expected.

## Gotchas

- Exit is 1 only on errors; warnings exit 0.
- The warning lists `souk sync --restore`, `souk contribute` and the `unmanaged:` alternative (C41). The older "publish it to a registry" hint is gone; if it shows up, the build is stale.
- C42 (help, commands.md, README.md, SPEC.md, ADR-0007 link) is docs, not binary behaviour: check with `grep -n contribute` on those files and `$SOUK --help`.
