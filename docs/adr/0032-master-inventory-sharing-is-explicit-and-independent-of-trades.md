# Master Inventory sharing is explicit and independent of Trades

Owners can choose to share their whole Master Inventory through a read-only link, independently of Collection and Wishlist sharing. This includes quantities from private Collections and Trade Inbox, but never Collection names, locations, or storage breakdowns. Sharing starts off. Disabling sharing revokes the link; enabling it again creates a fresh link that does not restore old access.

This decision supersedes ADR-0028's rejection of optional whole-inventory sharing, not its Trade access rules. A Trade still shows only offered items. Joining or opening a Trade never requires anyone to share Master Inventory.

## Considered options

- Share only totals from Shared Collections. Rejected because those totals would not represent Master Inventory and would omit private holdings.
- Keep Collection links as the only way to show owned cards. Rejected because visitors would need several links and would have to add quantities themselves.
- Make inventory sharing a prerequisite for Trades. Rejected because agreeing to one exchange must not require exposing all holdings.
- Enable optional sharing of all totals, independently of Trades. Chosen because owners explicitly choose disclosure and visitors get complete quantities.

## Consequences

- Enabling sharing reveals quantities from private Collections and Trade Inbox too. The share control must state this before the owner enables it.
- Shared quantities remain computed from Inventory Entries. Sharing adds access state, not another holdings store.
- Shared access follows ADR-0025's read-only, link-only, no-indexing, name-only identity rules. The new resource needs a revocable identity for each enabled sharing period, unlike the existing fixed Wishlist path.
- Filters only set the starting view. They cannot conceal parts of the owner's holdings from a visitor who has the link.
- A signed-in visitor can compare holdings with their own unmet Wishlist quantities without sharing their own inventory or Wishlist.
- Revoking access cannot erase quantities a visitor already copied.

See the [feature spec](../../.scratch/shared-master-inventory/spec.md) for browsing and comparison requirements. This decision records approved behavior; implementation remains pending.
