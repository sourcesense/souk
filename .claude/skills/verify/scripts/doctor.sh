#!/usr/bin/env bash
# Read-only: is this $RUN worth driving? Usage: doctor.sh <RUN>
set -euo pipefail
RUN=$1; . "$RUN/env.sh"
fail() { echo "DOCTOR FAIL: $*" >&2; exit 1; }
[ -x "$SOUK" ] || fail "no binary at $SOUK"
H=$("$SOUK" --help 2>&1); grep -q "^  contribute" <<<"$H" || fail "binary has no contribute command (stale build?)"
[ "$(git -C "$RUN/registry" rev-parse --abbrev-ref HEAD)" = main ] || fail "registry not on main"
[ "$(git -C "$RUN/registry" ls-files -s bundles/tools/scripts/hello.sh | cut -c1-6)" = 100755 ] || fail "fixture bundle script is not executable (old setup.sh?)"
[ -f "$RUN/project/souk.lock" ] || fail "project not synced (no souk.lock)"
case $RUN in "$(git rev-parse --show-toplevel)"*) fail "RUN is inside the repo";; esac
[ "$XDG_CACHE_HOME" = "$RUN/cache" ] || fail "XDG_CACHE_HOME not isolated (source $RUN/env.sh)"
[ -z "$(ls -A "$TMPDIR")" ] || fail "TMPDIR not empty: $(ls -A "$TMPDIR")"
echo "DOCTOR OK $RUN ($("$SOUK" version 2>&1 | head -1))"
