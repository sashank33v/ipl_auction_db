-- Independent additive auth migration. Run as the core schema owner, not the Discord role.
-- Stop if the existing database has case-insensitive duplicate emails.
BEGIN;
SET LOCAL lock_timeout = '5s';
CREATE UNIQUE INDEX IF NOT EXISTS arena_auth_email_ci_uq ON users (lower(email));
CREATE TABLE IF NOT EXISTS arena_auth_google (
    subject text PRIMARY KEY CHECK (length(subject) BETWEEN 1 AND 255),
    user_id uuid NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    linked_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS arena_auth_flow (
    state_hash text PRIMARY KEY,
    browser_hash text NOT NULL,
    nonce text NOT NULL,
    verifier text NOT NULL,
    link_user_id uuid REFERENCES users(id) ON DELETE CASCADE,
    link_session_hash text NOT NULL DEFAULT '',
    expires_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS arena_auth_flow_expiry ON arena_auth_flow(expires_at);
CREATE TABLE IF NOT EXISTS arena_auth_google_pending (
    token_hash text PRIMARY KEY,
    subject text NOT NULL,
    email text NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS arena_auth_google_pending_expiry ON arena_auth_google_pending(expires_at);
CREATE TABLE IF NOT EXISTS arena_auth_reset (
    token_hash text PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    used_at timestamptz
);
CREATE INDEX IF NOT EXISTS arena_auth_reset_user_created ON arena_auth_reset(user_id, created_at DESC);
COMMIT;
