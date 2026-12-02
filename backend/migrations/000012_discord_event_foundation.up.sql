-- Companion-owned durable event journal. No changes to core tables.
CREATE TABLE discord6i_event_cursors (
 generation uuid NOT NULL REFERENCES discord6i_slots(generation) ON DELETE CASCADE,
 auction_id uuid NOT NULL, last_sequence bigint NOT NULL DEFAULT 0 CHECK(last_sequence >= 0),
 PRIMARY KEY(generation,auction_id)
);
CREATE TABLE discord6i_event_queue (
 generation uuid NOT NULL, auction_id uuid NOT NULL, sequence bigint NOT NULL CHECK(sequence > 0),
 event_id uuid NOT NULL, event_type text NOT NULL, payload jsonb NOT NULL,
 line text NOT NULL, captured_at timestamptz NOT NULL DEFAULT now(), delivered_at timestamptz,
 PRIMARY KEY(generation,auction_id,sequence), UNIQUE(generation,event_id),
 FOREIGN KEY(generation,auction_id) REFERENCES discord6i_event_cursors(generation,auction_id) ON DELETE CASCADE
);
CREATE INDEX discord6i_event_pending ON discord6i_event_queue(generation,auction_id,sequence) WHERE delivered_at IS NULL;
CREATE TABLE discord6i_event_batches (
 generation uuid NOT NULL, auction_id uuid NOT NULL, first_sequence bigint NOT NULL, last_sequence bigint NOT NULL,
 channel_id text NOT NULL, body text NOT NULL, attempted_at timestamptz, message_id text,
 PRIMARY KEY(generation,auction_id,first_sequence), CHECK(last_sequence>=first_sequence),
 FOREIGN KEY(generation,auction_id) REFERENCES discord6i_event_cursors(generation,auction_id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX discord6i_one_pending_batch ON discord6i_event_batches(generation,auction_id) WHERE message_id IS NULL;
