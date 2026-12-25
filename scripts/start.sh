#!/bin/sh
# Start a new branch from the latest origin/main, regardless of local HEAD.
set -eu
name=${1:?usage: mise run start <branch>}
[ -z "$(git status --porcelain)" ] || { echo "Uncommitted changes" >&2; exit 1; }
git fetch --prune origin
git switch --no-track -c "$name" origin/main
