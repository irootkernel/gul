package api

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	rpc "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/engine"
)

func TestV2EmptyTextSaveRetainsAttachmentsUntilExplicitDiscard(t *testing.T) {
	f, _ := readFixture(t)
	a := engine.Attachment{ID: "shared", MediaType: "image/jpeg", ByteLength: 1, SHA256: strings.Repeat("a", 64), RelativeName: "shared.jpg"}
	d, _, err := f.store.Engine().StageDraftAttachment(t.Context(), "owner", "v2-session", 0, a)
	if err != nil {
		t.Fatal(err)
	}
	token, csrf := loginFixture(t, f, "")
	sessions := rpc.NewSessionServiceClient(f.server.Client(), f.server.URL)
	saved, err := sessions.SaveDraft(t.Context(), authHeaders(f, &v2.SaveDraftRequest{SessionId: "v2-session", ExpectedRevision: d.Revision, Content: ""}, token, csrf))
	if err != nil || len(saved.Msg.Attachments) != 1 {
		t.Fatal("empty text silently discarded attachments", saved, err)
	}
	files := rpc.NewFileServiceClient(f.server.Client(), f.server.URL)
	discarded, err := files.DiscardAttachment(t.Context(), authHeaders(f, &v2.DiscardAttachmentRequest{SessionId: "v2-session", ExpectedRevision: saved.Msg.Revision, AttachmentId: "shared"}, token, csrf))
	if err != nil || len(discarded.Msg.Attachments) != 0 {
		t.Fatal(discarded, err)
	}
}
func TestV2AttachmentAndResultRoutesKeepAuthenticationBoundary(t *testing.T) {
	f, _ := readFixture(t)
	token, csrf := loginFixture(t, f, "")
	files := rpc.NewFileServiceClient(f.server.Client(), f.server.URL)
	results := rpc.NewConversationServiceClient(f.server.Client(), f.server.URL)
	assertAuth := func(err error) {
		t.Helper()
		if code := connect.CodeOf(err); code != connect.CodeUnauthenticated && code != connect.CodePermissionDenied {
			t.Fatal("expected authentication/CSRF denial, got", code, err)
		}
	}
	for _, creds := range [][2]string{{"", csrf}, {token, ""}} {
		if _, err := files.StageAttachment(t.Context(), authHeaders(f, &v2.StageAttachmentRequest{SessionId: "v2-session", Jpeg: []byte("private")}, creds[0], creds[1])); err == nil {
			t.Fatal("stage auth bypass")
		} else {
			assertAuth(err)
		}
		if _, err := files.DiscardAttachment(t.Context(), authHeaders(f, &v2.DiscardAttachmentRequest{SessionId: "v2-session", AttachmentId: "private"}, creds[0], creds[1])); err == nil {
			t.Fatal("discard auth bypass")
		} else {
			assertAuth(err)
		}
		if _, err := results.ListResults(t.Context(), authHeaders(f, &v2.ListResultsRequest{SessionId: "v2-session"}, creds[0], creds[1])); err == nil {
			t.Fatal("results auth bypass")
		} else {
			assertAuth(err)
		}
		if _, err := results.ReadResultChunk(t.Context(), authHeaders(f, &v2.ReadResultChunkRequest{SessionId: "v2-session"}, creds[0], creds[1])); err == nil {
			t.Fatal("result bytes auth bypass")
		} else {
			assertAuth(err)
		}
	}
}
func TestV2AttachmentTransportAcceptsFourMiBAndRejectsLarger(t *testing.T) {
	f, e := readFixture(t)
	parent, err := os.MkdirTemp("/tmp", "gul-t8-stage-api-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(parent) })
	parent, err = filepath.EvalSymlinks(parent)
	if err != nil {
		t.Fatal(err)
	}
	e.V2Store = engine.V2WriteStore{Root: filepath.Join(parent, "private-stage")}
	token, csrf := loginFixture(t, f, "")
	files := rpc.NewFileServiceClient(f.server.Client(), f.server.URL)
	var jpegBytes bytes.Buffer
	if err := jpeg.Encode(&jpegBytes, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, 4194304)
	copy(data, jpegBytes.Bytes())
	res, err := files.StageAttachment(t.Context(), authHeaders(f, &v2.StageAttachmentRequest{SessionId: "v2-session", Jpeg: data}, token, csrf))
	if err != nil || res.Msg.Conflict || len(res.Msg.Attachments) != 1 {
		t.Fatal("4MiB image rejected by transport", err)
	}
	got := res.Msg.Attachments[0]
	if got.ByteLength != uint64(len(data)) || got.Sha256 != fmt.Sprintf("%x", sha256.Sum256(data)) {
		t.Fatal("bad content binding")
	}
	draft, err := e.GetDraft(t.Context(), "owner", "v2-session")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.V2Store.VerifyAttachment(draft.Attachments[0]); err != nil {
		t.Fatal("private bytes unavailable", err)
	}
	if _, err := files.StageAttachment(t.Context(), authHeaders(f, &v2.StageAttachmentRequest{SessionId: "v2-session", ExpectedRevision: res.Msg.Revision, Jpeg: append(data, 0)}, token, csrf)); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatal("over4MiB accepted", err)
	}
}
