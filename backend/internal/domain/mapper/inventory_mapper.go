package mapper

import (
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
)

func ToInventoryEntry(e entity.InventoryEntry) dto.InventoryEntry {
	return dto.InventoryEntry{CardID: e.CardID, Quantity: e.Quantity}
}

func ToInventoryItem(host ImageHost, r repository.CardResult, includeViewerQuantity bool) dto.InventoryItem {
	item := dto.InventoryItem{Card: ToCardSummary(host, r), Quantity: r.Quantity}
	if includeViewerQuantity {
		item.ViewerNeededQuantity = &r.ViewerNeededQuantity
	}
	return item
}

func ToCardHolding(h repository.CardHolding) dto.CardHolding {
	return dto.CardHolding{Collection: dto.HoldingCollection{ID: h.CollectionID, Name: h.CollectionTitle}, Quantity: h.Quantity}
}
