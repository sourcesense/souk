# contribute

`souk contribute [names...]` pushes one branch `souk/<kind>/<name>` per diverged managed resource to the registry it came from, with one commit, and prints the URL; the project is left untouched.

## Sub-features

- `contribute-yes` --yes pushes; summary, warning and URL printed (C1, C5, C7).
- `contribute-prompt` tmux prompt; y pushes, n or Escape does not, exit 0 (C3, C4).
- `contribute-select` no names = doctor's digest-drifted set; names filter; ambiguous/unknown exit 2 (C2, C11-C16).
- `contribute-skip` URL source, path registry, unmanaged are not contributed (C17-C19).
- `contribute-rule` diverged rule on `souk/rules/<name>`; upstream README/description survive (C20-C21).
- `contribute-bundle` managed scripts/taskfile to upstream paths, exec bit kept; seeded zone reported not contributable (C23-C24).
- `contribute-as` as-installed skill goes to upstream path/name; `name:` edit exit 2 (C25-C26).
- `contribute-artefacts` no aggregator, marked block, `.souk/`, lock, descriptor on any branch (C22).
- `contribute-noninteractive` no TTY and no --yes exits 2 naming --yes (C6).
- `contribute-untouched` project byte-identical, tempdir clone removed, dirty/detached accepted (C8-C10).
- `contribute-refusals` existing branch, rejected push exit 3, moved ref, non-applying diff exit 4 (C28-C32).
- `contribute-shape` commit title/body, -m, no tool attribution, provider URL (C34-C38).
- `contribute-dryrun-json` --dry-run and --json envelope (C39, C40). Both flags are in `contribute --help`; recipes in SKILL.md (Drive).
- `contribute-out-of-scope` offline, no API, no fork, no lifecycle after push (C43-C45).

## How to get to it (user POV)

- `souk contribute` in a terminal (prompt).
- `souk contribute --yes`, `--dry-run`, `-m <title>`, `--json`, with or without names.

## Driving it with the souk CLI

Preconditions: `DOCTOR OK`; one file under `.claude/skills/alpha/` edited by hand.

- **Push.** `$SOUK -C $RUN/project contribute --yes </dev/null`. Exit 0; `git -C $RUN/registry for-each-ref refs/heads/souk/` lists `souk/skills/alpha`; `rev-list --count main..souk/skills/alpha` is 1; parent equals `main`; `git diff main souk/skills/alpha` is only the edit.
- **Many.** Edit skill `alpha`, rule `style` (`format.md`), bundle script and `.souk/bundles/includes/Taskfile.tools.yaml`; `contribute --yes`. One branch per resource, `rev-list --count` 1 each; `git diff --raw main souk/bundles/tools` shows `100755` on `scripts/hello.sh` and only `Taskfile.yaml` besides; `git diff --stat main <branch>` of each lists only its upstream paths (C11, C20-C23). Output names `resources/tools/` as not contributable after editing `resources/tools/seed.txt` (C24). Hand-edits to `.souk/bundles/Taskfile.yaml` appear on no branch.
- **Names.** `contribute --yes style tools` pushes only those two. No names and nothing edited: `Nothing to contribute: ...` exit 0. `alpha` unedited: `skill alpha is not diverged`, exit 0. Unknown: exit 2 `no managed resource named`. Skill+rule same name: exit 2 `is ambiguous`. `unmanaged` name: exit 2; orphan name: exit 2 (unknown). URL-source or path-registry name: exit 2 `not contributable`; without names they print `Not contributable, skipped:` and exit 0 with the rest pushed (C12-C19).
- **As.** With the as-fixture, edit the body: `contribute --yes local-alpha` gives `souk/skills/alpha` touching only `skills/alpha/SKILL.md`; changing the `name:` line gives exit 2 `its name: line cannot be contributed`, no branch (C25-C26).
- **Decline.** tmux recipe in SKILL.md, answer `n`. Output `Nothing was contributed.`, EXIT=0, no `souk/` ref.
- **Untouched.** `snap.sh project` before and after; diff empty; `ls -A $RUN/tmp` empty.
- **Offline.** Same as Push with proxies at `127.0.0.1:9`; exit 0.
- **Lifecycle.** After Push: `souk.lock` hash unchanged, `doctor` still warns, `sync </dev/null` restores upstream text, the branch keeps the edit.

- **Refusals and shape.** See the recipe list in SKILL.md (Drive): C27-C38 and C45 are driven with one fresh `$RUN` each.

## Gotchas

- `env.sh` exports `GIT_AUTHOR_*`/`GIT_COMMITTER_*`; they override any git config, so unset them before checking C37.
- `--json` without `--yes` and without `--dry-run` is exit 2 `confirmation-needed`; `--json --dry-run` never prompts and needs no `--yes`.

- Build before HOME is moved (mise shims), which `setup.sh` already does.
- A rule with only README.md installs nothing; the fixture adds `format.md`.
- Output line reads `skill/<name>` (singular type), branch is `souk/skills/<name>`.
- Never double-drive one registry across scenarios that create `souk/` branches: re-run `setup.sh`.
