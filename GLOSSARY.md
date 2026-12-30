# Cardstack

A TCG collection tracker: users record which physical cards they own, across multiple named groupings, and see a combined total across everything they own.

## Language

**Game**:
A distinct trading card game (Pokémon TCG, Riftbound, ...). Each Game owns its own set of card attributes — Pokémon's HP/types/attacks don't apply to Riftbound, and the model must not assume they're universal.

**Series**:
An optional grouping of one or more Expansion Sets released under one named product line within a Game — Pokémon TCG's Indonesian releases group into four: Scarlet & Violet, Sword & Shield ("Pedang & Perisai"), Sun & Moon ("Matahari & Bulan"), and Mega Evolution ("Evolusi Mega"). Optional because the concept doesn't apply to every Game — a Game with no Series data simply has Expansion Sets belonging to none, not a special case to work around. Carries the same regional-scoping invariant as Expansion Set: a Series is not assumed shared across regions (another region could split the same real-world card eras into a different number of Series, the same way Expansion Sets already split unevenly). A Series has no release date of its own — the date used to order Series for display is derived as the earliest ReleaseDate among its Expansion Sets, computed at read time rather than stored (the attribute ADR-0008 anticipated Series might eventually carry).
_Avoid_: confusing a Series with an Expansion Set — "Scarlet & Violet" names the Series, `SV1V` (or similar) names one Expansion Set within it.

**Expansion Set**:
A released batch of cards within a Game, identified by its own set code and scoped to one specific print edition/region — e.g. `MEG` (English/International Mega Evolution), `m1l`/`m1s` (Japan's Mega Brave / Mega Symphonia), `MA1` (Indonesian Evolusi Mega). Belongs to zero or one Series. Regions are not locale variants of one shared set: the same real-world card era can be split into a different number of Expansion Sets per region (Japan splits Mega Evolution into two sets where Indonesia and English each have one). MVP models only Indonesian print editions, across the four Series listed above; other regions (EN, JP) are out of scope until explicitly added, each as their own distinct Expansion Sets.
_Avoid_: assuming an Expansion Set is shared or reused across regions by default.

**Card**:
A specific printed card design within exactly one Expansion Set — number and rarity are scoped to that Expansion Set, not shared across regions. Where one upstream source bundles several locale names onto a single record (TCGDex's Asia-region SV data carries `id`/`ja`/`zh-tw`/`th` names on one shared file, because those storefronts happen to sell an identical print run), that's a detail of that source's data shape for that specific print edition — not a general rule that a Card spans regions. A future Japan or English Expansion Set gets its own, unrelated Cards, even for "the same" real-world card. Printed numbers need not be unique within an Expansion Set: Champion, Finalist and Top 4 versions of Simbol Kemenangan are distinct Cards even when they share a name and printed number. This is the unit quantities are tracked against in MVP (see Card Variant).

**Card Embedding**:
The vector that an image-embedding model makes from a Card's hosted image, stored with the name of the model that produced it and a source naming which image was embedded, so a Card can hold several (one per model and source). Card scanning matches a photo to a Card by comparing the photo's vector with Card Embeddings of the same model; a Card with no hosted image has none and cannot be matched.
_Avoid_: calling it a Card attribute or a Card Variant — it describes the picture, not the print, and changing the model replaces every row.

**User-supplied Embedding**:
A Card Embedding made from a user's photo instead of the catalog image: the photo of a Correction that an Admin approved, embedded as an extra image of the Card the user chose, so the next photo of the same print scores higher. Only an Admin's approval makes one, and it belongs to the one print the user chose, not to its Reprints.
_Avoid_: calling the photo a catalog image — it is only ever embedded, never shown as the Card's picture.

**Card Category**:
The primary, mutually-exclusive structural classification every Card has within its Game — Pokémon TCG's are `Pokémon`/`Trainer`/`Energy`; another Game defines its own vocabulary (e.g. a hypothetical Creature/Land/Spell split). Exactly one Category per Card. Generalizes across Games as a concept even though the vocabulary of values is Game-specific — distinct from Card Tag, which is non-exclusive and secondary.

**Card Rarity**:
The print-rarity tier of a Card, exactly one per Card. A first-class, per-Game lookup table (not plain text) — Pokémon TCG's vocabulary (`C`/`U`/`R`/.../`SAR`/`MUR`/`FUR`/...) is a cryptic code, unlike Card Category's already-legible labels, so it's decoded through a real row rather than stored raw (ADR-0009). Scoped to `(Game, code)`, not to Series or Expansion Set: within Pokémon TCG the *active* tier roster rotates print-era to print-era (older Series produced `UR`; Evolusi Mega instead produces `SAR`/`MUR`/`FUR`; `MUR` itself stops appearing after Evolusi Mega's fifth set) — but no code has been observed to change meaning, so a Game-wide vocabulary is correct even though not every Expansion Set uses every row in it.
_Avoid_: assuming an unused rarity code on an older/newer Expansion Set means the vocabulary is Set-scoped — it means that tier simply wasn't produced in that print run, not that the code means something else there.

**Regulation Mark**:
A letter (`A`-`J` observed so far) printed on every Card, controlling official tournament format legality (Standard/Expanded) — not a rarity, not a category, and not decoded into a lookup row. Captured verbatim into Card's Game-specific `attributes` rather than resolved into a format label: which marks are Standard-legal is a floor comparison that moves every yearly rotation, so freezing a computed "Standard"/"Expanded" bucket at ingestion time would go stale (ADR-0010). `A`/`B`/`C` are legitimate, Asia-only marks from the Sun & Moon era (the "Matahari & Bulan" Series) — expected to appear on cards from that Series, not a scraping error.
_Avoid_: confusing this with Card Rarity — both are short, cryptic-looking per-card codes, but Rarity is print-tier (`C`/`U`/`R`/`RR`/...) and Regulation Mark is format legality (`A`-`J`); the two vocabularies even coincidentally overlap on the letter `C`, which means something completely different in each. Also avoid inventing a third "format" bucket beyond Standard/Expanded on this data — no such official format exists (ADR-0010).

**Card Tag**:
Zero or more secondary classification labels a Card carries beyond its Category — Pokémon TCG's Trainer/Energy subtype markers (`Item`/`Supporter`/`Stadium`/`Pokémon Tool`/`Energi Dasar`/`Energi Spesial`) are what's actually modeled here, one structurally-exposed value per Card. Vocabulary is entirely Game-defined; what generalizes across Games is the mechanism (an arbitrary, multi-valued label set per Card), not the labels themselves.
_Avoid_: conflating Card Tag with Card Variant — a Tag describes what a card *is* (its kind/subtype), a Variant would describe how a specific physical copy was *printed*. Also avoid assuming Pokémon's own special/promotional markers (`ex`/`GX`/`V`/`VMAX`/...) live here in MVP — the source doesn't expose them as structured data (only baked into the card's display name), so they're captured best-effort into Card's Game-specific `attributes` instead, not as a Tag, until a source exposes them cleanly enough to filter on.

**Proxy**:
A stand-in used in place of a Card when playing a deck; it is not a catalog Card.
_Avoid_: treating a Proxy as a Card or as proof that the player owns the Card it represents.

**Card Variant**:
Not modeled in MVP. A specific print finish of a Card (normal, reverse holo, holo, first edition, ...) — dropped from the schema because no data source currently ingested supplies finish/variant data. Inventory Entry and Master Inventory track against Card directly until a source that carries finish data is actually added. Do not conflate with Card Tag (see above).

**Catalog Run**:
One catalog update, from the initial start through any restarts.

**Catalog Attempt**:
One execution of a **Catalog Run**. A restart begins a new attempt within the same run and preserves the earlier attempt’s results.

**Step Report**:
The progress and results of one step in a **Catalog Attempt**.

**Source Report**:
The part of the ingestion **Step Report** that describes results for one **Source**.

**Failure**:
A technical operation that did not succeed during a **Catalog Attempt**. One failure can affect many **Card Source Records**, or the number affected can be unknown.

**Source**:
Who supplies Card and Expansion Set content: the Pokémon Asia site, TCG Collector, or an Admin. Every Card and Expansion Set records the Source that created it and the Source that last updated its metadata. Pokémon Asia supplies missing content and replaces TCG Collector content when it becomes available; existing Pokémon Asia metadata stays unchanged. Admin-edited metadata stays protected, but a changed upstream image may replace the image without changing metadata ownership. An upstream image counts as changed only when its version changed since the last check, not merely because it differs from an Admin-uploaded photo. Sources can identify the same **Card** with different record identifiers or Card numbers. Equivalent numbers within the same **Expansion Set** can establish a unique match, but an **Admin** must confirm a cross-Source number mismatch or a match that relies on a reused Card number; names and images alone do not prove identity. One exception: TCG Collector may fill the logo of any Expansion Set whatever its Sources, but only while that Expansion Set has none, and it changes nothing else on the row, including who last updated it. An Expansion Set shows its logo when it has one and falls back to the cover from the Pokémon Asia site otherwise.
_Avoid_: treating Source priority as permission to overwrite Admin metadata, or treating image replacement as a transfer of metadata ownership.

**Card Source Record**:
A **Source**'s description of a **Card**, with its own record identifier and displayed Card number. That number can differ from the Card's printed number, and several confirmed Card Source Records can describe one **Card**.
_Avoid_: treating a Source's record identifier or displayed number as a universal Card identity, or treating a missing source image as proof that the **Card** has no usable image. Another confirmed **Source** can supply the Card image.

**Final Card**:
A **Card** with a confirmed Pokémon Asia **Card Source Record** and a validated Pokémon Asia image hosted for the catalog. A validated Asia image awaiting hosting needs hosting, not another source ingestion.
_Avoid_: using metadata ownership or an image URL alone as proof that a Card is final.

**Card Match Review**:
An **Admin** review of whether **Card Source Records** describe the same **Card**, retaining both confirmed matches and confirmed differences. An unresolved review holds suspect source records out of the catalog without blocking unrelated catalog work.
_Avoid_: treating a pending review as another **Card**, a failed catalog run, or an automatic retry for unavailable images or metadata.

**Card Merge**:
A confirmed correction that unites duplicate catalog records for one **Card**, moving stored references to the survivor and preserving combined recorded quantities. Former Card identifiers no longer resolve to a Card.
_Avoid_: combining distinct printed designs or **Reprints** as duplicate Cards.

**Published**:
Whether an Expansion Set, with all its Cards, is visible to anyone but an Admin working in the Admin app. An unpublished Expansion Set is in the catalog but absent from every user-facing view, including to an Admin who signs in to the user app: browsing, search, filters, counts, inventory pickers and card scanning. Existing Expansion Sets are published. A set that TCG Collector adds because no other Source had its code starts unpublished, so an operator can check its Cards before anyone can record holdings against them; the operator publishes it by hand. A Card has no Published state of its own: a Card added to an already published Expansion Set is visible at once.
_Avoid_: using "published" for a Card, or for Series — it is a property of the Expansion Set only.

**Curated**:
A Card or Expansion Set that an Admin last updated. Exists because some real Expansion Sets have no usable upstream source — the Indonesian promo set `SM-P` ("Kartu Promo Matahari & Bulan") is absent from the Asia site — so their Cards must be entered by hand.
_Avoid_: calling a Card "custom" or "manual" — those say how it was typed, not whose row it is.

**Collection**:
A user-owned, named grouping of Cards with quantities (a binder, box, or deck). Has a user-given title, an optional description, and an optional maximum card-count limit (a Collection with a Layout has none: its capacity is its Slot count). May carry an informal type label (binder/box/deck) for the owner's own organization; MVP applies no type-specific rules (no deck-size enforcement). May optionally carry a Layout, which makes it a binder-style Collection: one physical binder is one Collection. Private to its owner until the owner shares it (see Shared).

**Deck**:
A user's named playing build, separate from the physical card ownership recorded in a Collection.
_Avoid_: using Deck and Collection as synonyms — a Collection can hold a physical deck, but a Deck does not establish ownership.

**Key Pokémon**:
A Pokémon chosen from the catalog to describe a Deck's identity, shared by Cards with the same full printed name across art and Expansion Sets; suffixes, forms and owner names remain distinct. The chosen names form the Deck's default descriptive name even when the owner gives it a different display name.
_Avoid_: calling each Key Pokémon an archetype or treating it as one specific printed Card.

**Event**:
A private, named day of play with one personal **Deck** and zero or more **Rounds**, including casual play. Its recorded Deck and date apply to all its Rounds and **Played Games**.
_Avoid_: treating Events on the same date as one Event, or a later Deck edit as a change to recorded play.

**Round**:
A numbered contest within an **Event**, with one opponent **Deck** description. A best-of-one Round has one **Played Game** and finishes when that game has a result.
_Avoid_: using Round for a bye or another unplayed result.

**Played Game**:
One game that started between the player and an opponent within a **Round**, with an optional result of Win, Loss or **Double Loss**.
_Avoid_: Game alone for the record, because Game names the trading card game.

**Match**:
An earlier standalone record of one played game between the player and an opponent using their chosen **Decks**, with a finished result of Win, Loss or **Double Loss**.
_Avoid_: using Match for an **Event** or **Round**, or grouping earlier Matches into guessed Events.

**Double Loss**:
A **Played Game** or **Match** result in which both players lose. For timed best-of-one play, it records the player-approved case where neither player takes all Prize cards.
_Avoid_: Draw or ordinary Loss, which do not express that both players lost, or a claim that this rule applies to every tournament.

**Move**:
Taking the chosen Cards out of one Collection and into another as whole Inventory Entries, every copy of each. A Card the destination already holds adds its quantity to the existing entry. A binder can be the source, which empties the Slots holding those Cards, but never the destination, since a Move chooses no Slot. A Move that would pass the destination's maximum card-count limit is refused whole, and nothing moves.
_Avoid_: using it for rearranging Slots inside one binder — that moves a Slot's card, not an Inventory Entry between Collections.

**Layout**:
The physical shape of a binder-style Collection: how many rows and columns each Page has, and how many Leaves there are. Uniform across the whole Collection. A Collection without a Layout (a box, a deck) has no Leaves, Pages or Slots and tracks quantity only.

**Leaf**:
One physical binder sheet, with a front Page and a back Page. The unit a person adds to or removes from a binder, always as both faces together. Leaves are ordered in the binder, and inserting or removing one renumbers the Pages after it, the way page numbers shift in a real binder.

**Page**:
One face of a Leaf, holding a fixed grid of Slots. Pages are numbered in the order a person turns through the binder.

**Slot**:
One pocket on a Page, addressed by its Page, row and column. Holds at most one physical card and is in one of three states: empty, holding a Card, or Unidentified. In a Collection with a Layout, the quantity of a Card is the number of its Slots; two copies of a Card take two Slots.
_Avoid_: calling a Slot a quantity or an Inventory Entry — an Inventory Entry says how many, a Slot says where.

**Unidentified**:
The state of a Slot or a Scan that holds a physical card the app could not match to a Card, whether because matching failed, no candidate was good enough, or the user marked it by hand. It counts toward no Card's quantity and no Master Inventory, since it has no Card, but it is a physical card in the binder and is shown as a count. The user resolves it by placing a Card in the Slot. An Unidentified Scan has no Slot to hold it and is set aside when its Draft Addition is confirmed.
_Avoid_: "unknown card" — Phase 1 already uses that for a Card id the server does not know; here the card exists but has no identity yet.

**Inventory Entry**:
The atomic record of how many of one Card a user holds within one Collection. This is where quantity actually lives — Collections and Master Inventory are both just views over Inventory Entries.
_Avoid_: "Inventory" alone — ambiguous between this (atomic, per-Collection) and Master Inventory (aggregate, per-user). Always say which one.

**Draft Addition**:
An unsaved, transient list of Scans that a user builds by photographing cards, aimed at one chosen Collection. Nothing in it is owned yet: it becomes Inventory Entries (or, in a Collection with a Layout, copies placed in empty Slots, which keep the Inventory Entries in step) only when the user reviews it and confirms, and abandoning it leaves the Collection untouched. Quantities are additions to what the Collection already holds, not new totals, and the Scans that chose the same Card add together.
_Avoid_: "inventory" or "collection" for the draft — it is neither; it is a pending change to one Collection's Inventory Entries.

**Scan**:
One photographed card in a Draft Addition, with the Card chosen for it and a quantity to add. A Scan shows the matcher's top candidate until the user picks another; when the matcher was not confident it also keeps the other candidates it ranked, so the user can change the choice, and when the matcher was confident it keeps only the top one. A Scan is pending while its photo is still being matched. A Scan can instead be marked Empty (the photo shows no card) or Unidentified (it shows a card but none of the candidates fits); a marked Scan adds nothing and is set aside when the Draft Addition is confirmed. Photographing the same Card twice makes two Scans; they are never merged, and the user may raise a Scan's quantity by hand.
_Avoid_: "match" or "candidate" for the Scan itself — a candidate is one Card the matcher offered for a Scan, and the Scan is the row that holds the choice among them.

**Page Review**:
The result of photographing one Page of a binder-style Collection: one cell per Slot, each with the Card the matcher chose, the other candidates it ranked, and any choice the user made by hand (a different Card, Empty, or Unidentified). Aimed at exactly one Page, and nothing in it is placed in the binder until the user confirms, which replaces that whole Page. A Page Review is pending from the moment its cells are cut until it is confirmed or discarded, and the user can leave and come back to a pending one. A Page has at most one pending Page Review per user.
_Avoid_: "Scan" or "Draft Addition" for it — a Scan is one photographed card in a Draft Addition, and a Draft Addition adds to a Collection's quantities, while a Page Review rewrites the Slots of one Page.

**Detection**:
What the matcher returned for one photographed card (a Scan, or one cell of a Page Review): the ranked Cards it offered, whether it was confident in the top one, and whether it saw no card at all. It is the matcher's answer as it was given; what the user then chose is separate and may differ.
_Avoid_: using it for the choice itself — the Scan or cell holds what the user chose, the Detection holds what the matcher said.

**Correction**:
A confirmed Scan or cell whose final choice differs from its Detection: the user chose a Card other than the matcher's top one, marked it Empty (no card is there) or Unidentified (a card is there but no candidate fits), or placed a Card where the Detection was Empty or offered none. Only confirming makes a Correction: a choice changed and changed back, or one in a review that was never confirmed, is none. A confirmed Scan or cell without a Correction is a confirmation. Corrections are kept so the operator can see which Cards the matcher is least sure of and which photos it handles badly, and an Admin can approve the photo of one that chose a Card as a User-supplied Embedding.

**Reprint**:
A Card that shares its name and its art with another Card in a different Expansion Set. The matcher cannot tell Reprints apart by the picture, so it also offers a Card's other Reprints: the printed set is the part the user has to choose.
_Avoid_: calling a card re-released with new art a Reprint — that is a different Card.

**Master Inventory**:
The combined quantity of each **Card** a user owns across all **Collections**, including private Collections and **Trade Inbox**. Can be **Shared** independently of those Collections, revealing totals but not Collection names or locations.

**Auth Identity**:
The (auth provider, auth subject) pair that proves who a caller is, issued by the identity provider (Clerk, ADR-0015), never by Cardstack. A User row is the Cardstack-side record of one Auth Identity, plus an email; the User's profile owns Collections. Cardstack stores no passwords or sessions.
_Avoid_: "account" for the Clerk-side login and "user" for the Cardstack-side row interchangeably — the identity lives at the provider, the row only points at it.

**Guest**:
A caller with no `Authorization` header. A Guest gets a deliberate catalog preview: browse Series and Expansion Sets, name search, and one page of 24 results; filters on rarity, category and tag, facet counts and further pages require an Auth Identity. A request whose token is present but invalid is not a Guest, it is rejected with 401.
_Avoid_: calling an expired-token caller a Guest.

**Admin**:
A signed-in caller the operator has named as allowed to write catalog content by hand (Expansion Sets and Cards, with their images). An Admin is an ordinary Auth Identity that the operator has listed; it is not a role stored in Cardstack, and nothing in the user app shows a signed-in user that Admin exists: an Admin who signs in to the user app is an ordinary user there. An Admin does the catalog work in the Admin app. Whatever an Admin writes becomes Curated.
_Avoid_: "admin user" or "admin account" — there is no separate account type, only an Auth Identity that happens to be listed.

**Admin app**:
The separate web app where an Admin writes catalog content, on its own host and apart from the app users sign in to (the user app). It uses the same API and the same sign-in as the user app, but the API accepts its admin routes only from this app. It is not linked from the user app and is not indexed.
_Avoid_: calling it the "admin page" or "admin area" — those named the old `/admin` inside the user app, which no longer exists.

**Shared**:
A **Collection**, **Wishlist**, or **Master Inventory** its owner has made viewable by anyone who has its link, signed in or not (a **Guest** included). Sharing is off by default, and turning it off makes the link stop working at once. A shared page shows the owner's full name, never their email, and has no edit controls. A Collection that is not Shared is private to its owner.
_Avoid_: "public" for a Collection that merely has a link nobody has been given — Shared is the owner's explicit choice, and a Collection is either Shared or private, nothing in between. Filters in a Shared link set the starting view, not access limits; viewers can clear them.

**Slug**:
The readable, stable name of a profile or of a Shared Collection, as it appears in their link: the owner's name or the Collection's title, lower-cased and hyphenated, followed by a short random-looking tail so two with the same name still differ (a Collection's tail is drawn afresh each time sharing is turned on, so a revoked link never comes back). A profile always has a Slug. A Collection has one only while it is Shared; a Collection with no Slug is private.

**Trade**:
A two-person exchange of cards, agreed in the app and executed by both sides once the cards have physically changed hands. Its state runs `open` (link made, second seat empty), `negotiating` (both seats filled, sides editable), `locked` (both sides accepted, sides frozen), `executed`, `cancelled`.
_Avoid_: calling its link Shared, or calling it a public inventory — a Trade shows only what each side puts in it, and no user's holdings are aggregated for strangers.

**Cancel**:
Ending a Trade after a counterparty has joined. The Trade stays in each participant's list as history with state `cancelled`, and its link stops working.
_Avoid_: Discard — Discard is for a Trade nobody has joined and leaves no history.

**Discard**:
Ending a Trade while it is still `open` and nobody has joined. The Trade and its offered items cease to exist, its link stops working at once, and no history row is kept.
_Avoid_: Cancel — Cancel keeps a cancelled Trade as history and is used once a counterparty has joined.

**Trade Item**:
One entry on a Trade side: a Card, a quantity, and the Collection it is meant to leave. The source Collection records intent only; execution takes the quantity from it first and from the same user's other Collections when it no longer holds enough.
_Avoid_: conflating it with a Wishlist Item (wanted, not offered) or with an Inventory Entry (the quantity that actually exists).

**Trade Inbox**:
The Collection a Trade creates for a side that receives cards, flagged apart from the owner's own Collections and shown on its own page until it empties. Cards land in it at execution, count toward Master Inventory at once, and leave it only by being moved into a real Collection.
_Avoid_: calling it a staging area or a fourth kind of holding — it is an ordinary Collection under the flag, which is what keeps every quantity in the app inside one.

**Wishlist**:
The cards a user wants and does not yet own, each with a wanted quantity. One per user. A Wishlist Item is one Card and the quantity wanted, and shows how many of that Card the user owns in Master Inventory next to it. Owning the Card never removes the item: it shows as fulfilled until the user clears it. Can be Shared, and anyone viewing a Shared Wishlist, a Guest included, sees the owner's owned and wanted for each item and whether it is fulfilled. A signed-in viewer of another user's Shared Wishlist sees how many of each Card they own themselves, so the two can see where a trade is possible.
_Avoid_: conflating it with Inventory Entry (owned quantity) — a Wishlist Item never counts toward Master Inventory.

**Wishlist Preset**:
A one-time way to fill a Wishlist: the user picks Expansion Sets (and may narrow by rarity, category or tag) and the rule "I own none yet", and every matching Card the user owns none of is added as a Wishlist Item with the chosen quantity. It is applied once and then forgotten; later catalog or inventory changes do not touch the Wishlist.

**Scan Filter**:
The Expansion Sets and/or rarities a scan is limited to. Applies to one scan session (a Draft Addition or a Page Review): the matcher only offers Cards inside it. Empty means no limit. The last one chosen is remembered for the user.
