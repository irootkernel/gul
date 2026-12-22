package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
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

func TestLibraryLogicalRedirect(t *testing.T) {
	for _, tc := range []struct{ target, location string }{
		{"/doc-1/ver-2?page=dir%2Fmain.html&page_query=chapter%3D1&page_fragment=section",
			"/cockpit/library/view?document_id=doc-1&page=dir%2Fmain.html&page_fragment=section&page_query=chapter%3D1&version_id=ver-2"},
		{"/doc-1/ver-2?page=..%2Fsecret", ""},
		{"/doc-1/ver-2?page=main.html&page=duplicate.html", ""},
		{"/doc-1/ver-2?page=main.html&page_query=chapter%3D1%26extra%3Dsecret", ""},
		{"/doc-1/ver-2?page=main.html&page_query=chapter%3D1%26chapter%3D2", ""},
		{"/doc-1/ver-2?page=main.html&q=secret", ""},
		{"/doc-1/ver-2?page=main.html&version_id=other", ""},
	} {
		query, err := LibraryLogicalSelection(httptest.NewRequest(http.MethodGet, "https://test"+strings.TrimSuffix(contracts.LibraryLogicalPrefix, "/")+tc.target, nil), "")
		if tc.location == "" && err == nil || tc.location != "" && (err != nil || contracts.LibraryViewPath+"?"+query.Encode() != tc.location) {
			t.Errorf("%s: %v %v", tc.target, query, err)
		}
	}
}

func TestValidLibraryViewQueryAllowsDraftIDExclusive(t *testing.T) {
	const id = "10000000-0000-0000-0000-000000000001"
	const id2 = "10000000-0000-0000-0000-000000000002"
	if !ValidLibraryViewQuery(url.Values{"draft_id": {id}, "page": {"index.html"}}) {
		t.Fatal("valid draft_id query rejected")
	}
	if ValidLibraryViewQuery(url.Values{"draft_id": {id}, "version_id": {id2}, "document_id": {id}}) {
		t.Fatal("mixed draft_id and version_id query accepted")
	}
}
