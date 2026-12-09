# 03: Match shared holdings to my Wishlist

**What to build:** Let a signed-in non-owner visitor see how many copies they still need from their Wishlist beside the owner’s held quantities. Offer an optional “On my Wishlist” filter that shows only unmet wants.

**Blocked by:** 01: Share and revoke Master Inventory.

**Status:** ready-for-agent

- [ ] For each Card, compute the visitor’s unmet need as wanted quantity minus their total owned quantity, with a minimum of zero. Include all their Collections and Trade Inbox in owned quantity. Cards absent from their Wishlist have no unmet need. Do not cap needed quantity by the owner’s held quantity or add a separate viewer-owned comparison.
- [ ] Mark unmet matches with needed quantity beside the owner’s quantity. Start with all holdings, subject to any supported saved browsing values. “On my Wishlist” is optional and matches only positive need; fulfilled Wishlist Items do not match. Do not edit either user’s Wishlist or inventory.
- [ ] An empty or fulfilled Wishlist gives no unmet matches. A filtered empty result explains that no cards match and offers a way to clear the comparison filter. Guests and owner self-views have no personal comparison controls or data.
- [ ] Comparison uses only the authenticated visitor’s data. Another visitor, Guest, or owner cannot receive it through responses or caches. Owner-created links do not encode personal data or turn on the comparison filter. Existing sharing revocation and authorization rules still apply.
- [ ] Browser tests cover wanted four with owned three, equal and excess holdings, absent Wishlist Items, empty Wishlist, Trade Inbox holdings, default full view, optional filtering, and Guest and owner views. Focused API checks prove visitor-specific data isolation. Extend existing comparison tests where possible and run affected compose verification. When ticket 02’s browsing controls are present, verify that both filter types combine rather than replace each other; do not add a dependency on ticket 02 just to build the comparison.

Follow the approved feature spec. Reuse the shared Wishlist’s existing comparison patterns where they fit, but compare unmet wants rather than adding its viewer-owned quantity controls. No new test-only interface, Trade integration, or sharing prerequisite is part of this ticket.
