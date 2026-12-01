package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/workspace"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestProtectedDolgoraeInteractionRequiresFreshStepUpOffMac(t *testing.T) {
	f := newAuthFixture(t, true)
	start := time.Now().UTC().Truncate(time.Second)
	var elapsed atomic.Int64
	f.boundary.Sessions = auth.NewSessionsWithClock(f.store.Auth(), func() time.Time {
		return start.Add(time.Duration(elapsed.Load()))
	})
	if err := f.store.Presentation().CreateAttachment(t.Context(), workspace.Attachment{
		SubjectID: "owner", ID: "interaction-workspace", CanonicalRoot: f.fileRoot, ProviderID: "fixture",
		FileDevice: "1", FileInode: "1", DisplayName: "Interaction fixture",
	}); err != nil {
		t.Fatal(err)
	}
	var protected, conflict atomic.Bool
	var answers atomic.Int32
	tool := http.NewServeMux()
	tool.HandleFunc("GET /v2/sessions/session", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(dolgoraev2.SessionSnapshot{SessionID: "session", Workspace: f.fileRoot, SessionGeneration: 1, Revision: 2})
	})
	tool.HandleFunc("GET /v2/sessions/session/interactions", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(dolgoraev2.InteractionList{Interactions: []dolgoraev2.InteractionRecord{{
			InteractionID: "item", TurnID: "turn", SessionGeneration: 1, InteractionRevision: 1, SessionRevision: 2,
			Kind: dolgoraev2.InteractionKind{Kind: "command_approval"}, Status: "pending", Protected: protected.Load(),
			Decisions: []dolgoraev2.DecisionOption{{DecisionID: "allow", Kind: "allow_once"}},
		}}})
	})
	tool.HandleFunc("POST /v2/sessions/session/interactions/item/answer", func(w http.ResponseWriter, _ *http.Request) {
		answers.Add(1)
		if conflict.Swap(false) {
			elapsed.Store(int64(auth.StepUpLifetime))
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":{"code":"SNAPSHOT_CONFLICT","message":"session revision moved"}}`))
			return
		}
		_ = json.NewEncoder(w).Encode(dolgoraev2.AnswerInteractionResponse{InteractionID: "item", Status: "resolved"})
	})
	dir, err := os.MkdirTemp("/tmp", "gul-e18-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "tool.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: tool}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	h := &ReadHandler{Core: f.core, Principal: f.boundary.Principal, Boundary: f.boundary,
		Engine: engine.New(f.store.V2Meta(), dolgoraev2.NewClient(socket), nil, "")}
	routes, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{Reads: h})
	if err != nil {
		t.Fatal(err)
	}
	req := &gulv2.ResolveInteractionRequest{SessionId: "session", InteractionId: "item", InteractionRevision: 1,
		ThreadGeneration: 1, TurnRef: "turn", Decision: gulv2.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE}
	body, err := protojson.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                                   string
		source                                 ingress
		protected, elevated, expired, conflict bool
		wantCode                               int
		wantAnswers                            int32
	}{
		{"remote-no-stepup", remoteIngress, true, false, false, false, http.StatusForbidden, 0},
		{"remote-stepup", remoteIngress, true, true, false, false, http.StatusOK, 1},
		{"remote-expired-stepup", remoteIngress, true, true, true, false, http.StatusForbidden, 0},
		{"Mac-local-no-stepup", localIngress, true, false, false, false, http.StatusOK, 1},
		{"desktop-no-stepup", desktopIngress, true, false, false, false, http.StatusOK, 1},
		{"remote-unprotected", remoteIngress, false, false, false, false, http.StatusOK, 1},
		{"unclassified-fails-closed", "", true, false, false, false, http.StatusForbidden, 0},
		{"expires-before-OCC-retry", remoteIngress, true, true, false, true, http.StatusForbidden, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			elapsed.Store(0)
			protected.Store(tc.protected)
			conflict.Store(tc.conflict)
			answers.Store(0)
			session, err := f.boundary.Sessions.Issue(t.Context(), "owner")
			if err != nil {
				t.Fatal(err)
			}
			if tc.elevated {
				bound, release, err := f.boundary.Sessions.Bind(t.Context(), session.Token, false)
				if err != nil {
					t.Fatal(err)
				}
				_, err = f.boundary.Sessions.StepUp(bound, func(context.Context) (string, error) { return "owner", nil })
				release()
				if err != nil {
					t.Fatal(err)
				}
			}
			if tc.expired {
				elapsed.Store(int64(auth.StepUpLifetime))
			}
			if tc.source == "" {
				ctx, release, err := f.boundary.Sessions.Bind(t.Context(), session.Token, false)
				if err != nil {
					t.Fatal(err)
				}
				defer release()
				ctx = context.WithValue(ctx, authRequestKey{}, &authRequest{owner: f.boundary, token: session.Token})
				if _, err := h.ResolveInteraction(ctx, connect.NewRequest(req)); connect.CodeOf(err) != connect.CodePermissionDenied || answers.Load() != 0 {
					t.Fatalf("unclassified error=%v POST requests=%d", err, answers.Load())
				}
				return
			}
			origin := f.server.URL
			if tc.source == remoteIngress {
				origin = cockpitTestRemote
			}
			req := authenticatedPost(t.Context(), origin, gulv2connect.OperatorServiceResolveInteractionProcedure, string(body), session)
			req.Header.Set("Connect-Protocol-Version", "1")
			if tc.source == remoteIngress {
				req = WithVerifiedServe(req)
			}
			if tc.source == desktopIngress {
				req.Header.Set(DesktopHeader, f.boundary.GrantNativeDesktop())
			}
			recorder := httptest.NewRecorder()
			routes.ServeHTTP(recorder, req)
			if recorder.Code != tc.wantCode || answers.Load() != tc.wantAnswers ||
				tc.wantCode == http.StatusForbidden && !strings.Contains(recorder.Body.String(), `"code":"permission_denied"`) {
				t.Fatalf("status=%d POST requests=%d body=%s", recorder.Code, answers.Load(), recorder.Body)
			}
		})
	}
}
