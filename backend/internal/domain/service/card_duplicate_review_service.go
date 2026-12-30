package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"math"
	"net/url"

	"github.com/google/uuid"

	"github.com/itsLeonB/cardstack/backend/internal/core/embedding"
	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/core/objectstore"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
)

const localEvidenceModel = "rgb-12x18-v1"

func (s *cardIngestionService) checkDuplicates(ctx context.Context, req dto.CardDuplicateCheck) (entity.CardSourceRecord, string, error) {
	record := req.Record
	var comparisons []entity.Card
	for _, card := range req.Cards {
		// Distinct numbers from the same source already have separate upstream identities.
		if card.CreatedBy != record.Source || equivalentSourceNumber(card.LocalID, record.Number) {
			comparisons = append(comparisons, card)
		}
	}
	if len(comparisons) == 0 {
		return record, "", nil
	}
	records, err := s.sources.ListForComparison(ctx, record.ExpansionSetID)
	if err != nil {
		return record, "", err
	}
	byCard := map[uuid.UUID]entity.CardSourceRecord{}
	for _, source := range records {
		if source.CardID == nil || source.ExpansionSetID != record.ExpansionSetID || source.HoldReason() != "" {
			continue
		}
		previous, found := byCard[*source.CardID]
		selected := source.Card != nil && source.HostedImageVersion != "" && source.HostedImageVersion == source.Card.ImageVersion
		validated := source.ValidatedImageVersion != "" && (source.ImageState == "validated" || source.ImageState == "hosted")
		if !found || selected || (validated && previous.ValidatedImageVersion == "") {
			byCard[*source.CardID] = source
		}
	}
	comparable := false
	for _, card := range comparisons {
		if _, found := byCard[card.ID]; found {
			comparable = true
			break
		}
	}
	if !comparable {
		return record, "comparison-image-unavailable", nil
	}
	failed := false
	evidence := func(current entity.CardSourceRecord, card entity.Card) (entity.CardSourceRecord, bool) {
		if (current.ImageState == "validated" || current.ImageState == "hosted") && current.ValidatedImageVersion != "" && current.LocalImageVersion == localEvidenceModel+":"+current.ValidatedImageVersion && validLocalEvidence(current.LocalImageEvidence) {
			return current, true
		}
		// Build legacy evidence from our hosted version, never another upstream freshness request.
		if current.ImageState == "hosted" && current.HostedImageVersion == current.ValidatedImageVersion && current.ValidatedImageVersion != "" {
			if s.store == nil || current.HostedImageKey == "" {
				return current, false
			}
			body, err := s.store.Get(ctx, current.HostedImageKey)
			if err != nil {
				failed = true
				logger.Error(err)
				return current, false
			}
			if fmt.Sprintf("%x", sha256.Sum256(body)) != current.ValidatedImageVersion {
				failed = true
				logger.Error(ungerr.ValidationError("Hosted comparison image does not match its validated version"))
				return current, false
			}
			local, err := localImageEvidence(body)
			if err != nil {
				failed = true
				logger.Error(err)
				return current, false
			}
			current.LocalImageVersion, current.LocalImageEvidence = localEvidenceModel+":"+current.ValidatedImageVersion, local
			return current, true
		}
		if current.ImageURL == "" {
			current.ImageState = "missing"
			return current, false
		}
		imageURL := current.ImageURL
		if req.ImageSource == entity.SourcePokemonAsia {
			parsed, err := url.Parse(imageURL)
			if err != nil {
				return current, false
			}
			imageURL = (&url.URL{Scheme: "https", Host: "asia.pokemon-card.com"}).ResolveReference(parsed).String()
		}
		if req.ImageSource != "" && (current.Source != req.ImageSource || mapper.CardSourceURL(imageURL, req.ImageSource, true) == "") {
			return current, false
		}
		card.SourceImageURL = current.ImageURL
		image, fetchErr := s.reader.FetchCardImage(ctx, card)
		if fetchErr != nil {
			current.ImageState = "fetch-failed"
			var imageErr *objectstore.ImageError
			if errors.As(fetchErr, &imageErr) && imageErr.State != "" {
				current.ImageState = imageErr.State
			}
			if current.ImageState == "fetch-failed" {
				failed = true
				logger.Error(fetchErr)
			}
			return current, false
		}
		if image.Source != current.Source {
			current.ImageState = "invalid"
			return current, false
		}
		local, decodeErr := localImageEvidence(image.Body)
		if decodeErr != nil {
			current.ImageState = "invalid"
			logger.Error(decodeErr)
			return current, false
		}
		current.ImageState, current.ValidatedImageVersion = "validated", image.Version
		current.LocalImageVersion, current.LocalImageEvidence = localEvidenceModel+":"+image.Version, local
		return current, true
	}
	ready := record.ValidatedImageVersion != "" && (record.ImageState == "validated" || record.ImageState == "hosted")
	if !ready {
		record, ready = evidence(record, req.Card)
	}
	if !ready {
		if record.ImageState == "fetch-failed" {
			return record, "comparison-image-failed", nil
		}
		return record, "comparison-image-unavailable", nil
	}
	unavailable := false
	vectorsByVersion := make(map[string][]entity.CardEmbedding)
	for _, card := range comparisons {
		existing, found := byCard[card.ID]
		if !found {
			unavailable = true
			continue
		}
		if existing.Name == "" {
			existing.Name = card.Name
		}
		candidate := entity.CardDuplicateCandidate{CardID: &card.ID, SourceRecordID: &existing.ID, Source: existing.Source, UpstreamID: existing.UpstreamID, Number: existing.Number, Name: existing.Name, ImageURL: existing.ImageURL, ReferenceURL: existing.ReferenceURL, ImageVersion: record.ValidatedImageVersion, ComparedImageVersion: existing.ValidatedImageVersion}
		// Local evidence can change the incoming version during this loop.
		vectors, loaded := vectorsByVersion[record.ValidatedImageVersion]
		if !loaded {
			vectors, err = s.embeddings.FindAll(ctx, crud.Specification[entity.CardEmbedding]{Model: entity.CardEmbedding{ImageVersion: record.ValidatedImageVersion, Source: "catalog"}})
			if err != nil {
				return record, "", err
			}
			vectorsByVersion[record.ValidatedImageVersion] = vectors
		}
		otherVectors := []entity.CardEmbedding(nil)
		if len(vectors) > 0 && existing.ValidatedImageVersion != "" && (existing.ImageState == "validated" || existing.ImageState == "hosted") {
			otherVectors, err = s.embeddings.FindAll(ctx, crud.Specification[entity.CardEmbedding]{Model: entity.CardEmbedding{ImageVersion: existing.ValidatedImageVersion, Source: "catalog"}})
			if err != nil {
				return record, "", err
			}
		}
		similarity, method := savedImageSimilarity(vectors, otherVectors), "saved-embedding"
		if similarity == nil {
			var incomingOK bool
			record, incomingOK = evidence(record, req.Card)
			if !incomingOK {
				unavailable = true
				continue
			}
			var ok bool
			before, beforeState, beforeVersion := existing.LocalImageVersion, existing.ImageState, existing.ValidatedImageVersion
			existing, ok = evidence(existing, card)
			if before != existing.LocalImageVersion || beforeState != existing.ImageState || beforeVersion != existing.ValidatedImageVersion {
				current, err := s.sources.FindFirst(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{BaseEntity: crud.BaseEntity{ID: existing.ID}}, ForUpdate: true})
				if err != nil {
					return record, "", err
				}
				if current.IsZero() || !current.UpdatedAt.Equal(existing.UpdatedAt) || current.ImageURL != existing.ImageURL {
					unavailable = true
					continue
				}
				current.LocalImageVersion, current.LocalImageEvidence = existing.LocalImageVersion, existing.LocalImageEvidence
				current.ImageState, current.ValidatedImageVersion = existing.ImageState, existing.ValidatedImageVersion
				if _, err := s.sources.Update(ctx, current); err != nil {
					return record, "", err
				}
			}
			if !ok {
				unavailable = true
				continue
			}
			score := localImageSimilarity(record.LocalImageEvidence, existing.LocalImageEvidence)
			similarity, method = &score, localEvidenceModel
		}
		// A reused number stays a candidate even when its designs differ.
		numbered := false
		for i := range record.Candidates {
			if record.Candidates[i].CardID != nil && *record.Candidates[i].CardID == card.ID {
				candidate.Reason = record.Candidates[i].Reason
				candidate.Similarity, candidate.Method = similarity, method
				candidate.ComparedImageVersion = existing.ValidatedImageVersion
				record.Candidates[i] = candidate
				numbered = true
				break
			}
		}
		// Candidate generation is not identity approval, including exact image matches.
		if !numbered && *similarity >= 0.92 {
			candidate.Similarity, candidate.Method, candidate.Reason = similarity, method, "similar-image"
			candidate.ComparedImageVersion = existing.ValidatedImageVersion
			record.Candidates = append(record.Candidates, candidate)
		}
	}
	if failed {
		return record, "comparison-image-failed", nil
	}
	if len(record.Candidates) > 0 {
		return record, "likely-duplicate", nil
	}
	if unavailable {
		return record, "comparison-image-unavailable", nil
	}
	return record, "", nil
}

func localImageEvidence(body []byte) ([]float32, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width > 25000000/config.Height {
		return nil, ungerr.ValidationError("Comparison image exceeds the pixel limit or cannot be decoded")
	}
	decoded, _, err := image.Decode(bytes.NewReader(body))
	if err != nil {
		return nil, ungerr.Wrap(err, "decoding comparison image")
	}
	const width, height = 12, 18
	out := make([]float32, width*height*3)
	bounds := decoded.Bounds()
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			x0, x1 := x*bounds.Dx()/width, (x+1)*bounds.Dx()/width
			y0, y1 := y*bounds.Dy()/height, (y+1)*bounds.Dy()/height
			if x1 <= x0 {
				x1 = x0 + 1
			}
			if y1 <= y0 {
				y1 = y0 + 1
			}
			var red, green, blue float64
			for py := y0; py < y1; py++ {
				for px := x0; px < x1; px++ {
					r, g, b, _ := decoded.At(bounds.Min.X+px, bounds.Min.Y+py).RGBA()
					red += float64(r)
					green += float64(g)
					blue += float64(b)
				}
			}
			divisor := float64((x1-x0)*(y1-y0)) * 65535
			i := (y*width + x) * 3
			out[i], out[i+1], out[i+2] = float32(red/divisor), float32(green/divisor), float32(blue/divisor)
		}
	}
	return out, nil
}

func validLocalEvidence(values []float32) bool {
	if len(values) != 12*18*3 {
		return false
	}
	for _, value := range values {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) || value < 0 || value > 1 {
			return false
		}
	}
	return true
}

func localImageSimilarity(a, b []float32) float64 {
	var distance float64
	for i := range a {
		distance += math.Abs(float64(a[i] - b[i]))
	}
	return 1 - distance/float64(len(a))
}

func savedImageSimilarity(a, b []entity.CardEmbedding) *float64 {
	for _, first := range a {
		for _, second := range b {
			if first.Model == "" || first.Model != second.Model || first.Source != "catalog" || second.Source != "catalog" || first.ImageVersion == "" || second.ImageVersion == "" {
				continue
			}
			x, y := first.Embedding.Slice(), second.Embedding.Slice()
			if len(x) != embedding.Dimensions || len(y) != embedding.Dimensions {
				continue
			}
			var dot, xx, yy float64
			for i := range x {
				dot += float64(x[i]) * float64(y[i])
				xx += float64(x[i]) * float64(x[i])
				yy += float64(y[i]) * float64(y[i])
			}
			similarity := dot / math.Sqrt(xx*yy)
			if math.IsNaN(similarity) || math.IsInf(similarity, 0) {
				continue
			}
			return &similarity
		}
	}
	return nil
}
