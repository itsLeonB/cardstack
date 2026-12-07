package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/catalogidentity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/ezutil/v2"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
)

type CardMergeService interface {
	Preview(context.Context, dto.CardMergeRequest) (dto.CardMergePreview, error)
	Confirm(context.Context, dto.CardMergeConfirmation) (dto.CardMergeResult, error)
}

type cardMergeService struct {
	transactor crud.Transactor
	repairs    repository.CardMergeRepository
	images     mapper.ImageHost
}

func NewCardMergeService(transactor crud.Transactor, repairs repository.CardMergeRepository, images mapper.ImageHost) CardMergeService {
	return &cardMergeService{transactor: transactor, repairs: repairs, images: images}
}

func (s *cardMergeService) Preview(ctx context.Context, req dto.CardMergeRequest) (dto.CardMergePreview, error) {
	out := dto.CardMergePreview{}
	if req.CardAID == uuid.Nil || req.CardBID == uuid.Nil || req.CardAID == req.CardBID {
		return out, ungerr.UnprocessableEntityError("choose two different Cards")
	}
	err := s.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.repairs.Lock(ctx); err != nil {
			return err
		}
		state, err := s.repairs.Load(ctx, []uuid.UUID{req.CardAID, req.CardBID})
		if err != nil {
			return err
		}
		survivor, _, reasons := mergePlan(state, req)
		before, err := json.Marshal(state)
		if err != nil {
			return ungerr.Wrap(err, "encoding merge evidence")
		}
		fingerprint := fmt.Sprintf("%x", sha256.Sum256(before))
		repair, err := s.repairs.Insert(ctx, entity.CardMergeRepair{CardAID: req.CardAID, CardBID: req.CardBID, RequestedSurvivorID: req.SurvivorID, SurvivorID: survivorID(survivor), Fingerprint: fingerprint, Before: before})
		if err != nil {
			return err
		}
		out = dto.CardMergePreview{PreviewToken: repair.ID, SurvivorID: repair.SurvivorID, BlockedReasons: reasons, ReferenceCounts: state.References, Cards: ezutil.MapSlice(state.Cards, func(card entity.Card) dto.CardMergeCard {
			return mapper.ToCardMergeCard(s.images, card, mergeSet(state, card))
		}), Sources: ezutil.MapSlice(state.Sources, mapper.ToCardSourceRecord)}
		if survivor.ID != uuid.Nil {
			card := mapper.ToCardMergeCard(s.images, survivor, mergeSet(state, survivor))
			out.ProposedOutcome = &card
		}
		return nil
	})
	return out, err
}

func (s *cardMergeService) Confirm(ctx context.Context, req dto.CardMergeConfirmation) (dto.CardMergeResult, error) {
	out := dto.CardMergeResult{}
	if !req.SamePrintConfirmed {
		return out, ungerr.UnprocessableEntityError("explicit same-print confirmation is required")
	}
	if req.PreviewToken == uuid.Nil {
		return out, ungerr.ConflictError("preview this pair before confirming")
	}
	err := s.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.repairs.Lock(ctx); err != nil {
			return err
		}
		repair, err := s.repairs.FindFirst(ctx, crud.Specification[entity.CardMergeRepair]{Model: entity.CardMergeRepair{BaseEntity: crud.BaseEntity{ID: req.PreviewToken}}, ForUpdate: true})
		if err != nil {
			return err
		}
		if repair.IsZero() || repair.CardAID != req.CardAID || repair.CardBID != req.CardBID || !sameMergeChoice(repair.RequestedSurvivorID, req.SurvivorID) {
			return ungerr.ConflictError("merge request does not match its preview")
		}
		if repair.CompletedAt != nil {
			out = dto.CardMergeResult{SurvivorID: *repair.SurvivorID, RetiredID: *repair.RetiredID, RepairID: repair.ID}
			return nil
		}
		state, err := s.repairs.Load(ctx, []uuid.UUID{req.CardAID, req.CardBID})
		if err != nil {
			if app, ok := errors.AsType[ungerr.AppError](err); ok && app.HttpStatus() == http.StatusNotFound {
				return ungerr.ConflictError("merge preview is stale; preview again")
			}
			return err
		}
		before, err := json.Marshal(state)
		if err != nil {
			return ungerr.Wrap(err, "encoding current merge evidence")
		}
		if fmt.Sprintf("%x", sha256.Sum256(before)) != repair.Fingerprint {
			return ungerr.ConflictError("merge preview is stale; preview again")
		}
		survivor, retired, reasons := mergePlan(state, dto.CardMergeRequest{CardAID: req.CardAID, CardBID: req.CardBID, SurvivorID: req.SurvivorID})
		if len(reasons) > 0 {
			return ungerr.ConflictError("merge is blocked; preview the blocked reasons")
		}
		after, err := s.repairs.Apply(ctx, survivor, retired, state.Sources)
		if err != nil {
			return err
		}
		evidence, err := json.Marshal(after)
		if err != nil {
			return ungerr.Wrap(err, "encoding completed merge evidence")
		}
		now := time.Now().UTC()
		repair.After, repair.CompletedAt, repair.RetiredID = evidence, &now, &retired.ID
		if _, err := s.repairs.Update(ctx, repair); err != nil {
			return err
		}
		out = dto.CardMergeResult{SurvivorID: survivor.ID, RetiredID: retired.ID, RepairID: repair.ID}
		return nil
	})
	return out, err
}

func sameMergeChoice(a, b *uuid.UUID) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func survivorID(card entity.Card) *uuid.UUID {
	if card.ID == uuid.Nil {
		return nil
	}
	return &card.ID
}

func mergeSet(state repository.CardMergeState, card entity.Card) entity.ExpansionSet {
	for _, set := range state.Sets {
		if set.ID == card.ExpansionSetID {
			return set
		}
	}
	return entity.ExpansionSet{}
}

func mergePlan(state repository.CardMergeState, req dto.CardMergeRequest) (entity.Card, entity.Card, []string) {
	reasons := []string{}
	a, b := state.Cards[0], state.Cards[1]
	sa, sb := mergeSet(state, a), mergeSet(state, b)
	if sa.GameID != sb.GameID {
		reasons = append(reasons, "Cards belong to different Games")
	}
	if sa.LocaleID != sb.LocaleID {
		reasons = append(reasons, "Cards belong to different print editions")
	}
	if a.ExpansionSetID != b.ExpansionSetID {
		reasons = append(reasons, "Cards belong to different Expansion Sets")
	}
	for _, card := range state.Cards {
		if card.ImageUploadPending || card.PendingImageVersion != "" {
			reasons = append(reasons, "Card image work is unfinished")
		}
	}
	keys := make([]string, 0, len(state.References))
	for key := range state.References {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		if key == "unfinished_embedding_batches" {
			if state.References[key] > 0 {
				reasons = append(reasons, "Paid embedding work is unfinished or unresolved")
			}
			continue
		}
		if state.References[key] > 0 && key != "inventory_entries" && key != "binder_slots" && key != "wishlist_items" && key != "trade_items" && key != "scan_feedback" && key != "card_embeddings" && key != "embedding_batches" && key != "embedding_batch_cards" {
			reasons = append(reasons, "Unsupported references: "+key)
		}
	}
	type tradeOfferKey struct {
		tradeID, collectionID uuid.UUID
		side                  int
	}
	quantities := make(map[tradeOfferKey]int64)
	for _, item := range state.TradeItems {
		if item.SourceCollectionID == nil {
			continue
		}
		key := tradeOfferKey{item.TradeID, *item.SourceCollectionID, item.Side}
		quantities[key] += int64(item.Quantity)
		if quantities[key] > 2147483647 {
			reasons = append(reasons, "Trade quantities exceed the supported range")
			break
		}
	}
	for _, source := range state.Sources {
		if source.CardID == nil {
			continue
		}
		if *source.CardID != a.ID && *source.CardID != b.ID {
			continue
		}
		if source.AcceptedExpansionSetID == nil || *source.AcceptedExpansionSetID != a.ExpansionSetID || source.ExpansionSetID != a.ExpansionSetID || source.AcceptedNumber == "" || catalogidentity.CardNumberKey(source.Number) != catalogidentity.CardNumberKey(source.AcceptedNumber) {
			reasons = append(reasons, "Linked source identity needs review")
		}
	}
	survivor, retired := entity.Card{}, entity.Card{}
	if (a.CreatedBy == entity.SourcePokemonAsia) != (b.CreatedBy == entity.SourcePokemonAsia) {
		survivor, retired = a, b
		if b.CreatedBy == entity.SourcePokemonAsia {
			survivor, retired = b, a
		}
		if req.SurvivorID != nil && *req.SurvivorID != survivor.ID {
			reasons = append(reasons, "The unique Asia-created Card must survive")
		}
	} else if req.SurvivorID == nil {
		reasons = append(reasons, "Choose the survivor explicitly")
	} else if *req.SurvivorID == a.ID {
		survivor, retired = a, b
	} else if *req.SurvivorID == b.ID {
		survivor, retired = b, a
	} else {
		reasons = append(reasons, "The survivor must belong to this pair")
	}
	if survivor.ID == uuid.Nil {
		return survivor, retired, reasons
	}
	metadata := survivor
	if retired.UpdatedBy == entity.SourceAdmin && survivor.UpdatedBy != entity.SourceAdmin {
		metadata = retired
	} else if survivor.UpdatedBy != entity.SourceAdmin && survivor.UpdatedBy != entity.SourcePokemonAsia && retired.UpdatedBy == entity.SourcePokemonAsia {
		metadata = retired
	}
	survivor.LocalID, survivor.Name, survivor.Category, survivor.Illustrator = metadata.LocalID, metadata.Name, metadata.Category, metadata.Illustrator
	survivor.Tags, survivor.RarityID, survivor.Attributes, survivor.Raw, survivor.UpdatedBy = metadata.Tags, metadata.RarityID, metadata.Attributes, metadata.Raw, metadata.UpdatedBy
	// Keep the Admin's image independently of source priority, and never replace a working image with an empty one.
	image := a
	if a.ID != survivor.ID {
		image = b
	}
	if mergeImageRank(retired, state.Sources) > mergeImageRank(image, state.Sources) {
		image = retired
	}
	survivor.ImageKey, survivor.ImageVersion = image.ImageKey, image.ImageVersion
	survivor.SourceImageURL, survivor.UpstreamImageVersion, survivor.UpstreamImageURL = image.SourceImageURL, image.UpstreamImageVersion, image.UpstreamImageURL
	survivor.ImageEditRevision = max(a.ImageEditRevision, b.ImageEditRevision) + 1
	survivor.ImageUploadPending, survivor.ImageUploadExpiresAt, survivor.PendingImageVersion = false, nil, ""
	return survivor, retired, reasons
}

func mergeImageRank(card entity.Card, sources []entity.CardSourceRecord) int {
	if card.ImageKey == "" {
		return -1
	}
	if card.UpdatedBy == entity.SourceAdmin {
		return 3
	}
	for _, source := range sources {
		if source.CardID != nil && *source.CardID == card.ID && source.ImageState == "hosted" && source.ValidatedImageVersion != "" && source.ValidatedImageVersion == source.HostedImageVersion && source.HostedImageKey == card.ImageKey && source.HostedImageVersion == card.ImageVersion {
			if source.Source == entity.SourcePokemonAsia {
				return 2
			}
			return 1
		}
	}
	return 0
}
