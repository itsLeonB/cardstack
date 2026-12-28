package mapper

import (
	"strings"

	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/ezutil/v2"
)

func ToDeckCard(host ImageHost, card entity.Card) dto.CardSummary {
	return dto.CardSummary{ID: card.ID, Name: card.Name, LocalID: card.LocalID, Category: card.Category, Illustrator: card.Illustrator, Tags: []string(card.Tags), Rarity: ToRaritySummary(card.Rarity), ExpansionSet: ToExpansionSetSummary(host, card.ExpansionSet), ImageURL: host.URL(card.ImageKey)}
}

func ToDeckSummary(host ImageHost, deck entity.Deck, cards []entity.Card) dto.DeckSummary {
	byName := make(map[string]dto.CardSummary, len(cards))
	for _, card := range cards {
		byName[card.Name] = ToDeckCard(host, card)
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
