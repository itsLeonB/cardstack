package routes

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/core/embedding"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	"github.com/itsLeonB/cardstack/backend/internal/provider"
	crud "github.com/itsLeonB/go-crud"

	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/pokemonasia"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/tcgcollector"
	"github.com/stretchr/testify/mock"

	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCatalogBackfillRequiresEvidenceAndDoesNotTrustLegacyImages(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	first, second := mergePair(t, api, c)
	require.NoError(t, api.db.Model(&first).Updates(map[string]any{"image_key": "legacy-hosted-key", "image_version": "unproven"}).Error)
	first = api.cardRow(t, first.ID)
	ingestion := resolutionIngester(api)
	req := dto.CardBackfillRequest{ExpansionSetID: c.set.ID, Links: []dto.CardBackfillLink{
		{CardID: first.ID, Source: entity.SourcePokemonAsia, UpstreamID: "legacy-asia-record", Number: "DAR", ReferenceURL: "https://asia.pokemon-card.com/id/card-search/detail/legacy-asia-record", ImageURL: "https://asia.pokemon-card.com/asia.png", Evidence: "Operator confirmed S10b darkness printing", SamePrintConfirmed: true},
		{CardID: second.ID, Source: entity.SourceTCGCollector, UpstreamID: "historical-failure", Number: "100"},
	}}
	preview, err := ingestion.PreviewBackfill(t.Context(), req)
	require.NoError(t, err)
	require.Len(t, preview.Items, 2)
	assert.Equal(t, "ready", preview.Items[0].State)
	assert.Equal(t, "unknown", preview.Items[0].ImageState)
	assert.Equal(t, "held", preview.Items[1].State)
	assert.Empty(t, sourceEvidence(t, api, c.bearerHeader, c.set.ID), "preview must not write source records")
	req.PreviewVersion = preview.Version
	_, err = ingestion.ApplyBackfill(t.Context(), req)
	require.NoError(t, err)
	records := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
	require.Len(t, records, 1)
	assert.Equal(t, first.ID, *records[0].CardID)
	assert.False(t, records[0].Final)
	assert.Equal(t, "unfinished", records[0].Work)
	assert.Empty(t, records[0].ValidatedImageVersion)
	assert.Empty(t, records[0].HostedImageKey)
	assert.Equal(t, first, api.cardRow(t, first.ID), "backfill must not edit legacy metadata or image state")
	preview, err = ingestion.PreviewBackfill(t.Context(), req)
	require.NoError(t, err)
	assert.Equal(t, "linked", preview.Items[0].State)
	req.PreviewVersion = preview.Version
	_, err = ingestion.ApplyBackfill(t.Context(), req)
	require.NoError(t, err)
	assert.Len(t, sourceEvidence(t, api, c.bearerHeader, c.set.ID), 1)
}

func TestCatalogBackfillRejectsChangedEvidenceAndKeepsExistingReviews(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	a, b := mergePair(t, api, c)
	ingestion := resolutionIngester(api)
	link := dto.CardBackfillLink{CardID: a.ID, Source: entity.SourcePokemonAsia, UpstreamID: "legacy", Number: "DAR", ReferenceURL: "https://asia.pokemon-card.com/evidence", Evidence: "Operator printing review", SamePrintConfirmed: true}
	req := dto.CardBackfillRequest{ExpansionSetID: c.set.ID, Links: []dto.CardBackfillLink{link}}
	preview, err := ingestion.PreviewBackfill(t.Context(), req)
	require.NoError(t, err)
	req.PreviewVersion = preview.Version
	require.NoError(t, api.db.Model(&entity.Card{}).Where("id = ?", a.ID).Updates(map[string]any{"updated_by": entity.SourceAdmin, "name": "New Admin edit"}).Error)
	_, err = ingestion.ApplyBackfill(t.Context(), req)
	require.Error(t, err)
	assert.Empty(t, sourceEvidence(t, api, c.bearerHeader, c.set.ID))
	preview, err = ingestion.PreviewBackfill(t.Context(), req)
	require.NoError(t, err)
	req.PreviewVersion = preview.Version
	req.Links[0].CardID = b.ID
	_, err = ingestion.ApplyBackfill(t.Context(), req)
	require.Error(t, err, "changing the proposed target invalidates approval")
	require.NoError(t, api.db.Create(&entity.CardSourceRecord{Source: link.Source, UpstreamID: link.UpstreamID, ExpansionSetID: c.set.ID, Number: "DAR", Reason: "review-pending"}).Error)
	preview, err = ingestion.PreviewBackfill(t.Context(), req)
	require.NoError(t, err)
	assert.Equal(t, "held", preview.Items[0].State)
	assert.Equal(t, "existing-source-requires-review", preview.Items[0].Reason)
	req.PreviewVersion = preview.Version
	_, err = ingestion.ApplyBackfill(t.Context(), req)
	require.NoError(t, err)
	records := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
	require.Len(t, records, 1)
	assert.Nil(t, records[0].CardID)
	assert.Equal(t, "review", records[0].Work)
	req.Links = append(req.Links, req.Links[0])
	preview, err = ingestion.PreviewBackfill(t.Context(), req)
	require.NoError(t, err)
	for _, item := range preview.Items {
		assert.Equal(t, "duplicate-manifest-identity", item.Reason)
	}
}

func TestCatalogBackfillEnergyPairsReuseMergedLinks(t *testing.T) {
	for _, expansion := range []struct {
		code, prefix string
		start        int
	}{{"S10b", "", 94}, {"S8a", "s8a-", 31}} {
		for index, energy := range []struct{ name, code string }{{"grass", "GRA"}, {"fire", "FIR"}, {"water", "WAT"}, {"lightning", "LIG"}, {"psychic", "PSY"}, {"fighting", "FIG"}, {"darkness", "DAR"}, {"metal", "MET"}} {
			t.Run(expansion.code+"/"+energy.name, func(t *testing.T) {
				api := catalogTestAPI(t)
				c := api.seedAdminCatalog(t)
				dir := prepareCollectorFixture(t, api)
				var game entity.Game
				require.NoError(t, api.db.Where("slug = ?", "pokemon-tcg").First(&game).Error)
				set := entity.ExpansionSet{GameID: game.ID, LocaleID: c.set.LocaleID, Code: expansion.code, Name: expansion.code, CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia, Published: true}
				require.NoError(t, api.db.Create(&set).Error)
				number := fmt.Sprintf("%03d", expansion.start+index)
				a := entity.Card{ExpansionSetID: set.ID, RarityID: c.promoRarity.ID, LocalID: energy.code, Name: energy.name, Category: "Energi", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia}
				b := a
				b.LocalID, b.CreatedBy, b.UpdatedBy = number, entity.SourceTCGCollector, entity.SourceTCGCollector
				require.NoError(t, api.db.Create(&a).Error)
				require.NoError(t, api.db.Create(&b).Error)
				body, err := os.ReadFile(filepath.Join("testdata", "duplicate-reviews", expansion.prefix+energy.name+"-asia.png"))
				require.NoError(t, err)
				collectorBody, err := os.ReadFile(filepath.Join("testdata", "duplicate-reviews", expansion.prefix+energy.name+"-collector.png"))
				require.NoError(t, err)
				var mu sync.Mutex
				details, images := 0, 0
				readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
					response := ""
					switch {
					case strings.HasPrefix(r.URL.Path, "/fixture/"):
						mu.Lock()
						images++
						mu.Unlock()
						image := body
						if strings.Contains(r.URL.Path, "collector") {
							image = collectorBody
						}
						_, writeErr := w.Write(image)
						assert.NoError(t, writeErr)
						return
					case strings.Contains(r.URL.Path, "/detail/101/"):
						mu.Lock()
						details++
						mu.Unlock()
						response = strings.ReplaceAll(collectorFixture(t, "catalog-asia-card.html"), "001/100", energy.code)
						response = strings.ReplaceAll(response, "<section", `<h3 class="commonHeader">Energi Dasar</h3><section`)
					case r.URL.Query().Get("pageNo") == "1" && strings.Contains(r.URL.Path, "/list/"):
						response = collectorFixture(t, "catalog-asia-list.html")
					case r.URL.Query().Get("pageNo") == "1":
						response = strings.ReplaceAll(collectorFixture(t, "catalog-asia-expansions.html"), "AS4D", expansion.code)
					}
					_, writeErr := w.Write([]byte(response))
					assert.NoError(t, writeErr)
				})
				collectorFixtureFile(t, dir, "sets-id.html", strings.ReplaceAll(collectorFixture(t, "catalog-collector-sets.html"), "AS4Di", expansion.code))
				collectorFixtureFile(t, dir, "sets-1-fixture.html", collectorFixtureList(t, []string{number}, "v1"))
				api.store.EXPECT().Put(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
				ingestion := resolutionIngester(api)
				req := dto.CardBackfillRequest{ExpansionSetID: set.ID, Links: []dto.CardBackfillLink{
					{CardID: a.ID, Source: entity.SourcePokemonAsia, UpstreamID: "101", Number: energy.code, ReferenceURL: "https://asia.pokemon-card.com/id/card-search/detail/101/", ImageURL: "https://asia.pokemon-card.com/fixture/asia-101", Evidence: "Operator-confirmed energy pair; fixture source IDs are controlled, not live IDs", SamePrintConfirmed: true},
					{CardID: b.ID, Source: entity.SourceTCGCollector, UpstreamID: "1", Number: number, ReferenceURL: "https://www.tcgcollector.com/cards/1/fixture", ImageURL: "https://static.tcgcollector.com/fixture/collector-image-v1", Evidence: "Operator-confirmed energy pair; fixture source IDs are controlled, not live IDs", SamePrintConfirmed: true},
				}}
				preview, err := ingestion.PreviewBackfill(t.Context(), req)
				require.NoError(t, err)
				require.Equal(t, "ready", preview.Items[0].State)
				require.Equal(t, "ready", preview.Items[1].State)
				req.PreviewVersion = preview.Version
				_, err = ingestion.ApplyBackfill(t.Context(), req)
				require.NoError(t, err)
				verify := func() {}
				if expansion.code == "S10b" && energy.code == "DAR" {
					verify = seedBackfillMixedReferences(t, api, a, b)
				}
				pair := map[string]any{"card_a_id": a.ID, "card_b_id": b.ID}
				merge := previewMerge(t, api, c, pair)
				require.Empty(t, merge.BlockedReasons)
				response := api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(pair, merge))
				require.Equal(t, http.StatusOK, response.Code, response.Body.String())
				asia := pokemonasia.NewIngester(api.db, api.store, 0)
				collector := tcgcollector.NewIngester(api.db, api.store, tcgcollector.NewDirSource(dir))
				initialImages, initialDetails := 0, 0
				verify()
				for run := 0; run < 2; run++ {
					summary, err := asia.Run(t.Context(), "", expansion.code)
					require.NoError(t, err)
					require.Empty(t, summary.Failures)
					report, err := collector.Run(t.Context(), tcgcollector.Options{Apply: true})
					require.NoError(t, err)
					sf, cf := report.Failures()
					require.Zero(t, sf+cf)
					sources := sourceEvidence(t, api, c.bearerHeader, set.ID)
					require.Len(t, sources, 2)
					for _, source := range sources {
						require.NotNil(t, source.CardID)
						assert.Equal(t, a.ID, *source.CardID)
					}
					var count int64
					require.NoError(t, api.db.Model(&entity.Card{}).Where("expansion_set_id = ?", set.ID).Count(&count).Error)
					assert.EqualValues(t, 1, count, "neither ingestion path may recreate a retired duplicate")
					mu.Lock()
					if run == 0 {
						initialImages, initialDetails = images, details
						t.Logf("initial validation: Asia detail=%d image/asset requests=%d", details, images)
					} else {
						if expansion.code == "S10b" && energy.code == "DAR" {
							assert.Equal(t, 2, details, "protected unproven image remains non-Final")
						} else {
							assert.Equal(t, 1, details, "Final state needs no second detail fetch")
						}
						assert.Equal(t, initialImages, images, "saved proof skips image requests")
						t.Logf("routine rerun: Asia detail=%d image/asset requests=%d", details-initialDetails, images-initialImages)
					}
					mu.Unlock()
					verify()
				}
			})
		}
	}
}

// This fixture joins the previously separate merge reference families before repeat ingestion.
func seedBackfillMixedReferences(t *testing.T, api testAPI, a, b entity.Card) func() {
	t.Helper()
	owner, profile := feedbackCaller(t, api)
	_, otherProfile := feedbackCaller(t, api)
	collection := feedbackCollection(t, api, owner)
	for i, card := range []entity.Card{a, b} {
		response := api.Post("/collections/"+collection+"/entries", bearer(owner), map[string]any{"cardId": card.ID, "quantity": 3 - i})
		require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
		require.Equal(t, http.StatusNoContent, api.Put("/wishlist/items/"+card.ID.String(), bearer(owner), map[string]any{"quantity": 3 - i}).Code)
	}
	binder := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, binder, 2, 2, 1)
	decodeBinderPage(t, placeCardAt(api, owner, binder, 1, 1, 1, a.ID))
	decodeBinderPage(t, placeCardAt(api, owner, binder, 1, 1, 2, b.ID))
	now := time.Now().UTC()
	otherID := uuid.MustParse(otherProfile)
	source := uuid.MustParse(collection)
	trade := entity.Trade{Slug: uuid.NewString(), OwnerProfileID: uuid.MustParse(profile), ParticipantProfileID: &otherID, Status: entity.TradeStatusLocked, OwnerAcceptedAt: &now, ParticipantAcceptedAt: &now, OwnerConfirmedAt: &now}
	require.NoError(t, api.db.Create(&trade).Error)
	require.NoError(t, api.db.Create(&[]entity.TradeItem{{TradeID: trade.ID, Side: entity.SideOwner, CardID: a.ID, SourceCollectionID: &source, Quantity: 3}, {TradeID: trade.ID, Side: entity.SideOwner, CardID: b.ID, SourceCollectionID: &source, Quantity: 2}}).Error)
	trades := provider.ProvideTradeService(&provider.DataSources{Gorm: api.db}, mapper.NewImageHost(testImageBase))
	lookup := dto.TradeLookup{Slug: trade.Slug, ProfileID: trade.OwnerProfileID}
	before, err := trades.Get(t.Context(), lookup)
	require.NoError(t, err)
	key := profile + "/" + uuid.NewString() + ".jpg"
	expectJPEG(api, key)
	row := withCard(cardScanRow(collection, "switched"), b.ID, 1, "top")
	row["imageKey"] = key
	require.Equal(t, http.StatusNoContent, api.Post("/scan/feedback", bearer(owner), feedbackBatch(row)).Code)
	var feedback entity.ScanFeedback
	require.NoError(t, api.db.First(&feedback, "card_id = ?", b.ID).Error)
	require.NoError(t, api.db.Model(&b).Updates(map[string]any{"image_key": "legacy-admin-image", "image_version": "v1", "updated_by": entity.SourceAdmin, "image_edit_revision": 1}).Error)
	repo := repository.NewEmbeddingRepository(crud.NewRepository[entity.CardEmbedding](api.db))
	batch := entity.EmbeddingBatch{JobName: "batches/" + uuid.NewString(), Correlation: "rehearsal-request", Model: api.model, Source: "catalog", State: entity.EmbeddingBatchSubmitted, ImageVersions: map[string]string{b.ID.String(): "v1"}, Manifest: map[string]entity.EmbeddingBatchImage{b.ID.String(): {Key: "legacy-admin-image", Version: "v1", Owner: entity.SourceAdmin, EditRevision: 1}}}
	require.NoError(t, repo.CreateBatch(t.Context(), &batch, []uuid.UUID{b.ID}))
	paid := mocks.NewMockBatchEmbedder(t)
	paid.EXPECT().Collect(mock.Anything, batch.JobName).Return(embedding.Outcome{Status: embedding.JobSucceeded, Vectors: map[string][]float32{b.ID.String(): axisVector(1)}}, nil).Once()
	job := service.NewEmbeddingService(repo, paid, mocks.NewMockImageFetcher(t), mapper.NewImageHost(testImageBase), api.model)
	summary, err := job.CollectBatches(t.Context())
	require.NoError(t, err)
	require.Equal(t, 1, summary.Embedded)
	var completed entity.EmbeddingBatch
	require.NoError(t, api.db.First(&completed, "id = ?", batch.ID).Error)
	return func() {
		assert.Equal(t, 7, masterQuantity(t, api, owner, a.ID))
		items, total := api.wishlist(t, owner, "")
		require.Equal(t, 1, total)
		require.Len(t, items, 1)
		assert.Equal(t, 5, items[0].WantedQuantity)
		page := getPage(t, api, owner, binder, 1)
		assert.Equal(t, 2, page.Data.CardTotal)
		for _, slot := range page.Data.Slots {
			if slot.Card != nil {
				assert.Equal(t, a.ID.String(), slot.Card.ID)
			}
		}
		after, err := trades.Get(t.Context(), lookup)
		require.NoError(t, err)
		assert.Equal(t, entity.TradeStatusLocked, after.Status)
		assert.Equal(t, before.Revision, after.Revision)
		assert.Equal(t, before.Accepted, after.Accepted)
		assert.Equal(t, before.OtherAccepted, after.OtherAccepted)
		assert.Equal(t, before.Confirmed, after.Confirmed)
		require.Len(t, after.OwnerItems, 1)
		assert.Equal(t, 5, after.OwnerItems[0].Quantity)
		assert.Equal(t, a.ID, after.OwnerItems[0].Card.ID)
		var saved entity.ScanFeedback
		require.NoError(t, api.db.First(&saved, "id = ?", feedback.ID).Error)
		assert.Equal(t, &a.ID, saved.CardID)
		assert.Equal(t, feedback.ImageKey, saved.ImageKey)
		assert.Equal(t, feedback.ProfileID, saved.ProfileID)
		var receipt entity.EmbeddingBatch
		require.NoError(t, api.db.First(&receipt, "id = ?", batch.ID).Error)
		assert.Equal(t, completed, receipt)
		var association entity.EmbeddingBatchCard
		require.NoError(t, api.db.First(&association, "batch_id = ?", batch.ID).Error)
		assert.Equal(t, a.ID, association.CardID)
		assert.Equal(t, b.ID, association.RequestCardID)
		assert.Equal(t, "legacy-admin-image", api.cardRow(t, a.ID).ImageKey)
	}
}
