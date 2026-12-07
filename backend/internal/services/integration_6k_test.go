package services

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sashank33v/ipl_auction_db/backend/internal/database"
	"github.com/sashank33v/ipl_auction_db/backend/internal/repository"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Runs the existing authoritative 4/10-member transaction suite while two
// independent analytics workers repeatedly query the same disposable database.
func Test6KConcurrentAnalytics(t *testing.T) {
	if os.Getenv("IPL_6K_ALLOW_FIXTURES") != "1" {
		t.Skip("isolated 6K fixture required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	cfg, err := pgxpool.ParseConfig(os.Getenv("IPL_6E_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal("invalid core fixture config")
	}
	if cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Port != 5432 || !strings.HasPrefix(cfg.ConnConfig.Database, "arenaqa_6k_") || !strings.HasSuffix(cfg.ConnConfig.Database, "_test") {
		t.Fatal("unsafe fixture")
	}
	cfg.MaxConns = 10
	cfg.MinConns = 0
	core, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("core fixture pool failed")
	}
	defer core.Close()
	p, err := database.OpenAnalytics(ctx, core, os.Getenv("IPL_6K_ANALYTICS_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if p.Config().MaxConns != 2 {
		t.Fatal("analytics pool cap")
	}
	repo := repository.NewAdminAnalyticsRepository(p)
	period, err := ParseAnalyticsRange("7", "", "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	// Ensure both real queries work before the workload starts.
	if _, err = repo.Overview(ctx, period.From, period.Until); err != nil {
		t.Fatal("initial overview failed", err)
	}
	if _, err = repo.Live(ctx, repository.AnalyticsPresence{UserIDs: []string{}}); err != nil {
		t.Fatal("initial live failed", err)
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	var live, history, active atomic.Int64
	failures := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			tick := time.NewTicker(20 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-stop:
					return
				case <-ctx.Done():
					return
				case <-tick.C:
				}
				q, c := context.WithTimeout(ctx, 5*time.Second)
				if i == 0 {
					v, e := repo.Live(q, repository.AnalyticsPresence{UserIDs: []string{}})
					c()
					if e != nil {
						failures <- fmt.Errorf("live query: %w", e)
						return
					}
					if v.PoolMax != 2 || v.Discord == nil {
						failures <- fmt.Errorf("pool/Discord invariant")
						return
					}
					live.Add(1)
					if v.ActiveAuctions > 0 {
						active.Add(1)
					}
				} else {
					_, e := repo.Overview(q, period.From, period.Until)
					c()
					if e != nil {
						failures <- fmt.Errorf("overview query: %w", e)
						return
					}
					history.Add(1)
				}
			}
		}(i)
	}
	ok := t.Run("core_auction_concurrency", TestAuctionConcurrency6E)
	close(stop)
	wg.Wait()
	close(failures)
	for e := range failures {
		t.Error(e)
	}
	t.Logf("concurrent analytics: live=%d overview=%d active-auction observations=%d", live.Load(), history.Load(), active.Load())
	if !ok || live.Load() == 0 || history.Load() == 0 || active.Load() == 0 {
		t.Fatal("missing successful concurrent workload evidence")
	}
}
