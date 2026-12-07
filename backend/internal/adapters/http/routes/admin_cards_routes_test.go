package routes

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/core/objectstore"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// adminCatalog is one Expansion Set with two Rarities, one of them the promo
// default "Tanpa Tanda", in a Game of its own so lookups cannot meet another
// test's rows.
type adminCatalog struct {
	set          entity.ExpansionSet
	promoRarity  entity.Rarity
	otherRarity  entity.Rarity
	bearerHeader string
}

func (a testAPI) seedAdminCatalog(t *testing.T) adminCatalog {
	t.Helper()

	s := uuid.NewString()
	game := entity.Game{Slug: "adm-" + s, Name: "Adm " + s}
	require.NoError(t, a.db.Create(&game).Error)
	locale := entity.Locale{Code: "adm-" + s}
	require.NoError(t, a.db.Create(&locale).Error)
	promo := entity.Rarity{GameID: game.ID, Code: "PR-" + s, Name: "Tanpa Tanda"}
	require.NoError(t, a.db.Create(&promo).Error)
	other := entity.Rarity{GameID: game.ID, Code: "RR-" + s, Name: "Double Rare"}
	require.NoError(t, a.db.Create(&other).Error)
	set := entity.ExpansionSet{CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia, GameID: game.ID, Code: "ADM-" + s, Name: "Set " + s, LocaleID: locale.ID}
	require.NoError(t, a.db.Create(&set).Error)

	token := a.tokenFor(t, adminEmail)
	return adminCatalog{set: set, promoRarity: promo, otherRarity: other, bearerHeader: bearer(token)}
}

type adminCardBody struct {
	Data struct {
		ID        uuid.UUID `json:"id"`
		LocalID   string    `json:"localId"`
		Name      string    `json:"name"`
		Category  string    `json:"category"`
		Tags      []string  `json:"tags"`
		RarityID  uuid.UUID `json:"rarityId"`
		Illustr   string    `json:"illustrator"`
		ImageURL  string    `json:"imageUrl"`
		SetID     uuid.UUID `json:"expansionSetId"`
		URL       string    `json:"url"`
		ExpiresAt time.Time `json:"expiresAt"`
	} `json:"data"`
}

func (c adminCatalog) cardBody(localID, name, category string) map[string]any {
	return map[string]any{"expansionSetId": c.set.ID, "localId": localID, "name": name, "category": category}
}

func createCard(t *testing.T, api testAPI, c adminCatalog, body map[string]any) (int, adminCardBody) {
	t.Helper()
	resp := api.Post("/admin/cards", c.bearerHeader, body)
	var out adminCardBody
	if resp.Code == http.StatusCreated {
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &out), resp.Body.String())
	}
	return resp.Code, out
}

func updateCard(t *testing.T, api testAPI, c adminCatalog, id uuid.UUID, body map[string]any) (int, adminCardBody) {
	t.Helper()
	resp := api.Put("/admin/cards/"+id.String(), c.bearerHeader, body)
	var out adminCardBody
	if resp.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &out), resp.Body.String())
	}
	return resp.Code, out
}

// editBody is a PUT body: every editable field of the Card, with a rarity.
func (c adminCatalog) editBody(name, category string) map[string]any {
	return map[string]any{"name": name, "category": category, "rarityId": c.promoRarity.ID}
}

func (a testAPI) cardRow(t *testing.T, id uuid.UUID) entity.Card {
	t.Helper()
	var card entity.Card
	require.NoError(t, a.db.First(&card, "id = ?", id).Error)
	return card
}

func TestAdminCards_CreateMakesACuratedCardWithTheDefaultRarity(t *testing.T) {
	api := newTestAPIWithAdmins(t, []string{adminEmail})
	c := api.seedAdminCatalog(t)

	code, created := createCard(t, api, c, c.cardBody("001", "Pikachu", "Pokémon"))

	require.Equal(t, http.StatusCreated, code)
	assert.Empty(t, created.Data.Tags, "tags come back as an array, empty here")
	row := api.cardRow(t, created.Data.ID)
	assert.Equal(t, entity.SourceAdmin, row.CreatedBy)
	assert.Equal(t, entity.SourceAdmin, row.UpdatedBy, "an admin write makes the admin the last updater")
	assert.Equal(t, c.promoRarity.ID, row.RarityID, `rarity defaults to "Tanpa Tanda" on create`)
	assert.Empty(t, row.Tags, "a Pokémon card has no tag")
	assert.Empty(t, row.Illustrator)
	assert.Empty(t, row.ImageKey, "the image key is set only by a confirmed upload")
}

func TestAdminCards_CreateOfAnExistingNumberIsAConflictAndChangesNothing(t *testing.T) {
	api := newTestAPIWithAdmins(t, []string{adminEmail})
	c := api.seedAdminCatalog(t)
	ingested := entity.Card{CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia, ExpansionSetID: c.set.ID, LocalID: "007", Name: "Typo", Category: "Pokémon", RarityID: c.otherRarity.ID}
	require.NoError(t, api.db.Create(&ingested).Error)

	code, _ := createCard(t, api, c, c.cardBody("007", "Other", "Pokémon"))

	assert.Equal(t, http.StatusConflict, code)
	row := api.cardRow(t, ingested.ID)
	assert.Equal(t, "Typo", row.Name, "a duplicate is not an update")
	assert.NotEqual(t, entity.SourceAdmin, row.UpdatedBy)
	var count int64
	require.NoError(t, api.db.Model(&entity.Card{}).Where("expansion_set_id = ?", c.set.ID).Count(&count).Error)
	assert.EqualValues(t, 1, count)
}

func TestAdminCards_CreateRejectsBadReferences(t *testing.T) {
	api := newTestAPIWithAdmins(t, []string{adminEmail})
	c := api.seedAdminCatalog(t)

	unknownSet := c.cardBody("001", "X", "Pokémon")
	unknownSet["expansionSetId"] = uuid.New()
	unknownRarity := c.cardBody("001", "X", "Pokémon")
	unknownRarity["rarityId"] = uuid.New()
	badCategory := c.cardBody("001", "X", "Weapon")
	tagOnPokemon := c.cardBody("001", "X", "Pokémon")
	tagOnPokemon["tags"] = []string{"Item"}
	badTag := c.cardBody("001", "X", "Trainer")
	badTag["tags"] = []string{"Gadget"}
	repeatedTag := c.cardBody("001", "X", "Trainer")
	repeatedTag["tags"] = []string{"Item", "Item"}
	blankNumber := c.cardBody("", "X", "Pokémon")

	for name, body := range map[string]map[string]any{
		"unknown set": unknownSet, "unknown rarity": unknownRarity, "unknown category": badCategory,
		"tag on a Pokémon": tagOnPokemon, "unknown tag": badTag, "repeated tag": repeatedTag, "empty number": blankNumber,
	} {
		code, _ := createCard(t, api, c, body)
		assert.Equal(t, http.StatusUnprocessableEntity, code, name)
	}

	var count int64
	require.NoError(t, api.db.Model(&entity.Card{}).Where("expansion_set_id = ?", c.set.ID).Count(&count).Error)
	assert.Zero(t, count, "a rejected write leaves nothing behind")
}

func TestAdminCards_UpdateReplacesEveryEditableFieldAndKeepsSetNumberAndImage(t *testing.T) {
	api := newTestAPIWithAdmins(t, []string{adminEmail})
	c := api.seedAdminCatalog(t)
	ingested := entity.Card{CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia,
		ExpansionSetID: c.set.ID, LocalID: "007", Name: "Typo", Category: "Pokémon",
		RarityID: c.otherRarity.ID, Illustrator: "Mitsuhiro Arita", ImageKey: "cards/keep",
	}
	require.NoError(t, api.db.Create(&ingested).Error)

	body := c.editBody("Fixed", "Trainer")
	body["tags"] = []string{"Item", "Supporter"}
	body["illustrator"] = "Someone"
	code, updated := updateCard(t, api, c, ingested.ID, body)

	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, ingested.ID, updated.Data.ID)
	assert.Equal(t, []string{"Item", "Supporter"}, updated.Data.Tags)
	row := api.cardRow(t, ingested.ID)
	assert.Equal(t, "Fixed", row.Name)
	assert.Equal(t, "Trainer", row.Category)
	assert.Equal(t, []string{"Item", "Supporter"}, []string(row.Tags))
	assert.Equal(t, c.promoRarity.ID, row.RarityID)
	assert.Equal(t, "Someone", row.Illustrator)
	assert.Equal(t, entity.SourceAdmin, row.UpdatedBy)
	assert.Equal(t, "007", row.LocalID)
	assert.Equal(t, c.set.ID, row.ExpansionSetID)
	assert.Equal(t, "cards/keep", row.ImageKey, "a correction keeps the hosted image")

	var count int64
	require.NoError(t, api.db.Model(&entity.Card{}).Where("expansion_set_id = ?", c.set.ID).Count(&count).Error)
	assert.EqualValues(t, 1, count)
}

func TestAdminCards_UpdateClearsWhatTheRequestLeavesOut(t *testing.T) {
	api := newTestAPIWithAdmins(t, []string{adminEmail})
	c := api.seedAdminCatalog(t)
	ingested := entity.Card{CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia,
		ExpansionSetID: c.set.ID, LocalID: "007", Name: "Typo", Category: "Trainer",
		Tags: []string{"Item"}, RarityID: c.otherRarity.ID, Illustrator: "Mitsuhiro Arita",
	}
	require.NoError(t, api.db.Create(&ingested).Error)

	code, _ := updateCard(t, api, c, ingested.ID, c.editBody("Fixed", "Pokémon"))

	require.Equal(t, http.StatusOK, code)
	row := api.cardRow(t, ingested.ID)
	assert.Empty(t, row.Illustrator, "a PUT replaces the card, so an omitted illustrator is cleared")
	assert.Empty(t, row.Tags, "an omitted tags list is cleared")
	assert.Equal(t, c.promoRarity.ID, row.RarityID)
}

func TestAdminCards_AGetResultCanBePutBackUnchanged(t *testing.T) {
	api := newTestAPIWithAdmins(t, []string{adminEmail})
	c := api.seedAdminCatalog(t)
	stored := entity.Card{CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia,
		ExpansionSetID: c.set.ID, LocalID: "010", Name: "Boss's Orders", Category: "Trainer",
		Tags: []string{"Item", "Supporter"}, RarityID: c.otherRarity.ID, Illustrator: "Someone",
	}
	require.NoError(t, api.db.Create(&stored).Error)
	resp := api.Get(c.cardPath("010"), c.bearerHeader)
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var got adminCardBody
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &got))
	assert.Equal(t, []string{"Item", "Supporter"}, got.Data.Tags, "every tag is listed, not the first")

	code, _ := updateCard(t, api, c, stored.ID, map[string]any{
		"name": got.Data.Name, "category": got.Data.Category, "tags": got.Data.Tags,
		"rarityId": got.Data.RarityID, "illustrator": got.Data.Illustr,
	})

	require.Equal(t, http.StatusOK, code)
	row := api.cardRow(t, stored.ID)
	assert.Equal(t, []string{"Item", "Supporter"}, []string(row.Tags))
	assert.Equal(t, c.otherRarity.ID, row.RarityID)
	assert.Equal(t, "Someone", row.Illustrator)
}

func TestAdminCards_UpdateRejectsWhatItCannotStore(t *testing.T) {
	api := newTestAPIWithAdmins(t, []string{adminEmail})
	c := api.seedAdminCatalog(t)
	stored := entity.Card{CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia, ExpansionSetID: c.set.ID, LocalID: "007", Name: "Keep", Category: "Pokémon", RarityID: c.otherRarity.ID}
	require.NoError(t, api.db.Create(&stored).Error)

	noRarity := c.editBody("X", "Pokémon")
	delete(noRarity, "rarityId")
	unknownRarity := c.editBody("X", "Pokémon")
	unknownRarity["rarityId"] = uuid.New()
	tagOnPokemon := c.editBody("X", "Pokémon")
	tagOnPokemon["tags"] = []string{"Item"}
	badTag := c.editBody("X", "Trainer")
	badTag["tags"] = []string{"Gadget"}

	for name, body := range map[string]map[string]any{
		"no rarity": noRarity, "unknown rarity": unknownRarity, "tag on a Pokémon": tagOnPokemon, "unknown tag": badTag,
	} {
		code, _ := updateCard(t, api, c, stored.ID, body)
		assert.Equal(t, http.StatusUnprocessableEntity, code, name)
	}
	assert.Equal(t, "Keep", api.cardRow(t, stored.ID).Name, "a rejected write changes nothing")

	code, _ := updateCard(t, api, c, uuid.New(), c.editBody("X", "Pokémon"))
	assert.Equal(t, http.StatusNotFound, code, "no card to update")
}

func TestAdminCards_ImageUploadSignsAServerChosenKey(t *testing.T) {
	api := newTestAPIWithAdmins(t, []string{adminEmail})
	c := api.seedAdminCatalog(t)
	_, card := createCard(t, api, c, c.cardBody("001", "Pikachu", "Pokémon"))
	expires := time.Now().Add(5 * time.Minute)
	api.store.EXPECT().
		PresignPut(mock.Anything, "cards/"+card.Data.ID.String(), "image/webp", mock.MatchedBy(func(ttl time.Duration) bool { return ttl > 0 && ttl <= 15*time.Minute })).
		Return("https://bucket.test/signed", expires, nil).Once()

	resp := api.Post("/admin/cards/"+card.Data.ID.String()+"/image-upload", c.bearerHeader, map[string]any{"contentType": "image/webp"})

	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var out adminCardBody
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &out))
	assert.Equal(t, "https://bucket.test/signed", out.Data.URL)

	bad := api.Post("/admin/cards/"+card.Data.ID.String()+"/image-upload", c.bearerHeader, map[string]any{"contentType": "image/gif"})
	assert.Equal(t, http.StatusUnprocessableEntity, bad.Code, "only JPEG, PNG and WebP can be signed")
	missing := api.Post("/admin/cards/"+uuid.NewString()+"/image-upload", c.bearerHeader, map[string]any{"contentType": "image/png"})
	assert.Equal(t, http.StatusNotFound, missing.Code, "no upload for a card that does not exist")
}

func TestAdminCards_ConfirmAcceptsOnlyAnImageSignature(t *testing.T) {
	signatures := map[string][]byte{
		"png":  {0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0},
		"jpeg": {0xff, 0xd8, 0xff, 0xe0, 0, 0, 0, 0, 0, 0, 0, 0},
		"webp": {'R', 'I', 'F', 'F', 1, 2, 3, 4, 'W', 'E', 'B', 'P'},
	}
	for name, head := range signatures {
		t.Run("accepts "+name, func(t *testing.T) {
			api := newTestAPIWithAdmins(t, []string{adminEmail})
			c := api.seedAdminCatalog(t)
			_, card := createCard(t, api, c, c.cardBody("001", "Pikachu", "Pokémon"))
			key := "cards/" + card.Data.ID.String()
			api.store.EXPECT().Get(mock.Anything, key).Return(head, nil).Once()
			version := fmt.Sprintf("%x", sha256.Sum256(head))
			confirmedKey := key + "/admin/" + version
			api.store.EXPECT().Put(mock.Anything, confirmedKey, http.DetectContentType(head), head).Return(nil).Once()

			resp := api.Post("/admin/cards/"+card.Data.ID.String()+"/image-confirm", c.bearerHeader)

			require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
			row := api.cardRow(t, card.Data.ID)
			assert.Equal(t, confirmedKey, row.ImageKey)
			assert.Equal(t, entity.SourceAdmin, row.UpdatedBy)
			var out adminCardBody
			require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &out))
			assert.Equal(t, testImageBase+"/"+confirmedKey, out.Data.ImageURL)
		})
	}

	t.Run("a wrong signature deletes the object and leaves the key unset", func(t *testing.T) {
		api := newTestAPIWithAdmins(t, []string{adminEmail})
		c := api.seedAdminCatalog(t)
		_, card := createCard(t, api, c, c.cardBody("001", "Pikachu", "Pokémon"))
		key := "cards/" + card.Data.ID.String()
		// A re-upload: the card already points at the key the bad file replaced.
		require.NoError(t, api.db.Model(&entity.Card{}).Where("id = ?", card.Data.ID).Update("image_key", key).Error)
		api.store.EXPECT().Get(mock.Anything, key).Return([]byte("GIF89a......"), nil).Once()
		api.store.EXPECT().Delete(mock.Anything, key).Return(nil).Once()

		resp := api.Post("/admin/cards/"+card.Data.ID.String()+"/image-confirm", c.bearerHeader)

		assert.Equal(t, http.StatusUnprocessableEntity, resp.Code, resp.Body.String())
		assert.Empty(t, api.cardRow(t, card.Data.ID).ImageKey)
	})

	t.Run("nothing uploaded is refused without a delete", func(t *testing.T) {
		api := newTestAPIWithAdmins(t, []string{adminEmail})
		c := api.seedAdminCatalog(t)
		_, card := createCard(t, api, c, c.cardBody("001", "Pikachu", "Pokémon"))
		api.store.EXPECT().Get(mock.Anything, mock.Anything).Return(nil, objectstore.ErrNotFound).Once()

		resp := api.Post("/admin/cards/"+card.Data.ID.String()+"/image-confirm", c.bearerHeader)

		assert.Equal(t, http.StatusUnprocessableEntity, resp.Code, resp.Body.String())
		assert.Empty(t, api.cardRow(t, card.Data.ID).ImageKey)
	})
}

func TestAdminCards_RejectedUploadKeepsSourceImage(t *testing.T) {
	api := newTestAPIWithAdmins(t, []string{adminEmail})
	c := api.seedAdminCatalog(t)
	_, card := createCard(t, api, c, c.cardBody("001", "Pikachu", "Pokémon"))
	key := "cards/" + card.Data.ID.String()
	sourceKey := key + "/source"
	require.NoError(t, api.db.Model(&entity.Card{}).Where("id = ?", card.Data.ID).Update("image_key", sourceKey).Error)
	api.store.EXPECT().Get(mock.Anything, key).Return([]byte("not an image"), nil).Once()
	api.store.EXPECT().Delete(mock.Anything, key).Return(nil).Once()
	res := api.Post("/admin/cards/"+card.Data.ID.String()+"/image-confirm", c.bearerHeader)
	assert.Equal(t, http.StatusUnprocessableEntity, res.Code)
	assert.Equal(t, sourceKey, api.cardRow(t, card.Data.ID).ImageKey)
}

func TestAdminCards_ACardWithoutAConfirmedImageIsNeverInTheCatalog(t *testing.T) {
	api := newTestAPIWithAdmins(t, []string{adminEmail})
	c := api.seedAdminCatalog(t)
	_, card := createCard(t, api, c, c.cardBody("001", "Pikachu", "Pokémon"))
	listed := func() bool {
		resp := api.Get("/catalog/cards?expansionSetId="+c.set.ID.String(), bearer(api.newUserToken(t)))
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		var body cardsEnvelope
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
		return len(body.Data) > 0
	}

	assert.False(t, listed(), "saved but not yet uploaded")

	api.store.EXPECT().Get(mock.Anything, mock.Anything).Return([]byte{0xff, 0xd8, 0xff, 0xe0, 0, 0, 0, 0, 0, 0, 0, 0}, nil).Once()
	api.store.EXPECT().Put(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil).Once()
	require.Equal(t, http.StatusOK, api.Post("/admin/cards/"+card.Data.ID.String()+"/image-confirm", c.bearerHeader).Code)

	assert.True(t, listed(), "visible once the image is confirmed")
}

func TestAdminCards_RoutesAnswerNotFoundToANonAdmin(t *testing.T) {
	api := newTestAPIWithAdmins(t, []string{adminEmail})
	c := api.seedAdminCatalog(t)
	nonAdmin := bearer(api.newUserToken(t))

	assert.Equal(t, http.StatusNotFound, api.Post("/admin/cards", nonAdmin, c.cardBody("001", "X", "Pokémon")).Code)
	assert.Equal(t, http.StatusNotFound, api.Put("/admin/cards/"+uuid.NewString(), nonAdmin, c.editBody("X", "Pokémon")).Code)
	assert.Equal(t, http.StatusNotFound, api.Post("/admin/cards/"+uuid.NewString()+"/image-upload", nonAdmin, map[string]any{"contentType": "image/png"}).Code)
	assert.Equal(t, http.StatusNotFound, api.Post("/admin/cards/"+uuid.NewString()+"/image-confirm", nonAdmin).Code)
}

// cardAt is the delete address of the Card with id.
func cardAt(id uuid.UUID) string { return "/admin/cards/" + id.String() }

// cardPath is the lookup address of the Card at localID in the catalog's set.
func (c adminCatalog) cardPath(localID string) string {
	return "/admin/cards?expansionSetId=" + c.set.ID.String() + "&localId=" + localID
}

func TestAdminCards_LookupFindsACardWithoutAnImageBySetAndNumber(t *testing.T) {
	api := newTestAPIWithAdmins(t, []string{adminEmail})
	c := api.seedAdminCatalog(t)
	_, card := createCard(t, api, c, c.cardBody("001", "Pikachu", "Pokémon"))

	resp := api.Get(c.cardPath("001"), c.bearerHeader)

	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var found adminCardBody
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &found))
	assert.Equal(t, card.Data.ID, found.Data.ID)
	assert.Equal(t, "Pikachu", found.Data.Name)
	assert.Empty(t, found.Data.ImageURL, "a card with no confirmed image is found too")
	assert.Equal(t, http.StatusNotFound, api.Get(c.cardPath("404"), c.bearerHeader).Code)
}

func TestAdminCards_LookupByIDKeepsSameNumberPrintsAccessible(t *testing.T) {
	api := newTestAPIWithAdmins(t, []string{adminEmail})
	c := api.seedAdminCatalog(t)
	for _, name := range []string{"Champion", "Finalist"} {
		card := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "M-P", Name: name, Category: "Trainer", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia}
		require.NoError(t, api.db.Create(&card).Error)
		path := "/admin/cards?cardId=" + card.ID.String()
		response := api.Get(path, c.bearerHeader)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var found adminCardBody
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &found))
		assert.Equal(t, card.ID, found.Data.ID)
		assert.Equal(t, name, found.Data.Name)
		assert.Empty(t, found.Data.ImageURL)
		assert.Equal(t, http.StatusNotFound, api.Get(path).Code)
	}
	assert.Equal(t, http.StatusConflict, api.Get(c.cardPath("M-P"), c.bearerHeader).Code)
	assert.Equal(t, http.StatusNotFound, api.Get("/admin/cards?cardId="+uuid.NewString(), c.bearerHeader).Code)
	assert.Equal(t, http.StatusNotFound, api.Get("/admin/cards?cardId="+uuid.Nil.String(), c.bearerHeader).Code)
}

func TestAdminCards_LookupAnswersNotFoundToANonAdmin(t *testing.T) {
	api := newTestAPIWithAdmins(t, []string{adminEmail})
	c := api.seedAdminCatalog(t)
	createCard(t, api, c, c.cardBody("001", "Pikachu", "Pokémon"))

	assert.Equal(t, http.StatusNotFound, api.Get(c.cardPath("001"), bearer(api.newUserToken(t))).Code, "signed-in non-Admin")
	assert.Equal(t, http.StatusNotFound, api.Get(c.cardPath("001")).Code, "guest")
}

func TestAdminCards_DeleteRemovesRowObjectEmbeddingsAndBatchMembership(t *testing.T) {
	api := newTestAPIWithAdmins(t, []string{adminEmail})
	c := api.seedAdminCatalog(t)
	_, card := createCard(t, api, c, c.cardBody("001", "Mistake", "Pokémon"))
	_, kept := createCard(t, api, c, c.cardBody("002", "Keeper", "Pokémon"))
	api.storeEmbedding(t, card.Data.ID, api.model, axisVector(0))
	api.storeEmbedding(t, kept.Data.ID, api.model, axisVector(0))
	batch := entity.EmbeddingBatch{JobName: "job-" + uuid.NewString(), Model: api.model, Source: "catalog", State: entity.EmbeddingBatchSubmitted}
	require.NoError(t, api.db.Create(&batch).Error)
	require.NoError(t, api.db.Create(&[]entity.EmbeddingBatchCard{{BatchID: batch.ID, CardID: card.Data.ID, RequestCardID: card.Data.ID}, {BatchID: batch.ID, CardID: kept.Data.ID, RequestCardID: kept.Data.ID}}).Error)
	api.store.EXPECT().Delete(mock.Anything, "cards/"+card.Data.ID.String()).Return(nil).Once()
	api.store.EXPECT().Delete(mock.Anything, "cards/fixture/"+card.Data.ID.String()).Return(nil).Once()

	resp := api.Delete(cardAt(card.Data.ID), c.bearerHeader)

	require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
	count := func(model any, where string, args ...any) int64 {
		var n int64
		require.NoError(t, api.db.Model(model).Where(where, args...).Count(&n).Error)
		return n
	}
	assert.Zero(t, count(&entity.Card{}, "id = ?", card.Data.ID), "the row is gone")
	assert.Zero(t, count(&entity.CardEmbedding{}, "card_id = ?", card.Data.ID), "its embeddings are gone")
	// An outstanding batch loses the card, so collecting it later finds a vector
	// for a card that is not in the batch and leaves it out, as it already does.
	assert.Zero(t, count(&entity.EmbeddingBatchCard{}, "card_id = ?", card.Data.ID))
	assert.EqualValues(t, 1, count(&entity.EmbeddingBatchCard{}, "card_id = ?", kept.Data.ID), "other cards are untouched")
	assert.EqualValues(t, 1, count(&entity.CardEmbedding{}, "card_id = ?", kept.Data.ID))
	assert.EqualValues(t, 1, count(&entity.Card{}, "id = ?", kept.Data.ID))
}

func TestAdminCards_DeleteIsRefusedWhileACollectionHoldsTheCard(t *testing.T) {
	api := newTestAPIWithAdmins(t, []string{adminEmail})
	c := api.seedAdminCatalog(t)
	_, card := createCard(t, api, c, c.cardBody("001", "Owned", "Pokémon"))
	owner := bearer(api.newUserToken(t))
	created := api.Post("/collections", owner, map[string]any{"title": "Binder"})
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	var col collectionEnvelope
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &col))
	entries := "/collections/" + col.Data.ID + "/entries"
	require.Equal(t, http.StatusCreated, api.Post(entries, owner, map[string]any{"cardId": card.Data.ID, "quantity": 2}).Code)

	resp := api.Delete(cardAt(card.Data.ID), c.bearerHeader)

	assert.Equal(t, http.StatusConflict, resp.Code, resp.Body.String())
	assert.Equal(t, card.Data.ID, api.cardRow(t, card.Data.ID).ID, "the card survives")
	var entry entity.InventoryEntry
	require.NoError(t, api.db.First(&entry, "card_id = ?", card.Data.ID).Error)
	assert.Equal(t, 2, entry.Quantity, "the collector's entry is untouched")

	// Once the collector removes it, the Admin can delete.
	require.Equal(t, http.StatusNoContent, api.Delete(entries+"/"+card.Data.ID.String(), owner).Code)
	api.store.EXPECT().Delete(mock.Anything, mock.Anything).Return(nil).Once()
	assert.Equal(t, http.StatusNoContent, api.Delete(cardAt(card.Data.ID), c.bearerHeader).Code)
}

func TestAdminCards_DeleteOfAnUnknownCardIsNotFound(t *testing.T) {
	api := newTestAPIWithAdmins(t, []string{adminEmail})
	c := api.seedAdminCatalog(t)

	assert.Equal(t, http.StatusNotFound, api.Delete(cardAt(uuid.New()), c.bearerHeader).Code)
}

func TestAdminCards_DeleteAnswersNotFoundToANonAdmin(t *testing.T) {
	api := newTestAPIWithAdmins(t, []string{adminEmail})
	c := api.seedAdminCatalog(t)
	_, card := createCard(t, api, c, c.cardBody("001", "Safe", "Pokémon"))

	assert.Equal(t, http.StatusNotFound, api.Delete(cardAt(card.Data.ID), bearer(api.newUserToken(t))).Code, "signed-in non-Admin")
	assert.Equal(t, http.StatusNotFound, api.Delete(cardAt(card.Data.ID)).Code, "guest")
	assert.Equal(t, card.Data.ID, api.cardRow(t, card.Data.ID).ID)
}
