# P7 — Chat & Voice Experience

## Implementation and boundaries

P1 already provides exactly five channels per generation, including `auction-chat` and `auction-voice`, host-only room-scoped block/unblock, linked identity membership and archive ACLs. P7 extends this existing mechanism, not a second chat or voice engine. Discord supplies native messaging and voice; the companion does not read chat messages or record audio. No migrations, new channel types, privileged bot permissions or auction actions. P5 and P6 remain active.

- Member-specific permissions: eligible normal linked participants can send text only in `auction-chat`, and connect/speak/use voice activity only in `auction-voice`. Dashboards remain bot-only. Archive removes send/connect/speak permissions. Unlinked, blocked, unrelated and membership-screening-pending accounts receive no member grants.
- Permission changes now require the Discord Modify Channel response to confirm both channel identity and the complete requested overwrite set. Ambiguous or mismatched receipts fail reconciliation. Duplicate overwrites are rejected by equality comparisons. The existing revoke-first flow and access ledger remain intact. This does not promise instantaneous revocation during Discord outages or concurrent changes.
- `--p7-check` uses GET-only Discord requests and DB SELECTs to compare current room membership, screening, access ledger, exact category/child identities and ACLs, and archived state. It detects elevated permissions on normal eligible linked members; owner/Administrator bypass is reported, not claimed secure. It does not inspect all unrelated guild accounts. The dedicated guild must remain restricted, including roles of outsiders. Audit can fail transiently during a reconciliation; rerun after stable state.
- Existing moderation is website/API-only, and changes are asynchronous. No moderation buttons added to Discord. Existing connected voice users may require a manual operator disconnect; no Move Members permission added. No guarantee of instant ejection.

## Install and verify

Use the bundle installer from `~/Arena-6i` with a clean `feature/6i-discord` tree containing P5. Full package race tests and project build must pass before it publishes `/tmp/arena-discord6i-p7`. Stop only the old companion gracefully, then run the new binary with existing restricted configuration and branding asset settings. No change to main backend, database or env files. Run `bash scripts/check_discord6i_p7.sh` after reconciliation. It checks P1/P2/P3 (including P4 metadata), P5/P6 version metrics and P7 ACLs. For the existing full persistent journal and stability smoke, the previous P5 script is still available with its P5 check binary; it reads the live companion metrics. No fresh commentary or auction is exercised by P7 checks.

## Manual acceptance (ordinary accounts, not Discord admins)

Use the existing recovering room only for nonmutating chat/voice checks. Use a separate disposable room for moderation/archive tests. Never create auction events solely to test this patch in the recovering room.

| Scenario | Expected |
|---|---|
| Eligible linked participant sends a test message in auction-chat | Allowed; other eligible members in the same room see it |
| Same member joins auction-voice and speaks to another normal member | Allowed; native Discord voice works |
| Same member attempts sending to live-auction/franchises/commentary | Denied |
| Normal outsider or member of another room only | Cannot see or join private channels |
| Host blocks participant in disposable room | After reconciliation, participant loses text/voice/channel access; verify rejoin denied, and manually disconnect existing voice connection if needed |
| Host unblocks participant | After reconciliation, desired access restored if still linked, eligible and screened |
| Nonhost attempts block/unblock or wrong-room target | 403 |
| Completed/cancelled disposable room | Historical text remains readable to eligible members; send and new voice connection denied |

Moderation API curl examples (use local disposable-room IDs, cookie jars, configured Origin; no secrets in shared logs):

```bash
BASE=http://127.0.0.1:8895
# Set ORIGIN, ROOM_ID, USER_ID, HOST_JAR, AGENT_JAR locally.
curl -sS -b "$HOST_JAR" "$BASE/discord/rooms/$ROOM_ID"
curl -sS -b "$AGENT_JAR" -H "Origin: $ORIGIN" -X POST -w '\n%{http_code}\n' "$BASE/discord/rooms/$ROOM_ID/members/$USER_ID/block" # expected 403 (nonhost)
curl -sS -b "$HOST_JAR" -H "Origin: $ORIGIN" -X POST -w '\n%{http_code}\n' "$BASE/discord/rooms/$ROOM_ID/members/$USER_ID/block"
# Verify access lost after reconciliation, then restore:
curl -sS -b "$HOST_JAR" -H "Origin: $ORIGIN" -X POST -w '\n%{http_code}\n' "$BASE/discord/rooms/$ROOM_ID/members/$USER_ID/unblock"
```

Postman: use same origin, host and agent session cookies and variables `base`, `room`, `user`; use GET room status and POST `/discord/rooms/{{room}}/members/{{user}}/block` or `/unblock` on the companion. Verify expected denial and restoration with ordinary Discord accounts. Do not test destructive cases on the recovering room.

## Generation verification

Offline targeted race tests cover existing voice/connect and provisioning invariants, exact ACLs, stale/revoked/cross-room/extra/duplicate grants, moved/missing channels, and confirmed/malformed/failed permission patch receipts using httptest. Only the exact Slot declaration was extracted to compile this isolated subset without unrelated dependencies. Go 1.26 dependency/toolchain download was unavailable here, so the DB-backed audit, full build, full race suite and live Discord behavior are not verified until run on the user's host.
