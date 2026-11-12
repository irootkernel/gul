package v2fixture

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"testing"
	"time"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
)

func TestPublicPushSupportedAndUnsupportedPendingCards(t *testing.T) {
	f, workspace := prepared(t)
	c := login(t, f)
	receiver, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := bytes.Repeat([]byte{9}, 16)
	if err := f.Push.Receiver(receiver.Bytes(), auth); err != nil {
		t.Fatal(err)
	}
	client := gulv2connect.NewPushServiceClient(f.HTTP, f.Host.Origin())
	if _, err := client.Subscribe(t.Context(), authorized(f, c, connect.NewRequest(&v2.SubscribeRequest{
		Endpoint: "https://fcm.googleapis.com/wp/pending-fixture", PublicKey: receiver.PublicKey().Bytes(), AuthSecret: auth,
	}), true)); err != nil {
		t.Fatal(err)
	}
	created := createPublic(t, f, c, workspace, "push-kinds", v2.SessionMode_SESSION_MODE_CAN_EDIT)
	id, run := created.Session.SessionId, f.Provider.IDs()[0]
	sessions := gulv2connect.NewSessionServiceClient(f.HTTP, f.Host.Origin())
	expected := 0
	for i, kind := range []string{"connector", "unsupported", "command", "file", "permission", "mcp", "input"} {
		if err := f.Provider.OpenCard(run, kind, kind == "input"); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(15 * time.Second)
		for {
			current, err := sessions.GetSession(t.Context(), authorized(f, c, connect.NewRequest(&v2.GetSessionRequest{SessionId: id}), false))
			if err == nil && current.Msg.Session != nil && current.Msg.Session.PendingApprovals == uint32(i+1) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("fresh pending projection unavailable", kind, current, err)
			}
			time.Sleep(20 * time.Millisecond)
		}
		if kind == "connector" || kind == "unsupported" {
			// The same committed projection would also commit a Push job, so this
			// is an observed no-enqueue check, not absence inferred after a sleep.
			outcomes, err := f.PushOutcomes(t.Context())
			if err != nil || len(outcomes) != 0 || f.Push.State().Requests != 0 {
				t.Fatal("unsupported card enqueued", kind, outcomes, err)
			}
			continue
		}
		expected++
		for len(f.Push.State().Receipts) < expected {
			if time.Now().After(deadline) {
				t.Fatal("qualified pending card not dispatched", kind, f.Push.State())
			}
			time.Sleep(20 * time.Millisecond)
		}
		state := f.Push.State()
		if state.Requests != expected || state.Invalid != 0 {
			t.Fatal("duplicate or malformed pending delivery", kind, state)
		}
		last := state.Receipts[expected-1]
		if last.Version != 1 || last.Kind != "approval" || last.Session != id {
			t.Fatal("wrong minimal pending payload", last)
		}
	}
	// Restart the actual engine with the same pending source identities. A new
	// unsupported card proves a fresh projection committed after restart.
	if err := f.Restart(t.Context()); err != nil {
		t.Fatal(err)
	}
	sessions = gulv2connect.NewSessionServiceClient(f.HTTP, f.Host.Origin())
	if err := f.Provider.OpenCard(run, "unsupported", false); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		current, err := sessions.GetSession(t.Context(), authorized(f, c, connect.NewRequest(&v2.GetSessionRequest{SessionId: id}), false))
		if err == nil && current.Msg.Session != nil && current.Msg.Session.PendingApprovals == 8 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fresh restart projection unavailable", current, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	outcomes, err := f.PushOutcomes(t.Context())
	total := 0
	for _, count := range outcomes {
		total += count
	}
	if err != nil || total != expected || f.Push.State().Requests != expected {
		t.Fatal("pending sources duplicated on restart", outcomes, f.Push.State(), err)
	}
}
