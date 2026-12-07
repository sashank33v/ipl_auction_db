BEGIN;
SET LOCAL lock_timeout = '2s';
SET LOCAL statement_timeout = '15s';
CREATE SCHEMA arena_analytics;
REVOKE ALL ON SCHEMA arena_analytics FROM PUBLIC;
CREATE TABLE arena_analytics.schema_version (
    version integer PRIMARY KEY CHECK (version = 1),
    installed_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO arena_analytics.schema_version(version) VALUES (1);

CREATE TABLE arena_analytics.analytics_activity_meta (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    installed_at timestamptz NOT NULL DEFAULT now()
);

INSERT INTO arena_analytics.analytics_activity_meta(singleton) VALUES (true);

CREATE TABLE arena_analytics.analytics_user_activity (
    user_id uuid NOT NULL,
    activity_day date NOT NULL,
    first_seen timestamptz NOT NULL DEFAULT now(),
    last_seen timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, activity_day),
    CHECK (last_seen >= first_seen)
);

CREATE INDEX idx_analytics_activity_day
    ON arena_analytics.analytics_user_activity(activity_day, user_id);

CREATE TABLE arena_analytics.analytics_presence_samples (
    sample_at timestamptz PRIMARY KEY,
    online_estimate bigint NOT NULL CHECK (online_estimate >= 0),
    socket_users bigint NOT NULL CHECK (socket_users >= 0),
    socket_connections bigint NOT NULL CHECK (socket_connections >= 0),
    active_auctions bigint NOT NULL CHECK (active_auctions >= 0)
);

COMMIT;
