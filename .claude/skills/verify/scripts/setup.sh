#!/usr/bin/env bash
# Build souk and a fixture (registry + synced project) in a fresh $RUN. Prints RUN on the last line.
# Usage: setup.sh [repo_root]   (default: git toplevel of cwd)
set -euo pipefail
ROOT=${1:-$(git rev-parse --show-toplevel)}
RUN=$(mktemp -d)
mkdir -p "$RUN"/{cache,tmp,home,evidence}
cat > "$RUN/env.sh" <<ENV
export RUN=$RUN
export XDG_CACHE_HOME=$RUN/cache TMPDIR=$RUN/tmp HOME=$RUN/home
export GIT_AUTHOR_NAME=Verify GIT_AUTHOR_EMAIL=verify@example.com
export GIT_COMMITTER_NAME=Verify GIT_COMMITTER_EMAIL=verify@example.com
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null
export SOUK=$RUN/souk
ENV
(cd "$ROOT" && go build -o "$RUN/souk" ./cmd/souk)  # before HOME moves: mise shims need the real HOME
. "$RUN/env.sh"

R=$RUN/registry P=$RUN/project
git init -q --initial-branch=main "$R"
mkdir -p "$R/skills/alpha" "$R/skills/beta" "$R/rules/style" "$R/bundles/tools/scripts" "$R/bundles/tools/resources"
printf -- '---\nname: alpha\ndescription: Alpha skill.\n---\n\nline one\nline two\nline three\n' > "$R/skills/alpha/SKILL.md"
printf -- '---\nname: beta\ndescription: Beta skill.\n---\n\nbeta body\n' > "$R/skills/beta/SKILL.md"
printf -- '---\ndescription: Style rule.\n---\n\nUse tabs.\n' > "$R/rules/style/README.md"
printf 'Indent with tabs.\n' > "$R/rules/style/format.md"
printf 'version: "3"\ntasks:\n  hello:\n    cmds:\n      - ./scripts/hello.sh\n' > "$R/bundles/tools/Taskfile.yaml"
printf '#!/bin/sh\necho hello\n' > "$R/bundles/tools/scripts/hello.sh"
printf 'seed\n' > "$R/bundles/tools/resources/seed.txt"
chmod +x "$R/bundles/tools/scripts/hello.sh"
git -C "$R" add -A && git -C "$R" commit -q -m "fixture registry"

git init -q --initial-branch=main "$P"
printf 'version: 1\n\nregistries:\n  default: file://%s\n\nskills:\n  - source: default\n    include: [skills/alpha]\n  - source: default\n    include: [skills/beta]\n\nrules:\n  - source: default\n    include: [rules/style]\n' "$R" > "$P/souk.yaml"
git -C "$P" add -A && git -C "$P" commit -q -m init
"$SOUK" -C "$P" sync </dev/null >"$RUN/sync.out" 2>&1 || { cat "$RUN/sync.out"; exit 1; }
echo "RUN=$RUN"
