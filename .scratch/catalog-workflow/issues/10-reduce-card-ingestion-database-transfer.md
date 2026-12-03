# 10: Investigate excess database transfer in app usage and ingestion

**What to build:** Measure whether normal app usage also fetches unused columns or repeats large reads. Fix confirmed waste, including the reproduced Pokémon Asia ingestion issue, without changing app behavior, Card identity checks, source precedence or Admin edits.

**Blocked by:** None (can start immediately).

**Status:** ready-for-agent

## Diagnosis

- Each Card save loads every Card in its Expansion Set with all columns, including raw source HTML
- The matching checks need identity fields, not every Card’s full source page
- Repeating that full-column read for each Card multiplies database transfer by the Expansion Set’s Card count
- Normal app usage remains untested; do not assume that its queries have the same defect
- Investigate column selection and related-record loading in catalog browsing/search, Card details, Collections/binders, wishlists/decks, scanning and Admin actions
- Direct versus pooled connections does not remove these result bytes; retain the worker’s direct/session connection for its execution lock

## Evidence

- Reported Neon usage: 17.16 GB since December 1, 2026; not a per-run measurement
- The run failed during `ingest-asia`, at Expansion Set 32/95, after Neon terminated its database session
- Read-only production aggregate: 14,248 Cards; 295,753,581 bytes of raw source HTML
- Local reproduction: saving one existing Card in a 100-Card Expansion Set, with 20,480 raw bytes per Card, received 2,081,610 database bytes
- Changing only the fixture’s Card count to one reduced that save to 22,606 database bytes
- The temporary fixture and byte counter were removed; production data and application code remain unchanged
- Confirmed: repeated full-column reads waste transfer; unconfirmed: their exact share of the monthly 17.16 GB

## Acceptance criteria

- [ ] Measure database-to-client bytes for representative normal app flows using realistic local catalog sizes; identify which returned columns and repeated reads contribute to transfer
- [ ] Report each investigated flow as confirmed waste, justified data access or unverified; separate measured findings from estimates
- [ ] Fix confirmed unused-column and repeated-read waste at its owning query; do not replace justified full-row reads with arbitrary projections
- [ ] For ingestion, read only the fields needed to identify conflicts across the Expansion Set; fetch full Card data only where needed
- [ ] Preserve app responses, pagination, authorization, numeric identity matching, ambiguous-identity rejection, source precedence, Admin edits and image metadata
- [ ] Add regression checks at the affected query boundaries, including unrelated Cards’ raw source pages; measure before and after with the same fixtures
- [ ] Pass the affected app-flow, ingestion and identity-policy tests against the shared local Postgres stack
- [ ] Validate without live scraping, paid calls, production writes or a production catalog restart
