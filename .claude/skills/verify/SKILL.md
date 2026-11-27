---
name: verify
description: Drive the built `souk` CLI (Go, cmd/souk) against a throwaway git registry and project to prove `souk contribute` and the `doctor` divergent-digest warning. Use to verify a change in the real binary, to check the contribute acceptance scenarios (.scratch/contribute/acceptance.md), or to capture evidence.
---

# Verify souk

No server. A drive = build the binary once, build a fixture (registry + synced project), edit a materialised file, run `souk`, observe the registry, the project and `$TMPDIR`. Drive only the built binary, never internal test helpers.

Never use the repo's own souk.yaml/souk.lock, `~/.cache/souk` or the company registry. Never share a `$RUN` between two drives: branch-exists and moved-ref scenarios mutate the registry.

## Launch

```bash
S=.claude/skills/verify/scripts
RUN=$($S/setup.sh | sed -n 's/^RUN=//p')   # builds $RUN/souk, registry, project, synced once
. $RUN/env.sh                               # XDG_CACHE_HOME, TMPDIR, HOME, GIT_* identity, $SOUK
```

- `setup.sh` runs `go build -o $RUN/souk ./cmd/souk` before `HOME` is moved (mise shims break under a fake HOME; always build first). Never call `setup.sh` from a shell that already sourced an `env.sh`: the build then fails with `go is not a valid shim`. Start a new shell per fixture, or `HOME=<real home>` with `XDG_CACHE_HOME` and `GIT_CONFIG_*` unset, as the replay `lib.sh` does.
- Registry `$RUN/registry` (git, `main`): skills `alpha` (SKILL.md: lines `line one/two/three`) and `beta`; rule `style` (README.md with `description` plus `format.md`; a rule with only a README installs nothing); bundle `tools` (Taskfile.yaml, scripts/hello.sh with mode 100755, resources/seed.txt). The fixture project declares alpha, beta and style only; `bundles:` is left out: append `\nbundles:\n  - name: tools\n    source: default\n` to souk.yaml and re-sync for bundle scenarios (installs `.souk/bundles/scripts/tools/hello.sh`, `.souk/bundles/includes/Taskfile.tools.yaml`, `.souk/bundles/Taskfile.yaml`, `resources/tools/seed.txt`). A rule installs only its non-README files (`.claude/rules/style/format.md`).
- Project `$RUN/project`: one commit, `souk.yaml` with `registries: default: file://$RUN/registry` and long-form entries (`source: default`, one `include:` per resource), then `souk sync`. Materialised at `.claude/skills/<n>/`, `.claude/rules/<n>/`.
- Ready: `$SOUK --help` exits 0 and lists `contribute`.

## Doctor

```bash
$S/doctor.sh $RUN      # read-only; prints DOCTOR OK or the first failed check
```

Run it first, and whenever a drive looks odd. Checks binary has `contribute`, registry on main, project synced, `$RUN` outside the repo, cache isolated, `$TMPDIR` empty. A fresh project also yields "souk.lock is not committed" from `souk doctor` (exit 0, baseline).

## Drive

Non-interactive (stdin `/dev/null` so `isTTY()` is false). Global flags: `-C <dir>`, `--json` (never prompts), `--no-cache`, `-q`. Exit codes: 0 ok, 1 out of sync, 2 config/invocation, 3 network/push, 4 conflict.

```bash
$SOUK -C $RUN/project contribute [names...] [--yes] [--dry-run] [-m <title>] [--json] </dev/null >out 2>err; echo $?
```

Only flags `contribute --help` lists exist in the current build; a flag that is missing is a ticket not yet landed, report it, do not fake it.

Edit (portable; BSD sed needs the `.bak`): `sed -i.bak 's/line two/line two edited/' $RUN/project/.claude/skills/alpha/SKILL.md && rm $RUN/project/.claude/skills/alpha/SKILL.md.bak`

Interactive prompt (huh form on stderr, TTY only, not with `--json`): a tmux session per drive, with unique name.

```bash
T=souk-verify-$$
tmux new-session -d -s $T -x 200 -y 50 "env XDG_CACHE_HOME=$XDG_CACHE_HOME TMPDIR=$TMPDIR HOME=$HOME GIT_AUTHOR_NAME=V GIT_AUTHOR_EMAIL=v@e GIT_COMMITTER_NAME=V GIT_COMMITTER_EMAIL=v@e bash --norc"
tmux send-keys -t $T "$SOUK -C $RUN/project contribute; echo EXIT=\$?" Enter
sleep 3; tmux capture-pane -p -t $T      # BEFORE: summary, warning, "Push N branch(es) to the registry?"
tmux send-keys -t $T n Enter             # or: y Enter ; or: Escape (refuses the form, falls back to no push)
sleep 2; tmux capture-pane -p -t $T      # AFTER: "Nothing was contributed." / EXIT=0
tmux kill-session -t $T
```

Fixture mutations: as-skill = replace the `alpha` entry in souk.yaml with `- source: default`, `include: [skills/alpha]`, `as: local-alpha`, re-sync (installed `name:` line reads `local-alpha`; edit that line to anything else for the name-line refusal); URL-source skill = `source: file://$RUN/registry` with `include: [skills/beta]` on the entry; path registry = `registries: loc: ./local-reg` in the project, skill `source: loc`, `include: [skills/pathy]`; unmanaged = `unmanaged:` list with `skills/mine` and a hand-made `.claude/skills/mine/`; orphan = a bare directory under `.claude/skills/` (naming it is exit 2, unknown); ambiguous name = a skill and a rule of the same name both declared (ambiguity is decided from souk.yaml, so a rule holding only README is enough); moved ref = new commit on `$RUN/registry` main after sync; rejected push = `$RUN/registry/.git/hooks/pre-receive` (`#!/bin/sh` then `exit 1`, chmod +x); existing branch = `git -C $RUN/registry branch souk/skills/<n>`; path registry / git-URL entry / `unmanaged:` = edit souk.yaml and re-sync; detached = `git -C $RUN/project checkout --detach`; GitHub URL = `git config --global url.file://$RUN/registry.insteadOf git@github.com:org/reg.git` (HOME is isolated) with an origin-style source.

Refusal and shape recipes (all proven on this build; one fresh `$RUN` each):
- C27 add `helpers/new.sh` (or any new file) and `rm` an installed file, `contribute --yes`: `git diff --name-status main <branch>` shows `A`/`D`; summary counts both.
- C28 commit an edit to another file of the skill on `$RUN/registry` main, then contribute: exit 0, branch parent = `main`, diff holds only the user's edit. C29 commit a different change to the same line: exit 4, `run \`souk update\` and redo it`, no `souk/` ref, listed under `Not pushed:`.
- C30 pre-made branch: exit 2 `already exists`, branch sha unchanged. C32 edit `alpha` and `beta`, pre-make `souk/skills/beta`: alpha pushed with URL, beta under `Not pushed:`, exit 2 (worst); with a pre-receive hook instead: exit 3.
- C31 pre-receive hook: exit 3, stderr `rejected the push`; `--json` has diagnostic code `push-rejected` (config errors carry other codes, e.g. `branch-exists`). C45 add `git init --bare $RUN/other.git` and `git -C $RUN/project remote add origin $RUN/other.git`, then the hook: exit 3, no `fork` in output, `for-each-ref` on `other.git` empty.
- C33 `GIT_CONFIG_GLOBAL=$RUN/gitconfig` with `url.file://$RUN/registry.insteadOf https://user:secret@github.com/org/reg.git`; set that URL as `default` in souk.yaml, delete `souk.lock` and `.claude`, re-sync; `grep -r secret` over output, `--json` output and `souk.lock` finds nothing.
- C38 same rewrite with a `github.com` URL: printed `https://github.com/org/reg/pull/new/souk/skills/alpha`; fixture `file://` prints remote URL plus `(branch souk/skills/alpha)` (C7).
- C34/C36 title `skills/alpha: changes from <dir>` (project dir is `project`; `git remote add origin git@example.com:org/my-app.git` gives `my-app`, C35 is the no-origin default), body = `resolved: <sha>` plus `files:` list; `-m "text"` replaces only the title.
- C37 unset `GIT_AUTHOR_*`/`GIT_COMMITTER_*` first (env.sh sets them and they win), then put `user.name`/`user.email` in `GIT_CONFIG_GLOBAL`: author and committer follow it, no trailer. `user.*` in the project's own `.git/config` (with `GIT_CONFIG_GLOBAL=/dev/null`) is used too.
- C6 stdin `/dev/null`, no `--yes`, plain and with `--json`: exit 2, `pass --yes to confirm` (`--json`: diagnostic `confirmation-needed`, `resources: []`), `for-each-ref refs/heads/souk/` empty.
- C39 `--dry-run` (piped and in the tmux TTY: no prompt): per resource the summary and `would push branch souk/<kind>/<name> to <url>`, then `Nothing was pushed: --dry-run.`, exit 0; `souk/` refs and `$RUN/tmp` unchanged. With the branch pre-made (after a real push): `Not pushed:` plus the `already exists` line, exit 2, no new ref (same codes as a real run).
- C40 `--json` (`--dry-run` or `--yes`): envelope `{version, command, data:{resources:[{type,name,branch,url,outcome}], dry_run}, diagnostics, exit_code}`; outcome `would-push` or `pushed`; a refusal entry has `outcome:"failed"`, `reason`, `code` (no branch/url). `exit_code` equals the process exit code.

`doctor`: `$SOUK -C $RUN/project doctor </dev/null` after an edit; the warning must say `souk contribute`.

## Evidence

Per scenario write `.scratch/contribute/evidence/<id>/` (in the repo, survives cleanup):

```bash
E=.scratch/contribute/evidence/C1; mkdir -p $E
$S/snap.sh project  $RUN/project  > $E/project.before; $S/snap.sh registry $RUN/registry > $E/registry.before
# ... run, saving cmd.txt (exact command line + env overrides from env.sh), exit, stdout, stderr
$S/snap.sh project  $RUN/project  > $E/project.after;  $S/snap.sh registry $RUN/registry > $E/registry.after
diff $E/project.before $E/project.after > $E/project.diff   # must be empty
ls -A $RUN/tmp > $E/tmpdir.after                            # must be empty: no leftover clone
```

`snap.sh project` = sha256 of every file outside `.git/`, souk.lock, souk.yaml, `git status --porcelain`, HEAD, for-each-ref. `snap.sh registry` = main, every `souk/` ref, and per branch: commit count vs main, parent, author/committer/message, `show --stat`, `diff main <branch>`. Interactive runs also keep the two tmux captures. Record the command sequence as the scenario's `replay`.

Proof standards:
- Exercise the real user path; capture the action and the resulting state, not only stdout.
- `--dry-run`: prove by observation that `for-each-ref refs/heads/souk/` is identical before and after; the name is not proof.
- Offline (C43): run with `HTTPS_PROXY=http://127.0.0.1:9 HTTP_PROXY=http://127.0.0.1:9` and no token variable; exit 0 and branch present.
- C44: lock byte-identical after contribute; `doctor` still warns; `sync </dev/null` then restores upstream content with no prompt.

## Cleanup

```bash
# evidence is already under .scratch/contribute/evidence/ (copy anything still in $RUN first)
tmux kill-session -t souk-verify-<pid> 2>/dev/null   # only the names you created, never by process name
rm -rf "$RUN"
```

Run it after failed attempts too. Evidence is never removed.

## Parallel

parallel_safe: yes. Several instances can run at once without sharing state: each drive has its own `$RUN` (own binary, registry, project, `XDG_CACHE_HOME`, `TMPDIR`, `HOME`) and its own uniquely named tmux session. souk has no daemon, port or global lock; its only shared state is the XDG cache, isolated per run. Shared state to avoid: one fixture registry used by two drives.

## Features

See [features/README.md](features/README.md).
