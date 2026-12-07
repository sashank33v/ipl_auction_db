#!/usr/bin/env bash
# Read-only export from the known local Arena DB; no live rows/credentials copied.
set -Eeuo pipefail
umask 077
root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$root"
state="$HOME/.arena-docker-local"
if [[ -e "$state" ]]; then printf 'Already exists: %s. Preserve it; do not overwrite or delete a volume.\n' "$state" >&2; exit 1; fi
command -v docker >/dev/null; command -v python3 >/dev/null; command -v pg_dump >/dev/null
sudo -v
base=(-h /var/run/postgresql -p 5432 -d ipl_auction_arena)
readsql() { sudo -n -u postgres psql -XAt -v ON_ERROR_STOP=1 "${base[@]}" -c "$1"; }
[[ "$(readsql 'select current_database()')" == ipl_auction_arena ]]
[[ "$(readsql "select version::text||':'||dirty::text from public.schema_migrations")" == '12:false' ]]
[[ "$(readsql 'select count(*) from public.players where is_active and is_auction_eligible')" == 543 ]]
pgnum="$(readsql 'show server_version_num')"; major=$((pgnum / 10000))
[[ "$major" -ge 15 && "$major" -le 19 ]] || { echo 'Unexpected PostgreSQL major; stop.' >&2; exit 1; }
tmp="$(mktemp -d "$HOME/.arena-docker-local.tmp.XXXXXX")"
trap 'rm -rf -- "$tmp"' EXIT
mkdir -p "$tmp/init" "$tmp/media/players" "$tmp/media/portraits" "$tmp/media/discord"
dump=(sudo -n -u postgres pg_dump "${base[@]}" --no-owner --no-privileges)
"${dump[@]}" --schema-only --exclude-schema=arena_analytics --section=pre-data > "$tmp/init/schema_pre.dumptext"
"${dump[@]}" --data-only --table=public.players --table=public.schema_migrations > "$tmp/init/catalogue.dumptext"
"${dump[@]}" --schema-only --exclude-schema=arena_analytics --section=post-data > "$tmp/init/schema_post.dumptext"
cp deploy/docker/init-db.sh "$tmp/init/00-init.sh"
cp backend/analytics/migrations/000001_analytics.up.sql "$tmp/init/analytics_schema.dumptext"
cp backend/analytics/grant_runtime.sql "$tmp/init/analytics_runtime.dumptext"
cp backend/analytics/grant_discord_read.sql "$tmp/init/analytics_discord.dumptext"
# These fixture files contain only schema and public catalogue; permissions allow
# the container's postgres UID to read the mounted directory, never private env files.
chmod 755 "$tmp/init"; chmod 644 "$tmp/init/"*.dumptext; chmod 755 "$tmp/init/00-init.sh"
python3 - "$root" "$tmp" "$state" "$major" <<'PY'
import pathlib, re, secrets, shutil, sys
root, tmp, state = map(pathlib.Path, sys.argv[1:4]); major = sys.argv[4]
player_name=re.compile(r'[a-z0-9-]+\.webp\Z')
source=root/'backend/assets/players'
if not source.is_dir(): raise SystemExit('Player asset directory missing; restore authorized assets before continuing.')
count=0
for f in source.iterdir():
    if f.is_file() and player_name.fullmatch(f.name):
        dst=tmp/'media/players'/f.name; shutil.copyfile(f,dst); dst.chmod(0o644); count+=1
if count < 2: raise SystemExit('Player media copy is incomplete.')
for src, dst in [(root/'frontend-arena/assets/portraits',tmp/'media/portraits'),(root/'backend/assets/discord6i',tmp/'media/discord')]:
    if not src.is_dir(): continue
    for f in src.rglob('*'):
        if f.is_file() and re.fullmatch(r'[A-Za-z0-9_.-]+',f.name) and f.suffix.lower() in {'.png','.webp','.jpg','.jpeg','.gif'}:
            rel=f.relative_to(src)
            if any(not re.fullmatch(r'[A-Za-z0-9_.-]+', p) or p.startswith('.') for p in rel.parts): continue
            target=dst/rel; target.parent.mkdir(parents=True,exist_ok=True); shutil.copyfile(f,target); target.chmod(0o644)
for d in (tmp/'media').rglob('*'):
    if d.is_dir(): d.chmod(0o755)
(tmp/'media').chmod(0o755)
analytics_pw=secrets.token_hex(32)
(tmp/'compose.env').write_text('\n'.join([f'ARENA_LOCAL_DIR={state}',f'ARENA_PG_MAJOR={major}',f'ARENA_PG_PASSWORD={secrets.token_hex(24)}',f'ARENA_CORE_PASSWORD={secrets.token_hex(24)}',f'ARENA_DISCORD_PASSWORD={secrets.token_hex(24)}',f'ARENA_ANALYTICS_PASSWORD={analytics_pw}'])+'\n')
(tmp/'core.env').write_text('# Local fixture only. No live OAuth or SMTP credentials copied.\nARENA_ADMIN_ANALYTICS_ENABLED=true\n'+f'ARENA_ADMIN_ANALYTICS_DATABASE_URL=postgresql://arena_analytics:{analytics_pw}@postgres:5432/arena_docker?sslmode=disable\n')
(tmp/'ai.env').write_text('# Local deterministic AI only. Configure optional cloud keys privately later.\n')
(tmp/'discord-test.env').write_text('# Use a DIFFERENT disposable guild/bot. Do not copy live credentials.\nDISCORD_BOT_TOKEN=\nDISCORD_CLIENT_ID=\nDISCORD_CLIENT_SECRET=\nDISCORD_GUILD_ID=\n')
for f in tmp.glob('*.env'): f.chmod(0o600)
print(f'Prepared {count} player WebP files; PostgreSQL major {major}; no users/sessions/rooms exported.')
PY
mv -- "$tmp" "$state"
trap - EXIT
printf 'Private fixture prepared at %s\n' "$state"
