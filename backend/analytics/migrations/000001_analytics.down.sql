BEGIN;
SET LOCAL lock_timeout = '2s';
DROP TABLE arena_analytics.analytics_presence_samples;
DROP TABLE arena_analytics.analytics_user_activity;
DROP TABLE arena_analytics.analytics_activity_meta;
DROP TABLE arena_analytics.schema_version;
DROP SCHEMA arena_analytics;
COMMIT;
