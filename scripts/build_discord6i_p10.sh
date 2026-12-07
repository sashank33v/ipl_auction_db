#!/usr/bin/env bash
set -euo pipefail
umask 077
cd "$(git rev-parse --show-toplevel)"
repo=$PWD
[[ $(git branch --show-current) == feature/6i-discord ]] || { echo 'STOP: wrong branch'; exit 1; }
[[ -z $(git status --porcelain) ]] || { echo 'STOP: commit reviewed changes first'; exit 1; }
commit=$(git rev-parse HEAD)
[[ $commit =~ ^[0-9a-f]{40}$ ]]
# Default outside source tree; reject paths within checkout to keep VCS metadata clean.
root=${1:-$HOME/arena-discord-releases}
mkdir -p -- "$root"
root=$(cd -- "$root" && pwd -P)
case "$root/" in "$repo/"*) echo 'STOP: release directory must be outside checkout'; exit 1;; esac
out="$root/$commit"
[[ ! -e $out && ! -L $out ]] || { echo "STOP: candidate already exists: $out"; exit 1; }
stage=$(mktemp -d "$root/.candidate.XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
unset IPL_6I_ALLOW_FIXTURES IPL_6I_TEST_DATABASE_URL
export GOTOOLCHAIN=auto
# No runtime credentials or DB fixtures are necessary for these gates.
{
  go version
  go vet ./backend/internal/discord6i ./backend/cmd/discord6i
  go build ./...
  bash scripts/test_discord6i_p9.sh
  go build -trimpath -buildvcs=true -o "$stage/arena-discord6i" ./backend/cmd/discord6i
} 2>&1 | tee "$stage/build-test.log"
go version -m "$stage/arena-discord6i" > "$stage/build-info.txt"
grep -Fq "vcs.revision=$commit" "$stage/build-info.txt"
grep -Fq 'vcs.modified=false' "$stage/build-info.txt"
[[ $(git rev-parse HEAD) == "$commit" && -z $(git status --porcelain) ]] || { echo 'STOP: source changed during build'; exit 1; }
printf 'commit=%s\nstatus=RELEASE_CANDIDATE\nschema_expected=12\n' "$commit" > "$stage/release.txt"
(cd "$stage" && sha256sum arena-discord6i build-info.txt build-test.log release.txt > SHA256SUMS)
bash scripts/verify_discord6i_p10.sh "$stage"
# GNU mv -T -n refuses overwrites; verify that the staging directory was moved.
mv -T -n -- "$stage" "$out"
[[ ! -e $stage ]] || { echo 'STOP: candidate destination occupied'; exit 1; }
trap - EXIT
printf 'PASS: release candidate built: %s\n' "$out"
echo 'NOT production approval: complete the independent live and manual acceptance gates.'
