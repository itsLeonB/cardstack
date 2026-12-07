package mapper

import (
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
)

func ToCardMergeCard(images ImageHost, card entity.Card, set entity.ExpansionSet) dto.CardMergeCard {
	return dto.CardMergeCard{ID: card.ID, ExpansionSetID: card.ExpansionSetID, GameID: set.GameID, LocaleID: set.LocaleID, LocalID: card.LocalID, Name: card.Name, Category: card.Category, Illustrator: card.Illustrator, Tags: append([]string{}, card.Tags...), RarityID: card.RarityID, Attributes: card.Attributes, CreatedBy: card.CreatedBy, UpdatedBy: card.UpdatedBy, ImageURL: images.URL(card.ImageKey), ImageVersion: card.ImageVersion}
}
