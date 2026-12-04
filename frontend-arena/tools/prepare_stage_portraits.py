#!/usr/bin/env python3
"""Copy current full-frame WebP player assets without any resampling or alpha changes.
Only the separate stage-full-v2 display directory is written. No Pillow required.
"""
import argparse, hashlib, os, re, shutil, tempfile
from pathlib import Path
p=argparse.ArgumentParser(description=__doc__)
p.add_argument('--source',type=Path,help='Override the default active player asset directory')
a=p.parse_args()
root=Path(__file__).resolve().parents[2]
src=(a.source or root/'backend/assets/players').resolve(strict=True)
dst=root/'frontend-arena/assets/portraits/stage-full-v2'
if not src.is_dir(): raise SystemExit('Player assets directory is missing')
for path in (dst.parent.parent,dst.parent,dst):
    if path.is_symlink(): raise SystemExit(f'Refusing symlink destination: {path}')
dst.mkdir(parents=True,exist_ok=True)
if src==dst.resolve(): raise SystemExit('Source and output must differ')
updated=unchanged=failed=0
for f in sorted(src.glob('*.webp')):
    if f.name=='default-avatar.webp' or not re.fullmatch(r'[a-z0-9-]+\.webp',f.name): continue
    out=dst/f.name
    tmp=None
    try:
        if not f.is_file() or out.is_symlink(): raise ValueError('Not a regular source or safe destination')
        raw=f.read_bytes()
        if len(raw)<12 or raw[:4]!=b'RIFF' or raw[8:12]!=b'WEBP': raise ValueError('Invalid WebP header')
        if out.is_file() and out.read_bytes()==raw: unchanged+=1;continue
        fd,name=tempfile.mkstemp(prefix='.stage-',dir=dst);tmp=Path(name)
        with os.fdopen(fd,'wb') as fp: fp.write(raw)
        tmp.chmod(0o644);os.replace(tmp,out);updated+=1
    except (OSError,ValueError) as err:
        failed+=1;print(f'{f.name}: {err}')
    finally:
        if tmp is not None and tmp.exists(): tmp.unlink()
print(f'Stage copies updated: {updated}; unchanged: {unchanged}; failed: {failed}. Source assets untouched.')
if failed or not updated+unchanged: raise SystemExit(1)
