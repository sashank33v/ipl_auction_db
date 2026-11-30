CREATE TABLE unsold_rounds (
    auction_id uuid NOT NULL REFERENCES auctions(id),
    round_number integer NOT NULL CHECK (round_number >= 2),
    phase text NOT NULL CHECK (phase IN ('NOMINATING','LOCKED')),
    opened_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    locked_at timestamptz,
    PRIMARY KEY (auction_id, round_number),
    CHECK ((phase = 'LOCKED') = (locked_at IS NOT NULL))
);
