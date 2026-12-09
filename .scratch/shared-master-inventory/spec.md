# Share my Master Inventory

Status: resolved

## Problem Statement

Owners can share individual Collections and their Wishlist, but cannot share a combined view of all their holdings. A friend must inspect separate links and add quantities to find cards they still need.

## Solution

Let owners explicitly share their live Master Inventory through a read-only link. Show totals across every Collection, including private Collections and Trade Inbox, without revealing where cards are stored. Let signed-in visitors compare those holdings with their own unmet Wishlist quantities.

## User Stories

### Owner control

1. As an owner, I want sharing off by default, so that my combined holdings stay private until I choose to share.
2. As an owner, I want a share control on Master Inventory, so that I can copy a link to my holdings.
3. As an owner, I want to stop sharing, so that existing links stop granting access immediately.
4. As an owner, I want a fresh link when I enable sharing again, so that revoked links never work again.
5. As an owner, I want to share Master Inventory without changing Collection or Wishlist sharing, so that those choices stay independent.

### Shared contents

6. As a visitor, I want combined quantities per Card, so that I can see the owner's total holdings.
7. As an owner, I want totals to include private Collections and Trade Inbox, so that my shared totals match Master Inventory.
8. As an owner, I want Collection names and locations hidden, so that sharing totals does not reveal my storage arrangements.
9. As a visitor, I want current quantities when I load the page, so that the view reflects changes since the link was copied.
10. As a Guest, I want to open the link without signing in, so that I can inspect the owner's holdings.

### Browsing and identity

11. As a visitor, I want read-only controls, so that I cannot change another person's holdings.
12. As a visitor, I want the same browsing controls as Master Inventory, so that I can search, filter, and use its existing ordering.
13. As an owner, I want the copied link to retain my starting view, so that recipients see the cards I selected first.
14. As a visitor, I want to clear the link's filters, so that I can inspect all shared holdings.
15. As an owner, I want visitors to see my full name but never my email, so that they can identify whose holdings they see.

### Wishlist comparison

16. As a signed-in non-owner visitor, I want to see how many copies I still need, so that I can compare holdings with my Wishlist.
17. As a visitor who wants four copies and owns three, I want the page to show one still needed, so that it does not overstate my need.
18. As a visitor whose wanted quantity is fulfilled, I want that Card excluded from unmet matches, so that I see only outstanding needs.
19. As a signed-in non-owner visitor, I want an optional “On my Wishlist” filter, so that I can limit results to unmet wants.
20. As a visitor, I want all holdings shown by default, subject to the owner's saved starting view, so that comparison does not silently narrow the inventory.

### Privacy and empty views

21. As an owner, I want no new links from existing Shared pages, so that enabling sharing does not create cross-page discovery.
22. As a visitor with no unmet matching wants, I want a clear empty result and a way to clear the comparison filter, so that I can return to all holdings.
23. As a Guest, I want to see only owner quantities, so that the page does not imply a personal Wishlist comparison.
24. As a visitor, I want unavailable links to give the same not-found result, so that I cannot distinguish private inventories from nonexistent ones.
25. As a visitor, I want my Wishlist comparison to stay personal, so that another visitor or the owner cannot receive my comparison data.

## Implementation Decisions

- Keep Master Inventory computed from Inventory Entries. Do not create a second stored set of holdings or a snapshot.
- Sharing covers all holdings, regardless of source Collection sharing state. Show Card-level totals only; do not return source Collection names, identifiers, locations, or storage breakdowns through the shared response.
- Show a privacy notice at the share control: enabling sharing reveals total quantities from private Collections and Trade Inbox too.
- Keep Master Inventory sharing independent of Collection and Wishlist sharing. Reuse existing owner-only authorization for changing sharing settings.
- Give each enabled sharing period its own stored, revocable link identity. Do not use a fixed profile-only path that becomes valid again after re-enabling. Exact route, storage fields, and API names remain implementation choices.
- Revocation blocks new reads through every filtered and unfiltered form of that link immediately. It cannot erase information visitors already copied.
- Reuse shared-page identity and access rules: full name, no email, read-only Guest access, no indexing or sitemap entry, rate limiting, and identical not-found responses for private, revoked, and nonexistent links. Invalid credentials must not become Guest access.
- Add the owner share control only on Master Inventory. Do not add cross-links from Shared Collections, Shared Wishlists, profiles, or Trades.
- Reuse existing Master Inventory search, supported filters, and sorting if present. Do not invent a new sort control. Follow the existing filtered-link convention for Current view versus Whole list and reset result pagination when copying a starting view.
- Filters set the starting view, not access limits. Viewers can change or clear them. A valid filter with no matches stays visible; unusable values follow the existing shared-link handling.
- For signed-in non-owner visitors, calculate needed quantity from their own Wishlist and Master Inventory: wanted minus owned, with a minimum of zero. A Card matches “On my Wishlist” only when needed quantity is positive. Quantity held by the owner does not cap the visitor's needed quantity.
- Show the owner's held quantity and mark unmet matches with the visitor's needed quantity. Do not add a separate viewer-owned quantity comparison. Cards absent from the visitor's Wishlist have no unmet need.
- Start without the viewer-specific filter, while honoring valid owner-saved browsing values. Do not encode a visitor's Wishlist data or personal comparison state in owner-created links.
- Guests and owner self-views have no visitor Wishlist comparison. A visitor with an empty or fulfilled Wishlist has no unmet matches.
- Follow current catalog publication rules; sharing must not expose unpublished Cards or sets. Ensure personalized responses cannot leak between visitors through caches.
- Extend the existing Master Inventory read behavior and shared-page components where they fit. Exact module boundaries and API contracts require implementation-time inspection; no new framework or test-only production interface is part of this spec.

## Testing Decisions

Use the existing browser test setup as the main boundary. Assert visible behavior rather than component state, query shape, helper calls, or internal storage choices. Use focused API checks for access and response privacy that browser assertions cannot prove.

- Browser coverage: owner enabling, copying, stopping, and re-enabling sharing; Guest opening; signed-in non-owner comparison; clearable filters; saved starting view; read-only controls; empty holdings and empty matches.
- Seed holdings for the same Card across ordinary, private, and Trade Inbox Collections. Confirm one combined total, then change holdings and reload the shared view to confirm live reads. Moving copies between those Collections must not change the total.
- Use distinct owners and visitors. Check wanted four and owned three gives one needed; equal or excess owned quantity gives no unmet match; absent Wishlist items do not match. Include own holdings in Trade Inbox when calculating need.
- Check that the default view includes nonmatching Cards, while “On my Wishlist” shows only positive unmet needs. Guests and owner self-views do not get personal comparison controls or data. Confirm saved owner filters combine with, rather than replace, the visitor filter.
- API coverage: only the owner can change sharing; private, revoked, and nonexistent links return the same not-found result; old links remain invalid after re-enabling; shared responses omit email and Collection details; comparison data belongs only to the authenticated visitor; invalid tokens do not gain Guest access.

Prior art is the existing Shared Collection browser suite, filtered shared-link behavior, shared Wishlist visitor comparison, and the compose-based verification stack. Prefer extending these tests over duplicating their existing proof. Real authentication remains real where the test setup requires it; API authorization checks must exercise the real authorization boundary, not a browser stub.

Run affected verification scripts through the shared compose stack during implementation. No application tests are required for publishing this spec alone.

## Out of Scope

- Snapshot exports, selected-Collection aggregates, exclusion rules, or reduced quantities that no longer represent Master Inventory.
- Editing through shared links, reservations, “for trade” flags, automatic Trade creation, or a promise that shown copies are available for trade.
- Viewer-owned quantity comparisons, Wishlist changes, or automatic removal of fulfilled Wishlist Items.
- Search discovery, cross-links between shared resources, new sort controls, or changes to existing Collection and Wishlist link behavior.
- New auth systems, dependencies, a second holdings store, or test-only production interfaces.

## Further Notes

The owner approved this scope and the browser-first test approach during the design interview. This spec requests implementation later; publishing it does not implement sharing.

[Master Inventory and sharing terms](../../GLOSSARY.md) define the domain. [ADR-0002](../../docs/adr/0002-master-inventory-is-computed.md) keeps holdings computed. [ADR-0032](../../docs/adr/0032-master-inventory-sharing-is-explicit-and-independent-of-trades.md) changes the earlier rejection of optional whole-inventory sharing without changing Trade visibility.

Code inspection was partial because Serena's Go symbol tools could not start without Go. Existing documentation confirms filtered-link behavior and the shared-page and Trade rules, but exact runtime contracts and reuse points need inspection before code changes. The docs do not claim that the requested feature already exists.

## Answer

All three tickets now have implementations on `feat/shared-master-inventory`. Merge commit `612b7c3faea18f4408b4ccb7db233e39495f78cf` combines saved browsing values with personal Wishlist comparison. See [ticket 02 verification](issues/02-browse-and-share-filtered-master-inventory.md#answer) for static results and the combined browser test.

Runtime verification remains open under the approved Docker exception. Browser/API tests, builds, typecheck, lint, canonical compose gates, and Go OpenAPI regeneration did not run. Resolved records implementation completion, not runtime or merge-readiness proof.
