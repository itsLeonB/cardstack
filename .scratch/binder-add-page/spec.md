# Correct binder contents recorded one face too early

Status: ready-for-agent

## Problem Statement

Binder owners can record cards on the wrong face of a Leaf. Adding a Leaf shifts later Pages by two, so it cannot correct contents recorded one face too early. Moving each Slot by hand makes this correction slow and risks further mistakes.

## Solution

Add **Add Page** beside the existing binder controls, with choices to insert before or after the current Page. Leave the inserted Page empty and shift every later Page’s contents and pending Page Review forward by one. Keep each card in its original row and column.

A Leaf remains one physical sheet with two Pages. This action corrects recorded positions; it does not create a physical sheet with only one face. Reuse an empty last Page when possible. Add a Leaf when the shift needs more space, including space for a pending review.

## User Stories

1. As a binder owner, I want to add an empty Page before the current Page, so that I can correct contents recorded one face too early.
2. As a binder owner, I want to add an empty Page after the current Page, so that I can correct the sequence from that boundary.
3. As a binder owner, I want all later contents to move together, so that I do not correct each Page by hand.
4. As a binder owner, I want earlier Pages to stay unchanged, so that correct placements remain correct.
5. As a binder owner, I want cards to keep their row and column, so that each Page keeps its arrangement.
6. As a binder owner, I want Unidentified Slots to move with identified cards, so that every recorded physical card keeps its position.
7. As a binder owner, I want card quantities to stay unchanged, so that correcting positions does not change ownership totals.
8. As a binder owner, I want pending Page Reviews to follow their original contents, so that later confirmation changes the intended Page.
9. As a binder owner, I want an empty last Page to absorb the shift, so that the app does not add an unused Leaf.
10. As a binder owner, I want the app to add a Leaf when the last Page contains cards, so that the correction loses nothing.
11. As a binder owner, I want a pending review on an empty last Page to keep its destination, so that unfinished scanning work survives.
12. As a binder owner, I want every Leaf to retain front and back Pages, so that the app still describes my physical binder.
13. As a binder owner, I want Add Leaf to keep its current behavior, so that adding a physical sheet remains a separate action.
14. As a binder owner, I want a failed correction to leave saved contents unchanged, so that I can retry without repairing partial changes.

## Implementation Decisions

The implementation keeps the current Leaf and Page model:

- Keep Leaf ordering, front/back faces, and uniform Page grids. Do not introduce independent Page records or change the glossary definitions.
- Insert before Page N by shifting Pages N onward. Insert after Page N by shifting Pages N+1 onward. Pages before that boundary stay unchanged.
- Move each affected Slot’s contents to the next Page at the same row and column. Preserve Card identities, empty positions, and Unidentified states. Leave the inserted Page empty.
- Keep Inventory Entries and Master Inventory quantities unchanged, as required by ADR-0020. This operation rearranges holdings; it neither adds nor removes cards.
- Keep the Leaf count unchanged if the last Page has no contents or pending review and the insertion position fits the current Layout. Otherwise append one Leaf. After shifting, any unused final face stays empty.
- Inserting after the final Page needs a new Leaf because the selected insertion position lies beyond the current Layout. Do not shift the former final Page in this case.
- Shift pending Page Reviews at or after the insertion boundary by one, including reviews of empty Pages. Preserve review choices, progress, and the existing ability to resume them. Earlier reviews stay unchanged.
- Count a pending review on the last Page as requiring space even when that Page has no saved contents. Account for that review when deciding whether to append a Leaf.
- Extend the existing binder service, authorized HTTP API, client mutation, binder controls, and review-position handling. Choose the exact request shape during implementation; retain existing Add Leaf contracts.
- Validate binder ownership, Layout presence, and the insertion position before changing saved contents. Apply saved Slot shifts and any Leaf addition in one transaction. Keep pending reviews unchanged when the saved operation fails.
- Preserve existing Add Leaf and Remove Leaf behavior. Do not interpret Add Page as an alias for adding a Leaf at the selected position.

## Testing Decisions

Use the existing binder HTTP API and binder UI test boundaries. The owner approved these boundaries during the design session. Assert saved results and visible actions, not helper calls or internal row-update order.

The test plan covers these groups:

1. **Positions:** insert before and after a Page, including the first Page, a middle Page, and after the final Page. Verify the empty inserted Page, unchanged earlier Pages, and preserved row and column positions across Leaf boundaries.
2. **Contents and quantities:** use multiple Cards, repeated copies, empty Slots, and Unidentified Slots. Verify that no contents disappear or duplicate. Assert unchanged Inventory Entries and Master Inventory totals through existing read APIs.
3. **Capacity:** reuse an empty last Page without growing. Add one Leaf when the last Page contains an identified card or an Unidentified Slot. Cover insertion after the final Page and the empty spare face after growth.
4. **Reviews:** verify shifted pending reviews, unchanged earlier reviews, a pending review on an empty last Page, preserved review choices, and confirmation against the new Page. Verify that failed requests leave review positions unchanged.
5. **Safety and existing actions:** reject invalid positions, non-binder Collections, and requests from another owner without changes. Verify all-or-nothing saved changes. Retain coverage for the existing Add Leaf and Remove Leaf actions.

Existing binder position, placement, and Slot route tests establish the HTTP-boundary pattern. Existing binder view, pending-review, and review-position tests establish the UI pattern. Extend those tests instead of adding production interfaces solely for testing. Run affected checks through the shared compose verification workflow.

## Out of Scope

This change does not include:

- Removing one Page, shifting contents backward, or adding a dedicated undo action
- Moving or swapping one whole Page independently of later Pages
- Independent Pages, odd Page counts, per-Page grid sizes, or changes to the physical Leaf model
- Changes to scanning, Card matching, or collection quantities
- Changes to existing Add Leaf and Remove Leaf semantics

## Further Notes

The design keeps the existing meanings of Leaf, Page, Slot, Unidentified, and Page Review. No glossary change or new architectural decision record is needed.

For example, a binder has four Pages with contents A, B, C, and an empty final Page. Adding before Page 2 produces A, empty, B, C without adding a Leaf. If the final Page instead contains D, the result is A, empty, B, C, D, empty across three Leaves.

This spec records the agreed design only. It does not authorize implementation in this session.
