package engine

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/provider"
	"google.golang.org/protobuf/proto"
)

var ErrResultUnavailable = errors.New("selected result source unavailable")

func admitResultRead(ctx context.Context, p provider.ResultsV2Port, methods ...string) (context.Context, error) {
	caps, err := p.GetCapabilities(ctx, &pb.GetCapabilitiesRequest{MinimumProtocolVersion: 2, MaximumProtocolVersion: 2})
	if err != nil {
		return ctx, err
	}
	if err := provider.CheckResultReadInstance(ctx, caps.GetContext().GetServerInstanceId()); err != nil {
		return ctx, err
	}
	if err := provider.ValidateCapabilitiesV2(caps, provider.RequiredT2MethodsV2()...); err != nil {
		return ctx, err
	}
	for _, method := range methods {
		if !slices.Contains(caps.SupportedMethods, method) {
			return ctx, ErrResultUnavailable
		}
	}
	return provider.ResultReadContext(ctx, caps.Context.ServerInstanceId), nil
}

func (e *Engine) resultBound(ctx context.Context, subject, id string, methods ...string) (context.Context, provider.Bound, provider.ResultsV2Port, error) {
	b, port, _, err := e.operatorBound(ctx, subject, id, true)
	if err != nil {
		return ctx, provider.Bound{}, nil, err
	}
	p, ok := port.(provider.ResultsV2Port)
	if !ok {
		return ctx, provider.Bound{}, nil, errNotReady
	}
	ctx, err = admitResultRead(ctx, p, methods...)
	if err != nil {
		return ctx, provider.Bound{}, nil, err
	}
	if err := verifyOperator(ctx, p, b); err != nil {
		return ctx, provider.Bound{}, nil, err
	}
	return ctx, b, p, nil
}

func (e *Engine) ListResults(ctx context.Context, subject, id, cursor string, limit uint32) (page *pb.ListOrchestratedSessionResultsResponse, availability string, err error) {
	method := "OrchestrationService.ListOrchestratedSessionResults"
	ctx, b, p, err := e.resultBound(ctx, subject, id, method)
	if err != nil {
		return nil, "", err
	}
	defer func() {
		if err == nil {
			_, err = admitResultRead(ctx, p, method)
			if err != nil {
				page, availability = nil, ""
			}
		}
	}()
	return provider.ListResultsV2(ctx, p, b, cursor, limit)
}
func (e *Engine) Result(ctx context.Context, subject, id, task string) (result *pb.CompleteResult, availability string, err error) {
	method := "BrokerService.CollectSpecialistTask"
	ctx, b, p, err := e.resultBound(ctx, subject, id, method)
	if err != nil {
		return nil, "", err
	}
	defer func() {
		if err == nil {
			_, err = admitResultRead(ctx, p, method)
			if err != nil {
				result, availability = nil, ""
			}
		}
	}()
	return provider.CollectResultV2(ctx, p, b, task)
}
func resultGroup(ctx context.Context, p provider.ResultsV2Port, b provider.Bound, group, cursor string, limit uint32) (*pb.CollectGroupResponse, string, error) {
	v, availability, err := provider.CollectResultGroupV2(ctx, p, b, group, cursor, limit)
	if err != nil || v == nil {
		return v, availability, err
	}
	if v.SourceManifest != nil {
		scope := v.Group.Assignment.ScopeRef
		result, err := provider.CompleteResultFromManifestV2(ctx, p, b, v.SourceManifest, scope)
		if err != nil {
			return nil, "", err
		}
		if result != nil {
			found := false
			for _, source := range v.Group.Coverage {
				if source.GetResultDigest() == result.ResultDigest && source.GetTaskRef() == result.Identity.Source.TaskRef &&
					source.GetWorkerRef() == result.Identity.Source.WorkerRef && source.State == result.Identity.TerminalOutcome &&
					source.GetRoleSnapshotDigest() == result.Identity.Source.RoleSnapshotDigest && source.GetAgentConfigurationDigest() == result.Identity.Source.AgentConfigurationDigest && source.GetAcceptedTaskDigest() == result.Identity.Source.AcceptedTaskDigest {
					found = true
					break
				}
			}
			if !found {
				return nil, "", provider.ErrInvalid
			}
			for _, existing := range v.Results {
				if existing.ResultId == result.ResultId {
					return nil, "", provider.ErrInvalid
				}
			}
			v.Results = append(v.Results, result)
		}
	}
	return v, availability, nil
}
func (e *Engine) ResultGroup(ctx context.Context, subject, id, group, cursor string, limit uint32) (page *pb.CollectGroupResponse, availability string, err error) {
	method := "GroupService.CollectGroup"
	ctx, b, p, err := e.resultBound(ctx, subject, id, method)
	if err != nil {
		return nil, "", err
	}
	defer func() {
		if err == nil {
			_, err = admitResultRead(ctx, p, method)
			if err != nil {
				page, availability = nil, ""
			}
		}
	}()
	return resultGroup(ctx, p, b, group, cursor, limit)
}
func mergedReference(ctx context.Context, p provider.ResultsV2Port, b provider.Bound, artifactID string) (*pb.ContentRef, error) {
	if artifactID == "" || len(artifactID) > 256 || strings.ContainsAny(artifactID, "/\\\x00\r\n") {
		return nil, ErrInvalid
	}
	run, controller := operatorRefs(b)
	v, err := p.GetArtifact(ctx, &pb.GetArtifactRequest{Run: run, Controller: controller, ArtifactId: artifactID})
	if err != nil {
		return nil, err
	}
	if v == nil || v.Artifact == nil || v.Artifact.ArtifactId != artifactID || v.MaximumChunkSize == 0 {
		return nil, provider.ErrInvalid
	}
	a := v.Artifact
	c := &pb.ContentRef{Content: &pb.BytesRef{ByteLength: a.ByteLength, Sha256: "sha256:" + a.Sha256}, MediaType: a.MediaType, Representation: &pb.ContentRef_Artifact{Artifact: a}, ArtifactOwner: run}
	if err := provider.ValidateResultContentV2(c); err != nil {
		return nil, err
	}
	return c, nil
}
func (e *Engine) MergedResult(ctx context.Context, subject, id, artifactID string) (ref *pb.ContentRef, data []byte, err error) {
	ctx, b, p, err := e.resultBound(ctx, subject, id)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if err == nil {
			_, err = admitResultRead(ctx, p)
			if err != nil {
				ref, data = nil, nil
			}
		}
	}()
	ref, err = mergedReference(ctx, p, b, artifactID)
	if err != nil {
		return nil, nil, err
	}
	if _, err = admitResultRead(ctx, p); err != nil {
		return nil, nil, err
	}
	data, err = e.cachedResultContent(ctx, p, b, subject, id, ref)
	return ref, data, err
}

func (e *Engine) cachedResultContent(ctx context.Context, p provider.ResultsV2Port, b provider.Bound, subject, id string, ref *pb.ContentRef) ([]byte, error) {
	if err := provider.ValidateResultContentV2(ref); err != nil {
		return nil, err
	}
	if ref.GetUnavailable() != nil {
		return nil, fmt.Errorf("result source unavailable")
	}
	if inline, ok := ref.Representation.(*pb.ContentRef_InlineBytes); ok {
		return bytes.Clone(inline.InlineBytes), nil
	}
	owner, err := provider.ResultContentOwnerV2(b, ref)
	if err != nil {
		return nil, err
	}
	// Resolve current authorization/reference before every cache lookup.
	cacheKey := key(subject, id) + "\x00result\x00" + owner.RunId + "\x00" + ref.GetArtifact().GetArtifactId() + "\x00" + ref.Content.Sha256
	cache := &e.originals
	cache.mu.Lock()
	for _, entry := range cache.entries {
		if entry.key == cacheKey {
			if uint64(len(entry.data)) != ref.Content.ByteLength {
				cache.mu.Unlock()
				return nil, provider.ErrInvalid
			}
			data := bytes.Clone(entry.data)
			cache.mu.Unlock()
			return data, nil
		}
	}
	cache.mu.Unlock()
	data, err := provider.ReadResultContentV2(ctx, p, b, ref)
	if err != nil {
		return nil, err
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	for cache.bytes+len(data) > provider.MaximumOriginal || len(cache.entries) >= 1000 {
		if len(cache.entries) == 0 {
			break
		}
		old := cache.entries[0]
		cache.entries = cache.entries[1:]
		cache.bytes -= len(old.data)
		clear(old.data)
	}
	// Concurrent identical reads must not create duplicate cache entries.
	for _, entry := range cache.entries {
		if entry.key == cacheKey {
			if uint64(len(entry.data)) != ref.Content.ByteLength {
				clear(data)
				return nil, provider.ErrInvalid
			}
			return data, nil
		}
	}
	cache.entries = append(cache.entries, cachedOriginal{key: cacheKey, data: bytes.Clone(data)})
	cache.bytes += len(data)
	return data, nil
}

// PublishedResultBytes re-resolves the listed Root-owned artifact before a cache hit.
func (e *Engine) PublishedResultBytes(ctx context.Context, subject, id, resultID, cursor string, limit uint32) (data []byte, err error) {
	const method = "OrchestrationService.ListOrchestratedSessionResults"
	ctx, b, p, err := e.resultBound(ctx, subject, id, method)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err == nil {
			_, err = admitResultRead(ctx, p, method)
			if err != nil {
				clear(data)
				data = nil
			}
		}
	}()
	ref, _, err := provider.PublishedResultContentV2(ctx, p, b, resultID, cursor, limit)
	if err != nil {
		return nil, err
	}
	if ref == nil {
		return nil, ErrNotFound
	}
	// Listing can yield while the binding or Controller is revoked/replaced.
	// Re-resolve both authority and the current channel before using cached bytes.
	currentContext, currentBound, currentPort, err := e.resultBound(ctx, subject, id, method)
	if err != nil {
		return nil, err
	}
	run, carrier := operatorRefs(b)
	currentRun, currentCarrier := operatorRefs(currentBound)
	if !proto.Equal(run, currentRun) || !proto.Equal(carrier, currentCarrier) ||
		b.PrincipalRef != currentBound.PrincipalRef || b.Binding.ProviderSessionID != currentBound.Binding.ProviderSessionID {
		return nil, ErrConflict
	}
	ctx, b, p = currentContext, currentBound, currentPort
	return e.cachedResultContent(ctx, p, b, subject, id, ref)
}

func (e *Engine) ResultBytes(ctx context.Context, subject, id, kind, source, resultID, selector string) (data []byte, err error) {
	var methods []string
	switch kind {
	case "individual":
		methods = []string{"BrokerService.CollectSpecialistTask"}
	case "group":
		methods = []string{"GroupService.CollectGroup"}
	case "merged":
	default:
		return nil, ErrInvalid
	}
	ctx, b, p, err := e.resultBound(ctx, subject, id, methods...)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err == nil {
			_, err = admitResultRead(ctx, p, methods...)
			if err != nil {
				data = nil
			}
		}
	}()
	var ref *pb.ContentRef
	switch kind {
	case "individual":
		r, _, err := provider.CollectResultV2(ctx, p, b, source)
		if err != nil {
			return nil, err
		}
		if r == nil {
			return nil, ErrNotFound
		}
		if r.ResultId != resultID {
			return nil, ErrConflict
		}
		ref = provider.ResultContentsV2(r)[selector]
	case "group":
		cursor := ""
		seen := map[string]bool{}
		var first *pb.GroupProjection
		for pages := 0; pages < 65; pages++ {
			v, _, err := resultGroup(ctx, p, b, source, cursor, 64)
			if err != nil {
				return nil, err
			}
			if v == nil {
				return nil, ErrNotFound
			}
			if first == nil {
				first = proto.Clone(v.Group).(*pb.GroupProjection)
			} else if first.GroupId != v.Group.GroupId ||
				first.SourceRevision != v.Group.SourceRevision || first.GroupAssignmentDigest != v.Group.GroupAssignmentDigest || !proto.Equal(first.Assignment, v.Group.Assignment) {
				return nil, ErrConflict
			}
			for _, r := range v.Results {
				if r.ResultId == resultID {
					ref = provider.ResultContentsV2(r)[selector]
					break
				}
			}
			if ref != nil || v.GetNextPageCursor() == "" {
				break
			}
			cursor = v.GetNextPageCursor()
			if seen[cursor] {
				return nil, provider.ErrInvalid
			}
			seen[cursor] = true
		}
	case "merged":
		if selector != "body" {
			return nil, ErrInvalid
		}
		ref, err = mergedReference(ctx, p, b, source)
		if err != nil {
			return nil, err
		}
	default:
		return nil, ErrInvalid
	}
	if ref == nil {
		return nil, ErrNotFound
	}
	if _, err = admitResultRead(ctx, p, methods...); err != nil {
		return nil, err
	}
	return e.cachedResultContent(ctx, p, b, subject, id, ref)
}

func ValidResultChunkRequest(offset uint64, length uint32, total uint64, hash string) bool {
	if length == 0 || length > provider.MaximumInline || total > provider.MaximumOriginal || offset > total || len(hash) != 64 || hash != strings.ToLower(hash) {
		return false
	}
	_, err := hex.DecodeString(hash)
	return err == nil
}
