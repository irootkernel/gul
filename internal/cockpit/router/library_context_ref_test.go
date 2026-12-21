package router

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

func TestHaeryongContextRefQueryValidationFailClosed(t *testing.T) {
	var upstreamHits atomic.Int32
	var lastContextRef string

	reg := haeryongRouterFixture(t, func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch req.URL.Path {
		case "/api/v1/documents", "/api/v1/jobs":
			upstreamHits.Add(1)
			lastContextRef = req.URL.Query().Get("context_ref")
			_, _ = w.Write([]byte(`{"request_id":"fixture","data":{"items":[],"next_cursor":null}}`))
		default:
			t.Errorf("unexpected K2 read %s", req.URL)
			http.NotFound(w, req)
		}
	})
	client, err := serviceclient.Connect(t.Context(), reg)
	if err != nil {
		t.Fatalf("Connect haeryong test server: %v", err)
	}
	defer client.CloseIdleConnections()

	r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{
			Registration: reg.Tool,
			Service:      client,
			Policies:     HaeryongLibraryPolicies(),
		}, nil
	})
	a := access(Local, time.Time{})

	pubRef := "aq:git:repo:" + strings.Repeat("a", 64)
	badRefs := []string{
		"aq:haepari:lock-request:req-1",
		"aq:haepari:grant-id:g-1",
		"not-a-ref",
		"aq:git:repo:../../etc/passwd",
		"aq:git:commit:abc1234", // non-strict short SHA rejected on query filter
	}

	// Both library-documents and get-jobs accept valid public ref and fail closed on private/malformed refs (0 upstream hits).
	for _, op := range []string{"library-documents", "get-jobs"} {
		for _, bad := range badRefs {
			before := upstreamHits.Load()
			_, fail := r.Invoke(t.Context(), a, Input{
				Tool:      domain.ToolHaeryong,
				Operation: op,
				Arguments: Arguments{Query: map[string]string{"context_ref": bad}},
			})
			if fail == nil || fail.Status != http.StatusBadRequest {
				t.Fatalf("%s with bad context_ref %q: got fail=%+v, want 400", op, bad, fail)
			}
			if upstreamHits.Load() != before {
				t.Fatalf("%s forwarded bad context_ref %q upstream", op, bad)
			}
		}

		before := upstreamHits.Load()
		lastContextRef = ""
		_, fail := r.Invoke(t.Context(), a, Input{
			Tool:      domain.ToolHaeryong,
			Operation: op,
			Arguments: Arguments{Query: map[string]string{"context_ref": pubRef}},
		})
		if fail != nil {
			t.Fatalf("%s with valid context_ref failed: %+v", op, fail)
		}
		if upstreamHits.Load() != before+1 || lastContextRef != pubRef {
			t.Fatalf("%s did not forward valid context_ref %q (got %q)", op, pubRef, lastContextRef)
		}
	}
}
