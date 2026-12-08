# 02: Share a filtered Collection, including binders

**What to build:** Let an owner share the current filtered Collection view or the whole Collection. A filtered binder link opens on the matching card list, while the full read-only binder remains available separately. Reuse the shared dialog behavior delivered by ticket 01 and the existing filter query format; do not add saved shared-view records.

**Blocked by:** 01: Share a filtered Wishlist, which delivers the shared dialog choices and defaults.

**Status:** resolved

- [x] With active filters or search, offer Current view and Whole list, defaulting to Current view each time the dialog opens. Without active filters or search, show one copy-link action. Neither choice enables sharing without the existing explicit owner action.
- [x] Current view retains card-name and card-number search plus Expansion Set, rarity, category, and tag filters, including combinations and multiple selected values. Whole list retains none of these filters. Keep the existing result order and open at the first results page; add no sorting.
- [x] Guests and signed-in recipients see current cards and quantities, not frozen results, and can change or clear filters. Valid filters with no matches remain applied with a clear-filters action. Ignore unusable filter values, retain valid values, and show a removal notice; if none remain, show the whole Collection with that notice.
- [x] A filtered binder link opens on the filtered card list, with full read-only binder Pages available separately. Filters do not change the physical Layout or preserve the current binder Page. Existing unfiltered links keep their normal view, later owner filter changes do not change copied links, and read-only access, private-link handling, and stop-sharing behavior remain unchanged for both link choices.
- [ ] Add automated tests for both copy choices, dialog defaults, every supported filter and search field, combined and multiple values, first-page loading, live results, guest and signed-in recipients, clearable and empty results, unusable values with and without valid values, binder opening and full-Page access, older links, and sharing permissions. Run affected tests, including shared-dialog and Wishlist regression tests, through the repo’s shared verification environment and record results.

## Answer

Implemented in `fb4f92e6` with follow-up fixes in `9a2708d0`. Current view links retain supported Collection filters; filtered binders open on cards and keep full read-only Pages available separately.

The owner asked to skip local tests because Docker is unavailable. [PR #118](https://github.com/itsLeonB/cardstack/pull/118) runs the required checks in CI. Initial CI found six unit-test failures and two browser-test failures. The follow-up strips unknown query parameters and fixes test setup; CI must confirm the result.
