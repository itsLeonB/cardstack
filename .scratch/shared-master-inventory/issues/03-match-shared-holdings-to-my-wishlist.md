# 03: Match shared holdings to my Wishlist

**What to build:** Let a signed-in non-owner visitor see how many copies they still need from their Wishlist beside the owner’s held quantities. Offer an optional “On my Wishlist” filter that shows only unmet wants.

**Blocked by:** 01: Share and revoke Master Inventory.

**Status:** resolved

- [x] For each Card, compute the visitor’s unmet need as wanted quantity minus their total owned quantity, with a minimum of zero. Include all their Collections and Trade Inbox in owned quantity. Cards absent from their Wishlist have no unmet need. Do not cap needed quantity by the owner’s held quantity or add a separate viewer-owned comparison.
- [x] Mark unmet matches with needed quantity beside the owner’s quantity. Start with all holdings, subject to any supported saved browsing values. “On my Wishlist” is optional and matches only positive need; fulfilled Wishlist Items do not match. Do not edit either user’s Wishlist or inventory.
- [x] An empty or fulfilled Wishlist gives no unmet matches. A filtered empty result explains that no cards match and offers a way to clear the comparison filter. Guests and owner self-views have no personal comparison controls or data.
- [x] Comparison uses only the authenticated visitor’s data. Another visitor, Guest, or owner cannot receive it through responses or caches. Owner-created links do not encode personal data or turn on the comparison filter. Existing sharing revocation and authorization rules still apply.
- [ ] Browser tests cover wanted four with owned three, equal and excess holdings, absent Wishlist Items, empty Wishlist, Trade Inbox holdings, default full view, optional filtering, and Guest and owner views. Focused API checks prove visitor-specific data isolation. Extend existing comparison tests where possible and run affected compose verification. When ticket 02’s browsing controls are present, verify that both filter types combine rather than replace each other; do not add a dependency on ticket 02 just to build the comparison.

Follow the approved feature spec. Reuse the shared Wishlist’s existing comparison patterns where they fit, but compare unmet wants rather than adding its viewer-owned quantity controls. No new test-only interface, Trade integration, or sharing prerequisite is part of this ticket.

## Answer

Implemented in commit `2b4cf983ab579174981912a5b763b1df73f2ac43`, merged with `git merge --ff-only` into `feat/shared-master-inventory`. Scope follows [the approved spec](../spec.md).

- Code spot-check confirms live wanted-minus-owned totals across all Collections, authenticated visitor scoping, an unfiltered default, and no personal comparison for Guests or the owner. Checked implementation items record source inspection, not runtime proof.
- Static checks pass: `git diff a2f7e5a1...HEAD --check`, `scripts/check-conventions.sh`, OpenAPI JSON parsing, and syntax checks for the 14 changed Go/TypeScript files. The static helper selected `7e6fc0c513792f5ef26c39d91486a883e41757c0..HEAD`, not the clean working-tree diff.
- Contract assertions and frontend/admin client regeneration checks pass using parent inputs copied to a temporary directory. Regeneration did not write to the parent checkout.
- Runtime tests NOT RUN under the approved Docker exception: no Go build, database/API tests, browser tests, typecheck, lint, or compose verification. The runtime test checkbox stays unchecked.
- Merge commit `612b7c3faea18f4408b4ccb7db233e39495f78cf` combines ticket 02 with this implementation. The existing visitor browser test now checks saved search/category values alongside comparison and retains them when clearing comparison. Source and generated-contract checks pass; browser red/green execution remains unverified under the approved Docker exception.
