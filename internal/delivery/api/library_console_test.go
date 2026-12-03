package api

import (
	"net/http/httptest"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/fanin"
)

func TestWriteLibrarySSE(t *testing.T) {
	for _, tc := range []struct {
		name, cursor, want string
	}{
		{"event", "broker-cursor", "id: broker-cursor\nevent: library.invalidated\ndata: {}\n\n"},
		{"snapshot", "snapshot-cursor", "id: snapshot-cursor\nevent: library.invalidated\ndata: {}\n\n"},
		{"resync", "resume-cursor", "id: resume-cursor\nevent: resync.required\ndata: {\"reason\":\"resync.required\",\"stream_epoch\":\"\",\"head\":\"\",\"resume_cursor\":\"resume-cursor\"}\n\n"},
		{"event", "malicious\nevent: forged", "event: library.invalidated\ndata: {}\n\n"},
		{"ready", "ignored", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			if err := writeLibrarySSE(recorder, fanin.Frame{Type: tc.name, Cursor: tc.cursor}); err != nil || recorder.Body.String() != tc.want {
				t.Fatalf("frame %q: %v", recorder.Body.String(), err)
			}
		})
	}
}
