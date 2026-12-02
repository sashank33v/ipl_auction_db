package discord6i

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5/pgconn"
)

// Fail closed if configuration accidentally uses the core login or a role that
// inherits write access to core tables. Runtime DML permissions are enforced by PG.
func (s Store) VerifyBoundary(ctx context.Context) error {
	var safe bool
	e := s.Pool.QueryRow(ctx, `SELECT current_user=session_user AND NOT EXISTS (SELECT 1 FROM pg_roles r WHERE r.rolname=current_user AND (r.rolsuper OR r.rolcreaterole OR r.rolcreatedb OR r.rolreplication OR r.rolbypassrls)) AND NOT EXISTS (SELECT 1 FROM pg_auth_members m JOIN pg_roles r ON r.oid=m.member WHERE r.rolname=current_user) AND NOT has_schema_privilege(current_user,'public','CREATE') AND NOT has_database_privilege(current_user,current_database(),'CREATE') AND NOT EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname NOT IN ('pg_catalog','information_schema') AND n.nspname NOT LIKE 'pg_temp_%' AND n.nspname NOT LIKE 'pg_toast%' AND c.relkind IN ('r','p','v','m','f') AND NOT (n.nspname='public' AND c.relname IN ('discord6i_links','discord6i_oauth','discord6i_slots','discord6i_messages','discord6i_history','discord6i_access','discord6i_blocks','discord6i_event_cursors','discord6i_event_queue','discord6i_event_batches')) AND (has_table_privilege(current_user,c.oid,'INSERT,UPDATE,DELETE,TRUNCATE,TRIGGER') OR has_any_column_privilege(current_user,c.oid,'INSERT,UPDATE,REFERENCES') OR pg_has_role(current_user,c.relowner,'USAGE'))) AND NOT EXISTS (SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname NOT IN ('pg_catalog','information_schema') AND p.prosecdef AND has_function_privilege(current_user,p.oid,'EXECUTE'))`).Scan(&safe)
	if e != nil || !safe {
		return errors.New("restricted Discord database role required; run P1 setup (no core credentials)")
	}
	return nil
}

func (s Store) CheckP1(ctx context.Context, guild string) error {
	for _, sql := range []string{`UPDATE rooms SET name=name WHERE false`, `DELETE FROM auction_events WHERE false`, `UPDATE teams SET remaining_purse=remaining_purse WHERE false`, `UPDATE auctions SET status=status WHERE false`, `INSERT INTO bids(room_id) SELECT NULL::uuid WHERE false`} {
		tx, e := s.Pool.Begin(ctx)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, sql)
		rollback(tx)
		var pe *pgconn.PgError
		if !errors.As(e, &pe) || pe.Code != "42501" {
			return errors.New("expected core DML permission denial")
		}
	}
	slots, e := s.slots(ctx, guild)
	if e != nil {
		return e
	}
	for _, sl := range slots {
		if sl.State != "CLEANING" {
			if _, e = s.projection(ctx, sl.Room); e != nil {
				return e
			}
		}
	}
	return nil
}
