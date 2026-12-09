package mapper

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/ungerr"
)

func BinderPageConfirmationRequestHash(req dto.BinderPageReplace) (string, error) {
	data, err := json.Marshal(struct {
		Slots           []dto.BinderSlotState
		ExpectedVersion string
	}{req.Slots, req.ExpectedVersion})
	if err != nil {
		return "", ungerr.Wrap(err, "encode Page confirmation request")
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func ToBinderPageConfirmation(req dto.BinderPageReplace, hash string, result dto.BinderPageReplaceResult) (entity.BinderPageConfirmation, error) {
	data, err := json.Marshal(result)
	if err != nil {
		return entity.BinderPageConfirmation{}, ungerr.Wrap(err, "encode Page confirmation result")
	}
	return entity.BinderPageConfirmation{CollectionID: req.CollectionID, OperationID: *req.OperationID, Page: req.Page, Saved: true, RequestHash: hash, Result: data}, nil
}

func ToBinderPageConfirmationResult(receipt entity.BinderPageConfirmation) (dto.BinderPageConfirmationResult, error) {
	if !receipt.Saved {
		return dto.BinderPageConfirmationResult{Outcome: "not-saved"}, nil
	}
	var result dto.BinderPageReplaceResult
	if err := json.Unmarshal(receipt.Result, &result); err != nil {
		return dto.BinderPageConfirmationResult{}, ungerr.Wrap(err, "decode Page confirmation result")
	}
	return dto.BinderPageConfirmationResult{Outcome: "saved", Result: &result}, nil
}
