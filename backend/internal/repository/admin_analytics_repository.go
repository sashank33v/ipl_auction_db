package repository

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type AdminAnalyticsRepository struct {
	db *pgxpool.Pool
}

func NewAdminAnalyticsRepository(db *pgxpool.Pool) *AdminAnalyticsRepository {
	return &AdminAnalyticsRepository{db: db}
}

// Internal only. Never serialize user identities to analytics clients.
type AnalyticsPresence struct {
	UserIDs     []string
	Connections int64
	Rooms       int64
}

type AnalyticsLive struct {
	AsOf               time.Time         `json:"as_of"`
	OnlineEstimate     int64             `json:"online_estimate"`
	RecentHTTPUsers    int64             `json:"recent_http_users"`
	SocketUsers        int64             `json:"socket_users"`
	SocketConnections  int64             `json:"socket_connections"`
	SocketRooms        int64             `json:"socket_rooms"`
	ActiveAuctions     int64             `json:"active_auctions"`
	WaitingAuctions    int64             `json:"waiting_auctions"`
	PausedAuctions     int64             `json:"paused_auctions"`
	RecoveringAuctions int64             `json:"recovering_auctions"`
	CompletedAuctions  int64             `json:"completed_auctions"`
	WaitingRooms       int64             `json:"waiting_rooms"`
	InProgressRooms    int64             `json:"in_progress_rooms"`
	CompletedRooms     int64             `json:"completed_rooms"`
	CancelledRooms     int64             `json:"cancelled_rooms"`
	StaleWaitingRooms  int64             `json:"stale_waiting_rooms"`
	OutboxPending      int64             `json:"outbox_pending"`
	OutboxFailed       int64             `json:"outbox_failed"`
	Discord            *AnalyticsDiscord `json:"discord,omitempty"`
	PoolMax            int32             `json:"pool_max"`
	PoolAcquired       int32             `json:"pool_acquired"`
	PoolIdle           int32             `json:"pool_idle"`
}

func (r *AdminAnalyticsRepository) Heartbeat(
	ctx context.Context, user string,
) error {
	_, err := r.db.Exec(ctx, `
        INSERT INTO arena_analytics.analytics_user_activity(
            user_id, activity_day
        )
        VALUES ($1, (now() AT TIME ZONE 'Asia/Kolkata')::date)
        ON CONFLICT (user_id, activity_day)
        DO UPDATE SET last_seen=now()
        WHERE analytics_user_activity.last_seen
              <= now() - interval '60 seconds'
    `, user)
	return err
}

func (r *AdminAnalyticsRepository) Live(
	ctx context.Context, presence AnalyticsPresence,
) (AnalyticsLive, error) {
	var out AnalyticsLive

	err := r.db.QueryRow(ctx, `
        WITH recent AS (
            SELECT DISTINCT user_id::text AS id
            FROM public.sessions
            WHERE revoked_at IS NULL
              AND expires_at > now()
              AND (
                  last_used_at >= now() - interval '2 minutes'
                  OR created_at >= now() - interval '2 minutes'
              )
        ), sockets AS (
            SELECT DISTINCT unnest($1::text[]) AS id
        ), online AS (
            SELECT id FROM recent
            UNION
            SELECT id FROM sockets
        )
        SELECT now(),
            (SELECT count(*) FROM online),
            (SELECT count(*) FROM recent),
            (SELECT count(*) FROM sockets),
            (SELECT count(*) FROM auctions WHERE status='ACTIVE'),
            (SELECT count(*) FROM auctions WHERE status='WAITING'),
            (SELECT count(*) FROM auctions WHERE status='PAUSED'),
            (SELECT count(*) FROM auctions WHERE status='RECOVERING'),
            (SELECT count(*) FROM auctions WHERE status='COMPLETED'),
            (SELECT count(*) FROM rooms WHERE status='WAITING'),
            (SELECT count(*) FROM rooms WHERE status='IN_PROGRESS'),
            (SELECT count(*) FROM rooms WHERE status='COMPLETED'),
            (SELECT count(*) FROM rooms WHERE status='CANCELLED'),
            (SELECT count(*) FROM rooms
             WHERE status='WAITING'
               AND created_at < now() - interval '24 hours'),
            (SELECT count(*) FROM outbox_events
             WHERE status='PENDING'),
            (SELECT count(*) FROM outbox_events
             WHERE status='FAILED')
    `, presence.UserIDs).Scan(
		&out.AsOf,
		&out.OnlineEstimate,
		&out.RecentHTTPUsers,
		&out.SocketUsers,
		&out.ActiveAuctions,
		&out.WaitingAuctions,
		&out.PausedAuctions,
		&out.RecoveringAuctions,
		&out.CompletedAuctions,
		&out.WaitingRooms,
		&out.InProgressRooms,
		&out.CompletedRooms,
		&out.CancelledRooms,
		&out.StaleWaitingRooms,
		&out.OutboxPending,
		&out.OutboxFailed,
	)

	if err != nil {
		return out, err
	}

	out.SocketConnections = presence.Connections
	out.SocketRooms = presence.Rooms

	stats := r.db.Stat()
	out.PoolMax = stats.MaxConns()
	out.PoolAcquired = stats.AcquiredConns()
	out.PoolIdle = stats.IdleConns()
	out.Discord = r.discordStats(ctx)

	return out, nil
}

func (r *AdminAnalyticsRepository) RecordSample(
	ctx context.Context, v AnalyticsLive,
) error {
	_, err := r.db.Exec(ctx, `
        INSERT INTO arena_analytics.analytics_presence_samples(
            sample_at, online_estimate, socket_users,
            socket_connections, active_auctions
        )
        VALUES (
            date_trunc('minute', $1::timestamptz), $2, $3, $4, $5
        )
        ON CONFLICT (sample_at) DO UPDATE SET
          online_estimate = greatest(
              analytics_presence_samples.online_estimate,
              EXCLUDED.online_estimate
          ),
          socket_users = greatest(
              analytics_presence_samples.socket_users,
              EXCLUDED.socket_users
          ),
          socket_connections = greatest(
              analytics_presence_samples.socket_connections,
              EXCLUDED.socket_connections
          ),
          active_auctions = greatest(
              analytics_presence_samples.active_auctions,
              EXCLUDED.active_auctions
          )
    `, v.AsOf, v.OnlineEstimate, v.SocketUsers,
		v.SocketConnections, v.ActiveAuctions)
	return err
}

func (r *AdminAnalyticsRepository) Overview(
	ctx context.Context, from, until time.Time,
) (json.RawMessage, error) {
	var result json.RawMessage

	err := r.db.QueryRow(ctx, `
WITH
bounds AS (
    SELECT
      ($1::timestamptz AT TIME ZONE 'Asia/Kolkata')::date AS d1,
      ($2::timestamptz AT TIME ZONE 'Asia/Kolkata')::date AS d2
),
days AS (
    SELECT b.d1+n AS day
    FROM bounds b
    CROSS JOIN LATERAL generate_series(0,b.d2-b.d1-1) AS g(n)
),
new_users AS (
    SELECT id, created_at
    FROM users WHERE created_at >= $1 AND created_at < $2
),
new_rooms AS (
    SELECT id, created_at
    FROM rooms WHERE created_at >= $1 AND created_at < $2
),
joins AS (
    SELECT user_id, room_id, joined_at
    FROM room_participants
    WHERE joined_at >= $1 AND joined_at < $2
),
started AS (
    SELECT id, room_id, started_at, completed_at
    FROM auctions
    WHERE started_at >= $1 AND started_at < $2
),
completed AS (
    SELECT id, started_at, completed_at
    FROM auctions
    WHERE completed_at >= $1 AND completed_at < $2
),
played AS (
    SELECT p.user_id, a.started_at
    FROM started a
    JOIN room_participants p ON p.room_id=a.room_id
),
bid_rows AS (
    SELECT b.id, b.created_at, b.bid_amount,
           p.user_id, t.franchise_code
    FROM bids b
    JOIN teams t ON t.id=b.team_id AND t.room_id=b.room_id
    JOIN room_participants p
      ON p.id=t.participant_id AND p.room_id=t.room_id
    WHERE b.created_at >= $1 AND b.created_at < $2
),
sales AS (
    SELECT s.id, s.acquired_at, s.purchase_price,
           t.franchise_code, p.full_name, p.country, p.role
    FROM squads s
    JOIN teams t ON t.id=s.team_id AND t.room_id=s.room_id
    JOIN room_players rp
      ON rp.id=s.room_player_id AND rp.room_id=s.room_id
    JOIN players p ON p.id=rp.player_id
    WHERE s.acquired_at >= $1 AND s.acquired_at < $2
),
selected_teams AS (
    SELECT franchise_code, created_at
    FROM teams WHERE created_at >= $1 AND created_at < $2
),
events AS (
    SELECT room_id, event_type, payload, created_at
    FROM auction_events
    WHERE created_at >= $1 AND created_at < $2
),
activity AS (
    SELECT user_id, activity_day AS day
    FROM arena_analytics.analytics_user_activity, bounds
    WHERE activity_day >= d1 AND activity_day < d2

    UNION
    SELECT user_id, (created_at AT TIME ZONE 'Asia/Kolkata')::date
    FROM sessions WHERE created_at >= $1 AND created_at < $2

    UNION
    SELECT user_id, (joined_at AT TIME ZONE 'Asia/Kolkata')::date
    FROM joins

    UNION
    SELECT user_id, (created_at AT TIME ZONE 'Asia/Kolkata')::date
    FROM bid_rows

    UNION
    SELECT p.user_id,
      (n.nominated_at AT TIME ZONE 'Asia/Kolkata')::date
    FROM unsold_nominations n
    JOIN teams t ON t.id=n.team_id AND t.room_id=n.room_id
    JOIN room_participants p
      ON p.id=t.participant_id AND p.room_id=t.room_id
    WHERE n.nominated_at >= $1 AND n.nominated_at < $2

    UNION
    SELECT p.user_id,
      (e.created_at AT TIME ZONE 'Asia/Kolkata')::date
    FROM events e
    JOIN room_participants p
      ON p.room_id=e.room_id
     AND p.id::text=e.payload->>'participant_id'
    WHERE e.event_type IN (
        'SKIP_VOTE_CAST','SKIP_VOTE_CANCELLED'
    )
),
active_users AS (
    SELECT user_id, count(*) AS active_days
    FROM activity GROUP BY user_id
),
samples AS (
    SELECT *
    FROM arena_analytics.analytics_presence_samples
    WHERE sample_at >= $1 AND sample_at < $2
),
cohort AS (
    SELECT u.id,
        EXISTS (
            SELECT 1 FROM joins j WHERE j.user_id=u.id
        ) AS joined,
        EXISTS (
            SELECT 1 FROM played p WHERE p.user_id=u.id
        ) AS played,
        EXISTS (
            SELECT 1 FROM bid_rows b WHERE b.user_id=u.id
        ) AS bid
    FROM new_users u
),
d1_eligible AS (
    SELECT id,
        (created_at AT TIME ZONE 'Asia/Kolkata')::date+1
            AS return_day
    FROM new_users
    WHERE (created_at AT TIME ZONE 'Asia/Kolkata')::date
          > (
            SELECT (installed_at AT TIME ZONE 'Asia/Kolkata')::date
            FROM arena_analytics.analytics_activity_meta
          )
      AND (created_at AT TIME ZONE 'Asia/Kolkata')::date+1
          < (now() AT TIME ZONE 'Asia/Kolkata')::date
      AND (created_at AT TIME ZONE 'Asia/Kolkata')::date+1
          < (SELECT d2 FROM bounds)
),
daily_activity AS (
    SELECT day, count(*) AS n FROM activity GROUP BY day
),
daily_users AS (
    SELECT (created_at AT TIME ZONE 'Asia/Kolkata')::date AS day,
           count(*) AS n
    FROM new_users GROUP BY 1
),
daily_rooms AS (
    SELECT (created_at AT TIME ZONE 'Asia/Kolkata')::date AS day,
           count(*) AS n
    FROM new_rooms GROUP BY 1
),
daily_joins AS (
    SELECT (joined_at AT TIME ZONE 'Asia/Kolkata')::date AS day,
           count(DISTINCT user_id) AS n
    FROM joins GROUP BY 1
),
daily_played AS (
    SELECT (started_at AT TIME ZONE 'Asia/Kolkata')::date AS day,
           count(DISTINCT user_id) AS n
    FROM played GROUP BY 1
),
daily_bids AS (
    SELECT (created_at AT TIME ZONE 'Asia/Kolkata')::date AS day,
           count(*) AS n
    FROM bid_rows GROUP BY 1
),
daily_sales AS (
    SELECT (acquired_at AT TIME ZONE 'Asia/Kolkata')::date AS day,
           count(*) AS n
    FROM sales GROUP BY 1
),
daily_completed AS (
    SELECT (completed_at AT TIME ZONE 'Asia/Kolkata')::date AS day,
           count(*) AS n
    FROM completed GROUP BY 1
),
daily_peak AS (
    SELECT (sample_at AT TIME ZONE 'Asia/Kolkata')::date AS day,
           max(online_estimate) AS n
    FROM samples GROUP BY 1
),
franchises(code,name) AS (
    VALUES
      ('CSK','Chennai Super Kings'),
      ('DC','Delhi Capitals'),
      ('GT','Gujarat Titans'),
      ('KKR','Kolkata Knight Riders'),
      ('LSG','Lucknow Super Giants'),
      ('MI','Mumbai Indians'),
      ('PBKS','Punjab Kings'),
      ('RR','Rajasthan Royals'),
      ('RCB','Royal Challengers Bengaluru'),
      ('SRH','Sunrisers Hyderabad')
),
team_counts AS (
    SELECT franchise_code, count(*) AS n
    FROM selected_teams GROUP BY franchise_code
),
bid_counts AS (
    SELECT franchise_code, count(*) AS n
    FROM bid_rows GROUP BY franchise_code
),
sale_counts AS (
    SELECT franchise_code, count(*) AS n,
           sum(purchase_price) AS spent
    FROM sales GROUP BY franchise_code
)
SELECT jsonb_build_object(
    'as_of', now(),
    'tracking_since', (
        SELECT installed_at FROM arena_analytics.analytics_activity_meta
    ),

    'registered_total', (SELECT count(*) FROM users),
    'new_users', (SELECT count(*) FROM new_users),
    'observed_active_users', (SELECT count(*) FROM active_users),
    'returning_active_users', (
        SELECT count(*) FROM active_users a
        JOIN users u ON u.id=a.user_id
        WHERE u.created_at < $1
    ),
    'repeat_active_users', (
        SELECT count(*) FROM active_users WHERE active_days>=2
    ),

    'rooms_created', (SELECT count(*) FROM new_rooms),
    'rooms_total', (SELECT count(*) FROM rooms),
    'room_joins', (SELECT count(*) FROM joins),
    'joined_users', (SELECT count(DISTINCT user_id) FROM joins),
    'played_users', (SELECT count(DISTINCT user_id) FROM played),
    'bidder_users', (SELECT count(DISTINCT user_id) FROM bid_rows),

    'auctions_started', (SELECT count(*) FROM started),
    'auctions_completed', (SELECT count(*) FROM completed),
    'started_cohort_completed', (
        SELECT count(*) FROM started WHERE completed_at < $2
    ),
    'average_duration_seconds', (
        SELECT round(avg(extract(epoch FROM completed_at-started_at)),2)
        FROM completed WHERE started_at IS NOT NULL
    ),

    'accepted_bids', (SELECT count(*) FROM bid_rows),
    'players_sold', (SELECT count(*) FROM sales),
    'total_purchase_value_cr', (
        SELECT coalesce(sum(purchase_price),0)::text FROM sales
    ),
    'average_purchase_price_cr', (
        SELECT round(avg(purchase_price),2)::text FROM sales
    ),
    'unsold_settlements', (
        SELECT count(*) FROM events WHERE event_type='PLAYER_UNSOLD'
    ),
    'skip_votes', (
        SELECT count(*) FROM events WHERE event_type='SKIP_VOTE_CAST'
    ),
    'skip_cancellations', (
        SELECT count(*) FROM events WHERE event_type='SKIP_VOTE_CANCELLED'
    ),
    'mini_auctions_completed', (
        SELECT count(*) FROM events
        WHERE event_type='UNSOLD_ROUND_COMPLETED'
    ),

    'sampled_peak_online', (SELECT max(online_estimate) FROM samples),
    'sampled_peak_socket_users', (SELECT max(socket_users) FROM samples),
    'sampled_peak_connections', (SELECT max(socket_connections) FROM samples),
    'sampled_peak_active_auctions', (SELECT max(active_auctions) FROM samples),
    'presence_sample_count', (SELECT count(*) FROM samples),

    'cohort', (
        SELECT jsonb_build_object(
            'registered',count(*),
            'joined',count(*) FILTER (WHERE joined),
            'played',count(*) FILTER (WHERE joined AND played),
            'bid',count(*) FILTER (WHERE joined AND played AND bid)
        ) FROM cohort
    ),

    'd1_eligible', (SELECT count(*) FROM d1_eligible),
    'd1_returned', (
        SELECT count(*) FROM d1_eligible e
        WHERE EXISTS (
            SELECT 1 FROM activity a
            WHERE a.user_id=e.id AND a.day=e.return_day
        )
    ),

    'daily', (
        SELECT coalesce(jsonb_agg(
            jsonb_build_object(
                'date',d.day,
                'active_users',coalesce(a.n,0),
                'new_users',coalesce(u.n,0),
                'rooms_created',coalesce(r.n,0),
                'joined_users',coalesce(j.n,0),
                'played_users',coalesce(p.n,0),
                'accepted_bids',coalesce(b.n,0),
                'players_sold',coalesce(s.n,0),
                'completed_auctions',coalesce(c.n,0),
                'peak_online',pk.n
            ) ORDER BY d.day
        ),'[]'::jsonb)
        FROM days d
        LEFT JOIN daily_activity a ON a.day=d.day
        LEFT JOIN daily_users u ON u.day=d.day
        LEFT JOIN daily_rooms r ON r.day=d.day
        LEFT JOIN daily_joins j ON j.day=d.day
        LEFT JOIN daily_played p ON p.day=d.day
        LEFT JOIN daily_bids b ON b.day=d.day
        LEFT JOIN daily_sales s ON s.day=d.day
        LEFT JOIN daily_completed c ON c.day=d.day
        LEFT JOIN daily_peak pk ON pk.day=d.day
    ),

    'franchises', (
        SELECT coalesce(jsonb_agg(
            jsonb_build_object(
                'code',f.code,
                'name',f.name,
                'selections',coalesce(t.n,0),
                'bids',coalesce(b.n,0),
                'purchases',coalesce(s.n,0),
                'spent_cr',coalesce(s.spent,0)::text
            ) ORDER BY coalesce(t.n,0) DESC,f.code
        ),'[]'::jsonb)
        FROM franchises f
        LEFT JOIN team_counts t ON t.franchise_code=f.code
        LEFT JOIN bid_counts b ON b.franchise_code=f.code
        LEFT JOIN sale_counts s ON s.franchise_code=f.code
    ),

    'top_purchases', (
        SELECT coalesce(jsonb_agg(
            jsonb_build_object(
                'player',full_name,
                'country',country,
                'role',role,
                'franchise',franchise_code,
                'price_cr',purchase_price::text
            ) ORDER BY purchase_price DESC, acquired_at, id
        ),'[]'::jsonb)
        FROM (
            SELECT * FROM sales
            ORDER BY purchase_price DESC,acquired_at,id
            LIMIT 10
        ) top_sales
    )
)
    `, from, until).Scan(&result)

	return result, err
}

// Discord figures are optional; an absent or unavailable companion is not zero usage.
type AnalyticsDiscord struct {
	ActiveLinks         int64 `json:"active_links"`
	ReadySlots          int64 `json:"ready_slots"`
	ProvisioningSlots   int64 `json:"provisioning_slots"`
	CleaningSlots       int64 `json:"cleaning_slots"`
	ArchivedSlots       int64 `json:"archived_slots"`
	ArchivedGenerations int64 `json:"archived_generations"`
	PendingCommentary   int64 `json:"pending_commentary"`
}

func (r *AdminAnalyticsRepository) discordStats(ctx context.Context) *AnalyticsDiscord {
	var available bool
	// All names are static. Missing relations or grants leave this section unavailable.
	err := r.db.QueryRow(ctx, `SELECT
      to_regclass('public.discord6i_links') IS NOT NULL AND
      to_regclass('public.discord6i_slots') IS NOT NULL AND
      to_regclass('public.discord6i_history') IS NOT NULL AND
      to_regclass('public.discord6i_event_queue') IS NOT NULL`).Scan(&available)
	if err != nil || !available {
		return nil
	}
	var v AnalyticsDiscord
	err = r.db.QueryRow(ctx, `SELECT
      (SELECT count(*) FROM public.discord6i_links WHERE active),
      (SELECT count(*) FROM public.discord6i_slots WHERE state='READY'),
      (SELECT count(*) FROM public.discord6i_slots WHERE state='PROVISIONING'),
      (SELECT count(*) FROM public.discord6i_slots WHERE state='CLEANING'),
      (SELECT count(*) FROM public.discord6i_slots WHERE state='ARCHIVED'),
      (SELECT count(*) FROM public.discord6i_history),
      (SELECT count(*) FROM public.discord6i_event_queue WHERE delivered_at IS NULL)`).Scan(&v.ActiveLinks, &v.ReadySlots, &v.ProvisioningSlots, &v.CleaningSlots, &v.ArchivedSlots, &v.ArchivedGenerations, &v.PendingCommentary)
	if err != nil {
		return nil
	}
	return &v
}

// Bounded pruning; no core tables are ever written. Retention is 120 days.
func (r *AdminAnalyticsRepository) Prune(ctx context.Context) error {
	_, err := r.db.Exec(ctx, `DELETE FROM arena_analytics.analytics_presence_samples WHERE sample_at IN
       (SELECT sample_at FROM arena_analytics.analytics_presence_samples WHERE sample_at < now()-interval '120 days' LIMIT 5000)`)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(ctx, `DELETE FROM arena_analytics.analytics_user_activity WHERE (user_id,activity_day) IN
       (SELECT a.user_id,a.activity_day FROM arena_analytics.analytics_user_activity a
        WHERE a.activity_day < (now() AT TIME ZONE 'Asia/Kolkata')::date-120
           OR NOT EXISTS (SELECT 1 FROM public.users u WHERE u.id=a.user_id) LIMIT 5000)`)
	return err
}
