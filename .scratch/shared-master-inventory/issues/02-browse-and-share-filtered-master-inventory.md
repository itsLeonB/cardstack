# 02: Browse and share a filtered Master Inventory view

**What to build:** Let visitors search and filter Shared Master Inventory with the existing Master Inventory browsing controls. Let owners copy the current view or whole inventory so recipients start with the intended view and can clear it.

**Blocked by:** 01: Share and revoke Master Inventory.

**Status:** ready-for-agent

- [ ] Shared Master Inventory supports the owner view’s existing search, supported filters, multiple selections, combinations, and ordering. Reuse any existing sorting; do not add a new sort control. Browsing remains read-only for Guests and signed-in visitors.
- [ ] With active search or filters, the share dialog offers Current view and Whole list and defaults to Current view each time it opens. Without active search or filters, it shows one copy-link action. Current view retains supported browsing values but resets pagination; Whole list omits filters. Earlier links do not change when the owner changes controls.
- [ ] Recipients see visible, changeable, clearable filters and can browse all holdings. Filters are starting values, never access restrictions. Unfiltered links keep the full default view, subject to pagination. Valid filters with no matches stay visible with a clear-filters action.
- [ ] Unusable values follow existing shared-link behavior: ignore unusable values, retain valid values, and show a notice; if none remain, show the full view with that notice. Every filtered link obeys the same revocation and privacy rules as the whole-inventory link. Owner-created links never capture visitor-specific Wishlist state.
- [ ] Browser tests prove copied-link choices, saved search and filter combinations, reset pagination, Guest and signed-in browsing, clearable and empty views, and unusable-value handling. Extend existing filtered-link proof where possible and run affected compose verification; add API assertions only for unproven access behavior.

Follow the approved feature spec and existing filtered-link conventions. No dependency on ticket 03 is required. Keep changes compatible with its optional visitor filter; do not require personal comparison to browse or share a starting view.
