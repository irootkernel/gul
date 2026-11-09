package main

import (
	"crypto/sha256"
	"encoding/hex"
	"reflect"
	"testing"
	"time"

	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestReconnectRejectsReplayAndCorrelatesSessionMutation(t *testing.T) {
	start := time.Now()
	for _, test := range []struct {
		name           string
		sequence       uint64
		session        string
		kind           v2.DeltaKind
		at             time.Time
		match, failure bool
	}{
		{"replayed original cursor", 7, "target", v2.DeltaKind_DELTA_KIND_CONVERSATION, start, false, true},
		{"older event", 6, "target", v2.DeltaKind_DELTA_KIND_CONVERSATION, start, false, true},
		{"other session", 8, "other", v2.DeltaKind_DELTA_KIND_CONVERSATION, start, false, false},
		{"old target mutation", 8, "target", v2.DeltaKind_DELTA_KIND_CONVERSATION, start.Add(-time.Second), false, false},
		{"unrelated target event", 8, "target", v2.DeltaKind_DELTA_KIND_HEALTH, start, false, false},
		{"correlated mutation", 8, "target", v2.DeltaKind_DELTA_KIND_CONVERSATION, start, true, false},
		{"normal heartbeat", 7, "", v2.DeltaKind_DELTA_KIND_HEARTBEAT, start, false, false},
		{"resync", 8, "", v2.DeltaKind_DELTA_KIND_RESYNC, start, false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			value := &v2.WatchResponse{Sequence: test.sequence, SessionId: test.session, Kind: test.kind, EmittedAt: timestamppb.New(test.at)}
			next, match, err := eventProgress(value, 7, "target", start)
			if match != test.match || (err != nil) != test.failure {
				t.Fatalf("match=%t error=%v", match, err)
			}
			if !test.failure && test.kind != v2.DeltaKind_DELTA_KIND_HEARTBEAT && next != test.sequence {
				t.Fatal("stream cursor did not advance across an unrelated session")
			}
		})
	}
}

func TestChangedNativeRequestIsRejectedBeforeUse(t *testing.T) {
	approved := []byte("{\"home\":\"/Users/isolated runner\"}")
	sum := sha256.Sum256(approved)
	expected := hex.EncodeToString(sum[:])
	if err := verifyApprovedRequest(approved, expected); err != nil {
		t.Fatal(err)
	}
	if err := verifyApprovedRequest([]byte("{\"home\":\"/Users/master\"}"), expected); err == nil {
		t.Fatal("changed HOME was accepted")
	}
	if err := verifyApprovedRequest(approved, ""); err == nil {
		t.Fatal("missing approval binding was accepted")
	}
}

func TestGulChildReceivesOnlyApprovedEnvironment(t *testing.T) {
	got := gulEnvironment([]string{"HOME=/isolated", "GUL_NATIVE_APPROVED_REQUEST=/private/request", "PATH=/usr/bin", "GUL_NATIVE_APPROVED_PACKET=digest", "GUL_NATIVE_APPROVED_REQUEST_SHA256=request-digest"})
	if !reflect.DeepEqual(got, []string{"HOME=/isolated", "PATH=/usr/bin"}) {
		t.Fatal(got)
	}
}
