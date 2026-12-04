package router

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

func TestNativeUploadRecoversLostAckAcrossRangePages(t *testing.T) {
	const relative = "nested/index.html"
	const producerPath = "/api/v1/uploads/" + consoleID
	for _, scenario := range []string{"confirmed", "cursor cycle", "wrong path", "wrong digest"} {
		t.Run(scenario, func(t *testing.T) {
			var puts, pages atomic.Int32
			conn := haeryongRouterFixture(t, func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Query().Get("path") != relative {
					t.Errorf("relative path binding lost: %s", req.URL.RawQuery)
				}
				switch req.Method + " " + req.URL.Path {
				case "PUT " + producerPath + "/entries":
					puts.Add(1)
					raw, err := io.ReadAll(req.Body)
					if err != nil || string(raw) != "end" || req.Header.Get(uploadOffset) != "3" {
						t.Errorf("original chunk: %q, %v", raw, err)
					}
					conn, _, err := http.NewResponseController(w).Hijack()
					if err != nil {
						t.Errorf("drop chunk acknowledgment: %v", err)
						return
					}
					_ = conn.Close()
				case "GET " + producerPath + "/ranges":
					page := pages.Add(1)
					cursor := req.URL.Query().Get("cursor")
					var row map[string]any
					var next any
					if page == 1 {
						if cursor != "" {
							t.Errorf("first page cursor: %q", cursor)
						}
						row = map[string]any{"offset": "0", "byte_size": "3", "bytes_sha256": strings.Repeat("a", 64)}
						next = "page2"
					} else {
						if page != 2 || cursor != "page2" {
							t.Errorf("unexpected range page %d cursor %q", page, cursor)
						}
						row = map[string]any{"offset": "3", "byte_size": "3",
							"bytes_sha256": "361e48d0308f20e32dba5fb56328baf18d72ef0ccb43b84f5c262d2a6a1fc6c8"}
						switch scenario {
						case "cursor cycle":
							next = "page2"
						case "wrong path":
							row["path"] = "another.html"
						case "wrong digest":
							row["bytes_sha256"] = strings.Repeat("f", 64)
						}
					}
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(map[string]any{"request_id": "k2", "data": map[string]any{"items": []any{row}, "next_cursor": next}})
				default:
					t.Errorf("unexpected K2 call %s %s", req.Method, req.URL.Path)
					http.NotFound(w, req)
				}
			}, "features.resumable_uploads", "features.atomic_import")
			client, err := serviceclient.Connect(t.Context(), conn)
			if err != nil {
				t.Fatal(err)
			}
			defer client.CloseIdleConnections()
			routes := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
				return Target{Registration: conn.Tool, Service: client, Policies: HaeryongLibraryPolicies()}, nil
			})
			library, failure := routes.OpenNativeLibrary(t.Context(), access(Desktop, time.Time{}), "", true)
			if failure != nil {
				t.Fatalf("open transfer library: %+v", failure)
			}
			upload := NativeUpload{ID: consoleID, library: library}
			failure = upload.Put(t.Context(), relative, 3, 6, []byte("end"))
			if scenario == "confirmed" && failure != nil ||
				scenario != "confirmed" && (failure == nil || failure.Error.Code != "OUTCOME_UNKNOWN") ||
				puts.Load() != 1 || pages.Load() != 2 {
				t.Fatalf("range recovery: failure=%+v PUTs=%d pages=%d", failure, puts.Load(), pages.Load())
			}
		})
	}
}
