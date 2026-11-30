# Backend architecture and cleanup boundary

Baseline commit `f245908ff86eb559950f236e62efbbeae4b351d6`. Go 1.26, Chi, Gorilla WebSocket, pgx, PostgreSQL; one backend instance. No ORM or external broker needed. Keep existing package boundaries; empty local-only directories are not visible to Git and must be reviewed locally, never blindly removed.

```mermaid
flowchart TD
  UI[Browser / Postman] --> API[Chi REST + WS handlers]
  API --> Auth[Origin / cookie / membership / presence]
  Auth --> S[Services]
  S --> A[Per-auction room actor for live commands]
  Timer[Timer engine] --> A
  A --> TX[Transaction manager + pgx repositories]
  TX --> DB[(PostgreSQL)]
  DB --> O[Outbox dispatcher]
  O --> H[Coalescing auction hub]
  H --> WS[WebSocket pull + snapshot / replay]
  DB --> WS
  WS --> UI
```

| Location | Purpose |
|---|---|
| backend/cmd/server | dependency wiring, configuration, recovery gate, worker lifecycle |
| internal/api | routes, public WebP assets |
| internal/handlers | HTTP/WS decode, identity, response contracts, live connection registry |
| internal/middleware | origin, CORS, auth, admin, rate limit, logging, recovery |
| internal/services | application workflows, scoped transaction entry, actor routing |
| internal/repository | SQL, locks, persistence, projections, durable events/outbox |
| internal/auction | rule validation, bid increments, timers, category queue options |
| internal/rooms | per-auction serialized bounded command queue; idle actor removed |
| internal/outbox | notification hub, worker and backoff |
| internal/database | connection pool and transaction helper |
| backend/migrations | versioned PostgreSQL schema, current 10 |
| datasets | approved data and provenance; not runtime mutation API |
| scripts | smoke and read-only integrity diagnostics |

Live commands share actor + auction row locks; transaction commits state, event and outbox together. Actor queue saturation returns busy; do not drop admitted commands silently. DB constraints protect cross-command consistency, even without actor. Timer uses lock/eligibility recheck and at most one transition. Outbox claims committed due rows with FOR UPDATE SKIP LOCKED, checks canonical event payload and metadata, publishes wake hint, marks status in transaction. Retries 1/2/4/8s, max five attempts, terminal FAILED; failed publication cannot roll back previously committed bid. WS independently reads committed DB state using repeatable read. Session presence is admission check, not a transaction lock. Reconnect replaces previous socket and takes fresh state; no automatic pause on host disconnect.

Startup: load `.env`, connect DB, configure actor/services, check outbox migration, recover interrupted ACTIVE auctions, start timer and outbox worker then HTTP. Shutdown: cancel root, HTTP shutdown, close sockets, join timer/outbox, close actors and DB. Health is liveness. Production TLS, origin configuration, DB readiness, monitoring, failover and real process-kill tests are deployment gates.

Cleanup in 6F: remove legacy unreachable master write methods/DTOs in PlayerHandler/Service/Repository, obsolete OutboxEventRepository/Service (including incomplete legacy insert), and unregistered MainNominationHandler + unused main/router wiring. Retain MainNominationWorkflowRepository/Service (engine and integration coverage), actual outbox dispatcher, all room-player endpoints and admin read-only endpoints. No changes to event writers, timers, bid rules, master data, database migrations or runtime endpoint surface. Historical scripts that issue cookie-only live commands may need presence-aware adaptation: use `TestLiveConcurrency6E` as working reference rather than blindly running older scripts. Do not add new indexes until measured.
