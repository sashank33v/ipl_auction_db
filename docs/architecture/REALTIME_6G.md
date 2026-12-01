# Milestone 6G — Real-Time Performance Optimization

## Architecture

- One shared snapshot feed per active auction.
- PostgreSQL remains the authoritative source of auction state.
- One outbox subscription and 500ms fallback poll per feed.
- Periodic authoritative snapshot refresh at approximately two seconds.
- Bounded history of 100 contiguous committed events.
- Independent socket writers and one-slot wake-up queues.
- Oversized or incomplete replay falls back to a full snapshot.
- Session and membership verification before commands and delivery,
  plus periodic verification while idle.
- Presence is overlaid on a private participant slice.
- Last subscriber removal cancels and releases the room feed.
- Four concurrent timer jobs with per-auction deduplication.
- Existing room actors and PostgreSQL deadline validation retained.

## Compatibility

No database migration, API route changes, auction rule changes,
new dependency, Discord integration or master dataset modification.

## Limitations

Process-local single-instance architecture.
Slow clients may need a full snapshot or reconnect.
Timer admission is bounded; overloaded jobs are reconsidered.
Per-socket authorization checks still require database reads.
Initial handshake retains existing authorization and snapshot load.

Performance improvements must be measured against the original
6F pre-Discord multi-room stress and endurance workloads.
