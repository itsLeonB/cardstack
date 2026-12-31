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
	gameCount := 0
	for _, round := range rounds {
		gameCount += round.PlayedGameCount
	}
	return dto.EventSummary{RoundCount: max(e.RoundCount, len(e.Rounds)), PlayedGameCount: max(e.PlayedGameCount, gameCount), ID: e.ID, Name: e.Name, Version: e.Version, Date: e.Date.Format(time.DateOnly), CreatedAt: e.CreatedAt.Truncate(time.Microsecond),
		Deck: dto.PlayedMatchDeck{ID: e.DeckID, NameOverride: e.DeckNameOverride, DisplayName: e.DeckDisplayName, KeyPokemon: e.DeckKeyPokemon}, Rounds: rounds}
}
func ToRoundSummary(r entity.EventRound) dto.RoundSummary {
	status := "in_progress"
	if r.RoundResult != "" {
		status = "finished"
	}
	name := r.OpponentNameOverride
	if name == "" {
		name = strings.Join(r.OpponentKeyPokemon, " / ")
	}
	if name == "" {
		name = "Unknown"
	}
	games := ezutil.MapSlice(append([]entity.PlayedGame{r.PlayedGame}, r.ExtraGames...), func(game entity.PlayedGame) dto.PlayedGameSummary {
		return dto.PlayedGameSummary{ID: game.GameID, Version: r.Version, FirstPlayer: game.FirstPlayer, Notes: game.Notes, Result: game.Result}
	})
	for i := range games {
		games[i].Number = i + 1
	}
	return dto.RoundSummary{PlayedGameCount: len(games), ID: r.ID, Number: r.Number, Status: status, Result: r.RoundResult, OpponentNameOverride: r.OpponentNameOverride, OpponentKeyPokemon: r.OpponentKeyPokemon, OpponentDisplayName: name,
		Game: games[0], Games: games}
}
