package database

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// OpenAnalytics never changes core pool settings. No credentials appear in errors.
func OpenAnalytics(ctx context.Context, core *pgxpool.Pool, dsn string) (*pgxpool.Pool, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, errors.New("analytics DSN missing")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("invalid analytics DSN")
	}
	cfg.MaxConns = 2
	cfg.MinConns = 0
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.ConnConfig.ConnectTimeout = 3 * time.Second
	cfg.ConnConfig.RuntimeParams["search_path"] = "pg_catalog,public"
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = "4000"
	cfg.ConnConfig.RuntimeParams["lock_timeout"] = "500"
	q, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(q, cfg)
	if err != nil {
		return nil, errors.New("analytics pool unavailable")
	}
	ok := false
	defer func() {
		if !ok {
			pool.Close()
		}
	}()
	var coreDB, coreAddr, coreUser, analyticsDB, analyticsAddr, analyticsUser string
	var corePort, analyticsPort int
	const identity = `SELECT current_database()::text,coalesce(inet_server_addr()::text,'local'),coalesce(inet_server_port(),0),current_user::text`
	if core.QueryRow(q, identity).Scan(&coreDB, &coreAddr, &corePort, &coreUser) != nil || pool.QueryRow(q, identity).Scan(&analyticsDB, &analyticsAddr, &analyticsPort, &analyticsUser) != nil {
		return nil, errors.New("analytics database identity unavailable")
	}
	if coreDB != analyticsDB || coreAddr != analyticsAddr || corePort != analyticsPort || coreUser == analyticsUser {
		return nil, errors.New("analytics must use same database with separate role and endpoint")
	}
	var unsafe bool
	if pool.QueryRow(q, `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname=current_user AND (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls))
       OR EXISTS (SELECT 1 FROM pg_auth_members m JOIN pg_roles r ON r.oid=m.member WHERE r.rolname=current_user)
       OR EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind IN ('r','p','v','m','f') AND
          (has_table_privilege(c.oid,'INSERT,UPDATE,DELETE,TRUNCATE,TRIGGER,REFERENCES') OR has_any_column_privilege(c.oid,'INSERT,UPDATE,REFERENCES')))
       OR has_column_privilege('public.users','password_hash','SELECT')
       OR has_column_privilege('public.users','email','SELECT')
       OR has_column_privilege('public.sessions','token_hash','SELECT')
       OR has_schema_privilege('arena_analytics','CREATE')
       OR has_schema_privilege('public','CREATE')`).Scan(&unsafe) != nil || unsafe {
		return nil, errors.New("analytics role is overprivileged or schema unavailable")
	}
	var version int
	if pool.QueryRow(q, `SELECT version FROM arena_analytics.schema_version`).Scan(&version) != nil || version != 1 {
		return nil, errors.New("analytics migration version 1 required")
	}
	ok = true
	return pool, nil
}
