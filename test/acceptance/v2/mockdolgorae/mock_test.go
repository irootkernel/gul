package mockdolgorae

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/dolgoraev2"
)

func TestK1ContextFixture(t *testing.T) {
	const ref = "aq:gaori:run:shared"
	root := t.TempDir()
	h := NewK1(root).Handler()
	call := func(handler http.Handler, method, path, body string, header bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if header {
			r.Header.Set("Aquarium-Context", ref)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	var caps dolgoraev2.Capabilities
	if err := json.Unmarshal(call(h, "GET", "/v2/capabilities", "", false).Body.Bytes(), &caps); err != nil || !caps.SupportsContextRefs() || caps.ContextRefs.MaxExportedExternalRefs != 14 {
		t.Fatalf("unexpected fixture capabilities: %+v, %v", caps, err)
	}
	create := func(workspace, parent, contextRef string, header bool) *httptest.ResponseRecorder {
		body, err := json.Marshal(dolgoraev2.CreateSessionRequest{Workspace: workspace, ParentSessionID: parent, ContextRefs: []string{contextRef}})
		if err != nil {
			t.Fatal(err)
		}
		return call(h, "POST", "/v2/sessions", string(body), header)
	}
	if got := create("/first", "", ref, true); got.Code != 400 {
		t.Fatal("fixture accepted an unexpected header")
	}
	if got := create("/first", "", "bad ref", false); got.Code != 400 {
		t.Fatal("fixture accepted an invalid ref")
	}
	for _, w := range []*httptest.ResponseRecorder{
		create("/first", "", ref, false), create("/first", "sess-v2-1", ref, false), create("/second", "sess-v2-1", ref, false),
	} {
		if w.Code != 201 || !strings.Contains(w.Body.String(), `"context_refs":["`+ref+`"]`) {
			t.Fatalf("missing created refs: %d %s", w.Code, w.Body.String())
		}
	}
	w := call(h, "GET", "/v2/sessions?parent_session_id=sess-v2-1&root_session_id=sess-v2-1&status=active&workspace=%2Ffirst&context_ref="+ref, "", false)
	var listed dolgoraev2.ListSessionsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &listed); err != nil || len(listed.Sessions) != 1 || listed.Sessions[0].SessionID != "sess-v2-2" {
		t.Fatalf("filters did not intersect: %+v %v", listed, err)
	}
	legacy := New(root).Handler()
	old := call(legacy, "POST", "/v2/sessions", `{"workspace":"/first"}`, false)
	for _, response := range []*httptest.ResponseRecorder{old, call(legacy, "GET", "/v2/capabilities", "", false), call(legacy, "GET", "/v2/sessions", "", false)} {
		body, err := io.ReadAll(response.Body)
		if err != nil || strings.Contains(string(body), `"context_refs"`) {
			t.Fatalf("legacy field should be absent: %s %v", body, err)
		}
	}
}
