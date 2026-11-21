package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"time"

	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/host"
)

const previousGulCommit = "c1cd750f368ee04ffc0c55593fe3eae6543e0094"

func functionalImageNames(selected, source string, images map[string]image) ([]string, error) {
	names := []string{"gul", "h3", "codex", "companion", "driver"}
	if selected == "gul-build-replacement" {
		if source != previousGulCommit {
			return nil, errors.New("fixed historical Gul source required")
		}
		names = append(names, "previous_gul")
		if images["gul"].Path == images["previous_gul"].Path || images["gul"].SHA256 == images["previous_gul"].SHA256 {
			return nil, errors.New("different Gul images required")
		}
	} else if source != "" {
		return nil, errors.New("historical Gul fields are case-only")
	}
	if len(images) != len(names) {
		return nil, errors.New("exact functional image inventory required")
	}
	for _, name := range names {
		v, ok := images[name]
		if !ok || v.Path == "" || len(v.SHA256) != 64 {
			return nil, errors.New("closed functional image required")
		}
	}
	return names, nil
}

type replacementState struct {
	Schema                                      int `json:"schema"`
	Subject, Run, Controller, ProviderSession   string
	CreationAttempt, CreationState, CreationKey string
	Draft                                       string
	DraftRevision                               uint64
}

func readReplacementState(ctx context.Context, path, session, client string) (replacementState, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}).String())
	if err != nil {
		return replacementState{}, err
	}
	defer db.Close()
	var state replacementState
	if err = db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&state.Schema); err != nil {
		return state, err
	}
	var check string
	if err = db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&check); err != nil || check != "ok" {
		return state, errors.New("replacement database integrity unavailable")
	}
	var count int
	if err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM primary_session_bindings WHERE session_id=?", session).Scan(&count); err != nil || count != 1 {
		return state, errors.New("replacement binding identity ambiguous")
	}
	if err = db.QueryRowContext(ctx, "SELECT subject_id,run_id,controller_binding_id,provider_session_id FROM primary_session_bindings WHERE session_id=?", session).Scan(&state.Subject, &state.Run, &state.Controller, &state.ProviderSession); err != nil {
		return state, err
	}
	if err = db.QueryRowContext(ctx, "SELECT attempt_id,state FROM creation_attempts WHERE subject_id=? AND client_attempt_id=?", state.Subject, client).Scan(&state.CreationAttempt, &state.CreationState); err != nil {
		return state, err
	}
	if err = db.QueryRowContext(ctx, "SELECT idempotency_key FROM creation_attempt_details WHERE subject_id=? AND client_attempt_id=?", state.Subject, client).Scan(&state.CreationKey); err != nil {
		return state, err
	}
	if err = db.QueryRowContext(ctx, "SELECT d.content,r.current_revision FROM drafts d JOIN draft_revisions r USING(subject_id,session_id) WHERE d.subject_id=? AND d.session_id=?", state.Subject, session).Scan(&state.Draft, &state.DraftRevision); err != nil {
		return state, err
	}
	return state, nil
}

func sameReplacementState(a, b replacementState) bool { a.Schema = b.Schema; return a == b }

func (m *m2Runner) runFunctionalBuildReplacement() {
	r := m.runner
	current := r.input.Images["gul"]
	previous := r.input.Images["previous_gul"]
	r.input.Images["gul"] = previous
	defer func() { r.input.Images["gul"] = current }()
	must(r.startWithAttachment(func(ctx context.Context, root string) (host.Attachment, error) {
		return attachHistoricalGul(ctx, root, r.command.Process.Pid)
	}))
	first := r.create(r.historicalWorkspace(), "build-replacement", "GUL_GATE_B_WRITE first")
	id := first.Session.SessionId
	r.final(id)
	r.observeNativeHome()
	originalTurn := r.lastTurn[id]
	if originalTurn == "" {
		panic("historical completed Turn identity missing")
	}
	draft := r.save(id, "build replacement retained draft")
	must(r.stop())
	path := filepath.Join(r.input.Data, "gul.sqlite")
	before, err := readReplacementState(context.Background(), path, id, "native-create-build-replacement")
	must(err)
	if before.Schema != 17 || before.Run == "" || before.Controller == "" || before.CreationAttempt != first.Creation.AttemptId ||
		before.CreationState != "accepted" || before.Draft != draft.Content || before.DraftRevision != draft.Revision {
		panic("historical replacement checkpoint inconsistent")
	}
	oldBackups, err := filepath.Glob(filepath.Join(r.input.Data, ".gul-migration-v17-*.sqlite"))
	must(err)
	known := map[string]bool{}
	for _, p := range oldBackups {
		known[p] = true
	}
	r.input.Images["gul"] = current
	must(r.start())
	after, err := readReplacementState(context.Background(), path, id, "native-create-build-replacement")
	must(err)
	if after.Schema != currentGulSchema || !sameReplacementState(before, after) {
		panic("replacement changed original identity or draft")
	}
	backups, err := filepath.Glob(filepath.Join(r.input.Data, ".gul-migration-v17-*.sqlite"))
	must(err)
	var backup string
	for _, p := range backups {
		if !known[p] {
			if backup != "" {
				panic("ambiguous new schema17 backup")
			}
			backup = p
		}
	}
	if backup == "" {
		panic("new schema17 backup missing")
	}
	saved, err := readReplacementState(context.Background(), backup, id, "native-create-build-replacement")
	must(err)
	if saved.Schema != 17 || !sameReplacementState(before, saved) {
		panic("schema17 backup lost original identity or draft")
	}
	creation, err := r.mutationSessionClient().RecoverCreation(context.Background(), auth(r, &v2.RecoverCreationRequest{ClientAttemptId: "native-create-build-replacement", Action: v2.CreationRecoveryAction_CREATION_RECOVERY_ACTION_CHECK_STATUS}, true))
	must(err)
	if creation.Msg.Creation == nil || creation.Msg.Creation.AttemptId != first.Creation.AttemptId || creation.Msg.Creation.Status != v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED || creation.Msg.Session == nil || creation.Msg.Session.SessionId != id {
		panic("replacement changed accepted creation")
	}
	retained, err := r.sessionClient().GetDraft(context.Background(), auth(r, &v2.GetDraftRequest{SessionId: id}, false))
	must(err)
	if retained.Msg.Content != draft.Content || retained.Msg.Revision != draft.Revision {
		panic("replacement lost retained draft")
	}
	page, err := gulv2connect.NewConversationServiceClient(r.http, r.origin).ListConversation(context.Background(), auth(r, &v2.ListConversationRequest{SessionId: id, Limit: 100}, false))
	must(err)
	found := false
	for _, item := range page.Msg.Items {
		if item.TurnId == originalTurn && item.Kind == v2.ConversationKind_CONVERSATION_KIND_ASSISTANT {
			found = true
		}
	}
	if !found {
		panic("replacement lost completed history")
	}
	r.record("replacement-retained-history", page.Msg)
	next := r.send(id, "GUL_GATE_B_NEXT explicit follow-up", "build-replacement-next")
	if next.AcceptedTurnId == "" || next.AcceptedTurnId == originalTurn {
		panic("replacement did not accept a new Turn")
	}
	r.final(id)
	r.observeNativeHome()
	writes, err := filepath.Glob(filepath.Join(r.input.Workspace, "gate-b-once-*"))
	must(err)
	if len(writes) != 1 {
		panic("replacement duplicated first WRITE")
	}
	body, err := os.ReadFile(writes[0])
	must(err)
	if string(body) != "write-once" {
		panic("replacement first WRITE was not exactly once")
	}
	must(r.close(id, "build-replacement-close"))
	receipt := map[string]any{"schema": "gul.native-build-replacement/v1", "previous_source_commit": previousGulCommit,
		"previous_image": previous, "current_image": current, "session_id": id, "before": before, "after": after,
		"backup": filepath.Base(backup), "backup_sha256": digestFile(backup), "backup_state": saved,
		"original_turn_id": originalTurn, "next_turn_id": next.AcceptedTurnId, "retained_history": true,
		"retained_public_draft_revision": retained.Msg.Revision, "first_write_exactly_once": true, "public_close_observed": true,
		"same_provider_only": true, "different_provider_build_pass": false, "full_task_pass": false}
	out, err := os.OpenFile(filepath.Join(r.input.Home, "gul-build-replacement.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	must(err)
	must(json.NewEncoder(out).Encode(receipt))
	must(out.Close())
	must(json.NewEncoder(r.evidence).Encode(map[string]any{"kind": "gul-build-replacement", "session_id": id, "original_turn_id": originalTurn, "next_turn_id": next.AcceptedTurnId, "same_provider_only": true}))
}
