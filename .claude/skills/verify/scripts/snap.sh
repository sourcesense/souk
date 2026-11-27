#!/usr/bin/env bash
# Snapshot of a project (tree hash excluding .git, lock, yaml, git state) or registry refs.
# Usage: snap.sh project <dir> | snap.sh registry <dir>     (writes to stdout)
set -euo pipefail
kind=$1 dir=$2
case $kind in
project)
  echo "## tree sha256 (excluding .git)"
  (cd "$dir" && find . -path ./.git -prune -o -type f -print | LC_ALL=C sort | xargs shasum -a 256)
  echo "## souk.lock / souk.yaml"; shasum -a 256 "$dir/souk.lock" "$dir/souk.yaml"
  echo "## status"; git -C "$dir" status --porcelain
  echo "## HEAD"; git -C "$dir" rev-parse HEAD
  echo "## refs"; git -C "$dir" for-each-ref ;;
registry)
  echo "## main"; git -C "$dir" rev-parse main
  echo "## refs/heads/souk/"; git -C "$dir" for-each-ref --format='%(refname) %(objectname)' refs/heads/souk/
  for b in $(git -C "$dir" for-each-ref --format='%(refname:short)' refs/heads/souk/); do
    echo "## $b commits: $(git -C "$dir" rev-list --count main.."$b") parent: $(git -C "$dir" rev-parse "$b"^)"
    git -C "$dir" log -1 --format='%an <%ae>%n%cn <%ce>%n%B' "$b"
    git -C "$dir" show --stat --format= "$b"
    git -C "$dir" diff main "$b"
  done ;;
esac
