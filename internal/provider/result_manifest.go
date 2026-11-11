package provider

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// StrictResultJSON rejects duplicate keys before typed decoding can lose them.
func StrictResultJSON(data []byte, target any) error {
	if len(data) > MaximumOriginal || !utf8.Valid(data) || !json.Valid(data) {
		return ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var walk func(int) error
	walk = func(depth int) error {
		if depth > 64 {
			return ErrInvalid
		}
		token, err := d.Token()
		if err != nil {
			return ErrInvalid
		}
		switch token {
		case json.Delim('{'):
			seen := map[string]bool{}
			for d.More() {
				k, err := d.Token()
				key, ok := k.(string)
				if err != nil || !ok || seen[key] {
					return ErrInvalid
				}
				seen[key] = true
				if err := walk(depth + 1); err != nil {
					return err
				}
			}
			end, err := d.Token()
			if err != nil || end != json.Delim('}') {
				return ErrInvalid
			}
		case json.Delim('['):
			for d.More() {
				if err := walk(depth + 1); err != nil {
					return err
				}
			}
			end, err := d.Token()
			if err != nil || end != json.Delim(']') {
				return ErrInvalid
			}
		}
		return nil
	}
	if err := walk(0); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return ErrInvalid
	}
	d = json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return ErrInvalid
	}
	return nil
}

type manifestContent struct {
	Content   *pb.BytesRef `json:"content"`
	MediaType string       `json:"media_type"`
	Artifact  *struct {
		ID         string `json:"artifact_id"`
		Kind       string `json:"kind"`
		Visibility string `json:"visibility"`
	} `json:"artifact"`
	Owner *struct {
		Workspace struct {
			Path string `json:"absolute_path"`
			ID   string `json:"expected_workspace_id"`
		} `json:"workspace"`
		RunID string `json:"run_id"`
	} `json:"artifact_owner"`
	Inline      *string `json:"inline_base64"`
	Unavailable *struct {
		Reason string `json:"reason"`
	} `json:"unavailable"`
}

func (m manifestContent) reference() (*pb.ContentRef, error) {
	c := &pb.ContentRef{Content: m.Content, MediaType: m.MediaType}
	count := 0
	if m.Artifact != nil {
		count++
		k, ok := pb.ArtifactKind_value[m.Artifact.Kind]
		if !ok {
			return nil, ErrInvalid
		}
		v, ok := pb.ArtifactVisibility_value[m.Artifact.Visibility]
		if !ok {
			return nil, ErrInvalid
		}
		c.Representation = &pb.ContentRef_Artifact{Artifact: &pb.ArtifactRef{ArtifactId: m.Artifact.ID, Kind: pb.ArtifactKind(k), Visibility: pb.ArtifactVisibility(v), MediaType: m.MediaType, ByteLength: m.Content.GetByteLength(), Sha256: strings.TrimPrefix(m.Content.GetSha256(), "sha256:")}}
	}
	if m.Inline != nil {
		count++
		data, err := base64.StdEncoding.DecodeString(*m.Inline)
		if err != nil {
			return nil, ErrInvalid
		}
		c.Representation = &pb.ContentRef_InlineBytes{InlineBytes: data}
	}
	if m.Unavailable != nil {
		count++
		c.Representation = &pb.ContentRef_Unavailable{Unavailable: &pb.UnavailableContent{Reason: m.Unavailable.Reason, ObservedByteLength: m.Content.GetByteLength(), Sha256: strings.TrimPrefix(m.Content.GetSha256(), "sha256:")}}
	}
	if count != 1 {
		return nil, ErrInvalid
	}
	if m.Owner != nil {
		c.ArtifactOwner = &pb.RunRef{RunId: m.Owner.RunID, Workspace: &pb.WorkspaceRef{AbsolutePath: m.Owner.Workspace.Path, ExpectedWorkspaceId: m.Owner.Workspace.ID}}
	}
	if err := ValidateResultContentV2(c); err != nil {
		return nil, err
	}
	return c, nil
}

type componentManifest struct {
	Schema       string `json:"schema"`
	ResultID     string `json:"result_id"`
	ResultDigest string `json:"result_digest"`
	Identity     struct {
		Content *pb.BytesRef      `json:"content"`
		Chunks  []manifestContent `json:"chunks"`
	} `json:"identity"`
	Pages []manifestContent `json:"component_pages"`
}
type componentManifestPage struct {
	Schema     string `json:"schema"`
	ResultID   string `json:"result_id"`
	Index      uint32 `json:"page_index"`
	Components []struct {
		Selector string          `json:"selector"`
		Content  manifestContent `json:"content_ref"`
	} `json:"components"`
}

func CompleteResultFromManifestV2(ctx context.Context, p PublicV2Port, b Bound, ref *pb.ContentRef, scope string) (*pb.CompleteResult, error) {
	data, err := ReadResultContentV2(ctx, p, b, ref)
	if err != nil {
		return nil, err
	}
	defer clear(data)
	// The earlier coverage-only manifest has no component discovery obligation.
	if len(bytes.TrimSpace(data)) > 0 && bytes.TrimSpace(data)[0] == '[' {
		var coverage []map[string]json.RawMessage
		if err := StrictResultJSON(data, &coverage); err != nil {
			return nil, err
		}
		return nil, nil
	}
	var m componentManifest
	if err := StrictResultJSON(data, &m); err != nil || m.Schema != "dolgorae.result-component-manifest/v1" || !resultID(m.ResultID) ||
		!ResultDigestValid(m.ResultDigest) || !resultBytes(m.Identity.Content) || len(m.Identity.Chunks) == 0 || len(m.Identity.Chunks) > 3 || len(m.Pages) > 4096 {
		return nil, ErrInvalid
	}
	identity := make([]byte, 0, m.Identity.Content.ByteLength)
	for _, chunk := range m.Identity.Chunks {
		c, err := chunk.reference()
		if err != nil {
			return nil, err
		}
		bytes, err := ReadResultContentV2(ctx, p, b, c)
		if err != nil {
			return nil, err
		}
		if uint64(len(identity)+len(bytes)) > m.Identity.Content.ByteLength {
			clear(bytes)
			clear(identity)
			return nil, ErrInvalid
		}
		identity = append(identity, bytes...)
		clear(bytes)
	}
	defer clear(identity)
	sum := sha256.Sum256(identity)
	if uint64(len(identity)) != m.Identity.Content.ByteLength || "sha256:"+hex.EncodeToString(sum[:]) != m.Identity.Content.Sha256 {
		return nil, ErrInvalid
	}
	var object map[string]json.RawMessage
	if err := StrictResultJSON(identity, &object); err != nil {
		return nil, err
	}
	if err := normalizeResultIdentityJSON(object); err != nil {
		return nil, err
	}
	normalized, err := json.Marshal(object)
	if err != nil {
		return nil, ErrInvalid
	}
	result := &pb.CompleteResult{ResultId: m.ResultID, ResultDigest: m.ResultDigest, Identity: &pb.CompleteResultIdentity{}}
	if err := protojson.Unmarshal(normalized, result.Identity); err != nil {
		return nil, ErrInvalid
	}
	components := map[string]*pb.ContentRef{}
	for n, page := range m.Pages {
		c, err := page.reference()
		if err != nil {
			return nil, err
		}
		body, err := ReadResultContentV2(ctx, p, b, c)
		if err != nil {
			return nil, err
		}
		var doc componentManifestPage
		err = StrictResultJSON(body, &doc)
		clear(body)
		if err != nil || doc.Schema != "dolgorae.result-component-manifest-page/v1" || doc.ResultID != m.ResultID || doc.Index != uint32(n) || len(doc.Components) > 256 {
			return nil, ErrInvalid
		}
		for _, component := range doc.Components {
			if components[component.Selector] != nil {
				return nil, ErrInvalid
			}
			c, err := component.Content.reference()
			if err != nil {
				return nil, err
			}
			components[component.Selector] = c
		}
	}
	result.FinalResponse = components["final_response"]
	delete(components, "final_response")
	result.StructuredOutput = components["structured_output"]
	delete(components, "structured_output")
	// Bind selectors and bytes together; equal content never substitutes one
	// provenance link for another.
	for n, change := range result.Identity.Changes {
		for _, side := range []struct {
			name string
			ref  *pb.BytesRef
		}{{"before", change.Before}, {"after", change.After}} {
			if side.ref == nil {
				continue
			}
			key := fmt.Sprintf("change:%d:%s", n, side.name)
			c := components[key]
			if c == nil || !proto.Equal(c.Content, side.ref) {
				return nil, ErrInvalid
			}
			result.ChangeContents = append(result.ChangeContents, c)
			delete(components, key)
		}
	}
	// The checked component publication currently refuses attachments. Do not
	// invent a selector convention for a future producer format.
	if len(result.Identity.Attachments) != 0 {
		return nil, ErrInvalid
	}
	if len(components) != 0 {
		return nil, ErrInvalid
	}
	if err := ValidateCompleteResultV2(result, scope); err != nil {
		return nil, err
	}
	return result, nil
}
func normalizeResultIdentityJSON(object map[string]json.RawMessage) error {
	var outcome string
	if err := json.Unmarshal(object["terminal_outcome"], &outcome); err != nil {
		return ErrInvalid
	}
	values := map[string]string{"completed": "TASK_OUTCOME_COMPLETED", "failed": "TASK_OUTCOME_FAILED", "cancelled": "TASK_OUTCOME_CANCELLED", "expired": "TASK_OUTCOME_EXPIRED"}
	value, ok := values[outcome]
	if !ok {
		return ErrInvalid
	}
	object["terminal_outcome"], _ = json.Marshal(value)
	var changes []map[string]json.RawMessage
	if err := json.Unmarshal(object["changes"], &changes); err != nil {
		return ErrInvalid
	}
	for _, change := range changes {
		var kind string
		if err := json.Unmarshal(change["kind"], &kind); err != nil {
			return ErrInvalid
		}
		value, ok := map[string]string{"add": "ACCEPTED_CHANGE_KIND_ADD", "modify": "ACCEPTED_CHANGE_KIND_MODIFY", "delete": "ACCEPTED_CHANGE_KIND_DELETE", "rename": "ACCEPTED_CHANGE_KIND_RENAME"}[kind]
		if !ok {
			return ErrInvalid
		}
		change["kind"], _ = json.Marshal(value)
	}
	object["changes"], _ = json.Marshal(changes)
	return nil
}
