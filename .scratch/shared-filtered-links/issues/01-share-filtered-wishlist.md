# 01: Share a filtered Wishlist

**What to build:** Let an owner copy a link to their current Wishlist view or the whole Wishlist. Friends open the intended view without changing who can access the Shared Wishlist. Extend the existing shared dialog for reuse by Collection sharing; reuse the existing filter query format, with no saved shared-view records or separate refactor.

**Blocked by:** None (can start immediately).

**Status:** resolved

- [x] With active filters or search, offer Current view and Whole list, defaulting to Current view each time the dialog opens. Without active filters or search, show one copy-link action. Treat status All as unfiltered. Neither choice enables sharing without the existing explicit owner action.
- [x] Current view retains card-name and card-number search, Expansion Set, rarity, category, tag, and Wishlist status, including combinations and multiple selected values. Whole list retains none of these filters. Keep the existing result order and open at the first results page; add no sorting. Do not include the recipient-specific I have it / I do not have it filter or any recipient holdings.
- [x] Guests and signed-in recipients see current cards and quantities, not frozen results. Status refers to the owner’s owned and wanted quantities. Keep the existing recipient holdings overlay and recipient-specific filtering behavior. Viewers can change or clear the shared filters; valid filters with no matches remain applied with a clear-filters action.
- [x] Ignore unusable filter values, retain valid values, and show a notice that some filters were removed. If none remain, show the whole Wishlist with that notice. Existing unfiltered links still open unfiltered; later owner filter changes do not change copied links. Preserve read-only access, private-link handling, and stop-sharing behavior for both link choices.
- [ ] Add automated tests for both copy choices, dialog defaults, every supported filter and search field, combined and multiple values, first-page loading, live results, guest and signed-in recipients, owner-relative status, recipient-filter exclusion, empty matches, unusable values with and without valid values, older links, and sharing permissions. Run the affected tests through the repo’s shared verification environment and record results.

## Comments

- Implemented in `4ded64a8d8071a6d4fd4ac842942834e01d8bd04` and integrated into `feat/shared-filtered-links`. Host checks report 109 passing tests across 9 files; these do not replace the compose gate. Docker is unavailable. The owner asked to skip local tests and run required checks in CI: [PR #118](https://github.com/itsLeonB/cardstack/pull/118). Ticket 02 can use the shared dialog and search validation.

## Answer

Current view links retain Wishlist filters and search; Whole list links omit them. Shared pages keep usable filters and show a notice for removed values. Local compose and browser checks remain unverified; CI must pass before merge.
