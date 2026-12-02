# 04: Add Collector fallback without human waits

**What to build:** The workflow checks TCG Collector after Asia and fills only the remaining catalog gaps. A genuine Cloudflare challenge becomes a visible blocked-source issue rather than a request for a person to unblock the normal run. Independent work on available data continues.

**Blocked by:** 03 — Ingest Pokémon Asia with the agreed Source rules.

**Status:** resolved

### Fallback behavior

- [x] Add Collector discovery and application after the applicable Asia checks, using the existing browser/profile and page-cache behavior and established source pacing. Do not replace normal capture with a mandatory saved-page handoff.
- [x] Insert missing fallback content without overwriting Asia or Admin metadata. Preserve existing source identity aliases, numeric matching, special-card exclusions, missing-logo exception, and unpublished defaults for Collector-created Expansion Sets.
- [x] Record each completed or failed unit so a crash or retry does not discard successful fallback work. An available existing catalog item must remain eligible for its supported asset work when another source item fails.
- [x] Recognize a genuine interstitial as a blocked Collector source, stop that capture path promptly, and show the cause in Admin. Do not wait indefinitely inside the browser for a person and do not evade the challenge.
- [x] Preserve the false-challenge fix: normal pages carrying ordinary Cloudflare scripts still reach the parser. Do not require human input for every run or claim genuine challenges can never occur.

### Retry and verification

- [x] Admin Retry failed can retry blocked Collector work under the normal single-active-run rule, after rechecking current Asia availability and Source ownership. Do not repeat completed or now-ineligible fallback writes.
- [x] Apply the shared safety rules to the manual Collector entry point without introducing a competing writer or a different Source policy. Preserve existing browser cleanup and cache error handling.
- [x] Use controlled source pages and the existing challenge-detection fixtures with real Postgres and the actual workflow. Cover a normal page, genuine challenge, missing content, missing-logo fill, unpublished new set, restart, and independent image progress.
- [x] Prove source-block details reach the Admin view without raw pages, cookies, profile contents, or credentials. No live scraping or challenge clearance is needed for automated acceptance.

## Answer

Collector now runs as durable fallback after current Asia checks. Shared locked writes retain identity, Source metadata, logos and visibility; genuine challenges persist as blocked-source issues without a human wait. Failed-only retry refreshes failed pages and rechecks Asia before fallback. Completed work, independent assets, immutable images and current-version guards survive the combined 03+04+05+06 workflow.

Full backend/Admin gates, consumer typecheck, real API/worker/Postgres recovery and retry tests, actual Chrome capture and the non-root worker image checks pass. Acceptance, exact commands, code head, repaired failures and retained limits (report removed). Cookie persistence and exact saved-wait deadline proof remain accepted limits. No live calls, deployment, push/PR or cleanup ran.
