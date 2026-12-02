-- Discord metadata only. No core auction writes or changes to existing tables.
CREATE TABLE discord6i_links (
 user_id uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
 discord_id text UNIQUE NOT NULL CHECK (discord_id ~ '^[0-9]{17,20}$'),
 linked_at timestamptz NOT NULL DEFAULT now(),
 active boolean NOT NULL DEFAULT true
);
CREATE TABLE discord6i_oauth (
 state_hash text PRIMARY KEY, user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 session_hash text NOT NULL UNIQUE, expires_at timestamptz NOT NULL
);
CREATE INDEX discord6i_oauth_expiry ON discord6i_oauth(expires_at);
CREATE TABLE discord6i_slots (
 host_id uuid NOT NULL REFERENCES users(id), slot smallint NOT NULL CHECK (slot BETWEEN 1 AND 2),
 room_id uuid NOT NULL UNIQUE, generation uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
 guild_id text NOT NULL, state text NOT NULL CHECK (state IN ('PROVISIONING','READY','ARCHIVED','CLEANING')),
 next_room_id uuid UNIQUE, category_id text, channels jsonb NOT NULL DEFAULT '{}'::jsonb,
 last_error text, updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(host_id,slot), CHECK ((state='CLEANING')=(next_room_id IS NOT NULL))
);
-- Room IDs deliberately retained after room deletion so private channels can be retired.
CREATE TABLE discord6i_messages (
 generation uuid NOT NULL REFERENCES discord6i_slots(generation) ON DELETE CASCADE,
 key text NOT NULL, channel_id text NOT NULL, message_id text NOT NULL, digest text NOT NULL,
 PRIMARY KEY(generation,key)
);
CREATE TABLE discord6i_history (
 generation uuid PRIMARY KEY, host_id uuid NOT NULL, room_id uuid NOT NULL, guild_id text NOT NULL,
 archived_at timestamptz NOT NULL DEFAULT now(), summary jsonb NOT NULL DEFAULT '{}'::jsonb
);
CREATE TABLE discord6i_access (
 generation uuid NOT NULL REFERENCES discord6i_slots(generation) ON DELETE CASCADE,
 discord_id text NOT NULL, PRIMARY KEY(generation,discord_id)
);
CREATE TABLE discord6i_blocks (
 room_id uuid NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
 user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 PRIMARY KEY(room_id,user_id)
);
