//go:build native_gate_b && !release && darwin

package gateway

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

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"golang.org/x/sys/unix"
)

const (
	NativeM2D4SpecSchema    = "gul.native-m2-d4-telemetry-spec/v1"
	NativeM2D4EventSchema   = "gul.native-m2-d4-telemetry-event/v1"
	NativeM2D4SummarySchema = "gul.native-m2-d4-telemetry-summary/v1"
	nativeWatchCensusSchema = "gul.native-watch-census-spec/v1"
)

type NativeM2D4TelemetrySpec struct {
	Schema               string   `json:"schema"`
	ApprovalSHA256       string   `json:"approval_sha256"`
	H3SHA256             string   `json:"h3_sha256"`
	WarmupEndMonotonicNS int64    `json:"warmup_end_monotonic_ns"`
	ActiveRunIDs         []string `json:"active_run_ids"`
	ClosedSessionPrefix  string   `json:"closed_session_prefix"`
}

type NativeM2D4TelemetryEvent struct {
	Schema            string `json:"schema"`
	Kind              string `json:"kind"`
	RunID             string `json:"run_id,omitempty"`
	TurnID            string `json:"turn_id,omitempty"`
	EventID           string `json:"event_id,omitempty"`
	Cursor            string `json:"cursor,omitempty"`
	InteractionID     string `json:"interaction_id,omitempty"`
	Token             string `json:"token,omitempty"`
	PublicReceiveNS   int64  `json:"public_receive_ns"`
	GatewayCompleteNS int64  `json:"gateway_complete_ns"`
	Phase             string `json:"phase"`
}

type NativeM2D4TelemetrySummary struct {
	Schema                          string         `json:"schema"`
	ApprovalSHA256                  string         `json:"approval_sha256"`
	WarmupEndMonotonicNS            int64          `json:"warmup_end_monotonic_ns"`
	ActiveWatchStreams              int            `json:"active_watch_streams"`
	PeakWatchStreams                int            `json:"peak_watch_streams"`
	TotalWatchStreamsOpened         int            `json:"total_watch_streams_opened"`
	ActiveWatchRunIDs               []string       `json:"active_watch_run_ids,omitempty"`
	WatchOpensByRun                 map[string]int `json:"watch_opens_by_run,omitempty"`
	GetRunWarmCount                 int            `json:"get_run_warm_count"`
	GetRunWarmP95MS                 float64        `json:"get_run_warm_p95_ms"`
	GetRunWarmMaxMS                 float64        `json:"get_run_warm_max_ms"`
	GetProfileWarmCount             int            `json:"get_profile_warm_count"`
	GetProfileWarmP95MS             float64        `json:"get_profile_warm_p95_ms"`
	GetProfileWarmMaxMS             float64        `json:"get_profile_warm_max_ms"`
	GetOrchestratedSessionWarmCount int            `json:"get_orchestrated_session_warm_count"`
	GetOrchestratedSessionWarmP95MS float64        `json:"get_orchestrated_session_warm_p95_ms"`
	GetOrchestratedSessionWarmMaxMS float64        `json:"get_orchestrated_session_warm_max_ms"`
	UnleasedBackgroundAttemptCount  int            `json:"unleased_background_attempt_count"`
	UnleasedBackgroundAttemptP95MS  float64        `json:"unleased_background_attempt_p95_ms"`
	UnleasedBackgroundAttemptMaxMS  float64        `json:"unleased_background_attempt_max_ms"`
	MaxOutstandingUnleasedMS        float64        `json:"max_outstanding_unleased_ms"`
	ClosedSessionPolls              int            `json:"closed_session_polls"`
	UpdatedAtMonotonicNS            int64          `json:"updated_at_monotonic_ns"`
}

type nativeM2D4State struct {
	mu                       sync.Mutex
	home                     string
	spec                     NativeM2D4TelemetrySpec
	specLoaded               bool
	specCheckNS              int64
	activeWatchStreams       int
	peakWatchStreams         int
	totalWatchStreamsOpened  int
	leasedRuns               map[string]int
	watchOpensByRun          map[string]int
	activeRunSet             map[string]bool
	closedRunSet             map[string]bool
	lastUnleasedAnchorNS     map[string]int64
	finalResponseWatchByTok  map[string]int64
	finalResponseWatchByTurn map[string]int64
	interactionOpenedWatch   map[string]int64
	interactionOpenedTurnID  map[string]string
	seenTimelineCursors      map[string]bool
	seenInteractions         map[string]bool
	getRunWarmMS             []float64
	getProfileWarmMS         []float64
	getOrchWarmMS            []float64
	unleasedIntervalsMS      []float64
	closedSessionPolls       int
	lastSummaryFlushNS       int64
}

var (
	nativeM2D4RegistryMu sync.Mutex
	nativeM2D4States     = map[string]*nativeM2D4State{}
	m2TokenPattern       = regexp.MustCompile(`(?:M2_FINAL\s+|m2-once-)([0-9a-f]{16})`)
)

// NativeM2D4NowNS returns the Darwin kernel CLOCK_UPTIME_RAW timestamp in nanoseconds,
// matching Python 3's time.monotonic_ns() on macOS.
func NativeM2D4NowNS() int64 {
	var ts unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_UPTIME_RAW, &ts); err == nil {
		return ts.Nano()
	}
	return 0 // An unavailable monotonic clock cannot supply timing evidence.
}

func (g *Gateway) nativeM2D4NowNS() int64 {
	return NativeM2D4NowNS()
}

func getNativeM2D4State(home string) *nativeM2D4State {
	nativeM2D4RegistryMu.Lock()
	defer nativeM2D4RegistryMu.Unlock()
	st := nativeM2D4States[home]
	if st == nil {
		st = &nativeM2D4State{
			home:                     home,
			leasedRuns:               map[string]int{},
			watchOpensByRun:          map[string]int{},
			activeRunSet:             map[string]bool{},
			closedRunSet:             map[string]bool{},
			lastUnleasedAnchorNS:     map[string]int64{},
			finalResponseWatchByTok:  map[string]int64{},
			finalResponseWatchByTurn: map[string]int64{},
			interactionOpenedWatch:   map[string]int64{},
			interactionOpenedTurnID:  map[string]string{},
			seenTimelineCursors:      map[string]bool{},
			seenInteractions:         map[string]bool{},
		}
		nativeM2D4States[home] = st
	}
	return st
}

func readNativeM2D4SpecFile(path string, out *NativeM2D4TelemetrySpec) error {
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
	if !ok || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 65536 || stat.Uid != uint32(os.Getuid()) || stat.Nlink != 1 {
		return ErrIdentity
	}
	dec := json.NewDecoder(io.LimitReader(f, 65537))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return ErrIdentity
	}
	if dec.Decode(new(any)) != io.EOF {
		return ErrIdentity
	}
	return nil
}

func (g *Gateway) armedM2D4State(nowNS int64) *nativeM2D4State {
	if nowNS <= 0 || !g.nativeWatchCensusCandidate() {
		return nil
	}
	st := getNativeM2D4State(g.config.Home)
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.specLoaded || nowNS-st.specCheckNS >= int64(250*time.Millisecond) {
		st.specCheckNS = nowNS
		specPath := filepath.Join(g.config.Home, "m2-d4-telemetry-spec.json")
		var spec NativeM2D4TelemetrySpec
		if err := readNativeM2D4SpecFile(specPath, &spec); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				st.specLoaded = false
				return nil
			}
			return nil
		}
		approvalBytes, err := hex.DecodeString(spec.ApprovalSHA256)
		schema, digest := NativeM2D4SpecSchema, FixedH3SHA256
		if g.config.DevelopmentCandidate == StartupQuiescenceCandidate {
			schema, digest = nativeWatchCensusSchema, StartupQuiescenceSHA256
		} else if g.config.DevelopmentCandidate == H3ReleaseCandidate {
			schema, digest = nativeWatchCensusSchema, H3ReleaseSHA256
		}
		if err != nil || len(approvalBytes) != sha256.Size || spec.Schema != schema || spec.H3SHA256 != digest {
			return nil
		}
		if ValidateDevelopmentCandidate(g.config.DevelopmentCandidate, g.config.Home) != nil {
			return nil
		}
		wasLoaded := st.specLoaded
		prevWarmup := st.spec.WarmupEndMonotonicNS
		st.spec = spec
		st.specLoaded = true
		if !wasLoaded || st.activeWatchStreams > st.peakWatchStreams {
			if st.activeWatchStreams > st.peakWatchStreams {
				st.peakWatchStreams = st.activeWatchStreams
			}
		}
		st.activeRunSet = make(map[string]bool, len(spec.ActiveRunIDs))
		for _, runID := range spec.ActiveRunIDs {
			if runID != "" {
				st.activeRunSet[runID] = true
				if st.leasedRuns[runID] == 0 && st.lastUnleasedAnchorNS[runID] == 0 {
					st.lastUnleasedAnchorNS[runID] = maxInt64(nowNS, spec.WarmupEndMonotonicNS)
				}
			}
		}
		if prevWarmup != spec.WarmupEndMonotonicNS && spec.WarmupEndMonotonicNS > 0 {
			for runID := range st.activeRunSet {
				if st.leasedRuns[runID] == 0 && st.lastUnleasedAnchorNS[runID] < spec.WarmupEndMonotonicNS {
					st.lastUnleasedAnchorNS[runID] = spec.WarmupEndMonotonicNS
				}
			}
			if st.activeWatchStreams > st.peakWatchStreams {
				st.peakWatchStreams = st.activeWatchStreams
			}
		}
		flushM2D4SummaryLocked(st, nowNS, true)
	}
	if !st.specLoaded {
		return nil
	}
	return st
}

func (g *Gateway) nativeWatchCensusCandidate() bool {
	return g != nil && g.config.Home != "" &&
		(g.config.DevelopmentCandidate == FixedH3Candidate || g.config.DevelopmentCandidate == StartupQuiescenceCandidate || g.config.DevelopmentCandidate == H3ReleaseCandidate)
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func phaseForTimestamp(nowNS, warmupEndNS int64) string {
	if warmupEndNS > 0 && nowNS < warmupEndNS {
		return "warmup"
	}
	return "measurement"
}

func appendM2D4EventLocked(home string, ev NativeM2D4TelemetryEvent) {
	ev.Schema = NativeM2D4EventSchema
	line, err := json.Marshal(ev)
	if err != nil || len(line) > 16384 {
		return
	}
	path := filepath.Join(home, "m2-d4-telemetry-events.jsonl")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND|syscall.O_NOFOLLOW, 0600)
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

func p95AndMax(samples []float64) (float64, float64) {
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

func flushM2D4SummaryLocked(st *nativeM2D4State, nowNS int64, force bool) {
	if !st.specLoaded {
		return
	}
	if !force && st.lastSummaryFlushNS > 0 && nowNS-st.lastSummaryFlushNS < int64(200*time.Millisecond) {
		return
	}
	st.lastSummaryFlushNS = nowNS
	getRunP95, getRunMax := p95AndMax(st.getRunWarmMS)
	getProfP95, getProfMax := p95AndMax(st.getProfileWarmMS)
	getOrchP95, getOrchMax := p95AndMax(st.getOrchWarmMS)
	unleasedP95, unleasedMax := p95AndMax(st.unleasedIntervalsMS)

	maxOutstandingMS := 0.0
	isWarm := st.spec.WarmupEndMonotonicNS == 0 || nowNS >= st.spec.WarmupEndMonotonicNS
	if isWarm {
		for runID := range st.activeRunSet {
			if st.closedRunSet[runID] || st.leasedRuns[runID] > 0 {
				continue
			}
			anchor := st.lastUnleasedAnchorNS[runID]
			if anchor == 0 {
				anchor = maxInt64(st.spec.WarmupEndMonotonicNS, st.specCheckNS)
				st.lastUnleasedAnchorNS[runID] = anchor
			}
			if anchor > 0 && nowNS >= anchor {
				ageMS := float64(nowNS-anchor) / 1e6
				if ageMS > maxOutstandingMS {
					maxOutstandingMS = ageMS
				}
			}
		}
		if maxOutstandingMS > unleasedMax {
			unleasedMax = maxOutstandingMS
		}
	}

	summary := NativeM2D4TelemetrySummary{
		Schema:                          NativeM2D4SummarySchema,
		ApprovalSHA256:                  st.spec.ApprovalSHA256,
		WarmupEndMonotonicNS:            st.spec.WarmupEndMonotonicNS,
		ActiveWatchStreams:              st.activeWatchStreams,
		PeakWatchStreams:                st.peakWatchStreams,
		TotalWatchStreamsOpened:         st.totalWatchStreamsOpened,
		GetRunWarmCount:                 len(st.getRunWarmMS),
		GetRunWarmP95MS:                 getRunP95,
		GetRunWarmMaxMS:                 getRunMax,
		GetProfileWarmCount:             len(st.getProfileWarmMS),
		GetProfileWarmP95MS:             getProfP95,
		GetProfileWarmMaxMS:             getProfMax,
		GetOrchestratedSessionWarmCount: len(st.getOrchWarmMS),
		GetOrchestratedSessionWarmP95MS: getOrchP95,
		GetOrchestratedSessionWarmMaxMS: getOrchMax,
		UnleasedBackgroundAttemptCount:  len(st.unleasedIntervalsMS),
		UnleasedBackgroundAttemptP95MS:  unleasedP95,
		UnleasedBackgroundAttemptMaxMS:  unleasedMax,
		MaxOutstandingUnleasedMS:        maxOutstandingMS,
		ClosedSessionPolls:              st.closedSessionPolls,
		UpdatedAtMonotonicNS:            nowNS,
	}
	if st.spec.Schema == nativeWatchCensusSchema {
		summary.WatchOpensByRun = st.watchOpensByRun
		for id, count := range st.leasedRuns {
			for i := 0; i < count; i++ {
				summary.ActiveWatchRunIDs = append(summary.ActiveWatchRunIDs, id)
			}
		}
		sort.Strings(summary.ActiveWatchRunIDs)
	}
	body, err := json.Marshal(summary)
	if err != nil {
		return
	}
	tmpPath := filepath.Join(st.home, "m2-d4-telemetry-summary.json.tmp")
	finalPath := filepath.Join(st.home, "m2-d4-telemetry-summary.json")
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

func (g *Gateway) nativeM2D4StreamOpened(runID string) {
	nowNS := NativeM2D4NowNS()
	if nowNS <= 0 || !g.nativeWatchCensusCandidate() {
		return
	}
	_ = g.armedM2D4State(nowNS)
	st := getNativeM2D4State(g.config.Home)
	st.mu.Lock()
	defer st.mu.Unlock()
	st.activeWatchStreams++
	st.totalWatchStreamsOpened++
	if st.activeWatchStreams > st.peakWatchStreams {
		st.peakWatchStreams = st.activeWatchStreams
	}
	if runID != "" {
		st.leasedRuns[runID]++
		if st.spec.Schema == nativeWatchCensusSchema {
			st.watchOpensByRun[runID]++
		}
		delete(st.lastUnleasedAnchorNS, runID)
	}
	flushM2D4SummaryLocked(st, nowNS, true)
}

func (g *Gateway) nativeM2D4StreamClosed(runID string) {
	nowNS := NativeM2D4NowNS()
	if nowNS <= 0 || !g.nativeWatchCensusCandidate() {
		return
	}
	_ = g.armedM2D4State(nowNS)
	st := getNativeM2D4State(g.config.Home)
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.activeWatchStreams > 0 {
		st.activeWatchStreams--
	}
	if runID != "" {
		if st.leasedRuns[runID] > 0 {
			st.leasedRuns[runID]--
		}
		if st.leasedRuns[runID] == 0 && !st.closedRunSet[runID] {
			st.lastUnleasedAnchorNS[runID] = maxInt64(nowNS, st.spec.WarmupEndMonotonicNS)
		}
	}
	flushM2D4SummaryLocked(st, nowNS, true)
}

func (g *Gateway) nativeM2D4StreamEvent(runID string, envelope *pb.RunEventEnvelope) {
	nowNS := NativeM2D4NowNS()
	st := g.armedM2D4State(nowNS)
	if st == nil || envelope == nil {
		return
	}
	ev := envelope.GetDurableEvent()
	if ev == nil {
		return
	}
	if runID == "" {
		runID = ev.GetRunId()
	}
	turnID := ev.GetTurnId()
	var interID string
	var token string

	st.mu.Lock()
	defer st.mu.Unlock()
	switch payload := ev.Event.(type) {
	case *pb.DurableRunEvent_FinalResponseAvailable:
		if payload.FinalResponseAvailable != nil {
			text := payload.FinalResponseAvailable.GetResponse().GetInlineUtf8()
			token = extractM2Token(text)
			if token != "" {
				keyTok := runID + "|" + token
				if _, exists := st.finalResponseWatchByTok[keyTok]; !exists {
					st.finalResponseWatchByTok[keyTok] = nowNS
				}
			}
			if turnID != "" {
				keyTurn := runID + "|" + turnID
				if _, exists := st.finalResponseWatchByTurn[keyTurn]; !exists {
					st.finalResponseWatchByTurn[keyTurn] = nowNS
				}
			}
		}
	case *pb.DurableRunEvent_InteractionOpened:
		if payload.InteractionOpened != nil {
			interID = payload.InteractionOpened.GetInteractionId()
			if interID != "" {
				keyInter := runID + "|" + interID
				if _, exists := st.interactionOpenedWatch[keyInter]; !exists {
					st.interactionOpenedWatch[keyInter] = nowNS
				}
				if turnID != "" {
					st.interactionOpenedTurnID[keyInter] = turnID
				}
			}
		}
	}

	appendM2D4EventLocked(st.home, NativeM2D4TelemetryEvent{
		Kind:              "watch_event_received",
		RunID:             runID,
		TurnID:            turnID,
		EventID:           ev.GetEventId(),
		Cursor:            ev.GetCursor(),
		InteractionID:     interID,
		Token:             token,
		PublicReceiveNS:   nowNS,
		GatewayCompleteNS: nowNS,
		Phase:             phaseForTimestamp(nowNS, st.spec.WarmupEndMonotonicNS),
	})
}

func (g *Gateway) nativeM2D4ObserveUnary(method, runID string, startNS, endNS int64, callErr error) {
	st := g.armedM2D4State(endNS)
	if st == nil || callErr != nil || endNS < startNS {
		return
	}
	durMS := float64(endNS-startNS) / 1e6
	st.mu.Lock()
	defer st.mu.Unlock()
	isWarm := st.spec.WarmupEndMonotonicNS == 0 || startNS >= st.spec.WarmupEndMonotonicNS
	switch method {
	case "RuntimeService.GetProfile":
		if isWarm {
			st.getProfileWarmMS = append(st.getProfileWarmMS, durMS)
		}
		flushM2D4SummaryLocked(st, endNS, true)
	case "OrchestrationService.GetOrchestratedSession":
		if isWarm {
			st.getOrchWarmMS = append(st.getOrchWarmMS, durMS)
		}
		flushM2D4SummaryLocked(st, endNS, false)
	case "RunService.CloseRun":
		if runID != "" {
			st.closedRunSet[runID] = true
			delete(st.lastUnleasedAnchorNS, runID)
		}
		flushM2D4SummaryLocked(st, endNS, true)
	}
}

func (g *Gateway) nativeM2D4ObserveGetRun(request *pb.GetRunRequest, response *pb.GetRunResponse, startNS, endNS int64, callErr error) {
	st := g.armedM2D4State(endNS)
	if st == nil || request == nil {
		return
	}
	runID := request.GetRun().GetRunId()
	st.mu.Lock()
	defer st.mu.Unlock()

	prefix := st.spec.ClosedSessionPrefix
	if prefix == "" {
		prefix = "m2-synthetic-closed-"
	}
	if strings.HasPrefix(runID, prefix) {
		st.closedSessionPolls++
		flushM2D4SummaryLocked(st, endNS, true)
		return
	}
	if callErr != nil || endNS < startNS {
		return
	}
	if response != nil && response.GetRun().GetLifecycle() == pb.RunLifecycle_RUN_LIFECYCLE_CLOSED {
		st.closedRunSet[runID] = true
		delete(st.lastUnleasedAnchorNS, runID)
	}
	durMS := float64(endNS-startNS) / 1e6
	isWarm := st.spec.WarmupEndMonotonicNS == 0 || startNS >= st.spec.WarmupEndMonotonicNS
	if isWarm {
		st.getRunWarmMS = append(st.getRunWarmMS, durMS)
	}
	inPool := len(st.activeRunSet) == 0 || st.activeRunSet[runID]
	if inPool && !st.closedRunSet[runID] && st.leasedRuns[runID] == 0 {
		anchor := st.lastUnleasedAnchorNS[runID]
		if anchor == 0 {
			st.lastUnleasedAnchorNS[runID] = maxInt64(endNS, st.spec.WarmupEndMonotonicNS)
		} else if isWarm && endNS >= anchor {
			intervalMS := float64(endNS-anchor) / 1e6
			st.unleasedIntervalsMS = append(st.unleasedIntervalsMS, intervalMS)
			st.lastUnleasedAnchorNS[runID] = endNS
		} else {
			st.lastUnleasedAnchorNS[runID] = maxInt64(endNS, st.spec.WarmupEndMonotonicNS)
		}
	}
	flushM2D4SummaryLocked(st, endNS, false)
}

func extractM2Token(text string) string {
	m := m2TokenPattern.FindStringSubmatch(text)
	if len(m) == 2 {
		return m[1]
	}
	return ""
}

func (g *Gateway) nativeM2D4ObserveTimeline(request *pb.ListRunTimelineItemsRequest, response *pb.ListRunTimelineItemsResponse, startNS, endNS int64, callErr error) {
	st := g.armedM2D4State(endNS)
	if st == nil || callErr != nil || request == nil || response == nil {
		return
	}
	runID := request.GetRun().GetRunId()
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, item := range response.GetItems() {
		cursor := item.GetCursor()
		dedupKey := runID + "|" + cursor
		if cursor != "" && st.seenTimelineCursors[dedupKey] {
			continue
		}
		if cursor != "" {
			st.seenTimelineCursors[dedupKey] = true
		}
		turnID := item.GetTurnId()
		text := item.GetInlineText()
		token := extractM2Token(text)
		if token == "" && text == "" {
			continue
		}
		pubRecvNS := startNS
		if token != "" {
			if watchNS, ok := st.finalResponseWatchByTok[runID+"|"+token]; ok && watchNS > 0 && watchNS <= endNS {
				pubRecvNS = watchNS
			}
		} else if turnID != "" {
			if watchNS, ok := st.finalResponseWatchByTurn[runID+"|"+turnID]; ok && watchNS > 0 && watchNS <= endNS {
				pubRecvNS = watchNS
			}
		}
		appendM2D4EventLocked(st.home, NativeM2D4TelemetryEvent{
			Kind:              "timeline_item_observed",
			RunID:             runID,
			TurnID:            turnID,
			Cursor:            cursor,
			Token:             token,
			PublicReceiveNS:   pubRecvNS,
			GatewayCompleteNS: endNS,
			Phase:             phaseForTimestamp(endNS, st.spec.WarmupEndMonotonicNS),
		})
	}
}

func (g *Gateway) nativeM2D4ObservePendingInteractions(request *pb.ListPendingInteractionsRequest, response *pb.ListPendingInteractionsResponse, startNS, endNS int64, callErr error) {
	st := g.armedM2D4State(endNS)
	if st == nil || callErr != nil || request == nil || response == nil {
		return
	}
	runID := request.GetRun().GetRunId()
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, item := range response.GetItems() {
		interID := item.GetInteractionId()
		dedupKey := runID + "|" + interID
		if interID != "" && st.seenInteractions[dedupKey] {
			continue
		}
		if interID != "" {
			st.seenInteractions[dedupKey] = true
		}
		pubRecvNS := startNS
		if interID != "" {
			if watchNS, ok := st.interactionOpenedWatch[dedupKey]; ok && watchNS > 0 && watchNS <= endNS {
				pubRecvNS = watchNS
			}
		}
		turnID := st.interactionOpenedTurnID[dedupKey]
		appendM2D4EventLocked(st.home, NativeM2D4TelemetryEvent{
			Kind:              "pending_interaction_observed",
			RunID:             runID,
			TurnID:            turnID,
			InteractionID:     interID,
			PublicReceiveNS:   pubRecvNS,
			GatewayCompleteNS: endNS,
			Phase:             phaseForTimestamp(endNS, st.spec.WarmupEndMonotonicNS),
		})
	}
}
