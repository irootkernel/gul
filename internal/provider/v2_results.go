package provider

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"mime"
	"path"
	"strings"
	"unicode/utf8"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
)

func RequiredT8MethodsV2() []string {
	return append(RequiredT2MethodsV2(),
		"OrchestrationService.ListOrchestratedSessionResults",
		"BrokerService.CollectSpecialistTask",
		"GroupService.CollectGroup",
	)
}

type ResultsV2Port interface {
	PublicV2Port
	ListOrchestratedSessionResults(context.Context, *pb.ListOrchestratedSessionResultsRequest) (*pb.ListOrchestratedSessionResultsResponse, error)
	CollectSpecialistTask(context.Context, *pb.CollectSpecialistTaskRequest) (*pb.CollectSpecialistTaskResponse, error)
	CollectGroup(context.Context, *pb.CollectGroupRequest) (*pb.CollectGroupResponse, error)
}

func validResultHash(value string) bool {
	if len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
func ResultDigestValid(value string) bool {
	return strings.HasPrefix(value, "sha256:") && validResultHash(strings.TrimPrefix(value, "sha256:"))
}
func resultID(value string) bool {
	return value != "" && len(value) <= 256 && !strings.ContainsAny(value, "/\\\x00\r\n") && utf8.ValidString(value)
}
func sameResultRun(a, b *pb.RunRef) bool {
	return a != nil && b != nil && proto.Equal(a, b)
}
func resultOwner(b Bound, owner *pb.RunRef) bool {
	return owner != nil && resultID(owner.RunId) && proto.Equal(owner.Workspace, refV2(b).Workspace)
}
func resultBytes(ref *pb.BytesRef) bool {
	return ref != nil && ref.ByteLength <= MaximumOriginal && ResultDigestValid(ref.Sha256)
}

// ResultScope preserves typed availability; an unavailable orchestration is not
// an empty successful result collection.
func ResultScope(ctx context.Context, p ResultsV2Port, b Bound) (*pb.ManagedScope, string, error) {
	v, err := p.GetOrchestratedSession(ctx, &pb.GetOrchestratedSessionRequest{RootRun: refV2(b), Controller: carrierV2(b)})
	if err != nil {
		return nil, "", err
	}
	if v == nil || !known(v.ProtoReflect()) || proto.Size(v) > MaximumPage || v.Session == nil ||
		!sameResultRun(v.Session.PrimaryRun, refV2(b)) {
		return nil, "", ErrInvalid
	}
	switch v.Session.Availability {
	case pb.OrchestratedSessionAvailability_ORCHESTRATED_SESSION_AVAILABILITY_UNAVAILABLE:
		return nil, "unavailable", nil
	case pb.OrchestratedSessionAvailability_ORCHESTRATED_SESSION_AVAILABILITY_RECOVERY_REQUIRED:
		return nil, "recovery_required", nil
	case pb.OrchestratedSessionAvailability_ORCHESTRATED_SESSION_AVAILABILITY_AVAILABLE:
		if !resultID(v.Session.SessionId) || v.Session.SourceRevision == 0 || (b.Binding.ProviderSessionID != "" && v.Session.SessionId != b.Binding.ProviderSessionID) {
			return nil, "", ErrInvalid
		}
		return &pb.ManagedScope{RootPrimaryRun: refV2(b), SessionId: v.Session.SessionId}, "available", nil
	default:
		return nil, "", ErrInvalid
	}
}

func ListResultsV2(ctx context.Context, p ResultsV2Port, b Bound, cursor string, limit uint32) (*pb.ListOrchestratedSessionResultsResponse, string, error) {
	if len(cursor) > 4096 || limit == 0 || limit > 100 {
		return nil, "", ErrInvalid
	}
	_, availability, err := ResultScope(ctx, p, b)
	if err != nil || availability != "available" {
		return nil, availability, err
	}
	r := &pb.ListOrchestratedSessionResultsRequest{RootRun: refV2(b), Controller: carrierV2(b), Limit: limit, ProjectionVersion: 2}
	if cursor != "" {
		r.PageCursor = &cursor
	}
	v, err := p.ListOrchestratedSessionResults(ctx, r)
	if err != nil {
		return nil, "", err
	}
	if v == nil || !known(v.ProtoReflect()) || proto.Size(v) > MaximumPage || v.SourceRevision == 0 ||
		v.CapturedAt == nil || v.CapturedAt.CheckValid() != nil || len(v.Items) > int(limit) || len(v.GetNextPageCursor()) > 4096 ||
		(v.GetNextPageCursor() != "" && (v.GetNextPageCursor() == cursor || len(v.Items) == 0)) {
		return nil, "", ErrInvalid
	}
	seen := map[string]bool{}
	var previous uint64
	for _, item := range v.Items {
		if !resultID(item.GetResultId()) || !resultID(item.GetTaskId()) || seen[item.ResultId] ||
			!resultOwner(b, item.SpecialistRun) || item.SpecialistRun.RunId == b.Binding.RunID ||
			!sameResultRun(item.ArtifactOwner, refV2(b)) || item.PublicationOrder <= previous || item.PublicationOrder > v.CapturedPublicationHead ||
			item.Format != pb.OrchestratedResultFormat_ORCHESTRATED_RESULT_FORMAT_UTF8_TEXT ||
			item.PublishedAt == nil || item.PublishedAt.CheckValid() != nil || !validResultHash(item.Sha256) ||
			item.ByteLength > MaximumOriginal || !validResultArtifact(item.Artifact) ||
			item.Artifact.ByteLength != item.ByteLength || item.Artifact.Sha256 != item.Sha256 {
			return nil, "", ErrInvalid
		}
		seen[item.ResultId] = true
		previous = item.PublicationOrder
	}
	return v, availability, nil
}

// PublishedResultContentV2 resolves only the selected authorized publication page.
// Publications are Root-owned final artifacts, not successor CompleteResults.
func PublishedResultContentV2(ctx context.Context, p ResultsV2Port, b Bound, selectedID, cursor string, limit uint32) (*pb.ContentRef, string, error) {
	if !resultID(selectedID) {
		return nil, "", ErrInvalid
	}
	page, availability, err := ListResultsV2(ctx, p, b, cursor, limit)
	if err != nil || page == nil {
		return nil, availability, err
	}
	for _, item := range page.Items {
		if item.ResultId != selectedID {
			continue
		}
		a := item.Artifact
		media, params, mediaErr := mime.ParseMediaType(a.MediaType)
		if a.Kind != pb.ArtifactKind_ARTIFACT_KIND_FINAL_RESPONSE ||
			a.Visibility != pb.ArtifactVisibility_ARTIFACT_VISIBILITY_CONTROLLER_ONLY ||
			mediaErr != nil || media != "text/plain" || (params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) {
			return nil, "", ErrInvalid
		}
		ref := &pb.ContentRef{
			Content:   &pb.BytesRef{ByteLength: item.ByteLength, Sha256: "sha256:" + item.Sha256},
			MediaType: a.MediaType, ArtifactOwner: proto.Clone(item.ArtifactOwner).(*pb.RunRef),
			Representation: &pb.ContentRef_Artifact{Artifact: proto.Clone(a).(*pb.ArtifactRef)},
		}
		if err := ValidateResultContentV2(ref); err != nil {
			return nil, "", err
		}
		return ref, availability, nil
	}
	return nil, availability, nil
}

func CollectResultV2(ctx context.Context, p ResultsV2Port, b Bound, task string) (*pb.CompleteResult, string, error) {
	if !resultID(task) {
		return nil, "", ErrInvalid
	}
	scope, availability, err := ResultScope(ctx, p, b)
	if err != nil || availability != "available" {
		return nil, availability, err
	}
	v, err := p.CollectSpecialistTask(ctx, &pb.CollectSpecialistTaskRequest{Scope: scope, Controller: carrierV2(b), TaskId: task})
	if err != nil {
		return nil, "", err
	}
	if v == nil || !known(v.ProtoReflect()) || proto.Size(v) > MaximumPage || v.Task == nil || v.Task.TaskId != task ||
		v.Identity == nil || !proto.Equal(v.Identity.Scope, scope) || !sameResultRun(v.Identity.RootPrimaryRun, refV2(b)) ||
		!resultOwner(b, v.Identity.SpecialistRun) || v.Identity.Facts == nil || v.Identity.Facts.GetTaskRef() != task ||
		v.Identity.Facts.WorkerRef != v.Task.MemberId || v.Task.Identity == nil {
		return nil, "", ErrInvalid
	}
	if v.Task.Result == nil {
		return nil, "not_yet_available", nil
	}
	result := v.Task.Result
	if err := ValidateCompleteResultV2(result, scope.SessionId); err != nil {
		return nil, "", err
	}
	if result.Identity.Source.TaskRef != task || result.Identity.Source.WorkerRef != v.Task.MemberId ||
		result.Identity.Source.AcceptedTaskDigest != v.Task.AcceptedTaskDigest ||
		result.ResultDigest != v.Identity.Facts.GetResultDigest() || result.ResultId != v.Identity.Facts.GetResultId() ||
		result.Identity.TerminalOutcome != v.Task.Outcome ||
		result.Identity.Source.RoleSnapshotDigest != v.Identity.Facts.RoleSnapshotDigest || result.Identity.Source.AgentConfigurationDigest != v.Identity.Facts.AgentConfigurationDigest ||
		result.Identity.Source.RoleSnapshotDigest != v.Task.Identity.RoleSnapshotDigest || result.Identity.Source.AgentConfigurationDigest != v.Task.Identity.AgentConfigurationDigest {
		return nil, "", ErrInvalid
	}
	return result, availability, nil
}

func CollectResultGroupV2(ctx context.Context, p ResultsV2Port, b Bound, group, cursor string, limit uint32) (*pb.CollectGroupResponse, string, error) {
	if !resultID(group) || len(cursor) > 4096 || limit == 0 || limit > 64 {
		return nil, "", ErrInvalid
	}
	scope, availability, err := ResultScope(ctx, p, b)
	if err != nil || availability != "available" {
		return nil, availability, err
	}
	r := &pb.CollectGroupRequest{Scope: &pb.DelegationScope{Scope: &pb.DelegationScope_Managed{Managed: scope}}, Controller: carrierV2(b), GroupId: group, Limit: limit}
	if cursor != "" {
		r.PageCursor = &cursor
	}
	v, err := p.CollectGroup(ctx, r)
	if err != nil {
		return nil, "", err
	}
	if v == nil || !known(v.ProtoReflect()) || proto.Size(v) > MaximumPage || v.Group == nil ||
		v.Group.GroupId != group || v.Group.SourceRevision == 0 || !ResultDigestValid(v.Group.GroupAssignmentDigest) ||
		v.Group.Assignment == nil || v.Group.Assignment.Schema != "dolgorae.group-assignment/v1" ||
		v.Group.Assignment.ScopeKind != "orchestrated_session" || v.Group.Assignment.ScopeRef != scope.SessionId ||
		len(v.Group.Assignment.Entries) == 0 || len(v.Group.Assignment.Entries) > 64 || len(v.Group.Coverage) > int(limit) ||
		len(v.GetNextPageCursor()) > 4096 || v.GetNextPageCursor() != "" && (cursor == v.GetNextPageCursor() || len(v.Group.Coverage) == 0) {
		return nil, "", ErrInvalid
	}
	entries := map[string]*pb.GroupAssignmentEntry{}
	last := ""
	for _, entry := range v.Group.Assignment.Entries {
		if !resultID(entry.EntryKey) || entry.EntryKey <= last || !ResultDigestValid(entry.RoleSnapshotDigest) ||
			!ResultDigestValid(entry.AgentConfigurationDigest) || !ResultDigestValid(entry.AcceptedTaskDigest) {
			return nil, "", ErrInvalid
		}
		entries[entry.EntryKey] = entry
		last = entry.EntryKey
	}
	sources := map[string]*pb.GroupSource{}
	for _, source := range v.Group.Coverage {
		entry := entries[source.GetEntryKey()]
		if entry == nil || sources[source.EntryKey] != nil || !ValidGroupSourceV2(source) ||
			(source.RoleSnapshotDigest != nil && source.GetRoleSnapshotDigest() != entry.RoleSnapshotDigest) ||
			(source.AgentConfigurationDigest != nil && source.GetAgentConfigurationDigest() != entry.AgentConfigurationDigest) ||
			(source.AcceptedTaskDigest != nil && source.GetAcceptedTaskDigest() != entry.AcceptedTaskDigest) {
			return nil, "", ErrInvalid
		}
		sources[source.EntryKey] = source
	}
	seen := map[string]bool{}
	for _, result := range v.Results {
		if err := ValidateCompleteResultV2(result, scope.SessionId); err != nil || seen[result.GetResultId()] {
			return nil, "", ErrInvalid
		}
		seen[result.ResultId] = true
		found := false
		for _, source := range sources {
			if source.GetTaskRef() == result.Identity.Source.TaskRef && source.GetWorkerRef() == result.Identity.Source.WorkerRef &&
				source.GetResultDigest() == result.ResultDigest && source.State == result.Identity.TerminalOutcome &&
				source.GetRoleSnapshotDigest() == result.Identity.Source.RoleSnapshotDigest && source.GetAgentConfigurationDigest() == result.Identity.Source.AgentConfigurationDigest && source.GetAcceptedTaskDigest() == result.Identity.Source.AcceptedTaskDigest {
				found = true
				break
			}
		}
		if !found {
			return nil, "", ErrInvalid
		}
	}
	if v.SourceManifest != nil {
		if err := ValidateResultContentV2(v.SourceManifest); err != nil {
			return nil, "", err
		}
	}
	return v, availability, nil
}

func ValidGroupSourceV2(s *pb.GroupSource) bool {
	if s == nil || !resultID(s.EntryKey) || !known(s.ProtoReflect()) || s.State < pb.TaskOutcome_TASK_OUTCOME_COMPLETED || s.State > pb.TaskOutcome_TASK_OUTCOME_MISSING {
		return false
	}
	for _, v := range []*string{s.WorkerRef, s.TaskRef} {
		if v != nil && !resultID(*v) {
			return false
		}
	}
	for _, v := range []*string{s.RoleSnapshotDigest, s.AgentConfigurationDigest, s.AcceptedTaskDigest, s.ResultDigest} {
		if v != nil && !ResultDigestValid(*v) {
			return false
		}
	}
	if s.State == pb.TaskOutcome_TASK_OUTCOME_UNKNOWN || s.State == pb.TaskOutcome_TASK_OUTCOME_MISSING {
		return s.ResultDigest == nil
	}
	return s.ResultDigest != nil && s.WorkerRef != nil && s.TaskRef != nil
}

func ValidateCompleteResultV2(r *pb.CompleteResult, scope string) error {
	if r == nil || !known(r.ProtoReflect()) || !resultID(r.ResultId) || !ResultDigestValid(r.ResultDigest) || r.Identity == nil ||
		r.Identity.Schema != "dolgorae.complete-result/v1" || r.Identity.Source == nil {
		return ErrInvalid
	}
	i, s := r.Identity, r.Identity.Source
	if s.ScopeKind != "orchestrated_session" || s.ScopeRef != scope || !resultID(s.WorkerRef) || !resultID(s.TaskRef) ||
		!ResultDigestValid(s.RoleSnapshotDigest) || !ResultDigestValid(s.AgentConfigurationDigest) || !ResultDigestValid(s.AcceptedTaskDigest) ||
		i.TerminalOutcome < pb.TaskOutcome_TASK_OUTCOME_COMPLETED || i.TerminalOutcome > pb.TaskOutcome_TASK_OUTCOME_EXPIRED ||
		len(i.Changes) > 4096 || len(i.Attachments) > 4096 {
		return ErrInvalid
	}
	pairs := [][2]*pb.BytesRef{{i.FinalResponse, r.GetFinalResponse().GetContent()}, {i.StructuredOutput, r.GetStructuredOutput().GetContent()}}
	for _, pair := range pairs {
		if !proto.Equal(pair[0], pair[1]) {
			return ErrInvalid
		}
	}
	for _, c := range []*pb.ContentRef{r.FinalResponse, r.StructuredOutput} {
		if c != nil {
			if err := ValidateResultContentV2(c); err != nil {
				return err
			}
		}
	}
	var refs []*pb.BytesRef
	for _, change := range i.Changes {
		if change == nil || change.Kind < pb.AcceptedChangeKind_ACCEPTED_CHANGE_KIND_ADD || change.Kind > pb.AcceptedChangeKind_ACCEPTED_CHANGE_KIND_RENAME || !safeResultPath(change.Path) ||
			change.OldPath != nil && !safeResultPath(change.GetOldPath()) {
			return ErrInvalid
		}
		for _, ref := range []*pb.BytesRef{change.Before, change.After} {
			if ref != nil {
				refs = append(refs, ref)
			}
		}
	}
	if len(refs) != len(r.ChangeContents) || len(i.Attachments) != len(r.AttachmentContents) {
		return ErrInvalid
	}
	for n, c := range r.ChangeContents {
		if err := ValidateResultContentV2(c); err != nil || !proto.Equal(refs[n], c.GetContent()) {
			return ErrInvalid
		}
	}
	for n, c := range r.AttachmentContents {
		if err := ValidateResultContentV2(c); err != nil || !proto.Equal(i.Attachments[n].GetContent(), c.GetContent()) {
			return ErrInvalid
		}
	}
	return nil
}
func safeResultPath(p string) bool {
	if p == "" || len(p) > 4096 || !utf8.ValidString(p) || strings.ContainsAny(p, "\x00\\") || path.IsAbs(p) || path.Clean(p) != p || p == ".." || strings.HasPrefix(p, "../") {
		return false
	}
	for _, part := range strings.Split(strings.ToLower(p), "/") {
		if part == ".dolgorae" {
			return false
		}
	}
	return true
}
func validResultArtifact(a *pb.ArtifactRef) bool {
	return a != nil && resultID(a.ArtifactId) && a.Kind >= pb.ArtifactKind_ARTIFACT_KIND_FILE_CHANGE_DIFF &&
		a.Kind <= pb.ArtifactKind_ARTIFACT_KIND_FINAL_RESPONSE && a.Visibility >= pb.ArtifactVisibility_ARTIFACT_VISIBILITY_OBSERVER &&
		a.Visibility <= pb.ArtifactVisibility_ARTIFACT_VISIBILITY_CONTROLLER_ONLY && resultBytes(&pb.BytesRef{ByteLength: a.ByteLength, Sha256: "sha256:" + a.Sha256})
}
func ValidateResultContentV2(c *pb.ContentRef) error {
	if c == nil || !known(c.ProtoReflect()) || !resultBytes(c.Content) || c.MediaType == "" || len(c.MediaType) > 256 {
		return ErrInvalid
	}
	switch v := c.Representation.(type) {
	case *pb.ContentRef_InlineBytes:
		sum := sha256.Sum256(v.InlineBytes)
		if len(v.InlineBytes) > 1<<20 || uint64(len(v.InlineBytes)) != c.Content.ByteLength || "sha256:"+hex.EncodeToString(sum[:]) != c.Content.Sha256 {
			return ErrInvalid
		}
	case *pb.ContentRef_Artifact:
		if !validResultArtifact(v.Artifact) || v.Artifact.ByteLength != c.Content.ByteLength || "sha256:"+v.Artifact.Sha256 != c.Content.Sha256 {
			return ErrInvalid
		}
	case *pb.ContentRef_Unavailable:
		if v.Unavailable == nil || v.Unavailable.Reason == "" || v.Unavailable.ObservedByteLength != c.Content.ByteLength || "sha256:"+v.Unavailable.Sha256 != c.Content.Sha256 {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return nil
}
func ResultContentsV2(r *pb.CompleteResult) map[string]*pb.ContentRef {
	out := map[string]*pb.ContentRef{}
	if r.FinalResponse != nil {
		out["final"] = r.FinalResponse
	}
	if r.StructuredOutput != nil {
		out["structured"] = r.StructuredOutput
	}
	for n, c := range r.ChangeContents {
		out[fmt.Sprintf("change:%d", n)] = c
	}
	for n, c := range r.AttachmentContents {
		out[fmt.Sprintf("attachment:%d", n)] = c
	}
	return out
}

// ResultContentOwnerV2 validates the bound Workspace before a content-cache hit.
func ResultContentOwnerV2(b Bound, c *pb.ContentRef) (*pb.RunRef, error) {
	if err := ValidateResultContentV2(c); err != nil {
		return nil, err
	}
	owner := c.ArtifactOwner
	if owner == nil {
		owner = refV2(b)
	}
	if !resultOwner(b, owner) {
		return nil, ErrInvalid
	}
	return owner, nil
}

// ReadResultContentV2 never substitutes the root Run for a returned artifact
// owner. Complete bytes are verified before any slice is released to a browser.
func ReadResultContentV2(ctx context.Context, p PublicV2Port, b Bound, c *pb.ContentRef) ([]byte, error) {
	if err := ValidateResultContentV2(c); err != nil {
		return nil, err
	}
	if inline, ok := c.Representation.(*pb.ContentRef_InlineBytes); ok {
		return bytes.Clone(inline.InlineBytes), nil
	}
	if c.GetUnavailable() != nil {
		return nil, fmt.Errorf("complete result content unavailable")
	}
	owner, err := ResultContentOwnerV2(b, c)
	if err != nil {
		return nil, err
	}
	a := c.GetArtifact()
	meta, err := p.GetArtifact(ctx, &pb.GetArtifactRequest{Run: owner, Controller: carrierV2(b), ArtifactId: a.ArtifactId})
	if err != nil {
		return nil, err
	}
	if meta == nil || !known(meta.ProtoReflect()) || meta.Artifact == nil || !proto.Equal(a, meta.Artifact) || meta.MaximumChunkSize == 0 || meta.Artifact.MediaType != c.MediaType {
		return nil, ErrInvalid
	}
	out := make([]byte, 0, c.Content.ByteLength)
	chunkSize := min(meta.MaximumChunkSize, uint32(MaximumInline))
	for offset := uint64(0); offset < c.Content.ByteLength; {
		v, err := p.ReadArtifactChunk(ctx, &pb.ReadArtifactChunkRequest{Run: owner, Controller: carrierV2(b), ArtifactId: a.ArtifactId, Offset: offset, Length: uint32(min(uint64(chunkSize), c.Content.ByteLength-offset))})
		if err != nil {
			clear(out)
			return nil, err
		}
		if v == nil || !known(v.ProtoReflect()) || v.ArtifactId != a.ArtifactId || v.Offset != offset || len(v.Data) == 0 ||
			v.Length != uint32(len(v.Data)) || v.Length > chunkSize || v.TotalByteLength != c.Content.ByteLength || "sha256:"+v.Sha256 != c.Content.Sha256 ||
			uint64(len(v.Data)) > c.Content.ByteLength-offset || v.Eof != (offset+uint64(len(v.Data)) == c.Content.ByteLength) {
			clear(out)
			return nil, ErrInvalid
		}
		out = append(out, v.Data...)
		offset += uint64(len(v.Data))
	}
	sum := sha256.Sum256(out)
	if uint64(len(out)) != c.Content.ByteLength || "sha256:"+hex.EncodeToString(sum[:]) != c.Content.Sha256 {
		clear(out)
		return nil, ErrInvalid
	}
	return out, nil
}
