package mapper

import (
	"net/url"
	"strings"

	"github.com/itsLeonB/ezutil/v2"

	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
)

func ToCardSourceRecord(record entity.CardSourceRecord) dto.CardSourceRecord {
	selected := record.Card != nil && record.HostedImageKey != "" && record.Card.ImageKey == record.HostedImageKey && record.Card.ImageVersion == record.HostedImageVersion
	final := record.RoutineWork() == "final"
	candidateEvidence := func(candidate entity.CardDuplicateCandidate) entity.CardDuplicateCandidate {
		candidate.ImageURL = CardSourceURL(candidate.ImageURL, candidate.Source, true)
		candidate.ReferenceURL = CardSourceURL(candidate.ReferenceURL, candidate.Source, false)
		return candidate
	}
	candidates := ezutil.MapSlice(record.Candidates, candidateEvidence)
	history := ezutil.MapSlice(record.DecisionHistory, func(prior entity.CardSourceDecision) entity.CardSourceDecision {
		prior.ImageURL = CardSourceURL(prior.ImageURL, prior.Source, true)
		prior.ReferenceURL = CardSourceURL(prior.ReferenceURL, prior.Source, false)
		prior.Candidates = ezutil.MapSlice(prior.Candidates, candidateEvidence)
		return prior
	})
	return dto.CardSourceRecord{RarityID: record.ObservedCard.RarityID, DecisionHistory: history, Decision: record.Decision, DecisionCardID: record.DecisionCardID, Name: record.Name, Candidates: candidates, ImageURL: CardSourceURL(record.ImageURL, record.Source, true), ImageState: record.ImageState, ValidatedImageVersion: record.ValidatedImageVersion, HostedImageVersion: record.HostedImageVersion, HostedImageKey: record.HostedImageKey, Selected: selected, Final: final, Work: record.RoutineWork(), ID: record.ID, Source: record.Source, UpstreamID: record.UpstreamID, ExpansionSetID: record.ExpansionSetID, Number: record.Number, ReferenceURL: CardSourceURL(record.ReferenceURL, record.Source, false), CardID: record.CardID, AcceptedNumber: record.AcceptedNumber, AcceptedExpansionSetID: record.AcceptedExpansionSetID, Reason: record.HoldReason()}
}

// CardSourceURL allows only the source hosts used by ingestion, without credentials.
func CardSourceURL(raw, source string, image bool) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" {
		return ""
	}
	host := "asia.pokemon-card.com"
	if source == entity.SourceTCGCollector {
		host = "www.tcgcollector.com"
		if image {
			host = "static.tcgcollector.com"
		}
	} else if source != entity.SourcePokemonAsia {
		return ""
	}
	if !strings.EqualFold(u.Host, host) {
		return ""
	}
	return u.String()
}
