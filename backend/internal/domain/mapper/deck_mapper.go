package mapper

import (
	"cmp"
	"slices"
	"strings"

	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/ezutil/v2"
)

func ToDeckRepresentatives(host ImageHost, cards []entity.Card) map[string]dto.CardSummary {
	byName := make(map[string]dto.CardSummary, len(cards))
	for _, card := range cards {
		byName[card.Name] = ToEntityCardSummary(host, card)
	}
	return byName
}

func ToDeckSummary(deck entity.Deck, byName map[string]dto.CardSummary) dto.DeckSummary {
	slices.SortFunc(deck.KeyPokemon, func(a, b entity.DeckKeyPokemon) int { return cmp.Compare(a.Position, b.Position) })
	keys := ezutil.MapSlice(deck.KeyPokemon, func(row entity.DeckKeyPokemon) dto.DeckKeyPokemon {
		name := row.Name
		key := dto.DeckKeyPokemon{Name: name}
		if card, ok := byName[name]; ok {
			key.Card = &card
		}
		return key
	})
	display := deck.NameOverride
	if display == "" {
		display = strings.Join(ezutil.MapSlice(keys, func(key dto.DeckKeyPokemon) string { return key.Name }), " / ")
	}
	return dto.DeckSummary{Archived: deck.Archived, ID: deck.ID, NameOverride: deck.NameOverride, DisplayName: display, KeyPokemon: keys}
}
