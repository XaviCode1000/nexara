#!/bin/sh
# Create a dedicated worktree and branch from the latest origin/main.
# The main checkout stays on main and clean; one worktree per task.
set -eu
name=${1:?usage: mise run start <branch>}
git check-ref-format --branch "$name" >/dev/null 2>&1 || { echo "Invalid branch name: $name" >&2; exit 1; }
root=$(git rev-parse --show-toplevel)
target="$(dirname "$root")/nexara-wt/$name"
[ ! -e "$target" ] || { echo "Worktree already exists: $target" >&2; exit 1; }
if git show-ref --verify --quiet "refs/heads/$name"; then
  echo "Branch already exists: $name" >&2
  exit 1
fi
git fetch --prune origin
git worktree add -b "$name" "$target" origin/main
echo "Worktree ready: $target"
