package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/core/objectstore"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
	"gorm.io/datatypes"
)

const (
	// DefaultRarityName is the rarity of a Card entered without one: the promo
	// mark of the Indonesian SM-P set (docs/adr/0019).
	DefaultRarityName = "Tanpa Tanda"

	// cardImageUploadTTL is how long a signed upload address stays valid.
	cardImageUploadTTL = 5 * time.Minute

	// signatureBytes is the longest file header isImageSignature reads (WebP's
	// RIFF....WEBP).
	signatureBytes = 12

	categoryTrainer = "Trainer"
)

const (
	adminSetNotFoundMsg   = "expansion set not found"
	adminRarityInvalidMsg = "rarity not found in this expansion set's game"
	adminTagNotAllowedMsg = "only a Trainer card carries a tag"
	adminCardNotFoundMsg  = "card not found"

	adminRarityRequiredMsg = "rarity is required"
	cardExistsMsg          = "a card with this expansion set and collector number already exists"
	noUploadMsg            = "no image has been uploaded for this card"
	notAnImageMsg          = "the uploaded file is not a JPEG, PNG or WebP image and was deleted"
	cardCollectedMsg       = "card is in a collection and cannot be deleted"
)

// CardAdminService is the Admin's write access to Cards and their images
// (docs/adr/0019). Every write marks the Card Curated.
type CardAdminService interface {
	// CreateCard creates the Card at (Expansion Set, collector number); one
	// already there is a conflict, never an update. A new Card has no image and
	// stays out of the catalog until ConfirmImage sets one.
	CreateCard(ctx context.Context, req dto.AdminCardCreate) (dto.AdminCard, error)
	// UpdateCard replaces the name, category, tags, rarity and illustrator of
	// the Card with req.ID with the request's, keeping nothing the request
	// leaves out. Its set, number and image stay.
	UpdateCard(ctx context.Context, req dto.AdminCardUpdate) (dto.AdminCard, error)
	// GetCard returns the Card at (Expansion Set, collector number), or not
	// found. It finds a Card that has no image yet, which no catalog list shows,
	// so the Admin can upload that Card's image.
	GetCard(ctx context.Context, req dto.CardLookup) (dto.AdminCard, error)
	// RequestImageUpload signs a short-lived PUT address for the Card's image
	// key, which the server derives from the Card's id.
	RequestImageUpload(ctx context.Context, req dto.CardImageUploadRequest) (dto.CardImageUpload, error)
	// ConfirmImage reads bounded full content, checks its JPEG, PNG or WebP
	// signature and saves an immutable hashed copy. It deletes rejected non-images.
	ConfirmImage(ctx context.Context, req dto.CardImageConfirm) (dto.AdminCard, error)
	// DeleteCard removes the Card, its hosted image object and (by cascade) its
	// embeddings and batch membership. A Card some Collection still holds is
	// refused with a conflict, because deleting it would erase a collector's
	// records.
	DeleteCard(ctx context.Context, req dto.CardDelete) error
}

type cardAdminService struct {
	transactor crud.Transactor
	cards      repository.CardRepository
	sets       crud.Repository[entity.ExpansionSet]
	rarities   crud.Repository[entity.Rarity]
	entries    crud.Repository[entity.InventoryEntry]
	store      objectstore.ObjectStore
	images     mapper.ImageHost
}

func NewCardAdminService(
	transactor crud.Transactor,
	cards repository.CardRepository,
	sets crud.Repository[entity.ExpansionSet],
	rarities crud.Repository[entity.Rarity],
	entries crud.Repository[entity.InventoryEntry],
	store objectstore.ObjectStore,
	images mapper.ImageHost,
) CardAdminService {
	return &cardAdminService{transactor: transactor, cards: cards, sets: sets, rarities: rarities, entries: entries, store: store, images: images}
}

func (s *cardAdminService) CreateCard(ctx context.Context, req dto.AdminCardCreate) (dto.AdminCard, error) {
	if err := validateTags(req.Category, req.Tags); err != nil {
		return dto.AdminCard{}, err
	}

	var saved entity.Card
	err := s.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		// Locking the set serializes writers to its cards, so two creates of the
		// same number cannot both insert.
		set, err := s.getSet(ctx, req.ExpansionSetID, true)
		if err != nil {
			return err
		}
		existing, err := s.cards.FindFirst(ctx, crud.Specification[entity.Card]{
			Model: entity.Card{ExpansionSetID: set.ID, LocalID: req.LocalID},
		})
		if err != nil {
			return err
		}
		if !existing.IsZero() {
			return ungerr.ConflictError(cardExistsMsg)
		}
		rarityID, err := s.resolveRarity(ctx, set, req.RarityID)
		if err != nil {
			return err
		}
		saved, err = s.cards.Insert(ctx, entity.Card{
			ExpansionSetID: set.ID, LocalID: req.LocalID, Name: req.Name, Category: req.Category,
			Illustrator: req.Illustrator, Tags: tagsOf(req.Tags), RarityID: rarityID, Attributes: datatypes.JSONMap{},
			CreatedBy: entity.SourceAdmin, UpdatedBy: entity.SourceAdmin,
		})
		return err
	})
	if err != nil {
		return dto.AdminCard{}, err
	}
	return mapper.ToAdminCard(s.images, saved), nil
}

func (s *cardAdminService) UpdateCard(ctx context.Context, req dto.AdminCardUpdate) (dto.AdminCard, error) {
	if err := validateTags(req.Category, req.Tags); err != nil {
		return dto.AdminCard{}, err
	}
	// A PUT replaces the Card, so a missing rarity is an error, never the default.
	if req.RarityID == uuid.Nil {
		return dto.AdminCard{}, ungerr.UnprocessableEntityError(adminRarityRequiredMsg)
	}

	var saved entity.Card
	err := s.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		card, err := s.getCard(ctx, req.ID, true)
		if err != nil {
			return err
		}
		set, err := s.getSet(ctx, card.ExpansionSetID, false)
		if err != nil {
			return err
		}
		if card.RarityID, err = s.resolveRarity(ctx, set, req.RarityID); err != nil {
			return err
		}
		card.Name, card.Category, card.Tags = req.Name, req.Category, tagsOf(req.Tags)
		card.Illustrator, card.UpdatedBy = req.Illustrator, entity.SourceAdmin
		card.ImageEditRevision++
		card.PendingImageVersion = ""
		saved, err = s.cards.Update(ctx, card)
		return err
	})
	if err != nil {
		return dto.AdminCard{}, err
	}
	return mapper.ToAdminCard(s.images, saved), nil
}

// validateTags refuses a tag on a card that is not a Trainer. The tag
// vocabulary itself is closed by the request schema.
func validateTags(category string, tags []string) error {
	if len(tags) > 0 && category != categoryTrainer {
		return ungerr.UnprocessableEntityError(adminTagNotAllowedMsg)
	}
	return nil
}

func tagsOf(tags []string) datatypes.JSONSlice[string] {
	return append(datatypes.JSONSlice[string]{}, tags...)
}

func (s *cardAdminService) GetCard(ctx context.Context, req dto.CardLookup) (dto.AdminCard, error) {
	if req.ID != uuid.Nil {
		card, err := s.getCard(ctx, req.ID, false)
		if err != nil {
			return dto.AdminCard{}, err
		}
		return mapper.ToAdminCard(s.images, card), nil
	}
	// A zero field would drop out of the Model below and widen the match.
	if req.ExpansionSetID == uuid.Nil || req.LocalID == "" {
		return dto.AdminCard{}, ungerr.NotFoundError(adminCardNotFoundMsg)
	}
	card, err := s.cards.FindForDisplay(ctx, req.ExpansionSetID, req.LocalID)
	if err != nil {
		return dto.AdminCard{}, err
	}
	if card.IsZero() {
		return dto.AdminCard{}, ungerr.NotFoundError(adminCardNotFoundMsg)
	}
	return mapper.ToAdminCard(s.images, card), nil
}

func (s *cardAdminService) getSet(ctx context.Context, id uuid.UUID, forUpdate bool) (entity.ExpansionSet, error) {
	if id == uuid.Nil {
		return entity.ExpansionSet{}, ungerr.UnprocessableEntityError(adminSetNotFoundMsg)
	}
	set, err := s.sets.FindFirst(ctx, crud.Specification[entity.ExpansionSet]{
		Model:     entity.ExpansionSet{BaseEntity: crud.BaseEntity{ID: id}},
		ForUpdate: forUpdate,
	})
	if err != nil {
		return entity.ExpansionSet{}, err
	}
	if set.IsZero() {
		return entity.ExpansionSet{}, ungerr.UnprocessableEntityError(adminSetNotFoundMsg)
	}
	return set, nil
}

// resolveRarity returns the chosen Rarity of set's Game, or the Game's
// DefaultRarityName one when none is chosen.
func (s *cardAdminService) resolveRarity(ctx context.Context, set entity.ExpansionSet, id uuid.UUID) (uuid.UUID, error) {
	model := entity.Rarity{GameID: set.GameID, Name: DefaultRarityName}
	if id != uuid.Nil {
		model = entity.Rarity{BaseEntity: crud.BaseEntity{ID: id}, GameID: set.GameID}
	}
	rarity, err := s.rarities.FindFirst(ctx, crud.Specification[entity.Rarity]{Model: model})
	if err != nil {
		return uuid.Nil, err
	}
	if rarity.IsZero() {
		return uuid.Nil, ungerr.UnprocessableEntityError(adminRarityInvalidMsg)
	}
	return rarity.ID, nil
}

func (s *cardAdminService) getCard(ctx context.Context, id uuid.UUID, forUpdate bool) (entity.Card, error) {
	if id == uuid.Nil {
		return entity.Card{}, ungerr.NotFoundError(adminCardNotFoundMsg)
	}
	card, err := s.cards.FindFirst(ctx, crud.Specification[entity.Card]{
		Model:     entity.Card{BaseEntity: crud.BaseEntity{ID: id}},
		ForUpdate: forUpdate,
	})
	if err != nil {
		return entity.Card{}, err
	}
	if card.IsZero() {
		return entity.Card{}, ungerr.NotFoundError(adminCardNotFoundMsg)
	}
	return card, nil
}

// cardImageKey is the object key of a Card's hosted image, the same one the
// ingester uses (docs/adr/0016).
func cardImageKey(id uuid.UUID) string { return "cards/" + id.String() }

func (s *cardAdminService) RequestImageUpload(ctx context.Context, req dto.CardImageUploadRequest) (dto.CardImageUpload, error) {
	card, err := s.getCard(ctx, req.CardID, false)
	if err != nil {
		return dto.CardImageUpload{}, err
	}
	url, expiresAt, err := s.store.PresignPut(ctx, cardImageKey(card.ID), req.ContentType, cardImageUploadTTL)
	if err != nil {
		return dto.CardImageUpload{}, err
	}
	// Protect in-flight hosting and legacy vectors before the stable upload key can change bytes.
	if _, err := s.updateCard(ctx, card.ID, func(current *entity.Card) {
		current.ImageUploadPending = true
		if current.ImageUploadExpiresAt == nil || current.ImageUploadExpiresAt.Before(expiresAt) {
			current.ImageUploadExpiresAt = &expiresAt
		}
	}); err != nil {
		return dto.CardImageUpload{}, err
	}
	return dto.CardImageUpload{URL: url, ContentType: req.ContentType, ExpiresAt: expiresAt}, nil
}

func (s *cardAdminService) ConfirmImage(ctx context.Context, req dto.CardImageConfirm) (dto.AdminCard, error) {
	// An unlocked look first, so an unknown Card is a 404 before any bucket call.
	snapshot, err := s.getCard(ctx, req.CardID, false)
	if err != nil {
		return dto.AdminCard{}, err
	}
	key := cardImageKey(req.CardID)

	// Read bounded full content, not just a signature: the upload key can keep its name while bytes change.
	head, err := s.store.Get(ctx, key)
	if errors.Is(err, objectstore.ErrNotFound) {
		return dto.AdminCard{}, ungerr.UnprocessableEntityError(noUploadMsg)
	}
	if err != nil {
		return dto.AdminCard{}, err
	}

	if !isImageSignature(head) {
		if err := s.store.Delete(ctx, key); err != nil {
			logger.Errorf("deleting rejected upload %q: %v", key, err)
		}
		// A re-upload has already replaced the old image under the same key, so
		// a Card that pointed at it would now point at nothing.
		if _, err := s.updateCard(ctx, req.CardID, func(card *entity.Card) {
			card.ImageUploadPending = false
			card.ImageUploadExpiresAt = nil
			if card.ImageKey == key {
				card.ImageKey, card.ImageVersion = "", ""
			}
		}); err != nil {
			return dto.AdminCard{}, err
		}
		return dto.AdminCard{}, ungerr.UnprocessableEntityError(notAnImageMsg)
	}

	version := fmt.Sprintf("%x", sha256.Sum256(head))
	confirmedKey := key + "/admin/" + version
	if err := s.store.Put(ctx, confirmedKey, http.DetectContentType(head), head); err != nil {
		return dto.AdminCard{}, err
	}
	var saved entity.Card
	err = s.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		card, err := s.getCard(ctx, req.CardID, true)
		if err != nil {
			return err
		}
		if !card.UpdatedAt.Equal(snapshot.UpdatedAt) || card.ImageVersion != snapshot.ImageVersion || card.ImageUploadPending != snapshot.ImageUploadPending {
			return ungerr.ConflictError("Card changed during image confirmation; confirm the current upload again.")
		}
		card.ImageKey, card.ImageVersion, card.UpdatedBy, card.ImageUploadPending = confirmedKey, version, entity.SourceAdmin, false
		card.ImageUploadExpiresAt = nil
		card.ImageEditRevision++
		card.PendingImageVersion = ""
		saved, err = s.cards.Update(ctx, card)
		return err
	})
	if err != nil {
		return dto.AdminCard{}, err
	}
	return mapper.ToAdminCard(s.images, saved), nil
}

// updateCard re-reads the Card under a row lock, applies change and saves it,
// so a concurrent UpsertCard's write is not overwritten with a stale row.
func (s *cardAdminService) updateCard(ctx context.Context, id uuid.UUID, change func(*entity.Card)) (entity.Card, error) {
	var saved entity.Card
	err := s.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		card, err := s.getCard(ctx, id, true)
		if err != nil {
			return err
		}
		card.ImageEditRevision++
		card.PendingImageVersion = ""
		change(&card)
		saved, err = s.cards.Update(ctx, card)
		return err
	})
	return saved, err
}

func (s *cardAdminService) DeleteCard(ctx context.Context, req dto.CardDelete) error {
	var imageKey string
	err := s.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		// The lock blocks a concurrent Inventory Entry insert (its foreign key
		// check shares the Card row), so the check below cannot go stale.
		card, err := s.getCard(ctx, req.ID, true)
		if err != nil {
			return err
		}
		held, err := s.entries.FindFirst(ctx, crud.Specification[entity.InventoryEntry]{
			Model: entity.InventoryEntry{CardID: card.ID},
		})
		if err != nil {
			return err
		}
		if !held.IsZero() {
			return ungerr.ConflictError(cardCollectedMsg)
		}
		imageKey = card.ImageKey
		return s.cards.Delete(ctx, card)
	})
	if err != nil {
		return err
	}

	// After the commit, so a failed delete never leaves a Card without its
	// image. The key comes from the id, not the row, because an upload that was
	// never confirmed leaves an object under it too. A failure leaves an orphan
	// object, which the logged key lets the owner remove.
	key := cardImageKey(req.ID)
	if err := s.store.Delete(ctx, key); err != nil {
		logger.Errorf("deleting image object %q of a deleted card: %v", key, err)
	}
	if imageKey != "" && imageKey != key {
		if err := s.store.Delete(ctx, imageKey); err != nil {
			logger.Errorf("deleting source image of a deleted card: %v", err)
		}
	}
	return nil
}

var (
	jpegMagic = []byte{0xff, 0xd8, 0xff}
	pngMagic  = []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
)

// isImageSignature reports whether head starts like a JPEG, a PNG or a WebP
// (a RIFF container whose form type is WEBP).
func isImageSignature(head []byte) bool {
	return bytes.HasPrefix(head, jpegMagic) ||
		bytes.HasPrefix(head, pngMagic) ||
		(len(head) >= signatureBytes && bytes.HasPrefix(head, []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WEBP")))
}
