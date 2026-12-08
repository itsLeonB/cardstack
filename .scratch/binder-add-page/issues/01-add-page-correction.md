# 01: Add Page to correct binder face positions

**What to build:** Let a binder owner choose **Add Page** before or after the current Page. Insert an empty Page by shifting all later contents and pending Page Reviews forward by one. Preserve paired Leaves and add a Leaf only when the correction needs more space. Deliver the complete API and UI behavior with tests.

**Blocked by:** None (can start immediately).

**Status:** ready-for-agent

## Acceptance criteria

- [ ] Offer Add Page before and after the current Page. Before Page N shifts Pages N onward; after Page N shifts Pages N+1 onward. Keep earlier Pages unchanged and leave the inserted Page empty.
- [ ] Move every affected Card and Unidentified Slot forward by one Page at the same row and column. Preserve empty positions. Do not lose or duplicate contents across Leaf boundaries.
- [ ] Keep Inventory Entries and Master Inventory quantities unchanged, following ADR-0020. Keep the existing Leaf and Page definitions and uniform grid shape.
- [ ] Reuse the empty final Page without adding a Leaf when the insertion fits the current Layout and that final Page has neither contents nor a pending review. Otherwise append exactly one Leaf. Keep each Leaf’s front and back Pages, leaving any spare final face empty.
- [ ] Allow insertion after the final Page by appending one Leaf. Leave the former final Page’s contents unchanged in this case.
- [ ] Shift pending Page Reviews at or after the insertion boundary by one, including reviews of empty Pages. Preserve choices, progress, and resume behavior. Leave earlier reviews unchanged. Confirming a shifted review updates its new Page.
- [ ] Let a pending review on an empty final Page trigger Leaf growth when that review must shift beyond the current Layout.
- [ ] Reject requests from another owner, invalid positions, and Collections without a Layout before changing saved contents. Keep all saved Slot shifts and any Leaf addition in one transaction. Failed requests leave saved contents and pending review positions unchanged.
- [ ] Keep existing Add Leaf and Remove Leaf behavior unchanged. Do not add single-Page removal, backward shifts, whole-Page swaps, a dedicated undo action, or independent Page records.
- [ ] Extend the existing binder HTTP API and UI test boundaries. Cover before/after insertion, the first and middle Pages, insertion after the final Page, mixed contents, unchanged quantities, capacity reuse and growth, pending review movement and confirmation, ownership checks, and failure behavior. Assert external behavior rather than helper calls or internal update order.
- [ ] Run affected checks through the shared compose verification workflow. Record results and any checks that could not run. Do not add production interfaces solely for testing.
