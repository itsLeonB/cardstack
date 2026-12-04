package routes

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/tcgcollector"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"
)

func collectorFixtureFile(t *testing.T, dir, name, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
}

func collectorFixture(t *testing.T, name string) string {
	t.Helper()
	page, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	return string(page)
}

func collectorFixtureList(t *testing.T, numbers []string, version string) string {
	t.Helper()
	item := collectorFixture(t, "catalog-collector-list.html")
	var list strings.Builder
	for i, number := range numbers {
		card := strings.ReplaceAll(item, "001/100", number)
		card = strings.ReplaceAll(card, "/cards/1/fixture", fmt.Sprintf("/cards/%d/fixture", i+1))
		card = strings.ReplaceAll(card, `data-card-id="1"`, fmt.Sprintf(`data-card-id="%d"`, i+1))
		card = strings.ReplaceAll(card, "collector-image", "collector-image-"+version)
		list.WriteString(card)
	}
	return list.String()
}

func prepareCollectorFixture(t *testing.T, api testAPI) string {
	t.Helper()
	game := entity.Game{Slug: "pokemon-tcg", Name: "Pokémon"}
	require.NoError(t, api.db.Create(&game).Error)
	dir := t.TempDir()
	collectorFixtureFile(t, dir, "sets-id.html", collectorFixture(t, "catalog-collector-sets.html"))
	// Reuse the saved detail page; no source or image provider is contacted.
	detail, err := os.ReadFile(filepath.Join("..", "..", "ingestion", "tcgcollector", "testdata", "card-pokemon-mega-venusaur.html"))
	require.NoError(t, err)
	for i := 1; i <= 7; i++ {
		collectorFixtureFile(t, dir, fmt.Sprintf("cards-%d-fixture.html", i), string(detail))
	}
	return dir
}

func TestCatalogCollectorExplicitWorkRefreshesCachedPages(t *testing.T) {
	api := catalogTestAPI(t)
	dir := prepareCollectorFixture(t, api)
	cache := t.TempDir()
	previous := config.Global
	config.Global = &config.Config{Gemini: config.Gemini{APIKey: "unused-fixture-key"}}
	t.Cleanup(func() { config.Global = previous })

	var collector catalogrunner.Step
	for run := 1; run <= 3; run++ {
		if run != 2 {
			// Rebuild Operations after a worker restart, keeping the disk cache.
			pages := tcgcollector.NewCacheSource(cache, tcgcollector.NewDirSource(dir))
			steps, err := catalogrunner.Operations(t.Context(), api.db, api.store, pages)
			require.NoError(t, err)
			for _, step := range steps {
				if step.Name == "ingest-collector" {
					collector = step
				}
			}
		}
		require.NotNil(t, collector.Run)
		var numbers []string
		for i := 1; i <= run; i++ {
			numbers = append(numbers, fmt.Sprintf("%03d/100", i))
		}
		collectorFixtureFile(t, dir, "sets-1-fixture.html", collectorFixtureList(t, numbers, "v1"))
		if run == 2 {
			sets := collectorFixture(t, "catalog-collector-sets.html")
			sets += strings.ReplaceAll(strings.ReplaceAll(sets, "AS4Di", "SM-P"), "/sets/1/fixture", "/sets/2/fixture")
			collectorFixtureFile(t, dir, "sets-id.html", sets)
			collectorFixtureFile(t, dir, "sets-2-fixture.html", collectorFixtureList(t, []string{"001/100"}, "v1"))
		}
		require.NoError(t, collector.Run(t.Context()))
		var set entity.ExpansionSet
		require.NoError(t, api.db.Where("code = ?", "AS4D").First(&set).Error)
		var count int64
		require.NoError(t, api.db.Model(&entity.Card{}).Where("expansion_set_id = ?", set.ID).Count(&count).Error)
		assert.Equal(t, int64(run), count, "explicit work must read the changed Card list")
		assert.False(t, set.Published)
		if run > 1 {
			var added entity.ExpansionSet
			require.NoError(t, api.db.Where("code = ?", "SM-P").First(&added).Error, "explicit work must read the changed sets page")
			assert.False(t, added.Published)
		}
	}
}

func TestCatalogCollectorRerunObservesHeldImagesWithoutMetadataChanges(t *testing.T) {
	api := catalogTestAPI(t)
	dir := prepareCollectorFixture(t, api)
	cases := []struct {
		number    string
		updatedBy string
		asiaImage bool
		observe   bool
	}{
		{"001/100", entity.SourceTCGCollector, false, true},
		{"002/100", entity.SourceAdmin, false, true},
		{"003/100", entity.SourcePokemonAsia, true, false},
		{"004/100", entity.SourceAdmin, true, false},
		{"R/RGB", entity.SourceTCGCollector, false, true},
		{"006/100", entity.SourceTCGCollector, false, false},
		{"007/100", entity.SourcePokemonAsia, false, true},
	}
	var numbers []string
	for _, tc := range cases {
		numbers = append(numbers, tc.number)
	}
	variants := ""
	collectorFixtureFile(t, dir, "sets-1-fixture.html", collectorFixtureList(t, numbers, "v1")+variants)
	in := tcgcollector.NewIngester(api.db, api.store, tcgcollector.NewDirSource(dir))
	report, err := in.Run(t.Context(), tcgcollector.Options{Apply: true})
	require.NoError(t, err)
	setsFailed, cardsFailed := report.Failures()
	require.Zero(t, setsFailed+cardsFailed)

	var set entity.ExpansionSet
	require.NoError(t, api.db.Where("code = ?", "AS4D").First(&set).Error)
	before := make([]entity.Card, len(cases))
	for i, tc := range cases {
		localID := strings.Split(tc.number, "/")[0]
		if tc.number == "R/RGB" {
			localID = tc.number
		}
		var card entity.Card
		require.NoError(t, api.db.Where("expansion_set_id = ? AND local_id = ?", set.ID, localID).First(&card).Error)
		assert.Equal(t, "https://static.tcgcollector.com/fixture/collector-image-v1", card.SourceImageURL, "new Cards must use the first listing")
		card.Name, card.Category, card.Illustrator = "Protected name", "Trainer", "Protected illustrator"
		card.Tags = datatypes.JSONSlice[string]{"Protected tag"}
		card.Attributes = datatypes.JSONMap{"protected": "value"}
		card.Raw = "protected raw data"
		card.UpdatedBy = tc.updatedBy
		card.ImageKey, card.ImageVersion = "cards/admin/hosted", "hosted-version"
		card.UpstreamImageURL, card.UpstreamImageVersion = card.SourceImageURL, "previous-observation"
		card.ImageEditRevision, card.PendingImageVersion = 7, "pending-version"
		card.ImageUploadPending = true
		if tc.asiaImage {
			card.SourceImageURL = "https://asia.pokemon-card.com/fixture/image"
		}
		require.NoError(t, api.db.Save(&card).Error)
		require.NoError(t, api.db.First(&before[i], "id = ?", card.ID).Error)
		// Held Cards need only the listing's image address, never a detail-page fetch.
		require.NoError(t, os.Remove(filepath.Join(dir, fmt.Sprintf("cards-%d-fixture.html", i+1))))
	}
	changed := collectorFixtureList(t, numbers, "v2")
	// One listing omits an image; it must not erase the last observation.
	item := collectorFixtureList(t, []string{"006/100"}, "v2")
	item = strings.ReplaceAll(item, "/cards/1/fixture", "/cards/6/fixture")
	item = strings.ReplaceAll(item, `data-card-id="1"`, `data-card-id="6"`)
	changed = strings.ReplaceAll(changed, item, strings.ReplaceAll(item, "https://static.tcgcollector.com/fixture/collector-image-v2 600w", ""))
	collectorFixtureFile(t, dir, "sets-1-fixture.html", changed+variants)

	for run, apply := range []bool{false, true, true, true} {
		report, err = in.Run(t.Context(), tcgcollector.Options{Apply: apply})
		require.NoError(t, err)
		setsFailed, cardsFailed = report.Failures()
		require.Zero(t, setsFailed+cardsFailed)
		require.Len(t, report.Cards, 1)
		assert.Equal(t, len(cases), report.Cards[0].Held)
		assert.Empty(t, report.Cards[0].Added)
		for i, tc := range cases {
			t.Run(fmt.Sprintf("run=%d/apply=%t/%s/%s", run, apply, tc.number, tc.updatedBy), func(t *testing.T) {
				var after entity.Card
				require.NoError(t, api.db.First(&after, "id = ?", before[i].ID).Error)
				want := before[i]
				if apply && tc.observe {
					want.SourceImageURL = "https://static.tcgcollector.com/fixture/collector-image-v2"
				}
				want.UpdatedAt = after.UpdatedAt
				assert.Equal(t, want, after)
			})
		}
	}
	var afterSet entity.ExpansionSet
	require.NoError(t, api.db.First(&afterSet, "id = ?", set.ID).Error)
	assert.Equal(t, set, afterSet, "observations must not change set metadata or Published")
}
