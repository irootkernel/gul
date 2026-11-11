//go:build native_gate_b && !release && darwin

package gateway

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
)

func TestNativeM2D4TelemetryAndClockStages(t *testing.T) {
	root, err := os.MkdirTemp("/private/tmp", "gul-m2-d4-gw-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(home, 0700); err != nil {
		t.Fatal(err)
	}

	t1 := NativeM2D4NowNS()
	time.Sleep(2 * time.Millisecond)
	t2 := NativeM2D4NowNS()
	if t1 <= 0 || t2 <= t1 {
		t.Fatalf("expected strictly increasing CLOCK_UPTIME_RAW timestamps, got %d -> %d", t1, t2)
	}

	approval := strings.Repeat("a", 64)
	warmupEnd := t2 + int64(10*time.Millisecond)
	spec := NativeM2D4TelemetrySpec{
		Schema:               NativeM2D4SpecSchema,
		ApprovalSHA256:       approval,
		H3SHA256:             FixedH3SHA256,
		WarmupEndMonotonicNS: warmupEnd,
		ActiveRunIDs:         []string{"run-1", "run-2", "run-3", "run-4", "run-5", "run-6", "run-7"},
		ClosedSessionPrefix:  "m2-synthetic-closed-",
	}
	specBytes, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	specPath := filepath.Join(home, "m2-d4-telemetry-spec.json")
	if err := os.WriteFile(specPath, specBytes, 0600); err != nil {
		t.Fatal(err)
	}

	gw := New(Config{
		Home:                 home,
		DevelopmentCandidate: FixedH3Candidate,
	})

	// Open 6 watch streams (run-1..run-6) and verify peak_watch_streams == 6.
	for i := 1; i <= 6; i++ {
		gw.nativeM2D4StreamOpened("run-" + string(rune('0'+i)))
	}
	// Warmup unary calls before warmupEnd should not count toward warm p95 samples.
	gw.nativeM2D4ObserveGetRun(
		&pb.GetRunRequest{Run: &pb.RunRef{RunId: "run-1"}},
		&pb.GetRunResponse{Run: &pb.RunProjection{RunId: "run-1"}},
		t1,
		t1+int64(80*time.Millisecond),
		nil,
	)

	// Measurement phase calls after warmupEnd:
	mStart := warmupEnd + int64(5*time.Millisecond)
	for i := 0; i < 20; i++ {
		callStart := mStart + int64(i)*int64(100*time.Millisecond)
		gw.nativeM2D4ObserveGetRun(
			&pb.GetRunRequest{Run: &pb.RunRef{RunId: "run-1"}},
			&pb.GetRunResponse{Run: &pb.RunProjection{RunId: "run-1"}},
			callStart,
			callStart+int64(12*time.Millisecond),
			nil,
		)
		gw.nativeM2D4ObserveUnary(
			"RuntimeService.GetProfile",
			"",
			callStart,
			callStart+int64(8*time.Millisecond),
			nil,
		)
		gw.nativeM2D4ObserveUnary(
			"OrchestrationService.GetOrchestratedSession",
			"run-1",
			callStart,
			callStart+int64(25*time.Millisecond),
			nil,
		)
	}

	// Unleased active run-7 background observation attempts every ~5s:
	gw.nativeM2D4ObserveGetRun(
		&pb.GetRunRequest{Run: &pb.RunRef{RunId: "run-7"}},
		&pb.GetRunResponse{Run: &pb.RunProjection{RunId: "run-7"}},
		warmupEnd+int64(4800*time.Millisecond),
		warmupEnd+int64(4815*time.Millisecond),
		nil,
	)
	gw.nativeM2D4ObserveGetRun(
		&pb.GetRunRequest{Run: &pb.RunRef{RunId: "run-7"}},
		&pb.GetRunResponse{Run: &pb.RunProjection{RunId: "run-7"}},
		warmupEnd+int64(9700*time.Millisecond),
		warmupEnd+int64(9712*time.Millisecond),
		nil,
	)

	// Stream event followed by timeline item observation and pending interaction observation:
	token := "0123456789abcdef"
	turnID := "turn-10"
	gw.nativeM2D4StreamEvent("run-1", &pb.RunEventEnvelope{
		Item: &pb.RunEventEnvelope_DurableEvent{
			DurableEvent: &pb.DurableRunEvent{
				RunId:   "run-1",
				TurnId:  &turnID,
				EventId: "ev-10",
				Cursor:  "10",
			},
		},
	})
	obsStart := NativeM2D4NowNS()
	obsEnd := obsStart + int64(4*time.Millisecond)
	gw.nativeM2D4ObserveTimeline(
		&pb.ListRunTimelineItemsRequest{Run: &pb.RunRef{RunId: "run-1"}},
		&pb.ListRunTimelineItemsResponse{
			Items: []*pb.TimelineItem{
				{
					Cursor:  "10",
					TurnId:  "turn-10",
					Content: &pb.TimelineItem_InlineText{InlineText: "M2_FINAL " + token},
				},
			},
		},
		obsStart,
		obsEnd,
		nil,
	)
	var pendingResp pb.ListPendingInteractionsResponse
	if err := json.Unmarshal([]byte(`{"items":[{"interaction_id":"inter-10","run_id":"run-1"}]}`), &pendingResp); err != nil {
		t.Fatal(err)
	}
	gw.nativeM2D4ObservePendingInteractions(
		&pb.ListPendingInteractionsRequest{Run: &pb.RunRef{RunId: "run-1"}},
		&pendingResp,
		obsStart,
		obsEnd,
		nil,
	)

	// Close one stream and verify activeWatchStreams drops to 5 while peakWatchStreams stays 6.
	gw.nativeM2D4StreamClosed("run-6")

	summaryBytes, err := os.ReadFile(filepath.Join(home, "m2-d4-telemetry-summary.json"))
	if err != nil {
		t.Fatal(err)
	}
	var summary NativeM2D4TelemetrySummary
	if err := json.Unmarshal(summaryBytes, &summary); err != nil {
		t.Fatal(err)
	}
	if summary.PeakWatchStreams != 6 || summary.ActiveWatchStreams != 5 {
		t.Fatalf("unexpected watch stream counts: peak=%d active=%d", summary.PeakWatchStreams, summary.ActiveWatchStreams)
	}
	if summary.GetRunWarmP95MS <= 0 || summary.GetRunWarmP95MS > 50.0 {
		t.Fatalf("unexpected GetRun warm p95: %v", summary.GetRunWarmP95MS)
	}
	if summary.GetProfileWarmP95MS <= 0 || summary.GetProfileWarmP95MS > 50.0 {
		t.Fatalf("unexpected GetProfile warm p95: %v", summary.GetProfileWarmP95MS)
	}
	if summary.GetOrchestratedSessionWarmP95MS <= 0 || summary.GetOrchestratedSessionWarmP95MS > 100.0 {
		t.Fatalf("unexpected GetOrchestratedSession warm p95: %v", summary.GetOrchestratedSessionWarmP95MS)
	}
	if summary.UnleasedBackgroundAttemptCount < 2 || summary.UnleasedBackgroundAttemptMaxMS > 10000.0 {
		t.Fatalf("unexpected unleased background attempts: count=%d max=%v", summary.UnleasedBackgroundAttemptCount, summary.UnleasedBackgroundAttemptMaxMS)
	}
	if summary.ClosedSessionPolls != 0 {
		t.Fatalf("expected 0 closed session polls, got %d", summary.ClosedSessionPolls)
	}

	eventsFile, err := os.Open(filepath.Join(home, "m2-d4-telemetry-events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer eventsFile.Close()
	var sawTimeline, sawInteraction bool
	scanner := bufio.NewScanner(eventsFile)
	for scanner.Scan() {
		var ev NativeM2D4TelemetryEvent
		if err := json.Unmarshal(scanner.Bytes(), &ev); err != nil {
			t.Fatal(err)
		}
		if ev.Kind == "timeline_item_observed" && ev.Token == token {
			sawTimeline = true
			if ev.PublicReceiveNS <= 0 || ev.GatewayCompleteNS < ev.PublicReceiveNS {
				t.Fatalf("invalid timeline event timestamps: %+v", ev)
			}
		}
		if ev.Kind == "pending_interaction_observed" && ev.InteractionID == "inter-10" {
			sawInteraction = true
			if ev.PublicReceiveNS <= 0 || ev.GatewayCompleteNS < ev.PublicReceiveNS {
				t.Fatalf("invalid interaction event timestamps: %+v", ev)
			}
		}
	}
	if !sawTimeline || !sawInteraction {
		t.Fatalf("missing expected telemetry events: sawTimeline=%v sawInteraction=%v", sawTimeline, sawInteraction)
	}
}
