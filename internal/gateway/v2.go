package gateway

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	contract "github.com/rootkernel/gul/contract"
	clientv2 "github.com/rootkernel/gul/contract/generated/go/clientv2"
	publicv1 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1"
	publicv2 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/provider"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

type v2Port struct {
	g *Gateway
}

func (g *Gateway) V2() provider.PublicV2Port {
	return v2Port{g: g}
}

func (g *Gateway) NegotiatedCapabilitiesV2() *publicv2.GetCapabilitiesResponse {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.negotiatedV2 == nil {
		return nil
	}
	return proto.Clone(g.negotiatedV2).(*publicv2.GetCapabilitiesResponse)
}

func (g *Gateway) AttachSocketV2(ctx context.Context, socket string) error {
	if err := socketParents(socket); err != nil {
		g.setFailure(err)
		return err
	}
	info, err := os.Lstat(socket)
	if err != nil || !privateSocket(info) {
		g.setFailure(ErrSocket)
		return ErrSocket
	}
	c := newClient(socket)
	c.validateCarrier = g.validate
	caps, err := negotiateV2(ctx, c)
	if err != nil {
		c.close(ctx)
		g.setFailure(err)
		return err
	}
	c.protocol, c.server = caps.Context.ProtocolVersion, caps.Context.ServerInstanceId
	g.mu.Lock()
	old := g.channel
	g.channel, g.err = c, nil
	g.negotiatedV2 = proto.Clone(caps).(*publicv2.GetCapabilitiesResponse)
	g.negotiated = nil
	f := caps.Features
	g.status.PersistentRuns, g.status.EventReplay, g.status.ControllerBinding, g.status.Artifacts = f.GetPersistentRuns(), f.GetEventReplay(), f.GetControllerBinding(), f.GetArtifactRetrieval()
	g.status.ReaderWriter, g.status.DurableWriter, g.status.FirstWriteViaSubmit = f.GetReaderWriterAccess(), f.GetDurableWriterAuthority(), f.GetFirstWriteViaSubmitTurn()
	for _, lane := range caps.GetLanes().GetItems() {
		if lane.GetLane() == publicv2.ExecutionLane_EXECUTION_LANE_DEDICATED {
			g.status.DedicatedWriter = lane.GetWriterSupport()
		}
	}
	g.status.Version = strings.TrimPrefix(caps.DolgoraeVersion, "v")
	g.status.Protocol = c.protocol
	g.status.Health, g.status.ChannelReady = "ready", true
	g.mu.Unlock()
	if old != nil {
		old.close(ctx)
	}
	return nil
}

func requestCopyV2[T any](c *client, request *T, protocol uint32) (*T, error) {
	message, ok := any(request).(proto.Message)
	if !ok || !message.ProtoReflect().IsValid() {
		return nil, provider.ErrIncompatible
	}
	copy := proto.Clone(message)
	m := copy.ProtoReflect()
	f := m.Descriptor().Fields().ByName("context")
	if f == nil {
		return nil, provider.ErrIncompatible
	}
	m.Set(f, protoreflect.ValueOfMessage((&publicv2.RequestContext{
		ProtocolVersion:  protocol,
		ClientRequestId:  uuid.NewString(),
		ClientInstanceId: c.instance,
	}).ProtoReflect()))
	return any(copy).(*T), nil
}

func (c *client) responseV2(message proto.Message, expectedProtocol uint32) error {
	if err := sanitizeResponse(message.ProtoReflect()); err != nil {
		return err
	}
	m := message.ProtoReflect()
	f := m.Descriptor().Fields().ByName("context")
	if f == nil {
		if ws, ok := message.(*publicv2.GetWorkspaceWriterStatusResponse); ok {
			r := ws.GetWriter().GetContext()
			if r == nil || r.ProtocolVersion != expectedProtocol || (c.server != "" && r.ServerInstanceId != c.server) || r.ServerInstanceId == "" {
				return provider.ErrIncompatible
			}
		}
		return nil
	}
	if !m.Has(f) {
		return provider.ErrIncompatible
	}
	r, ok := m.Get(f).Message().Interface().(*publicv2.ResponseContext)
	if !ok || r.ProtocolVersion != expectedProtocol || (c.server != "" && r.ServerInstanceId != c.server) || r.ServerInstanceId == "" {
		return provider.ErrIncompatible
	}
	return nil
}

func callV2[T, R any](ctx context.Context, c *client, method string, request *T, mutation bool, timeout time.Duration,
	invoke func(context.Context, *connect.Request[T]) (*connect.Response[R], error)) (*R, error) {
	if request == nil {
		return nil, provider.ErrIncompatible
	}
	bounded, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := bounded.Err(); err != nil {
		return nil, err
	}
	if err := provider.CheckResultReadInstance(ctx, c.server); err != nil {
		return nil, err
	}
	perform := func(ctx context.Context) (proto.Message, error) {
		copy, err := requestCopyV2(c, request, 2)
		if err != nil {
			return nil, err
		}
		slots := c.reads
		if mutation {
			slots = c.mutations
		}
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-c.lifetime.Done():
			return nil, ErrUnavailable
		}
		defer func() { <-slots }()
		if c.validateCarrier != nil {
			m := any(copy).(proto.Message).ProtoReflect()
			field := m.Descriptor().Fields().ByName("controller")
			if field != nil && !m.Has(field) && method != "ArtifactService.GetArtifact" && method != "ArtifactService.ReadArtifactChunk" {
				return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("controller carrier unavailable"))
			}
			if field != nil && m.Has(field) {
				refV2, ok := m.Get(field).Message().Interface().(*publicv2.ControllerCarrierRef)
				if !ok {
					return nil, provider.ErrIncompatible
				}
				refV1 := &publicv1.ControllerCarrierRef{
					AbsoluteFilePath:             refV2.AbsoluteFilePath,
					ExpectedControllerId:         refV2.ExpectedControllerId,
					ExpectedControllerGeneration: refV2.ExpectedControllerGeneration,
				}
				var allocV1 *publicv1.StartRunRequest
				vMethod := method
				if startV2, ok := any(copy).(*publicv2.StartRunRequest); ok && startV2.Workspace != nil {
					allocV1 = &publicv1.StartRunRequest{
						IdempotencyKey: startV2.IdempotencyKey,
						Workspace: &publicv1.WorkspaceRef{
							AbsolutePath:        startV2.Workspace.AbsolutePath,
							ExpectedWorkspaceId: startV2.Workspace.ExpectedWorkspaceId,
						},
					}
				} else if lookupV2, ok := any(copy).(*publicv2.LookupOperationRequest); ok &&
					lookupV2.GetOperation().GetOperationKind() == publicv2.OperationKind_OPERATION_KIND_START_RUN &&
					lookupV2.GetOperation().GetCallerScope().GetWorkspaceId() != "" {
					allocV1 = &publicv1.StartRunRequest{
						Workspace: &publicv1.WorkspaceRef{
							ExpectedWorkspaceId: lookupV2.GetOperation().GetCallerScope().GetWorkspaceId(),
						},
					}
				}
				if err = c.validateCarrier(ctx, vMethod, refV1, allocV1); err != nil {
					return nil, err
				}
			}
		}
		response, err := invoke(ctx, connect.NewRequest(copy))
		if err != nil {
			return nil, err
		}
		message := any(response.Msg).(proto.Message)
		if err = c.responseV2(message, 2); err != nil {
			return nil, err
		}
		return message, nil
	}
	c.mu.Lock()
	if c.closing {
		c.mu.Unlock()
		return nil, ErrUnavailable
	}
	if mutation {
		c.active.Add(1)
		c.mu.Unlock()
		defer c.active.Done()
		stop := context.AfterFunc(c.lifetime, cancel)
		defer stop()
		result, err := perform(bounded)
		if err != nil {
			return nil, err
		}
		return any(result).(*R), nil
	}
	keyMessage := proto.Clone(any(request).(proto.Message))
	keyMessage.ProtoReflect().Clear(keyMessage.ProtoReflect().Descriptor().Fields().ByName("context"))
	bytes, err := proto.MarshalOptions{Deterministic: true}.Marshal(keyMessage)
	if err != nil {
		c.mu.Unlock()
		return nil, err
	}
	digest := sha256.Sum256(bytes)
	key := "v2:" + method + string(digest[:])
	pending := c.pending[key]
	if pending == nil {
		if len(c.pending) >= 256 {
			c.mu.Unlock()
			return nil, ErrReadBudget
		}
		pending = &pendingRead{done: make(chan struct{})}
		c.pending[key] = pending
		c.active.Add(1)
		go func() {
			defer c.active.Done()
			readCtx, readCancel := context.WithTimeout(c.lifetime, timeout)
			defer readCancel()
			err := readCtx.Err()
			if err == nil {
				pending.result, err = perform(readCtx)
			}
			pending.err = err
			c.mu.Lock()
			delete(c.pending, key)
			close(pending.done)
			c.mu.Unlock()
		}()
	}
	c.mu.Unlock()
	select {
	case <-bounded.Done():
		return nil, bounded.Err()
	case <-pending.done:
		if pending.err != nil {
			return nil, pending.err
		}
		return any(proto.Clone(pending.result)).(*R), nil
	}
}

func negotiateV2(ctx context.Context, c *client) (*publicv2.GetCapabilitiesResponse, error) {
	handshake, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	request, _ := requestCopyV2(c, &publicv2.GetCapabilitiesRequest{MinimumProtocolVersion: 2, MaximumProtocolVersion: 2}, 2)
	response, err := c.runtimeV2.GetCapabilities(handshake, connect.NewRequest(request))
	if err != nil {
		switch connect.CodeOf(err) {
		case connect.CodeUnavailable, connect.CodeDeadlineExceeded, connect.CodeCanceled, connect.CodeResourceExhausted, connect.CodeUnimplemented:
			return nil, err
		default:
			return nil, errors.Join(provider.ErrIncompatible, err)
		}
	}
	if err = sanitizeResponse(response.Msg.ProtoReflect()); err == nil {
		err = provider.ValidateCapabilitiesV2(response.Msg, provider.RequiredT2MethodsV2()...)
	}
	if err != nil {
		return nil, errors.Join(provider.ErrIncompatible, err)
	}
	return response.Msg, nil
}

func (p v2Port) GetCapabilities(ctx context.Context, request *publicv2.GetCapabilitiesRequest) (*publicv2.GetCapabilitiesResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	caps, err := callV2(ctx, c, "RuntimeService.GetCapabilities", request, false, 5*time.Second, c.runtimeV2.GetCapabilities)
	if err == nil {
		err = provider.ValidateCapabilitiesV2(caps, provider.RequiredT2MethodsV2()...)
		if err == nil && c.productionV2 {
			err = productionAdmissionV2(caps, contract.QualifiedRelease())
		}
	}
	if err != nil {
		if !callerCanceledRead(ctx, err) && !errors.Is(err, provider.ErrResultReadReplaced) {
			if provider.ResultReadInstance(ctx) != "" {
				p.g.capabilitiesFailedIfCurrent(c, err)
			} else {
				p.g.capabilitiesFailed(err)
			}
		}
		return nil, err
	}
	p.g.mu.Lock()
	if provider.ResultReadInstance(ctx) != "" && p.g.channel != c {
		p.g.mu.Unlock()
		return nil, provider.ErrResultReadReplaced
	}
	p.g.status.ChannelReady = true
	p.g.status.Health = "ready"
	p.g.mu.Unlock()
	return caps, nil
}

func (p v2Port) InspectWorkspace(ctx context.Context, request *publicv2.InspectWorkspaceRequest) (*publicv2.InspectWorkspaceResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	return callV2(ctx, c, "RuntimeService.InspectWorkspace", request, false, 5*time.Second, c.runtimeV2.InspectWorkspace)
}

func (p v2Port) ListProfiles(ctx context.Context, request *publicv2.ListProfilesRequest) (*publicv2.ListProfilesResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	return callV2(ctx, c, "RuntimeService.ListProfiles", request, false, 5*time.Second, c.runtimeV2.ListProfiles)
}

func (p v2Port) GetProfile(ctx context.Context, request *publicv2.GetProfileRequest) (*publicv2.GetProfileResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	startNS := p.g.nativeM2D4NowNS()
	response, err := callV2(ctx, c, "RuntimeService.GetProfile", request, false, 5*time.Second, c.runtimeV2.GetProfile)
	p.g.nativeM2D4ObserveUnary("RuntimeService.GetProfile", "", startNS, p.g.nativeM2D4NowNS(), err)
	return response, err
}

func (p v2Port) ValidateProvisioning(ctx context.Context, request *publicv2.ValidateProvisioningRequest) (*publicv2.ValidateProvisioningResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	return callV2(ctx, c, "ProvisioningService.ValidateProvisioning", request, false, 10*time.Second, c.provisioningV2.ValidateProvisioning)
}

func (p v2Port) StartRun(ctx context.Context, request *publicv2.StartRunRequest) (*publicv2.StartRunResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	response, err := callV2(ctx, c, "RunService.StartRun", request, true, 30*time.Second, c.runV2.StartRun)
	if err == nil {
		p.g.nativeGroupCapture(c, request, response)
	}
	return response, err
}

func (p v2Port) ListRuns(ctx context.Context, request *publicv2.ListRunsRequest) (*publicv2.ListRunsResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	return callV2(ctx, c, "RunService.ListRuns", request, false, 5*time.Second, c.runV2.ListRuns)
}

func (p v2Port) GetRun(ctx context.Context, request *publicv2.GetRunRequest) (*publicv2.GetRunResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	startNS := p.g.nativeM2D4NowNS()
	response, err := callV2(ctx, c, "RunService.GetRun", request, false, 5*time.Second, c.runV2.GetRun)
	p.g.nativeM2D4ObserveGetRun(request, response, startNS, p.g.nativeM2D4NowNS(), err)
	return response, err
}

func (p v2Port) SubmitTurn(ctx context.Context, request *publicv2.SubmitTurnRequest) (*publicv2.SubmitTurnAccepted, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	return callV2(ctx, c, "RunService.SubmitTurn", request, true, 20*time.Second, func(ctx context.Context, q *connect.Request[publicv2.SubmitTurnRequest]) (*connect.Response[publicv2.SubmitTurnAccepted], error) {
		if err := p.g.nativeReplayBeforeSend(q.Msg); err != nil {
			return nil, err
		}
		if err := p.g.nativeM2BeforeSend(q.Msg); err != nil {
			return nil, err
		}
		response, err := c.runV2.SubmitTurn(ctx, q)
		if err == nil {
			err = p.g.nativeM2AfterAccepted(ctx, q.Msg, response.Msg)
		}
		if err != nil {
			return nil, err
		}
		return response, nil
	})
}

func (p v2Port) LookupOperation(ctx context.Context, request *publicv2.LookupOperationRequest) (*publicv2.LookupOperationResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	response, err := callV2(ctx, c, "OperationService.LookupOperation", request, false, 5*time.Second, c.operationV2.LookupOperation)
	if err == nil {
		err = p.g.nativeReplayObserveLookup(request, response)
	}
	return response, err
}

const startReconciliationMethod = "OperationService.ReconcileStartOperation"

func (p v2Port) startReconciliationClient() *client {
	g := p.g
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.err != nil || g.channel == nil ||
		clientv2.RequireMethods(g.negotiatedV2, clientv2.StartReconciliationDescriptorSHA256, startReconciliationMethod) != nil {
		return nil
	}
	return g.channel
}

func (p v2Port) SupportsStartReconciliation() bool {
	return p.startReconciliationClient() != nil
}

func (p v2Port) ReconcileStartOperation(ctx context.Context, request *publicv2.ReconcileStartOperationRequest) (*publicv2.LookupOperationResponse, error) {
	c := p.startReconciliationClient()
	if c == nil {
		return nil, provider.ErrIncompatible
	}
	return callV2(ctx, c, startReconciliationMethod, request, true, 10*time.Second, c.operationV2.ReconcileStartOperation)
}

func (p v2Port) ListRunTimelineItems(ctx context.Context, request *publicv2.ListRunTimelineItemsRequest) (*publicv2.ListRunTimelineItemsResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	startNS := p.g.nativeM2D4NowNS()
	response, err := callV2(ctx, c, "ObservationService.ListRunTimelineItems", request, false, 5*time.Second, func(ctx context.Context, q *connect.Request[publicv2.ListRunTimelineItemsRequest]) (*connect.Response[publicv2.ListRunTimelineItemsResponse], error) {
		if err := p.g.nativeTimelineBeforeRead(q.Msg); err != nil {
			return nil, err
		}
		return c.observationV2.ListRunTimelineItems(ctx, q)
	})
	p.g.nativeM2D4ObserveTimeline(request, response, startNS, p.g.nativeM2D4NowNS(), err)
	return response, err
}

func (p v2Port) ListPendingInteractions(ctx context.Context, request *publicv2.ListPendingInteractionsRequest) (*publicv2.ListPendingInteractionsResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	startNS := p.g.nativeM2D4NowNS()
	response, err := callV2(ctx, c, "InteractionService.ListPendingInteractions", request, false, 5*time.Second, c.interactionV2.ListPendingInteractions)
	p.g.nativeM2D4ObservePendingInteractions(request, response, startNS, p.g.nativeM2D4NowNS(), err)
	return response, err
}

func (p v2Port) GetControllerInteraction(ctx context.Context, request *publicv2.GetControllerInteractionRequest) (*publicv2.GetControllerInteractionResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	return callV2(ctx, c, "InteractionService.GetControllerInteraction", request, false, 5*time.Second, c.interactionV2.GetControllerInteraction)
}

func (p v2Port) ResolveInteraction(ctx context.Context, request *publicv2.ResolveInteractionRequest) (*publicv2.ResolveInteractionResponse, error) {
	if request != nil && request.GetAnswer().GetProtectedInput() != nil {
		return nil, provider.ErrIncompatible
	}
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	return callV2(ctx, c, "InteractionService.ResolveInteraction", request, true, 20*time.Second, c.interactionV2.ResolveInteraction)
}

func (p v2Port) InterruptTurn(ctx context.Context, request *publicv2.InterruptTurnRequest) (*publicv2.RunMutationResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	return callV2(ctx, c, "RunService.InterruptTurn", request, true, 10*time.Second, c.runV2.InterruptTurn)
}

func (p v2Port) CloseRun(ctx context.Context, request *publicv2.CloseRunRequest) (*publicv2.RunMutationResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	return callV2(ctx, c, "RunService.CloseRun", request, true, 10*time.Second, c.runV2.CloseRun)
}

func (p v2Port) RecoverRun(ctx context.Context, request *publicv2.RecoverRunRequest) (*publicv2.RunMutationResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	return callV2(ctx, c, "RunService.RecoverRun", request, true, 60*time.Second, c.runV2.RecoverRun)
}

func (p v2Port) ReconcileRun(ctx context.Context, request *publicv2.ReconcileRunRequest) (*publicv2.RunMutationResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	return callV2(ctx, c, "RunService.ReconcileRun", request, true, 60*time.Second, c.runV2.ReconcileRun)
}

// ReleaseWriter is tokenless: callV2 sends once and never manufactures replay identity.
func (p v2Port) ReleaseWriter(ctx context.Context, request *publicv2.ReleaseWriterRequest) (*publicv2.WriterState, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	return callV2(ctx, c, "WriterService.ReleaseWriter", request, true, 15*time.Second, c.writerV2.ReleaseWriter)
}

func (p v2Port) GetWorkspaceWriterStatus(ctx context.Context, request *publicv2.GetWorkspaceWriterStatusRequest) (*publicv2.GetWorkspaceWriterStatusResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	return callV2(ctx, c, "WriterService.GetWorkspaceWriterStatus", request, false, 5*time.Second, c.writerV2.GetWorkspaceWriterStatus)
}

func (p v2Port) GetOrchestratedSession(ctx context.Context, request *publicv2.GetOrchestratedSessionRequest) (*publicv2.GetOrchestratedSessionResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	startNS := p.g.nativeM2D4NowNS()
	response, err := callV2(ctx, c, "OrchestrationService.GetOrchestratedSession", request, false, 5*time.Second, c.orchestrationV2.GetOrchestratedSession)
	p.g.nativeM2D4ObserveUnary("OrchestrationService.GetOrchestratedSession", request.GetRootRun().GetRunId(), startNS, p.g.nativeM2D4NowNS(), err)
	return response, err
}

func (p v2Port) GetArtifact(ctx context.Context, request *publicv2.GetArtifactRequest) (*publicv2.GetArtifactResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	return callV2(ctx, c, "ArtifactService.GetArtifact", request, false, 5*time.Second, c.artifactV2.GetArtifact)
}

func (p v2Port) ReadArtifactChunk(ctx context.Context, request *publicv2.ReadArtifactChunkRequest) (*publicv2.ReadArtifactChunkResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	return callV2(ctx, c, "ArtifactService.ReadArtifactChunk", request, false, 5*time.Second, c.artifactV2.ReadArtifactChunk)
}

func (p v2Port) VerifyController(ctx context.Context, request *publicv2.VerifyControllerRequest) (*publicv2.VerifyControllerResponse, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	return callV2(ctx, c, "ControllerService.VerifyController", request, false, 5*time.Second, c.controllerV2.VerifyController)
}

type eventStreamV2 struct {
	gateway *Gateway
	runID   string
	stream  *connect.ServerStreamForClient[publicv2.RunEventEnvelope]
	client  *client
	cancel  context.CancelFunc
	release func()
	once    sync.Once
}

func (s *eventStreamV2) Receive() (*publicv2.RunEventEnvelope, error) {
	if s.stream.Receive() {
		message := s.stream.Msg()
		if err := s.client.responseV2(message, 2); err != nil {
			_ = s.Close()
			return nil, err
		}
		s.gateway.nativeM2D4StreamEvent(s.runID, message)
		return message, nil
	}
	err := s.stream.Err()
	_ = s.Close()
	if err == nil {
		err = io.EOF
	}
	return nil, err
}

func (s *eventStreamV2) Close() error {
	var err error
	s.once.Do(func() { s.cancel(); err = s.stream.Close(); s.release() })
	return err
}

func (p v2Port) WatchRunEvents(ctx context.Context, request *publicv2.WatchRunEventsRequest) (provider.EventStreamV2, error) {
	c, err := p.g.client()
	if err != nil {
		return nil, err
	}
	select {
	case c.streams <- struct{}{}:
	default:
		return nil, ErrReadBudget
	}
	release := func() { <-c.streams }
	copy, err := requestCopyV2(c, request, 2)
	if err != nil {
		release()
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(c.lifetime, cancel)
	stream, err := c.observationV2.WatchRunEvents(ctx, connect.NewRequest(copy))
	if err != nil {
		stop()
		cancel()
		release()
		return nil, err
	}
	runID := request.GetRun().GetRunId()
	p.g.nativeM2D4StreamOpened(runID)
	return &eventStreamV2{gateway: p.g, runID: runID, stream: stream, client: c, cancel: cancel, release: func() { p.g.nativeM2D4StreamClosed(runID); stop(); release() }}, nil
}
