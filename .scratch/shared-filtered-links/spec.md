# Share a filtered Wishlist or Collection

Status: Implemented on `feat/shared-filtered-links` in [PR #118](https://github.com/itsLeonB/cardstack/pull/118). Both tickets are resolved; final CI checks remain required before merge.

## Goal

As an owner, I want to share a Wishlist or Collection with its current filters so friends see the cards I meant to show.

## Confirmed behavior

- When filters apply, offer two share choices: Current view or Whole list. Default to Current view each time the dialog opens.
- Without active filters or search, show one copy-link action because both choices produce the same link.
- A current-view link keeps the existing filters and search text, but opens at the first results page. Keep the existing result order; do not add sorting.
- Show current cards and quantities when the link opens, not a frozen copy of the results.
- Filters set the starting view, not access limits. Viewers can change or clear them and browse the whole Shared Wishlist or Collection.
- If the saved filters match no cards, keep them, show no matches, and offer a clear-filters action.
- Existing links without filters keep the normal unfiltered view. Later filter changes do not change earlier links.
- Existing sharing permissions still apply. Neither link choice enables sharing without the owner's existing explicit action, and stopping sharing still blocks both links.
- Ignore unusable filter values, apply the remaining valid values, and show a notice that some filters were removed. If none remain, show the whole list with that notice.
- A filtered binder link opens on the filtered card list. Keep the full, read-only binder Pages available separately; filters do not change the binder's physical layout or preserve its current Page.

## Included filters

Both resource types include card-name and card-number search plus Expansion Set, rarity, category, and tag filters, including multiple selected values. Wishlists also include status: All, Still needed, or Fulfilled. All is the unfiltered status.

The signed-in recipient's existing I have it / I do not have it filter remains recipient-specific. Owner-created links do not capture a recipient's holdings or enable that filter.

## Checks required for implementation

1. For both resource types, Current view copies each supported filter and search value, including combinations and multiple selections; Whole list copies no filters.
2. With active filters, the dialog defaults to Current view. With no active filters, it shows one copy-link action.
3. Guests and signed-in recipients open the intended filtered view at the first results page. Wishlist status still refers to the owner's owned and wanted quantities.
4. Filters remain visible and clearable. Empty matches keep valid filters; unusable values produce a notice and leave valid values applied. Old unfiltered links still work.
5. Filtered binder links open on the card list with the full binder available separately. Sharing permissions and stop-sharing behavior stay unchanged.

## Code findings

The shared routes already accept the existing filter query parameters, but the owner's share components build links from slugs alone. Neither page has a sort control. Reuse the existing route filter format rather than adding saved shared-view records.

- Owner link creation: `frontend/src/components/wishlist/wishlist-share.tsx` and `frontend/src/components/collections/collection-share.tsx`
- Shared view routes: `frontend/src/routes/s/$profileSlug/wishlist.tsx` and `frontend/src/routes/s/$profileSlug/$collectionSlug.tsx`
- Filter definitions: `frontend/src/lib/catalog-search.ts` and `frontend/src/lib/wishlist.ts`
- Existing access decision: [Shared pages are link-only](../../docs/adr/0025-shared-pages-are-link-only-and-identified-by-stored-slugs.md)

## Not included

Frozen results, new sort controls, restricted access to only matching cards, saved owner-wide filter defaults, and sharing a particular binder Page are outside this feature.

## Related terms

See [Shared, Wishlist, and Collection](../../GLOSSARY.md).
