package observability

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Start uses the existing pool, performs only a bounded indexed read every 15s,
// and does not change its configuration or create any tables.
func Start(ctx context.Context, db *pgxpool.Pool) {
	start(ctx, func(c context.Context) ([]sample, error) {
		s := db.Stat()
		v := []sample{
			{"arena_db_pool_acquired", float64(s.AcquiredConns()), "gauge"}, {"arena_db_pool_idle", float64(s.IdleConns()), "gauge"}, {"arena_db_pool_total", float64(s.TotalConns()), "gauge"}, {"arena_db_pool_max", float64(s.MaxConns()), "gauge"}, {"arena_db_pool_acquires_total", float64(s.AcquireCount()), "counter"}, {"arena_db_pool_acquire_seconds_total", s.AcquireDuration().Seconds(), "counter"}, {"arena_db_pool_empty_acquires_total", float64(s.EmptyAcquireCount()), "counter"}, {"arena_db_pool_canceled_acquires_total", float64(s.CanceledAcquireCount()), "counter"}}
		var pending, failed int64
		var oldest float64
		err := db.QueryRow(c, `SELECT (SELECT count(*) FROM public.outbox_events WHERE status='PENDING'), (SELECT count(*) FROM public.outbox_events WHERE status='FAILED'), COALESCE((SELECT GREATEST(0,EXTRACT(EPOCH FROM clock_timestamp()-min(created_at))) FROM public.outbox_events WHERE status='PENDING'),0)::double precision`).Scan(&pending, &failed, &oldest)
		if err != nil {
			return nil, err
		}
		return append(v, sample{"arena_outbox_pending", float64(pending), "gauge"}, sample{"arena_outbox_failed", float64(failed), "gauge"}, sample{"arena_outbox_oldest_pending_seconds", oldest, "gauge"}), nil
	})
}
