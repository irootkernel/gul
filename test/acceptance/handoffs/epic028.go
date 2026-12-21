package handoffs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
)

const maxEPIC028ContextRefs = 16

// verbatimContextRefs returns a non-nil JSON array preserving stored refs
// verbatim per R3-09 (Gul's single publicContextRefs guard strips private handles).
func verbatimContextRefs(refs []string) []string {
	if len(refs) == 0 {
		return []string{}
	}
	return slices.Clone(refs)
}

// idempotencyHashBytes excludes context_refs from memo.add idempotency hashing
// when EPIC-028 mode is enabled (D11 replay invariance).
func (f *Fixture) idempotencyHashBytes(op string, bodyBytes []byte) []byte {
	if !f.enableEPIC028 || op != "memo.add" {
		return bodyBytes
	}
	var doc map[string]any
	if err := json.Unmarshal(bodyBytes, &doc); err != nil {
		return bodyBytes
	}
	delete(doc, "context_refs")
	canonical, err := json.Marshal(doc)
	if err != nil {
		return bodyBytes
	}
	return canonical
}

// parseEPIC028RequestContextRefs validates an explicit context_refs JSON array
// (up to 16 valid aq: tokens, <=256B each; fails closed on malformed items).
// Under R3-09 Sorage stores valid aq: refs verbatim (including private handle
// tokens if an upstream client submits them); Gul's single guard strips handles.
func parseEPIC028RequestContextRefs(doc map[string]any) ([]string, bool) {
	raw, exists := doc["context_refs"]
	if !exists || raw == nil {
		return nil, true
	}
	list, ok := raw.([]any)
	if !ok || len(list) > maxEPIC028ContextRefs {
		return nil, false
	}
	out := make([]string, 0, len(list))
	seen := make(map[string]bool, len(list))
	for _, item := range list {
		s, ok := item.(string)
		if !ok {
			return nil, false
		}
		if _, err := anchors.ParseRef(s); err != nil {
			return nil, false
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out, true
}

// handleHandoffCreateEPIC028 handles non-normative EPIC-028 handoff creation
// over JSON or multipart/form-data. Only explicit request-body context_refs
// are persisted; the Aquarium-Context header is audit-only (R1-28/SVC-009).
func (f *Fixture) handleHandoffCreateEPIC028(w http.ResponseWriter, r *http.Request, bodyBytes []byte) {
	var title, summary, senderProjectID, recipientID string
	var artifactBody []byte
	var refs []string

	ct := r.Header.Get("Content-Type")
	mediaType, params, _ := mime.ParseMediaType(ct)
	switch {
	case strings.HasPrefix(mediaType, "multipart/"):
		mr := multipart.NewReader(bytes.NewReader(bodyBytes), params["boundary"])
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
				return
			}
			val, err := io.ReadAll(part)
			_ = part.Close()
			if err != nil {
				writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
				return
			}
			switch part.FormName() {
			case "title":
				title = string(val)
			case "summary":
				summary = string(val)
			case "senderProjectId":
				senderProjectID = string(val)
			case "recipientProjectId":
				recipientID = string(val)
			case "artifact":
				artifactBody = val
			case "context_refs":
				var parsed any
				if err := json.Unmarshal(val, &parsed); err != nil {
					writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
					return
				}
				var valid bool
				refs, valid = parseEPIC028RequestContextRefs(map[string]any{"context_refs": parsed})
				if !valid {
					writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
					return
				}
			}
		}
	default:
		var doc map[string]any
		if err := json.Unmarshal(bodyBytes, &doc); err != nil {
			writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
			return
		}
		var valid bool
		refs, valid = parseEPIC028RequestContextRefs(doc)
		if !valid {
			writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
			return
		}
		title, _ = doc["title"].(string)
		summary, _ = doc["summary"].(string)
		senderProjectID, _ = doc["senderProjectId"].(string)
		recipientID, _ = doc["recipientProjectId"].(string)
		if rawBody, ok := doc["artifactBody"].(string); ok {
			artifactBody = []byte(rawBody)
		}
	}

	if strings.TrimSpace(title) == "" {
		writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
		return
	}
	if len(artifactBody) == 0 {
		artifactBody = []byte("# Handoff Artifact\n")
	}
	if recipientID == "" {
		recipientID = "22222222-2222-4222-8222-222222222222"
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now().UTC().Format(time.RFC3339)
	h := &HandoffRecord{
		ID:              fmt.Sprintf("h-%03d", len(f.handoffs)+1),
		Title:           title,
		Summary:         summary,
		State:           "pending",
		RowVersion:      1,
		Revision:        1,
		SenderProjectID: senderProjectID,
		SenderSlug:      "alpha",
		SenderPath:      CanarySenderPath,
		RecipientID:     recipientID,
		RecipientSlug:   "beta",
		CreatedAt:       now,
		UpdatedAt:       now,
		ContextRefs:     refs,
		ArtifactBody:    artifactBody,
	}
	f.handoffs = append([]*HandoffRecord{h}, f.handoffs...)
	writeSorageOK(w, f.handoffView(h))
}

// AddMemo appends a memo record to the fixture for deterministic test seeding.
func (f *Fixture) AddMemo(m MemoRecord) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := m
	f.memos = append([]*MemoRecord{&cp}, f.memos...)
}

// AddChannel appends a channel record to the fixture for deterministic target-only tests.
func (f *Fixture) AddChannel(c ChannelRecord) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := c
	f.channels = append([]*ChannelRecord{&cp}, f.channels...)
}
