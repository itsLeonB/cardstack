package mapper

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/ezutil/v2"
)

func ToEventSummary(e entity.Event) dto.EventSummary {
	rounds := ezutil.MapSlice(e.Rounds, ToRoundSummary)
	slices.SortFunc(rounds, func(a, b dto.RoundSummary) int { return cmp.Compare(a.Number, b.Number) })
	return dto.EventSummary{RoundCount: max(e.RoundCount, len(e.Rounds)), PlayedGameCount: max(e.RoundCount, len(e.Rounds)), ID: e.ID, Name: e.Name, Version: e.Version, Date: e.Date.Format(time.DateOnly), CreatedAt: e.CreatedAt.Truncate(time.Microsecond),
		Deck: dto.PlayedMatchDeck{ID: e.DeckID, NameOverride: e.DeckNameOverride, DisplayName: e.DeckDisplayName, KeyPokemon: e.DeckKeyPokemon}, Rounds: rounds}
}
func ToRoundSummary(r entity.EventRound) dto.RoundSummary {
	status := "in_progress"
	if r.Result != "" {
		status = "finished"
	}
	name := r.OpponentNameOverride
	if name == "" {
		name = strings.Join(r.OpponentKeyPokemon, " / ")
	}
	if name == "" {
		name = "Unknown"
	}
	return dto.RoundSummary{PlayedGameCount: 1, ID: r.ID, Number: r.Number, Status: status, Result: r.Result, OpponentNameOverride: r.OpponentNameOverride, OpponentKeyPokemon: r.OpponentKeyPokemon, OpponentDisplayName: name,
		Game: dto.PlayedGameSummary{ID: r.GameID, Version: r.Version, FirstPlayer: r.FirstPlayer, Notes: r.Notes, Result: r.Result}}
}
