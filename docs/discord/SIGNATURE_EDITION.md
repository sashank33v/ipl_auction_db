# ARENA Signature Edition

Visual upgrade built on the supplied latest premium patch.

## Architecture
- Existing native embeds and Discord action rows are retained.
- Generated graphics are data-driven, not mockup screenshots.
- Original franchise logo PNGs and local player WebP endpoint only.
- Stadium artwork remains on demand; banners and jerseys are excluded.
- Existing public message keys and footer recovery markers remain unchanged.
- Existing attachment upload and receipt verification remain unchanged.
- Additional public graphic cache is bounded at 32 entries and 16 MiB.
- Cache keys include room identity and relevant display data.
- Existing native text remains available if image generation fails.

## Interactions
- My War Room, player/snapshot, squad and purchase views.
- Domestic/overseas filters.
- Portrait-backed private Playing XI.
- Records, spending, presence, upcoming pool and player dossiers.
- Commentary filters for recent committed events only.
- No auction control or mutation is introduced.

## Security
Commentary filtering is source-message and generation bound.
Private graphic responses retain post-render identity verification.
Playing XI remains a preview; no official squad changes are saved.

## Validation
Run build, vet and race tests using the installer.
Real Discord desktop/mobile acceptance remains mandatory.
Existing database P1/P2/P3 checks and lifecycle tests remain applicable.

## Limitation
Classic Discord embeds place the graphic below the native text fields.
The approved illustrative reference is not an arbitrary HTML surface.
Components V2 migration is deliberately excluded from this release
to preserve the current message recovery and media verification contract.
