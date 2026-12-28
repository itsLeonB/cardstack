-- E2E test fixture for the frontend's Playwright suite. Deterministic and
-- synthetic (not real scraped data): kept independent of ticket 04's live
-- scraper output so e2e assertions never silently break if that output
-- changes, and self-contained under its own Game/Locale so it never
-- collides with real Pokémon TCG data seeded by the ingester, or with
-- other tests' leftover rows in a shared database.
--
-- Rows carry the Pokémon Asia Source, as the catalog rows they stand in for do
-- (ADR-0021).
--
-- Cards use fixed internal IDs; printed numbers are not unique (ADR-0030).
-- Other rows use their natural keys, so repeated seeds add no duplicate rows.
--
-- Covers every catalog browse/search facet (ticket 05) plus the
-- series-less Expansion Set fix: two Rarities, two Categories, a Tag,
-- exact name/set+number lookups, and one ungrouped Expansion Set.
--
-- Run after migrations, before starting the API server, e.g.:
--   psql "$DATABASE_URL" -f internal/adapters/db/postgres/testdata/e2e_seed.sql

INSERT INTO games (slug, name) VALUES ('e2e-test-game', 'E2E Test Game')
ON CONFLICT (slug) DO NOTHING;

INSERT INTO locales (code) VALUES ('e2e')
ON CONFLICT (code) DO NOTHING;

INSERT INTO series (game_id, code, name)
SELECT g.id, 'test-series', 'Test Series Alpha'
FROM games g
WHERE g.slug = 'e2e-test-game'
ON CONFLICT (game_id, code) DO NOTHING;

INSERT INTO rarities (game_id, code, name)
SELECT g.id, 'C', 'Common'
FROM games g
WHERE g.slug = 'e2e-test-game'
ON CONFLICT (game_id, code) DO NOTHING;

INSERT INTO rarities (game_id, code, name)
SELECT g.id, 'R', 'Rare'
FROM games g
WHERE g.slug = 'e2e-test-game'
ON CONFLICT (game_id, code) DO NOTHING;

-- Grouped Expansion Set, under Test Series Alpha.
INSERT INTO expansion_sets (game_id, code, name, locale_id, series_id, release_date, created_by, updated_by)
SELECT g.id, 'TSA', 'Test Set Alpha', l.id, s.id, DATE '2020-01-01', 'pokemon-asia', 'pokemon-asia'
FROM games g
JOIN locales l ON l.code = 'e2e'
JOIN series s ON s.game_id = g.id AND s.code = 'test-series'
WHERE g.slug = 'e2e-test-game'
ON CONFLICT (game_id, code) DO NOTHING;

-- Ungrouped Expansion Set (no Series) — exercises the fix that surfaces
-- these through GET /catalog/series's ungroupedExpansionSets.
INSERT INTO expansion_sets (game_id, code, name, locale_id, series_id, release_date, created_by, updated_by)
SELECT g.id, 'TSU', 'Ungrouped Test Set', l.id, NULL, NULL, 'pokemon-asia', 'pokemon-asia'
FROM games g
JOIN locales l ON l.code = 'e2e'
WHERE g.slug = 'e2e-test-game'
ON CONFLICT (game_id, code) DO NOTHING;

-- Cards in Test Set Alpha (TSA):
--   001 E2E Sparky        / Creature / Common / tags: [Basic]
--   002 E2E Boulder       / Creature / Rare   / tags: [Evolved]
--   003 E2E Trainer Card  / Support  / Common / tags: []
-- image_key is left empty on every fixture Card so the UI renders its
-- name-placeholder fallback deterministically, with no network dependency.
INSERT INTO cards (id, expansion_set_id, local_id, name, category, illustrator, tags, rarity_id, image_key, created_by, updated_by)
SELECT '00000000-0000-4000-8000-00000000e201'::uuid, es.id, '001', 'E2E Sparky', 'Creature', 'E2E Illustrator', '["Basic"]'::jsonb, r.id, '', 'pokemon-asia', 'pokemon-asia'
FROM expansion_sets es
JOIN games g ON g.id = es.game_id
JOIN rarities r ON r.game_id = g.id AND r.code = 'C'
WHERE g.slug = 'e2e-test-game' AND es.code = 'TSA'
ON CONFLICT (id) DO NOTHING;

INSERT INTO cards (id, expansion_set_id, local_id, name, category, illustrator, tags, rarity_id, image_key, created_by, updated_by)
SELECT '00000000-0000-4000-8000-00000000e202'::uuid, es.id, '002', 'E2E Boulder', 'Creature', 'E2E Illustrator', '["Evolved"]'::jsonb, r.id, '', 'pokemon-asia', 'pokemon-asia'
FROM expansion_sets es
JOIN games g ON g.id = es.game_id
JOIN rarities r ON r.game_id = g.id AND r.code = 'R'
WHERE g.slug = 'e2e-test-game' AND es.code = 'TSA'
ON CONFLICT (id) DO NOTHING;

INSERT INTO cards (id, expansion_set_id, local_id, name, category, illustrator, tags, rarity_id, image_key, created_by, updated_by)
SELECT '00000000-0000-4000-8000-00000000e203'::uuid, es.id, '003', 'E2E Trainer Card', 'Support', 'E2E Illustrator', '[]'::jsonb, r.id, '', 'pokemon-asia', 'pokemon-asia'
FROM expansion_sets es
JOIN games g ON g.id = es.game_id
JOIN rarities r ON r.game_id = g.id AND r.code = 'C'
WHERE g.slug = 'e2e-test-game' AND es.code = 'TSA'
ON CONFLICT (id) DO NOTHING;

-- Card in the ungrouped set (TSU):
--   001 E2E Orphan Card / Creature / Common / tags: [Basic]
INSERT INTO cards (id, expansion_set_id, local_id, name, category, illustrator, tags, rarity_id, image_key, created_by, updated_by)
SELECT '00000000-0000-4000-8000-00000000e204'::uuid, es.id, '001', 'E2E Orphan Card', 'Creature', 'E2E Illustrator', '["Basic"]'::jsonb, r.id, '', 'pokemon-asia', 'pokemon-asia'
FROM expansion_sets es
JOIN games g ON g.id = es.game_id
JOIN rarities r ON r.game_id = g.id AND r.code = 'C'
WHERE g.slug = 'e2e-test-game' AND es.code = 'TSU'
ON CONFLICT (id) DO NOTHING;

-- Personal Deck fixtures use the Pokémon catalog, not the generic browse fixture.
INSERT INTO games (slug, name) VALUES ('pokemon-tcg', 'Pokémon TCG') ON CONFLICT (slug) DO NOTHING;
INSERT INTO rarities (game_id, code, name)
SELECT id, 'e2e-deck', 'E2E Deck Rarity' FROM games WHERE slug = 'pokemon-tcg'
ON CONFLICT (game_id, code) DO NOTHING;
INSERT INTO expansion_sets (game_id, code, name, locale_id, published, created_by, updated_by)
SELECT g.id, 'E2E-DECK', 'E2E Deck Set', l.id, true, 'pokemon-asia', 'pokemon-asia'
FROM games g JOIN locales l ON l.code = 'e2e' WHERE g.slug = 'pokemon-tcg'
ON CONFLICT (game_id, code) DO NOTHING;
INSERT INTO cards (id, expansion_set_id, local_id, name, category, rarity_id, created_by, updated_by)
SELECT fixture.id::uuid, es.id, fixture.number, fixture.name, 'Pokémon', r.id, 'pokemon-asia', 'pokemon-asia'
FROM (VALUES
 ('00000000-0000-4000-8000-00000000e251', '001', 'E2E Dragapult ex'),
 ('00000000-0000-4000-8000-00000000e252', '002', 'E2E Dusknoir'),
 ('00000000-0000-4000-8000-00000000e253', '003', 'E2E Budew'),
 ('00000000-0000-4000-8000-00000000e254', '004', 'E2E Dragapult ex')
) AS fixture(id, number, name)
JOIN expansion_sets es ON es.code = 'E2E-DECK'
JOIN games g ON g.id = es.game_id AND g.slug = 'pokemon-tcg'
JOIN rarities r ON r.game_id = g.id AND r.code = 'e2e-deck'
ON CONFLICT (id) DO NOTHING;
