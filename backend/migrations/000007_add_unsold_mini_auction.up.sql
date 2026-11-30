ALTER TABLE unsold_rounds DROP CONSTRAINT unsold_rounds_phase_check, DROP CONSTRAINT unsold_rounds_check;
ALTER TABLE unsold_rounds ADD COLUMN started_at timestamptz, ADD COLUMN completed_at timestamptz,
 ADD CONSTRAINT unsold_rounds_phase_check CHECK (phase IN ('NOMINATING','LOCKED','RUNNING','COMPLETED')),
 ADD CONSTRAINT unsold_rounds_lifecycle_check CHECK (
 (phase='NOMINATING' AND locked_at IS NULL AND started_at IS NULL AND completed_at IS NULL) OR
 (phase='LOCKED' AND locked_at IS NOT NULL AND started_at IS NULL AND completed_at IS NULL) OR
 (phase='RUNNING' AND locked_at IS NOT NULL AND started_at IS NOT NULL AND completed_at IS NULL) OR
 (phase='COMPLETED' AND locked_at IS NOT NULL AND started_at IS NOT NULL AND completed_at IS NOT NULL));
CREATE TABLE unsold_round_queue (
 auction_id uuid NOT NULL,
 round_number integer NOT NULL,
 room_id uuid NOT NULL,
 room_player_id uuid NOT NULL,
 position integer NOT NULL CHECK (position > 0),
 revealed_at timestamptz,
 outcome text CHECK (outcome IN ('SOLD','UNSOLD')),
 PRIMARY KEY (auction_id,round_number,room_player_id),
 UNIQUE (auction_id,round_number,position),
 FOREIGN KEY (auction_id,round_number) REFERENCES unsold_rounds(auction_id,round_number),
 FOREIGN KEY (auction_id,room_id) REFERENCES auctions(id,room_id),
 FOREIGN KEY (room_player_id,room_id) REFERENCES room_players(id,room_id),
 CHECK (outcome IS NULL OR revealed_at IS NOT NULL)
);
CREATE UNIQUE INDEX unsold_queue_one_live ON unsold_round_queue(auction_id,round_number) WHERE revealed_at IS NOT NULL AND outcome IS NULL;
