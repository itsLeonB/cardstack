package dto

import "github.com/google/uuid"

type SeriesImageRequest struct {
	Code     string
	Content  []byte
	ImageKey string
}

type SetCoverRequest struct {
	ID       uuid.UUID
	ImageKey string
	CoverKey string
}
