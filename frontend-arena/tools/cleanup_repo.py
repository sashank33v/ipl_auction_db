#!/usr/bin/env python3
"""Remove obsolete phase docs from the worktree (backup to home), and ignore local generated media.
No git add, rm, reset, commit, push, or deletion of player media. Dry run is default.
"""
import argparse, pathlib, subprocess, shutil, tempfile
p=argparse.ArgumentParser(description=__doc__)
p.add_argument('--apply', action='store_true')
p.add_argument('--local-player-assets', action='store_true', help='also ignore the active player asset directory; must be provisioned separately for fresh clones')
a=p.parse_args()
root=pathlib.Path(subprocess.check_output(['git','rev-parse','--show-toplevel'],text=True).strip()).resolve()
if pathlib.Path(__file__).resolve().parents[2]!=root: raise SystemExit('Run the copy installed in the Arena repository.')
front=root/'frontend-arena'
if not (front/'README.md').is_file(): raise SystemExit('Install consolidated frontend README first.')
names=['F2_APPLY_README.md',*[f'F{i}_README.md' for i in range(2,10)]]
docs=[d/n for d in (root,front) for n in names if (d/n).is_file() and not (d/n).is_symlink()]
patterns=['/backend/assets/players_enhanced/','/backend/assets/players_original_*/','/backend/assets/players.symlink-backup-*','/frontend-arena/assets/portraits/','/frontend-arena/tests/test-output.txt']
if a.local_player_assets: patterns.insert(0,'/backend/assets/players/')
ignore=root/'.gitignore'
if ignore.is_symlink(): raise SystemExit('Refusing to modify symlink .gitignore.')
old=ignore.read_text() if ignore.exists() else ''
new=[v for v in patterns if v not in old.splitlines()]
print('Repository:',root)
print('Phase docs to move outside repo:',*[str(f.relative_to(root)) for f in docs],sep='\n  ')
print('Ignore entries to append:',*new,sep='\n  ')
tracked=subprocess.check_output(['git','ls-files','-z','--','backend/assets/players','backend/assets/players_enhanced','backend/assets/players_original_*','backend/assets/players.symlink-backup-*','frontend-arena/assets/portraits','frontend-arena/tests/test-output.txt']).split(b'\0')
tracked=[x.decode(errors='replace') for x in tracked if x]
print(f'Tracked matching asset/test paths: {len(tracked)}. Ignore rules will NOT untrack these.')
if tracked: print('First tracked paths:',*tracked[:10],sep='\n  ')
if not a.apply:
 print('Dry run only; use --apply when ready.'); raise SystemExit(0)
if not docs and not new:
 print('Cleanup already applied; no changes needed.'); raise SystemExit(0)
backup=pathlib.Path(tempfile.mkdtemp(prefix='arena-f10-cleanup-',dir=pathlib.Path.home()))
if ignore.exists(): shutil.copy2(ignore,backup/'.gitignore.before')
else: (backup/'gitignore-was-absent').touch()
for f in docs:
 dst=backup/f.relative_to(root);dst.parent.mkdir(parents=True,exist_ok=True);shutil.move(str(f),str(dst))
if new: ignore.write_text(old.rstrip('\n')+'\n\n# ARENA local media and generated artifacts (provision separately)\n'+'\n'.join(new)+'\n')
print('Backup:',backup)
print('Cleanup complete. No asset files or Git index entries changed. Review git status before staging.')
