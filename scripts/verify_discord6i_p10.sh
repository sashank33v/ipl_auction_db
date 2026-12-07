#!/usr/bin/env bash
set -euo pipefail
[[ $# == 1 ]] || { echo 'Usage: verify_discord6i_p10.sh RELEASE_DIR'; exit 2; }
cd -- "$1"
for f in arena-discord6i build-info.txt build-test.log release.txt SHA256SUMS; do
  [[ -f $f && ! -L $f ]] || { echo "STOP: missing or nonregular file: $f"; exit 1; }
done
[[ -x arena-discord6i ]]
# Exact expected paths and one digest each. Never follow attacker-supplied manifest paths.
python3 - <<'PY'
import pathlib,re
expected={'arena-discord6i','build-info.txt','build-test.log','release.txt'}
lines=pathlib.Path('SHA256SUMS').read_text().splitlines()
parsed=[re.fullmatch(r'[0-9a-f]{64}  ([a-zA-Z0-9.-]+)',s) for s in lines]
if len(lines)!=4 or not all(parsed) or {m[1] for m in parsed}!=expected:
    raise SystemExit('STOP: unexpected manifest contents')
release=pathlib.Path('release.txt').read_text()
if not re.fullmatch(r'commit=[0-9a-f]{40}\nstatus=RELEASE_CANDIDATE\nschema_expected=12\n',release):
    raise SystemExit('STOP: invalid release metadata')
PY
sha256sum --strict -c SHA256SUMS
commit=$(sed -n 's/^commit=//p' release.txt)
grep -Fq "vcs.revision=$commit" build-info.txt
grep -Fq 'vcs.modified=false' build-info.txt
echo "PASS: candidate integrity for $commit (checksum, not a cryptographic signature)"
