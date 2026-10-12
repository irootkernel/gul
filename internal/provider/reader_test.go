package provider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	publicv1 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1"
	"github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1/dolgoraev1connect"
	"github.com/rootkernel/gul/contract/port"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func typedError(t *testing.T, code string, retry publicv1.RetryClassification, recovery publicv1.RecoveryClassification, action publicv1.RequiredClientAction) error {
	t.Helper()
	detail, err := connect.NewErrorDetail(&publicv1.DolgoraeErrorDetail{DetailVersion: 1, DolgoraeErrorCode: code, RetryClassification: retry, RecoveryClassification: recovery, Action: action})
	if err != nil {
		t.Fatal(err)
	}
	rpc := connect.NewError(connect.CodeFailedPrecondition, errors.New("PRIVATE-STATUS-TEXT"))
	rpc.AddDetail(detail)
	return rpc
}
func TestClassificationUsesTypedMappingAndNeverStatusText(t *testing.T) {
	none := publicv1.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE
	forbidden := publicv1.RetryClassification_RETRY_CLASSIFICATION_FORBIDDEN
	for _, row := range []struct {
		err  error
		want Classification
	}{
		{typedError(t, "RUN_STATE_CONFLICT", forbidden, none, publicv1.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_SNAPSHOT), Rejected},
		{typedError(t, "OUTCOME_UNKNOWN", forbidden, publicv1.RecoveryClassification_RECOVERY_CLASSIFICATION_OUTCOME_UNKNOWN, publicv1.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECONCILE_RUN), Unknown},
		{typedError(t, "TRANSPORT_FAILURE", publicv1.RetryClassification_RETRY_CLASSIFICATION_EXACT_IDEMPOTENCY_KEY, publicv1.RecoveryClassification_RECOVERY_CLASSIFICATION_SNAPSHOT_REQUIRED, publicv1.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_SNAPSHOT), RetrySameKey},
		{connect.NewError(connect.CodeUnavailable, errors.New("RUN_STATE_CONFLICT")), Transport},
		{connect.NewError(connect.CodeAborted, errors.New("OUTCOME_UNKNOWN")), Unknown},
		{typedError(t, "UNKNOWN_FUTURE_CODE", forbidden, none, publicv1.RequiredClientAction_REQUIRED_CLIENT_ACTION_ABORT), Unknown},
	} {
		if got := classifyRead(row.err); got != row.want {
			t.Fatalf("class %v want %v", got, row.want)
		}
	}
}

type watchPort struct {
	port.PublicContractPort
	calls []publicv1.ProjectionProfile
	first error
}

func (p *watchPort) WatchRunEvents(_ context.Context, r *publicv1.WatchRunEventsRequest) (port.EventStream, error) {
	p.calls = append(p.calls, r.Projection)
	if len(p.calls) == 1 {
		return nil, p.first
	}
	return &emptyStream{}, nil
}

type emptyStream struct{}

func (*emptyStream) Receive() (*publicv1.RunEventEnvelope, error) { return nil, context.Canceled }
func (*emptyStream) Close() error                                 { return nil }
func TestOperationalWatchFallsBackOnlyForTypedProjectionRefusal(t *testing.T) {
	unsupported := typedError(t, "PROJECTION_PROFILE_UNSUPPORTED", publicv1.RetryClassification_RETRY_CLASSIFICATION_FORBIDDEN, publicv1.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE, publicv1.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_CAPABILITIES)
	p := &watchPort{first: unsupported}
	a := &Adapter{Port: p}
	stream, err := a.Watch(t.Context(), eventBinding(), "0")
	if err != nil {
		t.Fatal(err)
	}
	stream.Close()
	if len(p.calls) != 2 || p.calls[0] != publicv1.ProjectionProfile_PROJECTION_PROFILE_OPERATIONAL || p.calls[1] != publicv1.ProjectionProfile_PROJECTION_PROFILE_MINIMAL {
		t.Fatal(p.calls)
	}
	p = &watchPort{first: connect.NewError(connect.CodeUnavailable, errors.New("PROJECTION_PROFILE_UNSUPPORTED"))}
	a.Port = p
	if _, err = a.Watch(t.Context(), eventBinding(), "0"); err == nil || len(p.calls) != 1 {
		t.Fatal("status text caused fallback", p.calls, err)
	}
}

type grpcWatchPort struct {
	port.PublicContractPort
	client dolgoraev1connect.ObservationServiceClient
}

func (p grpcWatchPort) WatchRunEvents(ctx context.Context, r *publicv1.WatchRunEventsRequest) (port.EventStream, error) {
	s, err := p.client.WatchRunEvents(ctx, connect.NewRequest(r))
	if err != nil {
		return nil, err
	}
	return &grpcEventStream{stream: s}, nil
}

type grpcEventStream struct {
	stream *connect.ServerStreamForClient[publicv1.RunEventEnvelope]
}

func (s *grpcEventStream) Receive() (*publicv1.RunEventEnvelope, error) {
	if s.stream.Receive() {
		return s.stream.Msg(), nil
	}
	if err := s.stream.Err(); err != nil {
		return nil, err
	}
	return nil, io.EOF
}
func (s *grpcEventStream) Close() error { return s.stream.Close() }

type projectionServer struct {
	dolgoraev1connect.UnimplementedObservationServiceHandler
	mu      sync.Mutex
	calls   []*publicv1.WatchRunEventsRequest
	refusal error
}

func (s *projectionServer) WatchRunEvents(ctx context.Context, r *connect.Request[publicv1.WatchRunEventsRequest], out *connect.ServerStream[publicv1.RunEventEnvelope]) error {
	s.mu.Lock()
	s.calls = append(s.calls, r.Msg)
	s.mu.Unlock()
	if r.Msg.Projection == publicv1.ProjectionProfile_PROJECTION_PROFILE_OPERATIONAL {
		return s.refusal
	}
	return out.Send(&publicv1.RunEventEnvelope{Item: &publicv1.RunEventEnvelope_Heartbeat{Heartbeat: &publicv1.RunEventHeartbeat{RunId: eventBinding().Binding.RunID, DurableHeadCursor: "7", Lifecycle: publicv1.RunLifecycle_RUN_LIFECYCLE_IDLE, EmittedAt: timestamppb.Now()}}})
}
func TestOperationalFallbackHandlesActualGRPCFirstReceiveRefusal(t *testing.T) {
	for _, typed := range []bool{true, false} {
		t.Run(fmt.Sprint(typed), func(t *testing.T) {
			refusal := error(connect.NewError(connect.CodeUnavailable, errors.New("PROJECTION_PROFILE_UNSUPPORTED")))
			if typed {
				refusal = typedError(t, "PROJECTION_PROFILE_UNSUPPORTED", publicv1.RetryClassification_RETRY_CLASSIFICATION_FORBIDDEN, publicv1.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE, publicv1.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_CAPABILITIES)
			}
			fixture := &projectionServer{refusal: refusal}
			mux := http.NewServeMux()
			path, handler := dolgoraev1connect.NewObservationServiceHandler(fixture)
			mux.Handle(path, handler)
			server := httptest.NewUnstartedServer(mux)
			server.EnableHTTP2 = true
			server.StartTLS()
			defer server.Close()
			p := grpcWatchPort{client: dolgoraev1connect.NewObservationServiceClient(server.Client(), server.URL, connect.WithGRPC())}
			adapter := &Adapter{Port: p}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			stream, err := adapter.Watch(ctx, eventBinding(), "7")
			if err != nil {
				t.Fatal("construction should defer server refusal", err)
			}
			defer stream.Close()
			event, err := stream.Receive()
			fixture.mu.Lock()
			defer fixture.mu.Unlock()
			if typed {
				if err != nil || !event.Heartbeat || len(fixture.calls) != 2 || fixture.calls[1].Projection != publicv1.ProjectionProfile_PROJECTION_PROFILE_MINIMAL || fixture.calls[1].AfterCursor != "7" {
					t.Fatal("first Receive did not fall back with committed cursor", event, err, len(fixture.calls))
				}
			} else if err == nil || len(fixture.calls) != 1 {
				t.Fatal("status text caused fallback", err, len(fixture.calls))
			}
		})
	}
}

type aggregatePort struct {
	port.PublicContractPort
	session *publicv1.OrchestratedSessionProjection
}

func (p *aggregatePort) GetOrchestratedSession(context.Context, *publicv1.GetOrchestratedSessionRequest) (*publicv1.GetOrchestratedSessionResponse, error) {
	return &publicv1.GetOrchestratedSessionResponse{Session: p.session}, nil
}

func TestSettlingWithoutWorkIsAttentionRatherThanActive(t *testing.T) {
	b := eventBinding()
	b.Binding.ProviderSessionID = "aggregate"
	p := &aggregatePort{session: &publicv1.OrchestratedSessionProjection{
		SessionId: "aggregate", PrimaryRun: &publicv1.RunRef{RunId: "run"}, AggregateRevision: 1,
		Lifecycle:     publicv1.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_COMPLETING,
		CloseProgress: publicv1.SessionCloseProgress_SESSION_CLOSE_PROGRESS_SETTLING,
	}}
	a := &Adapter{Port: p}
	s, err := a.AggregateState(t.Context(), b)
	if err != nil || s.Active || !s.Attention {
		t.Fatal("settling retained an active watch", s, err)
	}
	p.session.AcceptedUnfinishedTaskCount = 1
	s, err = a.AggregateState(t.Context(), b)
	if err != nil || !s.Active || !s.Attention {
		t.Fatal("real unfinished work disappeared", s, err)
	}
}
