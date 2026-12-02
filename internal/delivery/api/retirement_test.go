package api

import (
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
)

func TestRetiredBrowserV1RoutesAreNotMounted(t *testing.T) {
	f := newAuthFixture(t, true)
	token, csrf := loginFixture(t, f, "")
	for _, path := range []string{
		"/gul.v1.AuthService/GetSession",
		"/gul.v1.RuntimeService/ListRuntimeProfiles",
		"/gul.v1.WorkspacePresentationService/ListWorkspaces",
		"/gul.v1.DirectSessionService/ListDirectSessions",
		"/gul.v1.ArtifactPresentationService/GetMetadata",
		"/gul.v1.InteractionPresentationService/ListPending",
		"/gul.v1.WriterActionService/GetActionState",
		"/gul.v1.FileService/ListDirectory",
		"/gul.v1.ClientEventService/WatchClientEvents",
		"/gul.v1.DiagnosticsService/GetSummary",
	} {
		r, err := http.NewRequest(http.MethodPost, f.server.URL+path, strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Connect-Protocol-Version", "1")
		r.Header.Set("Origin", f.server.URL)
		r.Header.Set(BrowserHeader, "1")
		browserFetchMetadata(r.Header)
		r.Header.Set(CSRFHeader, csrf)
		r.Header.Set("Cookie", SessionCookie+"="+token)
		response, err := f.server.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusNotFound {
			t.Fatal("retired browser route remains mounted", path, response.StatusCode)
		}
	}
	// The retained v2 diagnostic route still works offline through the same
	// authenticated boundary, independently of retired namespaces.
	response, err := gulv2connect.NewDiagnosticsServiceClient(f.server.Client(), f.server.URL).GetSummary(t.Context(), authHeaders(f, &pb.GetSummaryRequest{}, token, csrf))
	if err != nil || !response.Msg.PersistenceReady || response.Msg.ProviderReady {
		t.Fatal("v2 offline diagnostics removed", response, err)
	}
	_, err = gulv2connect.NewDiagnosticsServiceClient(f.server.Client(), f.server.URL).GetSummary(t.Context(), authHeaders(f, &pb.GetSummaryRequest{}, "", csrf))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatal("diagnostic auth bypass", err)
	}
}
