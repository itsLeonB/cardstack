# 01: Share and revoke Master Inventory

**What to build:** Let an owner enable sharing from Master Inventory and copy a read-only link that works for Guests. Show live combined quantities across all Collections, including private Collections and Trade Inbox, without revealing storage details. Let the owner revoke access and generate a fresh link when sharing resumes.

**Blocked by:** None (can start immediately).

**Status:** resolved

- [ ] Sharing starts off, and only the owner can change it. The share control warns that totals include private Collections and Trade Inbox. Master Inventory sharing does not change Collection or Wishlist sharing.
- [ ] Guests and signed-in visitors can open an enabled link and browse Card-level totals, including all result pages. Totals match computed Master Inventory; no stored duplicate holdings or snapshot is introduced. Changes appear on reload, and moving copies between Collections does not change the total. Empty holdings have a clear empty state.
- [ ] The page is read-only and shows the owner’s full name, never email. Shared responses omit source Collection names, identifiers, locations, and storage breakdowns. Existing catalog publication rules still exclude unpublished content. No new cross-links appear on other shared pages, profiles, or Trades.
- [ ] Stopping sharing immediately blocks new reads. Enabling it again produces a fresh link; old links never become valid again. Private, revoked, and nonexistent links return identical not-found results. Invalid credentials do not become Guest access. Follow existing shared-page rate limits, noindex, sitemap exclusion, and cache rules that prevent revoked access.
- [ ] Browser tests prove the owner-to-Guest sharing flow, live aggregation, empty holdings, and revocation across re-enabling. Focused real API checks prove owner-only changes, unavailable-link behavior, response privacy, and publication limits. Reuse existing test tools and run affected compose verification.

Search, filters, existing sorting, and filtered-link choices belong to ticket 02. Personal Wishlist comparison belongs to ticket 03. This ticket must remain usable and safe without either enhancement. Follow the approved feature spec and ADR-0032; do not change Trade visibility or existing shared-resource links. Exact reuse points require code inspection before implementation.

## Answer

Implementation complete in commit `d483c9d4001d0adf8093a9a00dd6528edde3dc92`, fast-forwarded into `feat/shared-master-inventory`. The safety spot-check found no integration blocker. Candidate and integrated diff checks passed.

Runtime checks NOT RUN under the user’s Docker exception; Go and Bun are unavailable on the host. The test checkbox stays unchecked because the added browser and API tests have not run.
