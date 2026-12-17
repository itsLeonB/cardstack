package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
	"github.com/pgvector/pgvector-go"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// EmbeddingRepository stores card image embeddings and answers the queries the
// embedding batch job and the matcher need. Every query takes a model, because
// a query only ever compares rows of one model.
type EmbeddingRepository interface {
	SaveCollection(context.Context, entity.EmbeddingBatch) error
	DeferCollections(context.Context, entity.EmbeddingBatch, time.Time) error
	StoreBatchResults(context.Context, *entity.EmbeddingBatch, []entity.CardEmbedding) (int, error)
	WithSubmissionAdmission(context.Context, func(context.Context) error) error
	ClaimIntent(context.Context, *entity.EmbeddingBatch, []entity.Card) (bool, error)
	SaveIntent(context.Context, entity.EmbeddingBatch) error
	ReleaseUnknownSubmissions(context.Context) error

	// Upsert stores embeddings, replacing any row with the same card, model and
	// source. An empty slice is a no-op.
	Upsert(ctx context.Context, embeddings []entity.CardEmbedding) error
	// CountEmbeddingStates counts the cards of setCode ("" for every set) by
	// their state for model and source.
	CountEmbeddingStates(ctx context.Context, model, source, setCode string) (EmbeddingStates, error)
	// ListPendingCards returns the cards of setCode that have a hosted image, no
	// embedding for model and source, and no place in an outstanding batch for
	// them, ordered by set code and local ID. ID, ImageKey and ImageVersion are set.
	ListPendingCards(ctx context.Context, model, source, setCode string) ([]entity.Card, error)
	// CreateBatch records a submitted batch and the cards it covers in one
	// transaction. It sets batch.ID.
	CreateBatch(ctx context.Context, batch *entity.EmbeddingBatch, cardIDs []uuid.UUID) error
	// ListSubmittedBatches returns the batches still awaiting collection.
	ListSubmittedBatches(ctx context.Context) ([]entity.EmbeddingBatch, error)
	// ListBatchCardIDs returns the cards batchID was submitted with.
	ListBatchCardIDs(ctx context.Context, batchID uuid.UUID) ([]uuid.UUID, error)
	// NearestCards returns the limit rows whose model embedding is closest to
	// query by cosine distance, nearest first, leaving out Cards of unpublished
	// Expansion Sets and of any Expansion Set or Rarity outside filter. A card
	// with several rows for the model appears once per row; choosing the best
	// row per card is the matcher's job (ticket 06).
	NearestCards(ctx context.Context, model string, query []float32, limit int, filter ScanFilter) ([]CardDistance, error)
}

// EmbeddingStates counts cards of one scope by their embedding state for one model.
type EmbeddingStates struct {
	Eligible   int64
	Total      int64
	NoImage    int64
	Embedded   int64
	InFlight   int64
	ReusedJobs int64
}

// CardDistance is the ID of a card and its cosine distance to a query vector.
type CardDistance struct {
	CardID   uuid.UUID
	Distance float64
}

// embeddingRepository is EmbeddingRepository's GORM-backed implementation. It
// embeds a crud.Repository only for GetGormInstance, so every method runs in
// the transaction carried by ctx, if any.
type embeddingRepository struct {
	crud.Repository[entity.CardEmbedding]
}

// NewEmbeddingRepository builds an EmbeddingRepository over base's database.
func NewEmbeddingRepository(base crud.Repository[entity.CardEmbedding]) EmbeddingRepository {
	return &embeddingRepository{Repository: base}
}

// DeferCollections saves a quota response and the other known waits atomically.
func (r *embeddingRepository) DeferCollections(ctx context.Context, batch entity.EmbeddingBatch, deadline time.Time) error {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return err
	}
	return crud.NewTransactor(db).WithinTransaction(ctx, func(ctx context.Context) error {
		if err := r.SaveCollection(ctx, batch); err != nil {
			return err
		}
		tx, err := r.GetGormInstance(ctx)
		if err != nil {
			return err
		}
		if err := tx.Model(&entity.EmbeddingBatch{}).Where("state = 'submitted' AND (collection_error = '' OR next_check_at IS NOT NULL) AND (next_check_at IS NULL OR next_check_at < ?)", deadline).Updates(map[string]any{"next_check_at": deadline}).Error; err != nil {
			return ungerr.Wrap(err, "saving provider quota waits")
		}
		return nil
	})
}

// SaveCollection never changes submission intent or releases a known job on a read error.
func (r *embeddingRepository) SaveCollection(ctx context.Context, batch entity.EmbeddingBatch) error {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return err
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		var saved entity.EmbeddingBatch
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", batch.ID).First(&saved).Error; err != nil {
			return err
		}
		if saved.State != entity.EmbeddingBatchSubmitted {
			return nil
		}
		return tx.Model(&batch).Select("State", "CollectedAt", "CollectionAttempts", "NextCheckAt", "CollectionError", "Outcomes").Updates(&batch).Error
	})
	if err != nil {
		return ungerr.Wrap(err, "saving embedding collection")
	}
	return nil
}

// StoreBatchResults commits vectors and their receipts together, before batch completion.
func (r *embeddingRepository) StoreBatchResults(ctx context.Context, batch *entity.EmbeddingBatch, rows []entity.CardEmbedding) (int, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return 0, err
	}
	stored := 0
	err = crud.NewTransactor(db).WithinTransaction(ctx, func(ctx context.Context) error {
		tx, err := r.GetGormInstance(ctx)
		if err != nil {
			return err
		}
		var saved entity.EmbeddingBatch
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", batch.ID).First(&saved).Error; err != nil {
			return ungerr.Wrap(err, "locking embedding collection")
		}
		if len(saved.Outcomes) > 0 || saved.State != entity.EmbeddingBatchSubmitted {
			batch.Outcomes = saved.Outcomes
			return nil
		}
		valid := make([]entity.CardEmbedding, 0, len(rows))
		for _, row := range rows {
			var card entity.Card
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", row.CardID).Find(&card).Error; err != nil {
				return ungerr.Wrap(err, "checking collected image")
			}
			current := !card.IsZero() && card.ImageKey != "" && card.ImageVersion == row.ImageVersion && (!card.ImageUploadPending || card.ImageKey != "cards/"+card.ID.String())
			if expected, ok := saved.Manifest[row.CardID.String()]; ok {
				current = current && sameSubmissionImage(card, expected)
			}
			if row.Source == "catalog" && !current {
				batch.Outcomes[row.CardID.String()] = "obsolete"
				continue
			}
			valid = append(valid, row)
		}
		if err := r.Upsert(ctx, valid); err != nil {
			return err
		}
		if err := tx.Model(batch).Select("Outcomes", "CollectionError").Updates(batch).Error; err != nil {
			return ungerr.Wrap(err, "saving collected item outcomes")
		}
		stored = len(valid)
		return nil
	})
	if err != nil {
		return 0, err
	}
	return stored, nil
}

func (r *embeddingRepository) Upsert(ctx context.Context, embeddings []entity.CardEmbedding) error {
	if len(embeddings) == 0 {
		return nil
	}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return err
	}

	err = db.
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "card_id"}, {Name: "model"}, {Name: "source"}},
			Where:     clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "EXCLUDED.source <> 'catalog' OR EXCLUDED.image_version = (SELECT image_version FROM cards WHERE id = EXCLUDED.card_id)"}}},
			DoUpdates: clause.AssignmentColumns([]string{"embedding", "updated_at", "image_version"}),
		}).
		Create(&embeddings).
		Error
	if err != nil {
		return ungerr.Wrap(err, "upserting card embeddings")
	}
	return nil
}

func (r *embeddingRepository) CountEmbeddingStates(ctx context.Context, model, source, setCode string) (EmbeddingStates, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return EmbeddingStates{}, err
	}

	var states EmbeddingStates
	err = cardsOfSet(db, setCode).
		Select(`COUNT(*) AS total,
			COUNT(*) FILTER (WHERE cards.image_key = '' OR (cards.image_upload_pending AND cards.image_key = ('cards/' || cards.id::text))) AS no_image,
			COUNT(*) FILTER (WHERE cards.image_key <> '' AND `+embeddedSQL+`) AS embedded,
			COUNT(*) FILTER (WHERE cards.image_key <> '' AND `+inFlightSQL+`) AS in_flight,
			COUNT(*) FILTER (WHERE cards.image_key <> '' AND (NOT cards.image_upload_pending OR cards.image_key <> ('cards/' || cards.id::text)) AND NOT `+embeddedSQL+` AND NOT `+inFlightSQL+`) AS eligible`,
			model, source, []string{"submitted", "uncertain"}, confirmedSubmissions(ctx), model, source,
			model, source, []string{"submitted", "uncertain"}, confirmedSubmissions(ctx), model, source).
		Scan(&states).
		Error
	if err != nil {
		return EmbeddingStates{}, ungerr.Wrap(err, "counting card embedding states")
	}
	err = cardsOfSet(db, setCode).
		Joins("JOIN embedding_batch_cards ebc ON ebc.card_id = cards.id JOIN embedding_batches eb ON eb.id = ebc.batch_id").
		Where("eb.state = ? AND eb.job_name <> '' AND eb.model = ? AND eb.source = ?", entity.EmbeddingBatchSubmitted, model, source).
		Where("cards.image_key <> '' AND (eb.source <> 'catalog' OR (ebc.image_version = cards.image_version AND (NOT cards.image_upload_pending OR cards.image_key <> ('cards/' || cards.id::text))))").
		Select("COUNT(DISTINCT eb.id)").Scan(&states.ReusedJobs).Error
	if err != nil {
		return EmbeddingStates{}, ungerr.Wrap(err, "counting reusable embedding jobs")
	}
	return states, nil
}

func (r *embeddingRepository) ListPendingCards(ctx context.Context, model, source, setCode string) ([]entity.Card, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}

	var cards []entity.Card
	err = cardsOfSet(db, setCode).
		Select("cards.*").
		Where("cards.image_key <> '' AND (NOT cards.image_upload_pending OR cards.image_key <> ('cards/' || cards.id::text))").
		Where("NOT "+embeddedSQL, model, source).
		Where("NOT "+inFlightSQL, []string{"submitted", "uncertain"}, confirmedSubmissions(ctx), model, source).
		Order("expansion_sets.code, cards.local_id").
		Find(&cards).
		Error
	if err != nil {
		return nil, ungerr.Wrap(err, "listing cards pending embedding")
	}
	return cards, nil
}

func (r *embeddingRepository) NearestCards(ctx context.Context, model string, query []float32, limit int, filter ScanFilter) ([]CardDistance, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}

	// The scan matcher never offers a Card of an unpublished set (GLOSSARY.md
	// Published). The join sits here, not after the limit, so unpublished rows
	// do not take up candidate slots.
	vector := pgvector.NewVector(query)
	var nearest []CardDistance
	run := func(tx *gorm.DB) error {
		search := tx.
			Table("card_embeddings").
			Joins("JOIN cards ON cards.id = card_embeddings.card_id").
			Joins("JOIN expansion_sets ON expansion_sets.id = cards.expansion_set_id AND expansion_sets.published = true").
			Select("card_embeddings.card_id AS card_id, card_embeddings.embedding <=> ? AS distance", vector).
			Where("card_embeddings.model = ?", model).
			Where("card_embeddings.source <> 'catalog' OR (" + currentCatalogImage("cards", "card_embeddings") + ")")
		return scopeScanFilter(search, filter).
			Order(clause.OrderBy{Expression: clause.Expr{SQL: "card_embeddings.embedding <=> ?", Vars: []any{vector}}}).
			Limit(limit).
			Scan(&nearest).
			Error
	}
	// Selective Scan Filters can make an HNSW index skip matching rows; relax
	// iterative scanning for them so a matching card is not missed.
	if len(filter.ExpansionSetIDs) > 0 || len(filter.RarityIDs) > 0 {
		err = db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("SET LOCAL hnsw.iterative_scan = 'strict_order'").Error; err != nil {
				return err
			}
			return run(tx)
		})
	} else {
		err = run(db)
	}
	if err != nil {
		return nil, ungerr.Wrap(err, "searching nearest card embeddings")
	}
	return nearest, nil
}

// cardsOfSet scopes a query to the cards of one Expansion Set by its code, or
// to every card when setCode is "".
func cardsOfSet(db *gorm.DB, setCode string) *gorm.DB {
	query := db.Model(&entity.Card{}).Joins("JOIN expansion_sets ON expansion_sets.id = cards.expansion_set_id")
	if setCode != "" {
		query = query.Where("expansion_sets.code = ?", setCode)
	}
	return query
}

// Aliases come only from the fixed queries below and the scan repositories.
func currentCatalogImage(card, vector string) string {
	return card + ".image_key <> '' AND " + vector + ".image_version = " + card + ".image_version AND (NOT " + card + ".image_upload_pending OR " + card + ".image_key <> ('cards/' || " + card + ".id::text))"
}

// embeddedSQL matches a card that already has an embedding for a model and
// source. inFlightSQL matches a card in a batch in the given state for them
// (args: state, model, source). Only a submitted batch makes a card not
// pending until the batch is collected or failed.
const (
	embeddedSQL = "EXISTS (SELECT 1 FROM card_embeddings ce WHERE ce.card_id = cards.id AND ce.model = ? AND ce.source = ? AND (ce.source <> 'catalog' OR (ce.image_version = cards.image_version AND (NOT cards.image_upload_pending OR cards.image_key <> ('cards/' || cards.id::text)))))"
	inFlightSQL = "cards.id IN (SELECT ebc.card_id FROM embedding_batch_cards ebc JOIN embedding_batches eb ON eb.id = ebc.batch_id WHERE eb.state IN ? AND NOT (eb.state = 'uncertain' AND eb.job_name = '' AND eb.id IN ?) AND ((eb.state = 'uncertain') OR (eb.model = ? AND eb.source = ? AND (eb.source <> 'catalog' OR (ebc.image_version = cards.image_version AND (NOT cards.image_upload_pending OR cards.image_key <> ('cards/' || cards.id::text)))))))"
)

func (r *embeddingRepository) CreateBatch(ctx context.Context, batch *entity.EmbeddingBatch, cardIDs []uuid.UUID) error {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return err
	}

	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(batch).Error; err != nil {
			return err
		}
		if len(cardIDs) == 0 {
			return nil
		}
		links := make([]entity.EmbeddingBatchCard, len(cardIDs))
		for i, id := range cardIDs {
			links[i] = entity.EmbeddingBatchCard{BatchID: batch.ID, CardID: id, RequestCardID: id, ImageVersion: batch.ImageVersions[id.String()]}
		}
		return tx.Create(&links).Error
	})
	if err != nil {
		return ungerr.Wrap(err, "recording embedding batch")
	}
	return nil
}

func (r *embeddingRepository) ListSubmittedBatches(ctx context.Context) ([]entity.EmbeddingBatch, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}

	var batches []entity.EmbeddingBatch
	err = db.
		Where("state = ?", entity.EmbeddingBatchSubmitted).
		Order("created_at").
		Find(&batches).
		Error
	if err != nil {
		return nil, ungerr.Wrap(err, "listing submitted embedding batches")
	}
	return batches, nil
}

func (r *embeddingRepository) ListBatchCardIDs(ctx context.Context, batchID uuid.UUID) ([]uuid.UUID, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}

	var cardIDs []uuid.UUID
	err = db.
		Model(&entity.EmbeddingBatchCard{}).
		Where("batch_id = ?", batchID).
		Pluck("request_card_id", &cardIDs).
		Error
	if err != nil {
		return nil, ungerr.Wrap(err, "listing embedding batch cards")
	}
	return cardIDs, nil
}

// WithSubmissionAdmission shares command execution admission with the worker.
func (r *embeddingRepository) WithSubmissionAdmission(ctx context.Context, submit func(context.Context) error) error {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return err
	}
	return NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](db)).WithManualHosting(ctx, submit)
}

// ClaimIntent serializes every submitter, then rechecks the actual locked Card images.
func (r *embeddingRepository) ClaimIntent(ctx context.Context, batch *entity.EmbeddingBatch, selected []entity.Card) (bool, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return false, err
	}
	claimed := false
	err = crud.NewTransactor(db).WithinTransaction(ctx, func(ctx context.Context) error {
		tx, err := r.GetGormInstance(ctx)
		if err != nil {
			return err
		}
		if err := tx.Exec("SELECT pg_advisory_xact_lock(78203023)").Error; err != nil {
			return ungerr.Wrap(err, "locking embedding submission")
		}
		ids := make([]uuid.UUID, 0, len(selected))
		expected := make(map[uuid.UUID]entity.Card, len(selected))
		for _, c := range selected {
			ids = append(ids, c.ID)
			expected[c.ID] = c
		}
		if len(ids) == 0 {
			return nil
		}
		var current []entity.Card
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id IN ?", ids).Order("id").Find(&current).Error; err != nil {
			return ungerr.Wrap(err, "locking embedding Card images")
		}
		if len(current) != len(selected) {
			return nil
		}
		for _, c := range current {
			old := expected[c.ID]
			if !sameSubmissionImage(c, entity.EmbeddingBatchImage{Key: old.ImageKey, Version: old.ImageVersion, Owner: old.UpdatedBy, EditRevision: old.ImageEditRevision}) {
				return nil
			}
		}
		var pending []entity.Card
		err = cardsOfSet(tx, "").Select("cards.*").Where("cards.id IN ?", ids).
			Where("NOT "+embeddedSQL, batch.Model, batch.Source).
			Where("NOT "+inFlightSQL, []string{"submitted", "uncertain"}, confirmedSubmissions(ctx), batch.Model, batch.Source).Find(&pending).Error
		if err != nil {
			return ungerr.Wrap(err, "rechecking embedding eligibility")
		}
		if len(pending) != len(selected) {
			return nil
		}
		if err := r.CreateBatch(ctx, batch, ids); err != nil {
			return err
		}
		claimed = true
		return nil
	})
	return claimed, err
}

func sameSubmissionImage(c entity.Card, expected entity.EmbeddingBatchImage) bool {
	return c.ImageKey != "" && c.ImageKey == expected.Key && c.ImageVersion == expected.Version && c.UpdatedBy == expected.Owner && c.ImageEditRevision == expected.EditRevision && (!c.ImageUploadPending || c.ImageKey != "cards/"+c.ID.String())
}

// SaveIntent records the returned provider ID before collection can start.
func (r *embeddingRepository) SaveIntent(ctx context.Context, batch entity.EmbeddingBatch) error {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return err
	}
	if err := db.Model(&entity.EmbeddingBatch{}).Where("id = ? AND state = 'uncertain'", batch.ID).Select("JobName", "State").Updates(&batch).Error; err != nil {
		return ungerr.Wrap(err, "saving embedding job")
	}
	return nil
}

// Explicit submission commands may retry an unknown acceptance; no background path calls this.
func (r *embeddingRepository) ReleaseUnknownSubmissions(ctx context.Context) error {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return err
	}
	query := db.Model(&entity.EmbeddingBatch{}).Where("state = 'uncertain' AND job_name = ''")
	if approved, guarded := ctx.Value(catalogSubmissionConsentKey{}).([]uuid.UUID); guarded {
		var unconfirmed int64
		check := db.Model(&entity.EmbeddingBatch{}).Where("state = 'uncertain' AND job_name = ''")
		if len(approved) > 0 {
			check = check.Where("id NOT IN ?", approved)
		}
		if err := check.Count(&unconfirmed).Error; err != nil {
			return ungerr.Wrap(err, "checking submission consent")
		}
		if unconfirmed > 0 {
			return ungerr.ConflictError("Provider acceptance changed. Load a new Restart preview and confirm the risk of another billable job.")
		}
		// Consent applies only to this execution; never erase unknown acceptance.
		return nil
	}
	if err := query.Update("state", "failed").Error; err != nil {
		return ungerr.Wrap(err, "releasing unknown submissions for manual retry")
	}
	return nil
}

func confirmedSubmissions(ctx context.Context) []uuid.UUID {
	ids, _ := ctx.Value(catalogSubmissionConsentKey{}).([]uuid.UUID)
	if len(ids) == 0 {
		return []uuid.UUID{uuid.Nil}
	}
	return ids
}
