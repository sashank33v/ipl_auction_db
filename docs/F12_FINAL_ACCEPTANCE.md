# ARENA F12 — Final Pre-Deployment Acceptance

Date: 2026-12-08
Status: PASS WITH LIMITATIONS

## Validated source commits

- Original automated QA: 5cc63d2
- AI accuracy retest: b01e347
- Final frontend and gateway: 1fd03be

## Automated validation

- Automated QA gates: 16/16 passed.
- Frontend tests: 86/86 passed.
- Final gateway checks: 11/11 passed.
- Responsive browser widths: 390, 768, 1024, 1440.
- Go tests, vet and applicable race tests passed.
- Govulncheck, Gitleaks and scoped image scans passed.
- Hardened PostgreSQL QA compatibility passed.
- Backup and restore: 16 table fingerprints matched.
- Database ACL and role checks passed.
- WebSocket reconnection and crash recovery passed.
- Gateway security and AI authorization checks passed.

## Full auction validation

- Main auction lots: 543.
- Main purchases: 71.
- Mini-auction lots: 2.
- Final sold players: 72.
- Final unsold players: 471.
- Four franchises completed squads of 18 players.

## Performance baseline

- Full auction bid p50: 30.67 ms.
- Full auction bid p95: 50.00 ms.
- Concurrent bid p95: 78.30 ms.
- Concurrent bid maximum: 87.08 ms.
- Concurrent rooms: 4 and 10 owners.
- Resource samples: 304.
- Resource sampling errors: 0.
- Sum of sampled container memory peaks: 151.41 MiB.
- Discord and host overhead excluded.

## Known limitations

- Discord ordinary-member and outsider isolation:
  NOT_RUN; no final production sign-off.
- AI general strategy responses may contain inaccuracies.
- Explicit timer and Smart Skip rules use local guidance.
- Full auction successful path used domestic players.
- All rule boundaries are not proven by that path alone.
- Responsive checks do not cover every live manual page.
- Production distribution rights for assets need review.
- Local performance is not a production capacity guarantee.
- Hardened PostgreSQL validated in QA, not adopted by
  the existing primary database.
- Original QA evidence carried forward through verified
  AI-only and CSS-only source changes.

## Deployment status

NOT STARTED.

No production hosting, DNS, domain, HTTPS configuration,
database cutover or public release performed.

This document records scoped local engineering evidence.
It does not certify unrestricted production readiness.
