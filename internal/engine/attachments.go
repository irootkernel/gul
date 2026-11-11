package engine

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"

	"github.com/google/uuid"
)

// Attachment mutations change the current draft, never an accepted attempt.
type attachmentRepository interface {
	StageDraftAttachment(context.Context, string, string, uint64, Attachment) (Draft, []string, error)
	DiscardDraftAttachment(context.Context, string, string, uint64, string) (Draft, []string, error)
}

func (e *Engine) StageAttachment(ctx context.Context, subject, id string, expected uint64, data []byte, detail string) (Draft, error) {
	if subject == "" || id == "" || len(id) > 256 || len(data) == 0 || len(data) > 4194304 ||
		(detail != "" && detail != "auto" && detail != "low" && detail != "high") {
		return Draft{}, ErrInvalid
	}
	// Browser file/paste/capture input shares the JPEG resize pipeline. Decode
	// both configuration and pixels so a truncated header is not accepted.
	config, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 2048 || config.Height > 2048 {
		return Draft{}, ErrInvalid
	}
	if _, err := jpeg.Decode(bytes.NewReader(data)); err != nil {
		return Draft{}, ErrInvalid
	}
	if _, err := e.Repo.Get(ctx, subject, id); err != nil {
		return Draft{}, ErrNotFound
	}
	repo, ok := e.Repo.(attachmentRepository)
	e.portsMu.RLock()
	store := e.V2Store
	e.portsMu.RUnlock()
	if !ok || store.Root == "" {
		return Draft{}, errNotReady
	}
	a := Attachment{ID: uuid.NewString(), MediaType: "image/jpeg", ByteLength: uint64(len(data)), Detail: detail}
	a.RelativeName = a.ID + ".jpg"
	a.SHA256, err = store.WriteAttachment(a.RelativeName, data)
	if err != nil {
		return Draft{}, err
	}
	draft, tombstones, err := repo.StageDraftAttachment(ctx, subject, id, expected, a)
	// An unclassified database/commit error may have committed. Preserve the
	// file until authoritative reconciliation/startup orphan recovery.
	if draft.Conflict || errors.Is(err, ErrInvalid) || errors.Is(err, ErrNotFound) {
		store.RemoveAttachments([]string{a.RelativeName})
	}
	if err == nil {
		store.RemoveAttachments(tombstones)
	}
	return draft, err
}

func (e *Engine) DiscardAttachment(ctx context.Context, subject, id string, expected uint64, attachmentID string) (Draft, error) {
	if subject == "" || id == "" || len(id) > 256 {
		return Draft{}, ErrInvalid
	}
	repo, ok := e.Repo.(attachmentRepository)
	if !ok {
		return Draft{}, errNotReady
	}
	draft, tombstones, err := repo.DiscardDraftAttachment(ctx, subject, id, expected, attachmentID)
	if err == nil {
		e.portsMu.RLock()
		store := e.V2Store
		e.portsMu.RUnlock()
		store.RemoveAttachments(tombstones)
	}
	return draft, err
}
