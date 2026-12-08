# ARENA — The Owners' Table

**A real-time, multiplayer IPL fantasy auction experience.**

Private rooms · Live bidding · Franchise management · AI strategy · Discord companion

ARENA recreates the excitement of an IPL player auction in an interactive, sports-broadcast-style interface. Friends compete as franchise owners, build their own squads, manage a virtual purse, and make strategic decisions under a live auction countdown.

Each room brings together **4–10 owners**, with one distinct IPL franchise per participant and a shared pool of **543 eligible players**. The objective is to assemble a balanced squad within the auction's budget and roster restrictions. Every owner, including the host, competes under the same bidding rules.

> ARENA is a fantasy simulation using virtual currency. It does not involve real-money betting, wagering or financial prizes.

## Explore ARENA

| Experience | Description |
| --- | --- |
| **Private rooms** | Create a room, invite friends with a private code, and select an available franchise. |
| **Live auction** | Follow player reveals, server-controlled countdowns, competing bids, recent activity and confirmed sale outcomes. |
| **Bidding console** | Place the opening bid, raise by the minimum increment, or choose a custom amount with quick controls and a slider. |
| **Smart Skip** | Vote to settle a lot early when the required owners agree. |
| **Player catalogue** | Explore the player pool with search, filters, profiles, price information and room-specific availability. |
| **War Room** | Review your purchases, remaining purse, squad composition, rival franchises and private Playing XI plan. |
| **Mini-auction** | Nominate unsold players and compete again in a shared pool. |
| **Strategy Desk** | Ask an integrated, read-only AI assistant about gameplay, auction rules, squad planning and strategy. |
| **Discord companion** | Optionally connect a Discord identity for room dashboards, commentary, text and voice channels. |
| **Results and archives** | Revisit final squads, purchase prices, finances, records and unsold players. |
| **Account and settings** | Manage your account, username, password recovery, sound and motion preferences; Google sign-in is available when configured. |
| **Admin analytics** | Authorized administrators can review aggregate registration, activity, room, auction and bidding metrics. |

The interface adapts to desktop, tablet and mobile, with franchise-inspired colours, player portraits, live scoreboard information, optional sound cues and reduced-motion support. The Strategy Desk stays accessible without covering the active player's details or countdown in its closed state.

## How to play

```mermaid
flowchart TD
    A[Sign in or create an account] --> B{Create or join a private room}
    B --> C[Choose an available franchise]
    C --> D[Wait for 4 to 10 owners]
    D --> E[Host prepares the player queue and starts]
    E --> F[Live player auction]
    F --> G[Track purse and squad in War Room]
    G --> H{Main player pool settled?}
    H -->|No| F
    H -->|Yes| I{More players needed or wanted?}
    I -->|Yes| J[Host opens unsold nominations]
    J --> K[Teams nominate players]
    K --> L[Host locks pool and starts mini-auction]
    L --> I
    I -->|No| M{All completion rules satisfied?}
    M -->|No| J
    M -->|Yes| N[Host completes auction]
    N --> O[Read-only results and archive]
```

1. **Enter ARENA:** sign in, create a private room as host or join an existing room using its code.
2. **Choose a franchise:** select a team that another owner has not already claimed. Selections can be changed before the auction starts.
3. **Prepare the auction:** the host can arrange player categories and shuffle selected categories. Starting locks membership, franchise selection and the prepared queue.
4. **Bid live:** players are revealed automatically. Watch the accepted price, leading franchise and countdown. Bid only within your remaining purse and roster limits.
5. **Build your squad:** use the catalogue and War Room to identify missing roles, compare purchases and plan a Playing XI. The Strategy Desk can provide additional guidance.
6. **Revisit unsold players:** after the main pool settles, the host may open nomination rounds and start mini-auctions.
7. **Finish and review:** once completion constraints are satisfied and every opened round is settled, the host completes the auction. The final results are retained as a read-only record.

### Available franchises

| Code | Franchise | Code | Franchise |
| --- | --- | --- | --- |
| MI | Mumbai Indians | SRH | Sunrisers Hyderabad |
| CSK | Chennai Super Kings | RR | Rajasthan Royals |
| RCB | Royal Challengers Bengaluru | DC | Delhi Capitals |
| KKR | Kolkata Knight Riders | PBKS | Punjab Kings |
| LSG | Lucknow Super Giants | GT | Gujarat Titans |

## Auction rulebook

All monetary values are virtual Indian rupee crores (Cr).

| Rule | Value |
| --- | ---: |
| Owners per room | 4–10 |
| Eligible player pool | 543 |
| Starting purse per franchise | ₹120 Cr |
| Minimum final squad size | 18 players |
| Maximum squad size | 25 players |
| Maximum overseas players per squad | 8 |
| Opening bidding window | 15 seconds |
| Window after each accepted bid | 7 seconds |
| Automatic transition between lots | 3 seconds |
| Unsold nominations per team per round | Up to 6 |

### Bidding and price increments

The opening bid must equal the player's base price. Every subsequent bid must meet the minimum increase determined by the **current accepted bid**, not the proposed new amount.

| Current accepted price | Minimum increase |
| --- | ---: |
| Below ₹1 Cr | ₹0.05 Cr |
| ₹1 Cr to below ₹5 Cr | ₹0.10 Cr |
| ₹5 Cr and above | ₹0.25 Cr |

Larger custom bids are allowed, with at most two decimal places, provided all server-side rules are satisfied. The engine checks the active lot, deadline, participant permissions, current price, purse, squad capacity, overseas limits and dynamic purse protection. Reserve protection helps prevent spending that would make the minimum squad size unaffordable.

### Live bidding lifecycle

```mermaid
flowchart TD
    R[Player revealed: 15-second window] --> Q{Valid opening bid accepted?}
    Q -->|Deadline expires without a bid| U[UNSOLD]
    Q -->|Yes| B[Record accepted bid and set 7-second deadline]
    B --> C{Higher valid bid before expiry?}
    C -->|Yes| B
    C -->|No: deadline expires| S[SOLD to confirmed highest bidder]
    S --> P[Commit purchase, purse, squad and event]
    U --> N[Next player after transition]
    P --> N
```

Every accepted bid resets the window to seven seconds. An early bid does not guarantee a purchase or prevent counter-bids. The server settles the lot as SOLD to the confirmed highest bidder or UNSOLD if there is no accepted bid. Smart Skip provides a separate early-settlement path. The browser displays timing information but never determines the result.

### Smart Skip

- Voting to skip prevents that owner from placing new bids until an allowed cancellation. Cancellation is available once per player per round.
- An accepted bid remains binding; skipping does not withdraw it.
- Without a leading bidder, all owners must vote to settle the lot early as UNSOLD.
- With a leading bidder, all other owners must vote to settle the lot early as SOLD to that bidder.
- Smart Skip is not a pause or an extension of the countdown.

### Host controls and mini-auctions

The host controls the queue, start, pause, resume, recovery, nomination rounds and final completion. The host has no special bidding priority or unilateral skip privilege. A host disconnect does not automatically pause the auction or transfer ownership.

After the main pool is settled, each franchise can nominate up to six unsold players per round. Duplicate nominations form a single shared pool. The host locks nominations and starts the mini-auction; all participating franchises can bid under the normal rules. Additional rounds may be opened when eligible unsold players remain. Completion requires valid squads, reconciled purses and no unsettled opened rounds.

## Franchise War Room

The War Room brings team management together with the live auction. It provides squad and role composition, overseas counts, purchase history, financial breakdowns, comparisons with rival franchises and a private Playing XI planner.

A valid Playing XI contains eleven owned players, at least one wicketkeeper, no more than four overseas players and distinct captain and vice-captain selections. Planning an XI does not alter the actual auction squad or award any points. The game focuses on the auction and squad-building experience rather than match simulation or a fabricated winner ranking.

## AI Strategy Desk

The assistant provides game knowledge and optional personalized strategy using verified room context. Room-specific analysis requires authenticated membership; advice is scoped to the accessible pool, squad, purse and auction phase.

- **Local guidance:** authoritative rules, including explicit timer and Smart Skip questions, can be answered without a cloud request. Eligible player shortlists and structured squad plans use verified game data.
- **Optional cloud assistance:** Google Gemini and Groq provide general strategy responses when configured and explicitly enabled for a request. Gemini is preferred, with Groq available as a fallback.
- **Privacy and authority:** the service is read-only, uses restricted core API reads and minimizes information sent to cloud providers. It cannot place bids, change auction state or access another room's private data through the normal interface.

AI advice is advisory, can contain inaccuracies, and is not a substitute for the live auction screen or server-confirmed rules. An unavailable provider must not interrupt the auction.

## Discord companion

Discord is an optional extension, not a requirement for playing ARENA. Owners can link their Discord accounts through OAuth, and the host can enable room-specific channels in an operator-managed guild.

The companion includes live auction and franchise dashboards, rule-based commentary, participant chat and voice channels. Discord interactions and dashboards complement the website; authoritative auction operations remain on the core application. The desktop interface provides an optional companion area and channel access controls. Voice and chat take place in Discord itself.

Room permissions are designed around linked identities and membership, with lifecycle management for private channels. Discord updates are best-effort, may lag or fail during outages, and ordinary-member/outsider isolation needs separate operational verification before public use. Discord administrators can bypass channel permissions. The auction engine runs independently of Discord.

## Technology stack

| Layer | Technology |
| --- | --- |
| Browser application | HTML5, CSS3, modular vanilla JavaScript (ES modules) |
| Core backend | Go, Chi HTTP router, REST APIs |
| Real-time communication | Gorilla WebSocket |
| Database | PostgreSQL, pgx v5, raw SQL and versioned migrations |
| Authentication | Server-side sessions, HttpOnly cookies, optional Google OAuth/OIDC |
| AI assistant | Separate Go service, deterministic guidance, Gemini and Groq HTTP APIs |
| Discord companion | Separate Go service, Discord REST API and OAuth2 |
| Local infrastructure | Docker Compose, Nginx reverse proxy, persistent PostgreSQL storage |
| Observability | Go instrumentation, Prometheus-compatible metrics and Grafana assets |
| Testing | Go unit/integration/race tests, Node.js tests, browser and security validation |

There is no React, Next.js, ORM, Redis or Kafka dependency in the application stack. The core engine uses a single authoritative backend instance; independent room actors allow different rooms to progress concurrently.

## System architecture

```mermaid
flowchart TB
    U[Owners on desktop, tablet or mobile] --> G[Nginx gateway / same-origin frontend]
    G --> F[Static HTML, CSS and JavaScript]
    G <-->|REST and WebSocket| C[Go core service]
    G -->|AI requests| AI[Read-only AI service]
    G -->|Optional Discord integration| D[Discord companion service]
    C --> A[Authentication and authorization]
    A --> R[Room actors and auction engine]
    R --> DB[(PostgreSQL)]
    R --> O[Committed events and transactional outbox]
    O --> W[WebSocket snapshot and event delivery]
    W --> C
    AI -->|Restricted authenticated reads| C
    AI -. Optional cloud consent .-> L[Gemini / Groq]
    D -->|Restricted DB access and core presence| DB
    D --> C
    D <-->|OAuth and channel updates| X[Discord API]
    C --> M[Metrics and admin analytics]
```

The browser sends commands and renders authoritative server responses. The core owns room membership, price validation, deadlines, purse balances, squad purchases and completion. PostgreSQL holds durable auction state, while the AI and Discord services operate within separate access boundaries.

### Concurrency and data consistency

- **Room-level serialization:** each room actor processes its own state-changing commands sequentially; independent rooms can operate concurrently.
- **Transaction-backed validation:** database row locks and latest-state checks protect simultaneous bids and settlement against stale data.
- **Atomic settlement:** a sale updates the room player, winning purse, squad assignment, durable event and outbox entry together. Failed transactions are not treated as successful sales.
- **Idempotency:** unique bid request IDs allow uncertain or repeated commands to be reconciled without creating duplicate accepted bids.
- **Authoritative timing:** persisted deadlines, not client clocks, determine accepted bids and settlement. Host pause preserves remaining time; crash recovery has separate semantics.
- **Durable real-time delivery:** committed events and sequence numbers support WebSocket synchronization, replay and snapshot replacement when a gap is detected. Socket delivery is not assumed to be exactly once.

### Disconnect and recovery

A browser refresh or temporary network interruption does not reset a franchise's purse or purchases. Reconnection uses an authenticated session and a fresh authoritative snapshot before live commands resume. Uncertain bid requests can be resolved using their request ID.

If the backend unexpectedly restarts during an active auction, it enters `RECOVERING` rather than settling a player because of downtime. The host resumes explicitly, preserving the active player and accepted bid and restoring a fresh full bidding window (15 seconds without a bid, seven seconds with one). Normal host pause/resume preserves the remaining window instead.

## Data and access boundaries

| Data | Purpose |
| --- | --- |
| `users`, `rooms`, `room_participants` | Accounts, room identity, membership and host permissions |
| `teams` | Unique room franchise assignments and remaining purse |
| `players`, `room_players` | Read-only master catalogue and room-specific player lifecycle |
| `auctions`, `bids`, `squads` | Current auction state, accepted bids and confirmed purchases |
| `auction_events`, `outbox_events` | Ordered durable events and publication state |
| `unsold_rounds`, `unsold_nominations`, `unsold_round_queue` | Nomination and mini-auction lifecycle |
| Separate analytics schema and Discord records | Restricted operational reporting and optional companion integration |

The master player catalogue is protected from application writes. Room-specific status and sale records are separate from master data, so different rooms can auction the same master player independently. Completed rooms expose frozen results instead of recalculating historical outcomes from mutable live state.

Security controls include session authentication, membership and host authorization, server-side command validation, origin checks, request throttling, restricted database roles, read-only assistant boundaries and administrator authorization for analytics. Keep credentials, provider keys and private backups outside source control.

## Repository layout

```text
ipl_auction_db/
├── backend/
│   ├── cmd/
│   │   ├── server/          # Core HTTP API and auction service
│   │   ├── arenaai/         # AI Strategy Desk service
│   │   ├── discord6i/       # Discord companion
│   │   └── authmigrate/     # Authentication migration utility
│   ├── internal/            # Handlers, middleware, rooms, auction,
│   │                        # services, repositories and outbox
│   ├── migrations/          # Core SQL migrations
│   ├── auth_migrations/     # Authentication-specific migrations
│   ├── analytics/           # Analytics schema and restricted grants
│   └── assets/              # Locally provisioned player/Discord media
├── frontend-arena/
│   ├── index.html           # Browser entry point
│   ├── styles.css           # Responsive broadcast interface
│   ├── arena-ai.css         # Strategy Desk styling
│   ├── src/                 # Browser modules and live state handling
│   ├── pages/               # Public information and rule pages
│   ├── assets/              # Frontend artwork and media
│   └── tests/               # Frontend contract tests
├── datasets/                # Player seed data and enrichment metadata
├── deploy/docker/          # Local Compose, gateway and setup scripts
├── monitoring/             # Observability configuration
├── scripts/                # Validation and operational utilities
├── docs/                   # API contracts and engineering documentation
├── go.mod
└── README.md
```

## Running ARENA locally

**Requirements:** Git, the Go toolchain specified in `go.mod`, PostgreSQL 17-compatible database, Python 3, Node.js for frontend tests, and authorized player/team media. Docker and Docker Compose are required for the containerized option.

### Option A — Docker Compose

The supplied Compose setup is a local, loopback-only environment. Its preparation script requires an existing correctly migrated and seeded local source database (`ipl_auction_arena`, clean core migration 12, 543 eligible players) and provisioned player assets. It is **not** a one-command installer for a fresh clone with an empty database. See [database documentation](docs/database/INTEGRITY.md) and the [Docker guide](deploy/docker/README.md) for setup prerequisites.

For an existing prepared Compose environment, use the repository wrapper. If preparing a new isolated fixture, inspect `deploy/docker/prepare.sh` first and run it only when its prerequisites are satisfied and `~/.arena-docker-local` does not already exist.

```bash
# Run from the repository root; preserve existing local state and credentials.
bash deploy/docker/arena.sh config --quiet
bash deploy/docker/arena.sh up -d --build postgres gateway core ai
bash deploy/docker/arena.sh ps
bash deploy/docker/smoke.sh
```

Open **http://localhost:13000**. Use separate accounts and browser profiles to simulate distinct owners. The optional Discord service uses a dedicated test profile and requires its own bot/guild credentials; see the Docker guide.

The standard Compose file uses the configured PostgreSQL image. A separate [hardened PostgreSQL recipe](deploy/docker/README.postgres-hardened.md) is available for isolated validation. Do not attach an existing database volume to an incompatible image or delete a volume to resolve a startup problem.

### Option B — Native development

Prepare a separate migrated and seeded local PostgreSQL database and configure the root working-directory `.env` privately. See [`backend/.env.example`](backend/.env.example) for the core configuration keys. Preserve any existing `.env` rather than overwriting it.

```bash
# Terminal 1 — repository root
go run ./backend/cmd/server/

# Terminal 2 — repository root
cd frontend-arena
python3 -m http.server 3000 --bind 127.0.0.1
```

Use `SERVER_PORT=8888`, `FRONTEND_URL=http://localhost:3000` and a valid local `DATABASE_URL` for this arrangement. Open **http://localhost:3000**. The AI and Discord companions require their respective services and private configuration; they are not started by the two native commands above.

For verification against a local test environment:

```bash
# From the repository root
go test ./...
go vet ./...
(cd frontend-arena && npm run check && npm test)
```

Database integration suites that require an explicit test DSN must use an isolated disposable database, never the working database. Keep the existing migration ledger and player master lock intact.

## Documentation

| Guide | Details |
| --- | --- |
| [REST API](docs/api/REST.md) | Route contracts, authorization, request and response formats |
| [WebSocket protocol](docs/websocket/PROTOCOL.md) | Live commands, snapshots, events and recovery |
| [Backend architecture](docs/architecture/BACKEND.md) | Service boundaries and transaction responsibilities |
| [Database integrity](docs/database/INTEGRITY.md) | Constraints, migrations and data validation |
| [Frontend guide](frontend-arena/README.md) | Browser modules, assets and local development |
| [Discord integration](docs/discord/SIGNATURE_EDITION.md) | Companion presentation and interactions |
| [Admin analytics](docs/frontend/ADMIN_ANALYTICS.md) | Dashboard and database permission model |
| [Observability](docs/observability/README.md) | Metrics and monitoring |
| [Docker guide](deploy/docker/README.md) | Local service configuration and operation |

## Usage and intellectual property

ARENA is an independent, unofficial fan project. It is not affiliated with, sponsored by or endorsed by the BCCI, IPL, IPL franchises or players. Franchise names and player information are used for identification in a fantasy simulation. Team logos, photographs and other third-party material remain the property of their respective rights holders. Use or distribute them only with the appropriate rights and permissions; missing portraits can use the application's fallback media.

No open-source license is asserted here. See any applicable repository license and obtain the necessary permissions before redistribution or public use.

---

**ARENA — Choose your franchise. Build your squad. Own the auction.**
