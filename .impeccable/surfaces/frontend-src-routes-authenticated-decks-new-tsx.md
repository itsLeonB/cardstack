---
version: 1
slug: "frontend-src-routes-authenticated-decks-new-tsx"
primary_target: "frontend/src/routes/_authenticated/decks/new.tsx"
related_targets: ["frontend/src/routes/_authenticated/decks/index.tsx","frontend/src/routes/_authenticated/decks/$deckId/edit.tsx"]
---

# Personal Decks

Mode: Operate. Signed-in players create, browse and edit private Decks. Reuse existing catalog tiles, search, PageContainer, PageHeader, form controls and theme tokens. Keep Collections and ownership unchanged. Separate create and edit pages follow the user’s chosen flow.

## Direction contract

**THESIS:** Choose the Pokémon that define a playing build, not a card list. Names, not print variants, determine selection.

**OWN-WORLD:** Inherit Cardstack’s current fonts, neutral surfaces, amber primary actions, borders and theme preference. Players use the app on phones and desktops in varied light; preserve both existing themes.

**STORY:** Open Decks, create a Deck, search catalog names, select Key Pokémon, optionally name the build, save, and later edit it. Keep selected names and the resulting Deck name visible together.

**FIRST VIEWPORT:** Existing page header and breadcrumbs lead into a compact Deck summary with name override and save action, followed by labeled catalog search and familiar card tiles. On small screens the same order becomes one column. Selection is the signature interaction: the tile action changes to Selected and the summary updates at once, with no decorative motion.

**FORM:** seed: none (pinned), “separate form page, reuse the catalog UI if possible”.

**FINISH:** "unreviewed and undocumented is unfinished; this build ends with the finish review, the verdict, DESIGN.md, and every shipping raster carrying its provenance". As an extension, preserve the incumbent system; do not create or replace DESIGN.md.
