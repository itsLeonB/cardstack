package mapper

import (
	"strings"

	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/ezutil/v2"
)

func ToDeckSummary(host ImageHost, deck entity.Deck, cards []entity.Card) dto.DeckSummary {
	byName := make(map[string]dto.CardSummary, len(cards))
	for _, card := range cards {
		byName[card.Name] = ToEntityCardSummary(host, card)
	}
	keys := ezutil.MapSlice([]string(deck.KeyPokemonNames), func(name string) dto.DeckKeyPokemon {
		key := dto.DeckKeyPokemon{Name: name}
		if card, ok := byName[name]; ok {
			key.Card = &card
		}
		return key
	})
	display := deck.NameOverride
	if display == "" {
		display = strings.Join(deck.KeyPokemonNames, " / ")
	}
	return dto.DeckSummary{ID: deck.ID, NameOverride: deck.NameOverride, DisplayName: display, KeyPokemon: keys}
}
