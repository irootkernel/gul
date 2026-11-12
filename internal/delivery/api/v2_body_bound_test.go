package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/provider"

	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
)

func TestV2EscapedMaximumDraftAndOversizeWirePreserveState(t *testing.T) {
	f, e := readFixture(t)
	token, csrf := loginFixture(t, f, "")
	post := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, f.server.URL+gulv2connect.SessionServiceSaveDraftProcedure, strings.NewReader(body))
		r.Header.Set("Origin", f.server.URL)
		r.Header.Set(BrowserHeader, "1")
		r.Header.Set(CSRFHeader, csrf)
		r.Header.Set("Cookie", SessionCookie+"="+token)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Connect-Protocol-Version", "1")
		w := httptest.NewRecorder()
		f.server.Config.Handler.ServeHTTP(w, r)
		return w
	}
	body := `{"sessionId":"v2-session","expectedRevision":"0","content":"` + strings.Repeat(`\u0001`, provider.MaximumInline) + `"}`
	if w := post(body); w.Code != http.StatusOK {
		t.Fatal("maximum escaped text refused", w.Code, w.Body.String())
	}
	draft, err := e.GetDraft(t.Context(), "owner", "v2-session")
	if err != nil || draft.Revision != 1 || draft.Content != strings.Repeat("\x01", provider.MaximumInline) {
		t.Fatal("maximum draft did not persist exactly", draft.Revision, err)
	}
	limit := 6*gulv2.MaximumSubmitTextBytes + 4096
	if w := post(`{"unknown":"` + strings.Repeat("x", limit) + `"}`); w.Code != http.StatusTooManyRequests {
		t.Fatal("oversize wire reached handler", w.Code, w.Body.String())
	}
	current, err := e.GetDraft(t.Context(), "owner", "v2-session")
	if err != nil || current.Revision != draft.Revision || current.Content != draft.Content {
		t.Fatal("wire refusal changed draft", current.Revision, err)
	}
}
