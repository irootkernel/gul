package engine_test

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

func attachmentJPEG(t *testing.T, width, height int) []byte {
	t.Helper()
	var data bytes.Buffer
	if err := jpeg.Encode(&data, image.NewRGBA(image.Rect(0, 0, width, height)), nil); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}
func TestStageAttachmentVerifiesImageAndKeepsPrivateStablePath(t *testing.T) {
	_, e, p, _, _, store, _ := newV2EngineHarness(t)
	bound := bindEdgeSession(t, e, p)
	id := bound.Session.ID
	draft, err := e.GetDraft(t.Context(), "sub-1", id)
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{[]byte("not jpeg"), attachmentJPEG(t, 2049, 1), make([]byte, 4194305)} {
		if _, err := e.StageAttachment(t.Context(), "sub-1", id, draft.Revision, data, "auto"); err == nil {
			t.Fatal("invalid image staged")
		}
	}
	current, err := e.StageAttachment(t.Context(), "sub-1", id, draft.Revision, attachmentJPEG(t, 20, 10), "auto")
	if err != nil || current.Conflict || len(current.Attachments) != 1 {
		t.Fatal(current, err)
	}
	a := current.Attachments[0]
	path, err := store.VerifyAttachment(a)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	stale, err := e.StageAttachment(t.Context(), "sub-1", id, draft.Revision, attachmentJPEG(t, 10, 10), "auto")
	if err != nil || !stale.Conflict {
		t.Fatal(stale, err)
	}
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(files) != 1 {
		t.Fatal("rejected stage left orphan file", len(files), err)
	}
	if _, err := e.DiscardAttachment(t.Context(), "sub-1", id, current.Revision, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("unreferenced file not removed", err)
	}
}
