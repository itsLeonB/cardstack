package mapper

import (
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
)

func ToCardSourceRecord(record entity.CardSourceRecord) dto.CardSourceRecord {
	selected := record.Card != nil && record.HostedImageKey != "" && record.Card.ImageKey == record.HostedImageKey && record.Card.ImageVersion == record.HostedImageVersion
	final := record.RoutineWork() == "final"
	return dto.CardSourceRecord{ImageURL: record.ImageURL, ImageState: record.ImageState, ValidatedImageVersion: record.ValidatedImageVersion, HostedImageVersion: record.HostedImageVersion, HostedImageKey: record.HostedImageKey, Selected: selected, Final: final, Work: record.RoutineWork(), ID: record.ID, Source: record.Source, UpstreamID: record.UpstreamID, ExpansionSetID: record.ExpansionSetID, Number: record.Number, ReferenceURL: record.ReferenceURL, CardID: record.CardID, AcceptedNumber: record.AcceptedNumber, AcceptedExpansionSetID: record.AcceptedExpansionSetID, Reason: record.HoldReason()}
}
