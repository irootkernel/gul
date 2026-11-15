package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
)

func resultDocument(r *pb.CompleteResult, task, availability string) (*v2.ResultDocument, error) {
	out := &v2.ResultDocument{TaskId: task, Availability: availability}
	if r == nil {
		return out, nil
	}
	identity, err := (protojson.MarshalOptions{UseProtoNames: true, EmitUnpopulated: true}).Marshal(r.Identity)
	if err != nil {
		return nil, provider.ErrInvalid
	}
	out.ResultId, out.ResultDigest, out.IdentityJson = r.ResultId, r.ResultDigest, string(identity)
	contents := provider.ResultContentsV2(r)
	keys := make([]string, 0, len(contents))
	for key := range contents {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		c := contents[key]
		available := "available"
		if c.GetUnavailable() != nil {
			available = "unavailable"
		}
		out.Contents = append(out.Contents, &v2.ResultContent{Selector: key, MediaType: c.MediaType, ByteLength: c.Content.ByteLength, Sha256: strings.TrimPrefix(c.Content.Sha256, "sha256:"), Availability: available})
	}
	return out, nil
}

func (h *ReadHandler) ListResults(ctx context.Context, r *connect.Request[v2.ListResultsRequest]) (*connect.Response[v2.ListResultsResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	limit := r.Msg.Limit
	if limit == 0 {
		limit = 50
	}
	page, availability, err := h.Engine.ListResults(ctx, subject, r.Msg.SessionId, r.Msg.PageCursor, limit)
	if err != nil {
		return nil, readError(err)
	}
	out := &v2.ListResultsResponse{Availability: availability}
	if page != nil {
		out.NextPageCursor, out.SourceRevision, out.PublicationHead = page.GetNextPageCursor(), page.SourceRevision, page.CapturedPublicationHead
		for _, item := range page.Items {
			out.Items = append(out.Items, &v2.SpecialistResult{ResultId: item.ResultId, TaskId: item.TaskId, WorkerRef: item.SpecialistRun.RunId, Role: item.SpecialistRole, PublicationOrder: item.PublicationOrder, ByteLength: item.ByteLength, Sha256: item.Sha256, PublicationPageCursor: r.Msg.PageCursor, PublicationPageLimit: limit})
		}
	}
	return connect.NewResponse(out), nil
}
func (h *ReadHandler) GetResult(ctx context.Context, r *connect.Request[v2.GetResultRequest]) (*connect.Response[v2.ResultDocument], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	result, availability, err := h.Engine.Result(ctx, subject, r.Msg.SessionId, r.Msg.TaskId)
	if err != nil {
		return nil, readError(err)
	}
	out, err := resultDocument(result, r.Msg.TaskId, availability)
	if err != nil {
		return nil, readError(err)
	}
	return connect.NewResponse(out), nil
}
func (h *ReadHandler) GetResultGroup(ctx context.Context, r *connect.Request[v2.GetResultGroupRequest]) (*connect.Response[v2.ResultGroupDocument], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	limit := r.Msg.Limit
	if limit == 0 {
		limit = 20
	}
	page, availability, err := h.Engine.ResultGroup(ctx, subject, r.Msg.SessionId, r.Msg.GroupId, r.Msg.PageCursor, limit)
	if err != nil {
		return nil, readError(err)
	}
	out := &v2.ResultGroupDocument{GroupId: r.Msg.GroupId, Availability: availability}
	if page != nil {
		g := page.Group
		out.GroupId, out.GroupAssignmentDigest, out.SourceRevision, out.NextPageCursor = g.GroupId, g.GroupAssignmentDigest, g.SourceRevision, page.GetNextPageCursor()
		out.AssignmentJson, err = publicResultJSON(g.Assignment)
		if err != nil {
			return nil, readError(err)
		}
		coverage := make([]string, 0, len(g.Coverage))
		for _, row := range g.Coverage {
			encoded, err := publicResultJSON(row)
			if err != nil {
				return nil, readError(err)
			}
			coverage = append(coverage, encoded)
		}
		out.CoverageJson = "[" + strings.Join(coverage, ",") + "]"
		for _, result := range page.Results {
			doc, err := resultDocument(result, result.Identity.Source.TaskRef, "available")
			if err != nil {
				return nil, readError(err)
			}
			out.Results = append(out.Results, doc)
		}
	}
	return connect.NewResponse(out), nil
}
func publicResultJSON(m interface{ ProtoReflect() protoreflect.Message }) (string, error) {
	data, err := (protojson.MarshalOptions{UseProtoNames: true, EmitUnpopulated: true}).Marshal(m)
	if err != nil {
		return "", provider.ErrInvalid
	}
	return string(data), nil
}
func (h *ReadHandler) GetMergedResult(ctx context.Context, r *connect.Request[v2.GetMergedResultRequest]) (*connect.Response[v2.MergedResultDocument], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	ref, data, err := h.Engine.MergedResult(ctx, subject, r.Msg.SessionId, r.Msg.ArtifactId)
	if err != nil {
		return nil, readError(err)
	}
	defer clear(data)
	out := &v2.MergedResultDocument{ArtifactId: r.Msg.ArtifactId, ByteLength: ref.Content.ByteLength, Sha256: strings.TrimPrefix(ref.Content.Sha256, "sha256:"), MediaType: ref.MediaType, Availability: "available"}
	out.CheckedMergedBody = provider.CheckedMergedOutputJSON(data)
	if out.CheckedMergedBody {
		out.MergedJson = string(data)
	}
	return connect.NewResponse(out), nil
}
func (h *ReadHandler) ReadResultChunk(ctx context.Context, r *connect.Request[v2.ReadResultChunkRequest]) (*connect.Response[v2.ReadResultChunkResponse], error) {
	subject, err := h.access(ctx)
	if err != nil {
		return nil, err
	}
	q := r.Msg
	if !engine.ValidResultChunkRequest(q.Offset, q.Length, q.ExpectedByteLength, q.ExpectedSha256) || len(q.Selector) > 128 || len(q.SourceId) > 256 || len(q.ResultId) > 256 {
		return nil, readError(engine.ErrInvalid)
	}
	var data []byte
	if q.Kind == "publication" {
		if q.SourceId == "" || q.SourceId != q.ResultId || q.Selector != "final" ||
			len(q.PublicationPageCursor) > 4096 || q.PublicationPageLimit == 0 || q.PublicationPageLimit > 100 {
			return nil, readError(engine.ErrInvalid)
		}
		data, err = h.Engine.PublishedResultBytes(ctx, subject, q.SessionId, q.ResultId, q.PublicationPageCursor, q.PublicationPageLimit)
	} else {
		if q.PublicationPageCursor != "" || q.PublicationPageLimit != 0 {
			return nil, readError(engine.ErrInvalid)
		}
		data, err = h.Engine.ResultBytes(ctx, subject, q.SessionId, q.Kind, q.SourceId, q.ResultId, q.Selector)
	}
	if err != nil {
		return nil, readError(err)
	}
	defer clear(data)
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	if uint64(len(data)) != q.ExpectedByteLength || hash != q.ExpectedSha256 {
		return nil, readError(engine.ErrConflict)
	}
	end := min(q.Offset+uint64(q.Length), uint64(len(data)))
	out := &v2.ReadResultChunkResponse{Data: append([]byte(nil), data[q.Offset:end]...), Offset: q.Offset, TotalByteLength: uint64(len(data)), Sha256: hash, Eof: end == uint64(len(data))}
	return connect.NewResponse(out), nil
}
