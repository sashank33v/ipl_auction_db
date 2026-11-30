-- Refuse destructive rollback after a mini-auction has started.
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM unsold_rounds WHERE phase IN ('RUNNING','COMPLETED')) OR EXISTS(SELECT 1 FROM unsold_round_queue) THEN
  RAISE EXCEPTION 'Mini-auction history exists; restore a backup instead of rolling back';
 END IF;
END $$;
DROP TABLE unsold_round_queue;
ALTER TABLE unsold_rounds DROP CONSTRAINT unsold_rounds_lifecycle_check, DROP CONSTRAINT unsold_rounds_phase_check,
 DROP COLUMN started_at, DROP COLUMN completed_at,
 ADD CONSTRAINT unsold_rounds_phase_check CHECK (phase IN ('NOMINATING','LOCKED')),
 ADD CONSTRAINT unsold_rounds_check CHECK ((phase='LOCKED')=(locked_at IS NOT NULL));
