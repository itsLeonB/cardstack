package mapper

import (
	"strings"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
)

func ToPlayedMatchSummary(m entity.PlayedMatch) dto.PlayedMatchSummary {
	status := "in_progress"
	if m.Result != "" {
		status = "finished"
	}
	opponent := m.OpponentNameOverride
	if opponent == "" {
		opponent = strings.Join(m.OpponentKeyPokemon, " / ")
	}
	return dto.PlayedMatchSummary{
		Version: m.Version, ID: m.ID, PlayedDate: m.PlayedDate.Format(time.DateOnly), EventName: m.EventName,
		FirstPlayer: m.FirstPlayer, Notes: m.Notes, Status: status, Result: m.Result,
		Deck:                 dto.PlayedMatchDeck{ID: m.DeckID, NameOverride: m.DeckNameOverride, DisplayName: m.DeckDisplayName, KeyPokemon: m.DeckKeyPokemon},
		OpponentNameOverride: m.OpponentNameOverride, OpponentKeyPokemon: m.OpponentKeyPokemon, OpponentDisplayName: opponent,
	}
}
