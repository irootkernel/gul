package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
)

const releaseHistoryCase = "release-history"
const observationCase = "watch-handoff"
const historyFaultCase = "history-read-fault"
const historyBaseline = "GUL_E16_HISTORY_BASELINE"
const backgroundPrompt = "GUL_E16_WATCH_BACKGROUND"

func checkObservationImage(path string) error {
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return err
	}
	for _, setting := range info.Settings {
		if setting.Key != "-tags" {
			continue
		}
		tags := strings.FieldsFunc(setting.Value, func(r rune) bool { return r == ',' || r == ' ' })
		if slices.Contains(tags, "native_gate_b") && !slices.Contains(tags, "release") {
			return nil
		}
	}
	return errors.New("history fault and Watch census require the native_gate_b test build")
}

func (m *m2Runner) focusSessions(stream string, ids []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	events := gulv2connect.NewEventsServiceClient(m.http, m.origin)
	_, err := events.Focus(ctx, auth(m.runner, &v2.FocusRequest{StreamId: stream, SessionIds: ids, Visible: len(ids) != 0}, false))
	must(err)
}

func (m *m2Runner) historyPage(id, before, after string, limit uint32) *v2.ListConversationResponse {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conversations := gulv2connect.NewConversationServiceClient(m.http, m.origin)
	got, err := conversations.ListConversation(ctx, auth(m.runner, &v2.ListConversationRequest{
		SessionId: id, Before: before, After: after, Limit: limit,
	}, false))
	if err != nil {
		panic(fmt.Errorf("ListConversation: %w", err))
	}
	return got.Msg
}

func (m *m2Runner) runReleaseHistory(workspace string) {
	const turns, pageSize = 250, 50
	marker := func(turn int) string { return fmt.Sprintf("GUL_E16_HISTORY_TURN_%03d", turn) }
	id := m.createMode(workspace, releaseHistoryCase, marker(1), v2.SessionMode_SESSION_MODE_READ_ONLY).GetSession().GetSessionId()
	turnIDs := make([]string, turns)
	deadline := time.Now().Add(25 * time.Minute)
	for turn := 1; turn <= turns; turn++ {
		if time.Now().After(deadline) {
			panic("release history exceeded its operation deadline")
		}
		m.focusSessions("native-release-history", []string{id})
		if turn > 1 {
			m.send(id, marker(turn), fmt.Sprintf("native-release-history-%03d", turn))
		}
		if turn == 1 {
			m.waitOversizedFinal(id)
		} else {
			m.final(id)
		}
		turnIDs[turn-1] = m.lastTurn[id]
	}
	m.focusSessions("native-release-history", nil)

	var items []*v2.ConversationItem
	before := ""
	for pageNumber := 0; pageNumber < 2*turns/pageSize; pageNumber++ {
		page := m.historyPage(id, before, "", pageSize)
		if len(page.Items) != pageSize || page.After != page.Items[0].GetCursor() {
			panic("invalid latest or older conversation page")
		}
		items = append(items, page.Items...)
		before = page.Before
		if pageNumber+1 < 2*turns/pageSize && before != page.Items[pageSize-1].GetCursor() {
			panic("older conversation cursor differs from the last item")
		}
	}
	if before != "" {
		panic("oldest conversation page still advertises older items")
	}
	var prior uint64
	for index, item := range items {
		cursor, err := strconv.ParseUint(item.Cursor, 10, 64)
		must(err)
		turn := turns - index/2
		kind, expected := v2.ConversationKind_CONVERSATION_KIND_ASSISTANT, "GUL_GATE_B_FINAL "+marker(turn)
		if index%2 != 0 {
			kind, expected = v2.ConversationKind_CONVERSATION_KIND_USER, marker(turn)
		}
		contentMatches := strings.HasPrefix(item.Text, expected)
		if turn == 1 && index%2 == 0 {
			contentMatches = item.HasOriginal
		}
		if cursor == 0 || index > 0 && cursor >= prior || item.TurnId != turnIDs[turn-1] ||
			item.Kind != kind || !contentMatches {
			panic(fmt.Sprintf("conversation item %d differs from its accepted Turn or cursor", index))
		}
		prior = cursor
	}
	newer := m.historyPage(id, "", items[pageSize].Cursor, pageSize)
	if len(newer.Items) != pageSize || newer.After != items[0].Cursor || newer.Before != "" {
		panic("forward conversation window differs from the latest page")
	}
	for i, item := range newer.Items {
		if item.Cursor != items[i].Cursor || item.TurnId != items[i].TurnId {
			panic("forward conversation reordered or duplicated a Turn")
		}
	}
	if len(m.historyPage(id, "", newer.After, pageSize).Items) != 0 {
		panic("forward conversation returned a row after the newest cursor")
	}
	original := items[len(items)-2]
	want := historyOriginal(marker(1))
	digest := m.verifyHistoryOriginal(id, original, want)
	must(json.NewEncoder(m.evidence).Encode(map[string]any{
		"kind": "release-history-verified", "session_id": id, "turns": turns, "items": len(items),
		"oldest_cursor": items[len(items)-1].Cursor, "latest_cursor": newer.After, "forward_items": len(newer.Items),
		"original_cursor": original.Cursor, "original_bytes": len(want), "original_sha256": digest,
	}))
}

func historyOriginal(marker string) []byte {
	return []byte("GUL_GATE_B_FINAL " + marker + "\n" + strings.Repeat("isolated original data\n", 12000) + "end of isolated original")
}

func (m *m2Runner) verifyHistoryOriginal(id string, item *v2.ConversationItem, want []byte) string {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	digest := fmt.Sprintf("%x", sha256.Sum256(want))
	conversations := gulv2connect.NewConversationServiceClient(m.http, m.origin)
	got, err := conversations.ReadOriginal(ctx, auth(m.runner, &v2.ReadOriginalRequest{SessionId: id, Cursor: item.Cursor}, false))
	if err != nil {
		panic(fmt.Errorf("ReadOriginal: %w", err))
	}
	if !item.HasOriginal || len(item.Text) >= len(want) || item.OriginalLength != uint64(len(want)) ||
		item.OriginalSha256 != digest || got.Msg.ByteLength != uint64(len(want)) ||
		got.Msg.Sha256 != digest || !bytes.Equal(got.Msg.Data, want) {
		panic("oversized original differs from the exact loopback output")
	}
	return digest
}

func (m *m2Runner) waitOversizedFinal(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	conversations := gulv2connect.NewConversationServiceClient(m.http, m.origin)
	turn := m.lastTurn[id]
	for {
		state, err := m.sessionClient().GetSession(ctx, auth(m.runner, &v2.GetSessionRequest{SessionId: id}, false))
		if err == nil && state.Msg.SendEligible {
			page, err := conversations.ListConversation(ctx, auth(m.runner, &v2.ListConversationRequest{SessionId: id, Limit: 10}, false))
			if err == nil {
				for _, item := range page.Msg.Items {
					if turn != "" && item.TurnId == turn && item.Kind == v2.ConversationKind_CONVERSATION_KIND_ASSISTANT && item.HasOriginal {
						return
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			panic("the first native Turn did not settle with an oversized original")
		case <-time.After(100 * time.Millisecond):
		}
	}
}

type watchCensus struct {
	Schema     string         `json:"schema"`
	Approval   string         `json:"approval_sha256"`
	Active     int            `json:"active_watch_streams"`
	Peak       int            `json:"peak_watch_streams"`
	Runs       []string       `json:"active_watch_run_ids"`
	OpensByRun map[string]int `json:"watch_opens_by_run"`
}

func (m *m2Runner) expectWatchCensus(selected []string) watchCensus {
	want := slices.Clone(selected)
	slices.Sort(want)
	deadline := time.Now().Add(30 * time.Second)
	path := filepath.Join(m.input.Home, "m2-d4-telemetry-summary.json")
	for {
		var raw json.RawMessage
		if err := readM2PrivateJSON(path, &raw); err == nil {
			var got watchCensus
			must(json.Unmarshal(raw, &got))
			if got.Schema != "gul.native-m2-d4-telemetry-summary/v1" || got.Approval != m.approval || got.Peak > 6 {
				panic("native Watch census provenance or capacity differs")
			}
			if got.Active == len(want) && slices.Equal(got.Runs, want) {
				return got
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			panic(err)
		}
		if time.Now().After(deadline) {
			panic(fmt.Sprintf("native Watch ownership did not converge to %v", want))
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (m *m2Runner) awaitWatchProjection(ids []string) {
	// The provider sends an idle heartbeat after 30 seconds on the stream.
	// Allow for stream startup while staying within the one-minute focus lease.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	for _, id := range ids {
		for {
			state, err := m.sessionClient().GetSession(ctx, auth(m.runner, &v2.GetSessionRequest{SessionId: id}, false))
			if err == nil && state.Msg.GetSession().GetFreshness() == "streaming" &&
				(state.Msg.GetActivitySource() == "operational" || state.Msg.GetActivitySource() == "minimal") {
				m.record("native-watch-projection", state.Msg)
				break
			}
			select {
			case <-ctx.Done():
				panic("foreground Watch did not produce a validated provider projection for " + id)
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
}

func (m *m2Runner) runWatchHandoff(workspace string) {
	const stream = "native-watch-handoff"
	ids, runs := make([]string, 7), make([]string, 7)
	for i := range ids {
		created := m.createMode(workspace, fmt.Sprintf("native-watch-%d", i), "", v2.SessionMode_SESSION_MODE_READ_ONLY)
		ids[i] = created.GetSession().GetSessionId()
		runs[i] = m.providerRunID(ids[i])
		if slices.Contains(runs[:i], runs[i]) {
			panic("Watch capacity fixture requires independent provider Runs")
		}
	}
	spec := filepath.Join(m.input.Home, "m2-d4-telemetry-spec.json")
	must(writeM2PrivateReceiptAtomic(spec, map[string]any{
		"schema": "gul.native-watch-census-spec/v1", "approval_sha256": m.approval,
		"h3_sha256": m.input.Images["h3"].SHA256, "active_run_ids": runs,
	}))
	m.focusSessions(stream, ids[:6])
	m.awaitWatchProjection(ids[:6])
	first := m.expectWatchCensus(runs[:6])
	if first.Peak != 6 || first.OpensByRun[runs[6]] != 0 {
		panic("the initial foreground did not own all six native Watch slots")
	}
	m.focusSessions(stream, ids[1:])
	m.awaitWatchProjection(ids[6:])
	second := m.expectWatchCensus(runs[1:])
	m.send(ids[0], backgroundPrompt, "native-watch-background")
	m.final(ids[0])
	after := m.expectWatchCensus(runs[1:])
	if after.OpensByRun[runs[0]] != second.OpensByRun[runs[0]] {
		panic("unfocused background Turn occupied a native Watch slot")
	}
	m.focusSessions(stream, nil)
	paused := m.expectWatchCensus(nil)
	must(json.NewEncoder(m.evidence).Encode(map[string]any{
		"kind": "native-watch-handoff-verified", "session_ids": ids, "provider_run_ids": runs,
		"initial_census": first, "handoff_census": second, "after_background": after,
		"background_turn": m.lastTurn[ids[0]], "after_blur": paused,
	}))
}

func (m *m2Runner) runHistoryFault(workspace string) {
	const stream = "native-history-fault"
	// Dolgorae declines interactive requests under its fixed read-only policy.
	// This caller may answer one synthetic form. The scripted model receives no
	// file operation and the Session Close settles its isolated Writer.
	created := m.create(workspace, historyFaultCase, historyBaseline)
	id := created.GetSession().GetSessionId()
	m.focusSessions(stream, []string{id})
	m.waitOversizedFinal(id)
	baselineTurn := m.lastTurn[id]
	m.runCase6PartialHistoryFault(id, m.input.Workspace, func(interactionID string) {
		m.verifyDegradedHistoryReads(id, baselineTurn, interactionID)
	})
	m.focusSessions(stream, nil)
}

func (m *m2Runner) verifyDegradedHistoryReads(id, baselineTurn, interactionID string) {
	page := m.historyPage(id, "", "", 1)
	var items []*v2.ConversationItem
	for {
		if len(page.Items) != 1 || page.After == "" || page.After != page.Items[0].Cursor {
			panic("latest or older retained page has an invalid cursor or item count")
		}
		items = append(items, page.Items[0])
		if page.Before == "" {
			break
		}
		if len(items) == 3 || page.Before != page.After {
			panic("older retained pages exceeded the two-Turn fixture or returned an invalid cursor")
		}
		page = m.historyPage(id, page.Before, "", 1)
	}
	if len(items) < 2 {
		panic("older conversation page lost the baseline Turn during history degradation")
	}
	oldest, original := items[len(items)-1], items[len(items)-2]
	if oldest.TurnId != baselineTurn || oldest.Kind != v2.ConversationKind_CONVERSATION_KIND_USER || oldest.Text != historyBaseline ||
		original.TurnId != baselineTurn || original.Kind != v2.ConversationKind_CONVERSATION_KIND_ASSISTANT {
		panic("retained baseline Turn changed while history was degraded")
	}
	forward := m.historyPage(id, "", oldest.Cursor, 3)
	if len(forward.Items) != len(items)-1 || forward.Before != "" || forward.After != items[0].Cursor {
		panic("forward retained page did not reach the latest cursor")
	}
	for i, item := range forward.Items {
		if item.Cursor != items[i].Cursor || item.TurnId != items[i].TurnId {
			panic("forward and older retained paging disagree")
		}
	}
	want := historyOriginal(historyBaseline)
	digest := m.verifyHistoryOriginal(id, original, want)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	after, err := m.sessionClient().GetSession(ctx, auth(m.runner, &v2.GetSessionRequest{SessionId: id}, false))
	must(err)
	if after.Msg.GetSession().GetHistoryStatus() != "degraded" {
		panic("history degradation did not persist through retained reads")
	}
	must(json.NewEncoder(m.evidence).Encode(map[string]any{
		"kind": "native-degraded-history-reads-verified", "session_id": id, "interaction_id": interactionID,
		"history_status": after.Msg.GetSession().GetHistoryStatus(), "latest_cursor": items[0].Cursor,
		"oldest_cursor": oldest.Cursor, "older_pages": len(items) - 1, "forward_items": len(forward.Items),
		"original_cursor": original.Cursor, "original_bytes": len(want), "original_sha256": digest,
	}))
}
