//go:build native_gate_b && !release && darwin

package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/rootkernel/gul/internal/engine"
	"golang.org/x/sys/unix"
)

const (
	NativeM2D4StorageSpecSchema   = "gul.native-m2-d4-storage-spec/v1"
	NativeM2D4StorageCommitSchema = "gul.native-m2-d4-storage-commit/v1"
	NativeM2D4LiveActorGetsSchema = "gul.native-m2-d4-live-actor-gets/v1"
)

type NativeM2D4StorageSpec struct {
	Schema               string `json:"schema"`
	ApprovalSHA256       string `json:"approval_sha256"`
	WarmupEndMonotonicNS int64  `json:"warmup_end_monotonic_ns"`
	ClosedSessionPrefix  string `json:"closed_session_prefix"`
}

type NativeM2D4StorageCommitRecord struct {
	Schema                string            `json:"schema"`
	SessionID             string            `json:"session_id"`
	HistoryOnly           bool              `json:"history_only"`
	Revision              uint64            `json:"revision"`
	PendingApprovals      uint32            `json:"pending_approvals"`
	EventCursor           string            `json:"event_cursor"`
	TimelineCursor        string            `json:"timeline_cursor"`
	InteractionIDs        []string          `json:"interaction_ids,omitempty"`
	InteractionReferences map[string]string `json:"interaction_references,omitempty"`
	TurnIDs               []string          `json:"turn_ids,omitempty"`
	Tokens                []string          `json:"tokens,omitempty"`
	GulCommitNS           int64             `json:"gul_commit_ns"`
}

type NativeM2D4LiveActorGetsSummary struct {
	Schema                string  `json:"schema"`
	ApprovalSHA256        string  `json:"approval_sha256"`
	LiveGetCalls          int     `json:"live_get_calls"`
	LiveGetWarmCalls      int     `json:"live_get_warm_calls"`
	LiveGetErrors         int     `json:"live_get_errors"`
	ClosedSessionGetCalls int     `json:"closed_session_get_calls"`
	WarmP95DurationMS     float64 `json:"warm_p95_duration_ms"`
	WarmMaxDurationMS     float64 `json:"warm_max_duration_ms"`
	UpdatedAtMonotonicNS  int64   `json:"updated_at_monotonic_ns"`
}

type nativeM2D4StorageState struct {
	mu                    sync.Mutex
	dataDir               string
	spec                  NativeM2D4StorageSpec
	specLoaded            bool
	specCheckNS           int64
	liveGetCalls          int
	liveGetErrors         int
	closedSessionGetCalls int
	warmDurationsMS       []float64
	lastSummaryFlushNS    int64
}

var (
	nativeM2D4StorageMu     sync.Mutex
	nativeM2D4StorageStates = map[string]*nativeM2D4StorageState{}
	storageTokenPattern     = regexp.MustCompile(`(?:M2_FINAL\s+|m2-once-)([0-9a-f]{16})`)
)

func NativeM2D4StorageNowNS() int64 {
	var ts unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_UPTIME_RAW, &ts); err == nil {
		return ts.Nano()
	}
	return 0 // An unavailable monotonic clock cannot supply timing evidence.
}

func (s *Store) nativeM2D4NowNS() int64 {
	return NativeM2D4StorageNowNS()
}

func getNativeM2D4StorageState(dataDir string) *nativeM2D4StorageState {
	nativeM2D4StorageMu.Lock()
	defer nativeM2D4StorageMu.Unlock()
	st := nativeM2D4StorageStates[dataDir]
	if st == nil {
		st = &nativeM2D4StorageState{dataDir: dataDir}
		nativeM2D4StorageStates[dataDir] = st
	}
	return st
}

func readNativeM2D4StorageSpec(path string, out *NativeM2D4StorageSpec) error {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 16384 || stat.Uid != uint32(os.Getuid()) || stat.Nlink != 1 {
		return errors.New("invalid storage spec file")
	}
	dec := json.NewDecoder(io.LimitReader(f, 16385))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return errors.New("trailing data in storage spec file")
	}
	return nil
}

func (s *Store) armedM2D4StorageState(nowNS int64) *nativeM2D4StorageState {
	if nowNS <= 0 || s == nil || s.path == "" {
		return nil
	}
	dataDir := filepath.Dir(s.path)
	st := getNativeM2D4StorageState(dataDir)
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.specLoaded || nowNS-st.specCheckNS >= int64(250*time.Millisecond) {
		st.specCheckNS = nowNS
		specPath := filepath.Join(dataDir, "m2-d4-storage-meter-spec.json")
		var spec NativeM2D4StorageSpec
		if err := readNativeM2D4StorageSpec(specPath, &spec); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				st.specLoaded = false
			}
			return nil
		}
		approvalBytes, err := hex.DecodeString(spec.ApprovalSHA256)
		if err != nil || len(approvalBytes) != sha256.Size || spec.Schema != NativeM2D4StorageSpecSchema {
			return nil
		}
		st.spec = spec
		st.specLoaded = true
	}
	if !st.specLoaded {
		return nil
	}
	return st
}

func (s *Store) nativeM2D4ObserveCommit(subjectID, sessionID string, b engine.Batch) {
	nowNS := NativeM2D4StorageNowNS()
	st := s.armedM2D4StorageState(nowNS)
	if st == nil {
		return
	}
	var interactionIDs []string
	interactionReferences := map[string]string{}
	seenInter := map[string]bool{}
	for _, card := range b.Snapshot.Cards {
		if card.ID != "" && !seenInter[card.ID] {
			seenInter[card.ID] = true
			interactionIDs = append(interactionIDs, card.ID)
			interactionReferences[engine.OperatorReference(subjectID, sessionID, "interaction", card.ID)] = card.ID
		}
	}
	var tokens []string
	seenTok := map[string]bool{}
	var turnIDs []string
	seenTurn := map[string]bool{}
	if b.Snapshot.TurnID != "" {
		seenTurn[b.Snapshot.TurnID] = true
		turnIDs = append(turnIDs, b.Snapshot.TurnID)
	}
	for _, item := range b.Items {
		if item.TurnID != "" && !seenTurn[item.TurnID] {
			seenTurn[item.TurnID] = true
			turnIDs = append(turnIDs, item.TurnID)
		}
		matches := storageTokenPattern.FindAllStringSubmatch(item.Text, -1)
		for _, m := range matches {
			if len(m) == 2 && !seenTok[m[1]] {
				seenTok[m[1]] = true
				tokens = append(tokens, m[1])
			}
		}
	}
	for _, act := range b.Activities {
		if act.TurnID != "" && !seenTurn[act.TurnID] {
			seenTurn[act.TurnID] = true
			turnIDs = append(turnIDs, act.TurnID)
		}
		fields := make([]string, 0, len(act.Command)+len(act.Paths)+1)
		fields = append(fields, act.Command...)
		fields = append(fields, act.Paths...)
		if act.Code != "" {
			fields = append(fields, act.Code)
		}
		for _, field := range fields {
			matches := storageTokenPattern.FindAllStringSubmatch(field, -1)
			for _, m := range matches {
				if len(m) == 2 && !seenTok[m[1]] {
					seenTok[m[1]] = true
					tokens = append(tokens, m[1])
				}
			}
		}
	}
	if len(tokens) == 0 && b.HistoryOnly {
		return
	}
	rec := NativeM2D4StorageCommitRecord{
		Schema:                NativeM2D4StorageCommitSchema,
		SessionID:             sessionID,
		HistoryOnly:           b.HistoryOnly,
		Revision:              b.Snapshot.Revision,
		PendingApprovals:      b.Snapshot.Pending,
		EventCursor:           b.EventCursor,
		TimelineCursor:        b.TimelineCursor,
		InteractionIDs:        interactionIDs,
		InteractionReferences: interactionReferences,
		TurnIDs:               turnIDs,
		Tokens:                tokens,
		GulCommitNS:           nowNS,
	}
	line, err := json.Marshal(rec)
	if err != nil || len(line) > 16384 {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	commitLog := filepath.Join(st.dataDir, "m2-d4-storage-commits.jsonl")
	f, err := os.OpenFile(commitLog, os.O_WRONLY|os.O_CREATE|os.O_APPEND|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > (32<<20) {
		return
	}
	_, _ = f.Write(append(line, '\n'))
}

func storageP95AndMax(samples []float64) (float64, float64) {
	if len(samples) == 0 {
		return 0, 0
	}
	sorted := append([]float64(nil), samples...)
	sort.Float64s(sorted)
	idx := int(math.Ceil(0.95*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx], sorted[len(sorted)-1]
}

func (s *Store) nativeM2D4ObserveActorGet(subjectID, sessionID string, startNS, endNS int64, callErr error) {
	st := s.armedM2D4StorageState(endNS)
	if st == nil || endNS < startNS {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.liveGetCalls++
	if callErr != nil {
		st.liveGetErrors++
	}
	prefix := st.spec.ClosedSessionPrefix
	if prefix == "" {
		prefix = "m2-synthetic-closed-"
	}
	if strings.HasPrefix(sessionID, prefix) {
		st.closedSessionGetCalls++
	}
	isWarm := st.spec.WarmupEndMonotonicNS == 0 || startNS >= st.spec.WarmupEndMonotonicNS
	if isWarm && callErr == nil {
		st.warmDurationsMS = append(st.warmDurationsMS, float64(endNS-startNS)/1e6)
	}
	if st.liveGetCalls > 32 && st.lastSummaryFlushNS > 0 && endNS-st.lastSummaryFlushNS < int64(200*time.Millisecond) {
		return
	}
	st.lastSummaryFlushNS = endNS
	p95MS, maxMS := storageP95AndMax(st.warmDurationsMS)
	summary := NativeM2D4LiveActorGetsSummary{
		Schema:                NativeM2D4LiveActorGetsSchema,
		ApprovalSHA256:        st.spec.ApprovalSHA256,
		LiveGetCalls:          st.liveGetCalls,
		LiveGetWarmCalls:      len(st.warmDurationsMS),
		LiveGetErrors:         st.liveGetErrors,
		ClosedSessionGetCalls: st.closedSessionGetCalls,
		WarmP95DurationMS:     p95MS,
		WarmMaxDurationMS:     maxMS,
		UpdatedAtMonotonicNS:  endNS,
	}
	body, err := json.Marshal(summary)
	if err != nil {
		return
	}
	tmpPath := filepath.Join(st.dataDir, "m2-d4-live-actor-gets.json.tmp")
	finalPath := filepath.Join(st.dataDir, "m2-d4-live-actor-gets.json")
	_ = os.Remove(tmpPath)
	f, err := os.OpenFile(tmpPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return
	}
	_, writeErr := f.Write(append(body, '\n'))
	syncErr := f.Sync()
	closeErr := f.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		return
	}
	_ = os.Rename(tmpPath, finalPath)
}
