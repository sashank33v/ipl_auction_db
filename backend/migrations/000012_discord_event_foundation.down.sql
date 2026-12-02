-- Stop companion first. Drops only P1 journal/delivery metadata; do not use for normal rollback.
DROP TABLE discord6i_event_batches;
DROP TABLE discord6i_event_queue;
DROP TABLE discord6i_event_cursors;
