package service

import (
	"context"

	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
)

func recordImageTransfer(ctx context.Context, name string) {
	RecordCatalogMediaCount(ctx, entity.CatalogHostImages, "Card image transfers", entity.CatalogReportCount{Name: name, Unit: "images", Kind: "attempt-change", Value: new(int64(1))})
}

func (s *CatalogImageService) reportImages(ctx context.Context) {
	if _, ok := ctx.Value(catalogMediaReportKey{}).(*CatalogMediaReport); !ok {
		return
	}
	counts := []entity.CatalogReportCount{}
	cards, err := s.cards.FindAll(ctx, crud.Specification[entity.Card]{})
	if err != nil {
		logger.Errorf("Card image coverage report unavailable: %v", err)
	}
	var covered, uncovered *int64
	if err == nil {
		covered, uncovered = new(int64(0)), new(int64(0))
		for _, card := range cards {
			if card.ImageKey != "" && (!card.ImageUploadPending || card.ImageKey != cardImageKey(card.ID)) {
				*covered++
			} else {
				*uncovered++
			}
		}
	}
	counts = append(counts, entity.CatalogReportCount{Name: "Cards with a hosted image", Unit: "Cards", Kind: "snapshot", Value: covered}, entity.CatalogReportCount{Name: "Cards without a hosted image", Unit: "Cards", Kind: "snapshot", Value: uncovered})
	records, sourceErr := s.sources.FindAll(ctx, crud.Specification[entity.CardSourceRecord]{PreloadRelations: []string{"Card"}})
	if sourceErr != nil {
		logger.Errorf("Source image report unavailable: %v", sourceErr)
	}
	values := map[string]int64{"Valid Source images": 0, "Missing Source images": 0, "Invalid Source images": 0, "Source image availability unknown": 0, "Already hosted images": 0, "Cards using fallback": 0}
	fallback := map[string]bool{}
	for _, record := range records {
		switch record.ImageState {
		case "hosted", "validated":
			values["Valid Source images"]++
		case "missing":
			values["Missing Source images"]++
		case "invalid":
			values["Invalid Source images"]++
		default:
			values["Source image availability unknown"]++
		}
		if record.ImageState == "hosted" && record.HostedImageKey != "" && record.HostedImageVersion != "" && record.HostedImageVersion == record.ValidatedImageVersion {
			values["Already hosted images"]++
		}
		if record.Source == entity.SourceTCGCollector && record.Card != nil && (!record.Card.ImageUploadPending || record.Card.ImageKey != cardImageKey(record.Card.ID)) && record.HostedImageKey != "" && record.Card.ImageKey == record.HostedImageKey && record.Card.ImageVersion == record.HostedImageVersion {
			fallback[record.Card.ID.String()] = true
		}
	}
	values["Cards using fallback"] = int64(len(fallback))
	for _, name := range []string{"Valid Source images", "Missing Source images", "Invalid Source images", "Source image availability unknown", "Already hosted images", "Cards using fallback"} {
		var value *int64
		if sourceErr == nil {
			value = new(values[name])
		}
		if name == "Cards using fallback" && err != nil {
			value = nil
		}
		unit := "Source images"
		if name == "Cards using fallback" {
			unit = "Cards"
		}
		counts = append(counts, entity.CatalogReportCount{Name: name, Unit: unit, Kind: "snapshot", Value: value})
	}
	for _, count := range counts {
		RecordCatalogMediaCount(ctx, entity.CatalogHostImages, "Card image coverage", count)
	}
}
