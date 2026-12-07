#!/usr/bin/env bash
# Invoked by the official postgres entrypoint, only on an empty Docker volume.
set -Eeuo pipefail
[[ "$POSTGRES_DB" == arena_docker && "$POSTGRES_USER" == postgres ]]
: "${ARENA_ANALYTICS_PASSWORD:?analytics fixture password missing}"
[[ "$ARENA_ANALYTICS_PASSWORD" =~ ^[0-9a-f]{64}$ ]]
psql_local() { psql -X -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" "$@"; }
# Files use .dumptext extension so the image does not automatically execute twice.
for part in schema_pre catalogue schema_post; do
  psql_local -f "/docker-entrypoint-initdb.d/$part.dumptext"
done
psql_local -v core_pw="$ARENA_CORE_PASSWORD" -v discord_pw="$ARENA_DISCORD_PASSWORD" <<'SQL'
CREATE ROLE arena_core LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD :'core_pw';
CREATE ROLE arena_discord LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD :'discord_pw';
REVOKE ALL ON DATABASE arena_docker FROM PUBLIC;
GRANT CONNECT ON DATABASE arena_docker TO arena_core, arena_discord;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
GRANT USAGE ON SCHEMA public TO arena_core, arena_discord;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO arena_core;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO arena_core;
GRANT EXECUTE ON ALL FUNCTIONS IN SCHEMA public TO arena_core;
GRANT SELECT ON public.rooms,public.room_participants,public.teams,public.players,public.room_players,public.auctions,public.bids,public.squads,public.auction_events TO arena_discord;
GRANT SELECT (id,username) ON public.users TO arena_discord;
GRANT SELECT (user_id,token_hash,revoked_at,expires_at) ON public.sessions TO arena_discord;
-- Use exact table grants for all installed Discord metadata and unsold projections.
SELECT format('GRANT SELECT ON TABLE %I.%I TO arena_discord;', schemaname, tablename)
FROM pg_tables WHERE schemaname='public' AND tablename LIKE 'unsold\_%' ESCAPE '\' \gexec
SELECT format('GRANT SELECT,INSERT,UPDATE,DELETE ON TABLE %I.%I TO arena_discord;', schemaname, tablename)
FROM pg_tables WHERE schemaname='public' AND tablename LIKE 'discord6i\_%' ESCAPE '\' \gexec
SELECT format('GRANT USAGE,SELECT ON SEQUENCE %I.%I TO arena_discord;', schemaname, sequencename)
FROM pg_sequences WHERE schemaname='public' AND sequencename LIKE 'discord6i\_%' ESCAPE '\' \gexec
SELECT format('REVOKE EXECUTE ON FUNCTION %s FROM PUBLIC;', p.oid::regprocedure)
FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND p.prosecdef \gexec
DO $$ BEGIN
 IF (SELECT count(*) FROM public.players WHERE is_active AND is_auction_eligible) <> 543 THEN RAISE EXCEPTION 'Expected 543 eligible players'; END IF;
 IF NOT EXISTS (SELECT 1 FROM public.schema_migrations WHERE version=12 AND NOT dirty) THEN RAISE EXCEPTION 'Expected migration 12, clean'; END IF;
 IF EXISTS (SELECT 1 FROM public.users) OR EXISTS (SELECT 1 FROM public.rooms) THEN RAISE EXCEPTION 'Fixture must be empty of users and rooms'; END IF;
 IF NOT EXISTS (SELECT 1 FROM pg_trigger t JOIN pg_proc p ON p.oid=t.tgfoid WHERE t.tgrelid='public.players'::regclass AND p.proname='protect_master_players' AND NOT t.tgisinternal AND t.tgenabled IN ('O','A')) THEN RAISE EXCEPTION 'Player protection missing'; END IF;
END $$;
SQL

# Install analytics separately from the core migration ledger (fresh fixture only).
psql_local -f /docker-entrypoint-initdb.d/analytics_schema.dumptext
psql_local <<'SQL'
\getenv analytics_pw ARENA_ANALYTICS_PASSWORD
CREATE ROLE arena_analytics LOGIN NOINHERIT NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD :'analytics_pw';
GRANT CONNECT ON DATABASE arena_docker TO arena_analytics;
SQL
psql_local -v analytics_role=arena_analytics -f /docker-entrypoint-initdb.d/analytics_runtime.dumptext
psql_local -v analytics_role=arena_analytics -f /docker-entrypoint-initdb.d/analytics_discord.dumptext
psql_local <<'SQL'
DO $$ BEGIN
 IF (SELECT count(*) FROM arena_analytics.schema_version WHERE version=1) <> 1 THEN RAISE EXCEPTION 'Analytics migration missing'; END IF;
 IF NOT has_database_privilege('arena_analytics','arena_docker','CONNECT') OR NOT has_table_privilege('arena_analytics','arena_analytics.analytics_user_activity','INSERT') THEN RAISE EXCEPTION 'Analytics grants missing'; END IF;
 IF has_schema_privilege('arena_analytics','public','CREATE') OR has_schema_privilege('arena_analytics','arena_analytics','CREATE') OR has_table_privilege('arena_analytics','public.users','UPDATE') OR has_column_privilege('arena_analytics','public.users','password_hash','SELECT') OR has_column_privilege('arena_analytics','public.users','email','SELECT') OR has_column_privilege('arena_analytics','public.sessions','token_hash','SELECT') THEN RAISE EXCEPTION 'Analytics role overprivileged'; END IF;
END $$;
SQL

# Readiness marker is written only after every restore and guard succeeds.
touch "$PGDATA/.arena-fixture-ready"
