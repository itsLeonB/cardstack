# 02: Browse and share a filtered Master Inventory view

**What to build:** Let visitors search and filter Shared Master Inventory with the existing Master Inventory browsing controls. Let owners copy the current view or whole inventory so recipients start with the intended view and can clear it.

**Blocked by:** 01: Share and revoke Master Inventory.

**Status:** resolved

- [x] Shared Master Inventory supports the owner view’s existing search, supported filters, multiple selections, combinations, and ordering. Reuse any existing sorting; do not add a new sort control. Browsing remains read-only for Guests and signed-in visitors.
- [x] With active search or filters, the share dialog offers Current view and Whole list and defaults to Current view each time it opens. Without active search or filters, it shows one copy-link action. Current view retains supported browsing values but resets pagination; Whole list omits filters. Earlier links do not change when the owner changes controls.
- [x] Recipients see visible, changeable, clearable filters and can browse all holdings. Filters are starting values, never access restrictions. Unfiltered links keep the full default view, subject to pagination. Valid filters with no matches stay visible with a clear-filters action.
- [x] Unusable values follow existing shared-link behavior: ignore unusable values, retain valid values, and show a notice; if none remain, show the full view with that notice. Every filtered link obeys the same revocation and privacy rules as the whole-inventory link. Owner-created links never capture visitor-specific Wishlist state.
- [ ] Browser tests prove copied-link choices, saved search and filter combinations, reset pagination, Guest and signed-in browsing, clearable and empty views, and unusable-value handling. Extend existing filtered-link proof where possible and run affected compose verification; add API assertions only for unproven access behavior.

Follow the approved feature spec and existing filtered-link conventions. No dependency on ticket 03 is required. Keep changes compatible with its optional visitor filter; do not require personal comparison to browse or share a starting view.

## Answer

Merged candidate `a06f23959c535d4b7f1737f4af042d2651053722` into `feat/shared-master-inventory` in merge commit `612b7c3faea18f4408b4ccb7db233e39495f78cf`. The merge preserves tickets 01 and 03.

- Source inspection confirms all six catalog filters, copy scopes, removed-value notices, clearable empty views, and privacy controls. Checked items record source inspection, not runtime proof.
- Extended the existing visitor browser test before merging, in `d688c93`. It checks saved search/category values with Wishlist filtering and retains those values when clearing comparison. The owner-copy test rejects personal comparison state. Neither red nor green browser execution ran.
- Static checks pass against the complete changed parent source: `git diff a2f7e5a1...HEAD --check`, `scripts/check-conventions.sh`, 16 Go syntax/format checks, 21 TypeScript syntax checks, 410 OpenAPI references, and Prettier core on eight non-generated TypeScript files.
- Node regeneration checks pass for 162 frontend and 71 admin generated files using copied parent inputs. Generated URL checks preserve repeated catalog values alongside `onMyWishlist=true`. Semantic source inspection confirms both filters reach the same query, facets recheck the link without comparison data, and session safeguards remain intact.
- Runtime tests and canonical compose gates NOT RUN under the approved Docker exception. No build, database/API tests, browser tests, typecheck, lint, or Go OpenAPI regeneration ran. Full Prettier failed because `tw-animate-css` is absent; core formatting passed. The runtime checkbox stays unchecked.

Standards candidate `b55c27647158b0a645dc6ab8364684eae46b55fa` fixes initial-entry Retry, mapper ownership, and shared session guards. This follow-up keeps later-page recovery on Load more and extends the browser test to both failure states. Guest/self privacy and monotonic session-version rejection remain intact by source inspection. Added browser, API, and session tests have NOT RUN. Final source syntax/format, conventions, whitespace, and Node client regeneration checks pass; runtime verification remains open under the approved Docker exception.
