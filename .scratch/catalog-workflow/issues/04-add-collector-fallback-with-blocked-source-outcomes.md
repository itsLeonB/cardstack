# 04: Add Collector fallback without human waits

**What to build:** The workflow checks TCG Collector after Asia and fills only the remaining catalog gaps. A genuine Cloudflare challenge becomes a visible blocked-source issue rather than a request for a person to unblock the normal run. Independent work on available data continues.

**Blocked by:** 03 — Ingest Pokémon Asia with the agreed Source rules.

**Status:** ready-for-agent

### Fallback behavior

- [ ] Add Collector discovery and application after the applicable Asia checks, using the existing browser/profile and page-cache behavior and established source pacing. Do not replace normal capture with a mandatory saved-page handoff.
- [ ] Insert missing fallback content without overwriting Asia or Admin metadata. Preserve existing source identity aliases, numeric matching, special-card exclusions, missing-logo exception, and unpublished defaults for Collector-created Expansion Sets.
- [ ] Record each completed or failed unit so a crash or retry does not discard successful fallback work. An available existing catalog item must remain eligible for its supported asset work when another source item fails.
- [ ] Recognize a genuine interstitial as a blocked Collector source, stop that capture path promptly, and show the cause in Admin. Do not wait indefinitely inside the browser for a person and do not evade the challenge.
- [ ] Preserve the false-challenge fix: normal pages carrying ordinary Cloudflare scripts still reach the parser. Do not require human input for every run or claim genuine challenges can never occur.

### Retry and verification

- [ ] Admin Retry failed can retry blocked Collector work under the normal single-active-run rule, after rechecking current Asia availability and Source ownership. Do not repeat completed or now-ineligible fallback writes.
- [ ] Apply the shared safety rules to the manual Collector entry point without introducing a competing writer or a different Source policy. Preserve existing browser cleanup and cache error handling.
- [ ] Use controlled source pages and the existing challenge-detection fixtures with real Postgres and the actual workflow. Cover a normal page, genuine challenge, missing content, missing-logo fill, unpublished new set, restart, and independent image progress.
- [ ] Prove source-block details reach the Admin view without raw pages, cookies, profile contents, or credentials. No live scraping or challenge clearance is needed for automated acceptance.
