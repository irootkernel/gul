package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"sync"
	"time"

	"connectrpc.com/connect"
	publicv1 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1"
	"github.com/rootkernel/gul/contract/port"
	history "github.com/rootkernel/gul/internal/provider/legacy"
	"github.com/rootkernel/gul/internal/provider/observation"
	"google.golang.org/protobuf/proto"
)

// Adapter reuses the already checked artifact/timeline validators during the
// additive cutover. Engine callers see only this typed adapter.
type Adapter struct {
	Port    port.PublicContractPort
	history *history.Provider
}

func New(p port.PublicContractPort, caps *publicv1.GetCapabilitiesResponse) (*Adapter, error) {
	h, err := history.New(p, caps)
	if err != nil {
		return nil, err
	}
	return &Adapter{Port: p, history: h}, nil
}
func ref(b Bound) *publicv1.RunRef {
	return &publicv1.RunRef{RunId: b.Binding.RunID, Workspace: &publicv1.WorkspaceRef{AbsolutePath: b.Workspace.CanonicalRoot, ExpectedWorkspaceId: b.Workspace.ProviderID}}
}
func carrier(b Bound) *publicv1.ControllerCarrierRef {
	return &publicv1.ControllerCarrierRef{AbsoluteFilePath: b.Carrier.AbsolutePath, ExpectedControllerId: b.Carrier.ControllerID, ExpectedControllerGeneration: b.Carrier.Generation}
}
func bound(b Bound) history.Bound {
	return history.Bound{Binding: b.Binding, Workspace: b.Workspace, Carrier: b.Carrier}
}

func (p *Adapter) Snapshot(ctx context.Context, b Bound) (Snapshot, error) {
	v, err := p.Port.GetRun(ctx, &publicv1.GetRunRequest{Run: ref(b)})
	if err != nil {
		return Snapshot{}, err
	}
	if v == nil || v.Run == nil || !known(v.ProtoReflect()) {
		return Snapshot{}, ErrInvalid
	}
	r := v.Run
	stamp := observation.Stamp{Head: observation.Cursor(r.GetStamp().GetCapturedHeadCursor()), Run: r.GetStamp().GetRunStateRevision(), Writer: r.GetStamp().GetWriterStateRevision(), Interaction: r.GetStamp().GetInteractionStateRevision()}
	if r.RunId != b.Binding.RunID || r.WorkspaceId != b.Workspace.ProviderID || r.Lifecycle == 0 || !stamp.Valid() || r.StateRevision != stamp.Run || r.EventCursor != string(stamp.Head) || r.Controller == nil || r.Controller.ControllerId != b.Carrier.ControllerID || r.Controller.Generation != b.Carrier.Generation || r.ControlMode != publicv1.ControlMode_CONTROL_MODE_DIRECT_INTERACTIVE || r.Configuration == nil || r.Configuration.Parent != nil {
		return Snapshot{}, ErrInvalid
	}
	// v1 has no immutable creation choice. A Thread/writer is observation,
	// never proof that the session was created writable.
	access := "unverified"
	if r.GetWriterAuthority().GetState() == publicv1.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE {
		access = "writer_verified"
	}
	closed := r.Lifecycle == publicv1.RunLifecycle_RUN_LIFECYCLE_CLOSED
	return Snapshot{Lifecycle: r.Lifecycle.String(), Mode: "unknown", EffectiveAccess: access, Head: r.EventCursor, Revision: r.StateRevision, Pending: r.PendingInteractionCount, Active: r.ActiveTurn != nil, Closed: closed, At: time.Now().UTC()}, nil
}
func (p *Adapter) Timeline(ctx context.Context, b Bound, after string) (Timeline, error) {
	v, err := p.history.Timeline(ctx, bound(b), after, 100)
	if err != nil {
		return Timeline{}, err
	}
	out := Timeline{Next: v.Next, Head: v.Head}
	for _, e := range v.Items {
		if e.Kind != history.Human && e.Kind != history.Assistant {
			continue
		}
		i := Item{Cursor: e.Cursor, TurnID: e.TurnID, Kind: "user", At: e.At}
		if e.Kind == history.Assistant {
			i.Kind = "assistant"
		}
		if e.Content.Inline != nil {
			if len(*e.Content.Inline) > MaximumInline {
				sum := sha256.Sum256([]byte(*e.Content.Inline))
				i.Artifact = &Artifact{ID: e.Cursor, SHA256: hex.EncodeToString(sum[:]), MediaType: "text/plain; charset=utf-8", Length: uint64(len(*e.Content.Inline))}
			} else {
				i.Text = *e.Content.Inline
			}
		}
		if e.Content.Artifact != nil {
			a := e.Content.Artifact
			i.Artifact = &Artifact{ID: a.ID, SHA256: a.SHA256, MediaType: a.MediaType, Length: a.Length, Kind: int32(a.Kind), Visibility: int32(a.Visibility)}
		}
		out.Items = append(out.Items, i)
	}
	return out, nil
}
func (p *Adapter) Cards(ctx context.Context, b Bound) ([]Card, error) {
	v, err := p.Port.ListPendingInteractions(ctx, &publicv1.ListPendingInteractionsRequest{Run: ref(b)})
	if err != nil {
		return nil, err
	}
	if v == nil || !known(v.ProtoReflect()) || len(v.Items) > 256 {
		return nil, ErrInvalid
	}
	out := []Card{}
	seen := map[string]bool{}
	for _, c := range v.Items {
		if c == nil || c.RunId != b.Binding.RunID || c.InteractionId == "" || len(c.InteractionId) > 256 || seen[c.InteractionId] || c.Kind == 0 || c.Status != publicv1.InteractionStatus_INTERACTION_STATUS_PENDING {
			return nil, ErrInvalid
		}
		seen[c.InteractionId] = true
		out = append(out, Card{ID: c.InteractionId, Kind: c.Kind.String(), Protected: c.ContainsProtectedInput})
	}
	return out, nil
}
func (p *Adapter) Aggregate(ctx context.Context, b Bound) (bool, uint32, error) {
	s, err := p.AggregateState(ctx, b)
	return s.Active, s.Pending, err
}
func (p *Adapter) AggregateState(ctx context.Context, b Bound) (AggregateState, error) {
	v, err := p.Port.GetOrchestratedSession(ctx, &publicv1.GetOrchestratedSessionRequest{RootRun: ref(b), Controller: carrier(b)})
	if err != nil {
		return AggregateState{}, err
	}
	if v == nil || v.Session == nil || !known(v.ProtoReflect()) {
		return AggregateState{}, ErrInvalid
	}
	s := v.Session
	if s.SessionId != b.Binding.ProviderSessionID || s.GetPrimaryRun().GetRunId() != b.Binding.RunID || s.AggregateRevision == 0 || s.Lifecycle == 0 || s.PendingApprovalCount > 256 {
		return AggregateState{}, ErrInvalid
	}
	active := s.NonterminalSpawnCount > 0 || s.AcceptedUnfinishedTaskCount > 0 || s.UnknownOutcomeTaskCount > 0
	return AggregateState{Active: active, Pending: uint32(s.PendingApprovalCount), Attention: s.CloseProgress == publicv1.SessionCloseProgress_SESSION_CLOSE_PROGRESS_SETTLING}, nil
}
func (p *Adapter) Watch(ctx context.Context, b Bound, after string) (Stream, error) {
	if !observation.Cursor(after).Valid() {
		return nil, ErrInvalid
	}
	r := &publicv1.WatchRunEventsRequest{Run: ref(b), AfterCursor: after, Projection: publicv1.ProjectionProfile_PROJECTION_PROFILE_OPERATIONAL, ProjectionVersion: 1}
	s, err := p.Port.WatchRunEvents(ctx, r)
	if err != nil && projectionUnsupported(err) {
		r.Projection = publicv1.ProjectionProfile_PROJECTION_PROFILE_MINIMAL
		s, err = p.Port.WatchRunEvents(ctx, r)
	}
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, ErrInvalid
	}
	out := &stream{raw: s, bound: b, ctx: ctx, first: true}
	if r.Projection == publicv1.ProjectionProfile_PROJECTION_PROFILE_OPERATIONAL {
		out.fallback = func() (port.EventStream, error) {
			fallback := proto.Clone(r).(*publicv1.WatchRunEventsRequest)
			fallback.Projection = publicv1.ProjectionProfile_PROJECTION_PROFILE_MINIMAL
			return p.Port.WatchRunEvents(ctx, fallback)
		}
	}
	return out, nil
}
func projectionUnsupported(err error) bool {
	var rpc *connect.Error
	if !errors.As(err, &rpc) || port.MapProviderError(err).Action != "REFRESH_CAPABILITIES" {
		return false
	}
	for _, d := range rpc.Details() {
		v, e := d.Value()
		if e != nil {
			return false
		}
		if detail, ok := v.(*publicv1.DolgoraeErrorDetail); ok {
			return known(detail.ProtoReflect()) && detail.DolgoraeErrorCode == "PROJECTION_PROFILE_UNSUPPORTED"
		}
	}
	return false
}

type stream struct {
	mu            sync.Mutex
	raw           port.EventStream
	bound         Bound
	ctx           context.Context
	first, closed bool
	fallback      func() (port.EventStream, error)
}

func (s *stream) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	raw := s.raw
	s.mu.Unlock()
	return raw.Close()
}
func (s *stream) Receive() (Event, error) {
	s.mu.Lock()
	raw, closed := s.raw, s.closed
	s.mu.Unlock()
	if closed {
		return Event{}, context.Canceled
	}
	v, err := raw.Receive()
	first := s.first
	s.first = false
	if err != nil && first && s.ctx.Err() == nil && s.fallback != nil && projectionUnsupported(err) {
		_ = raw.Close()
		fresh, openErr := s.fallback()
		if openErr != nil {
			return Event{}, openErr
		}
		if fresh == nil {
			return Event{}, ErrInvalid
		}
		s.mu.Lock()
		closed = s.closed
		if !closed {
			s.raw = fresh
		}
		s.mu.Unlock()
		if closed {
			_ = fresh.Close()
			return Event{}, context.Canceled
		}
		v, err = fresh.Receive()
	}
	if err != nil {
		return Event{}, err
	}
	return Decode(v, s.bound)
}
func (p *Adapter) ReadOriginal(ctx context.Context, b Bound, a Artifact) ([]byte, error) {
	if a.Kind == 0 {
		cursor, err := strconv.ParseUint(a.ID, 10, 64)
		if err != nil || cursor == 0 || a.Length > MaximumOriginal {
			return nil, ErrInvalid
		}
		v, err := p.history.Timeline(ctx, bound(b), strconv.FormatUint(cursor-1, 10), 1)
		if err != nil {
			return nil, err
		}
		if len(v.Items) != 1 || v.Items[0].Cursor != a.ID || v.Items[0].Content.Inline == nil {
			return nil, ErrInvalid
		}
		data := []byte(*v.Items[0].Content.Inline)
		sum := sha256.Sum256(data)
		if uint64(len(data)) != a.Length || hex.EncodeToString(sum[:]) != a.SHA256 {
			clear(data)
			return nil, ErrInvalid
		}
		return data, nil
	}
	return p.history.ReadArtifact(ctx, bound(b), history.Artifact{ID: a.ID, SHA256: a.SHA256, MediaType: a.MediaType, Length: a.Length, Kind: uint32(a.Kind), Visibility: uint32(a.Visibility)})
}

type Classification uint8

const (
	Rejected Classification = iota
	Unknown
	RetrySameKey
	Transport
	RecoveryNeeded
)

// Classify consumes typed retry/recovery fields from the pinned error mapping.
// It never parses provider status text or authorizes an automatic mutation retry.
func classifyRead(err error) Classification {
	if err == nil {
		return Rejected
	}
	var rpc *connect.Error
	if !errors.As(err, &rpc) {
		return Transport
	}
	mapped := port.MapProviderError(err)
	if mapped.Code == "PROVIDER_BLOCKED" || mapped.Code == "PROTOCOL_INCOMPATIBLE" {
		return Unknown
	}
	for _, d := range rpc.Details() {
		v, decodeErr := d.Value()
		detail, ok := v.(*publicv1.DolgoraeErrorDetail)
		if decodeErr != nil || !ok {
			continue
		}
		if !known(detail.ProtoReflect()) {
			return Unknown
		}
		if detail.RecoveryClassification == publicv1.RecoveryClassification_RECOVERY_CLASSIFICATION_OUTCOME_UNKNOWN {
			return Unknown
		}
		if detail.RetryClassification == publicv1.RetryClassification_RETRY_CLASSIFICATION_EXACT_IDEMPOTENCY_KEY {
			return RetrySameKey
		}
	}
	if mapped.Code == "OUTCOME_UNKNOWN" {
		return Unknown
	}
	if mapped.Action == "RETRY_EXACT_IDEMPOTENCY_KEY" {
		return RetrySameKey
	}
	if mapped.Code == "TRANSPORT_UNAVAILABLE" || mapped.Code == "DEADLINE_EXCEEDED" {
		return Transport
	}
	return Rejected
}
