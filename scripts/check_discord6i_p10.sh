#!/usr/bin/env bash
set -euo pipefail
[[ $# == 2 && $2 =~ ^[1-9][0-9]*$ ]] || { echo 'Usage: check_discord6i_p10.sh RELEASE_DIR COMPANION_PID'; exit 2; }
release=$(cd -- "$1" && pwd -P)
pid=$2
cd "$(git rev-parse --show-toplevel)"
bash scripts/verify_discord6i_p10.sh "$release"
commit=$(sed -n 's/^commit=//p' "$release/release.txt")
[[ $(git rev-parse HEAD) == "$commit" && -z $(git status --porcelain) ]] || { echo 'STOP: runtime checkout differs from release commit'; exit 1; }
# Linux /proc: require exact binary path and content, and expected working directory.
check_process() {
  [[ $(readlink -f "/proc/$pid/exe") == "$release/arena-discord6i" ]] || { echo 'STOP: PID is not the selected candidate'; exit 1; }
  cmp -s "/proc/$pid/exe" "$release/arena-discord6i" || { echo 'STOP: running binary differs'; exit 1; }
  [[ $(readlink -f "/proc/$pid/cwd") == "$PWD" ]] || { echo 'STOP: companion working directory differs'; exit 1; }
}
check_process
export DISCORD6I_CHECK_BINARY="$release/arena-discord6i"
bash scripts/check_discord6i_p89.sh
check_process
bash scripts/verify_discord6i_p10.sh "$release"
echo 'PASS: P10 candidate identity, checksum and live infrastructure gate.'
echo 'NOT production approval: review P8/P9 acceptance matrix, failure history, deployment isolation and rollback rehearsal.'
