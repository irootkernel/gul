package serviceclient

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

func TestRenderSessionCleanupBindsBothRouteVariables(t *testing.T) {
	op := contracts.Operation{ID: "close", Method: http.MethodPost, Path: RenderClosePath, Idempotency: "natural"}
	c := &Client{tool: domain.ToolHaeryong, operations: map[string]contracts.Operation{op.ID: op}}
	if !c.AllowsPrincipalCleanup("close", "session_id") {
		t.Fatal("render close fallback was denied")
	}
	params, ok := renderCleanupParams(op, "session_id", RenderHandle("version-one", "session-one"))
	if !ok || !reflect.DeepEqual(params, map[string]string{"id": "version-one", "session_id": "session-one"}) {
		t.Fatalf("cleanup parameters: %v", params)
	}
	if _, ok := renderCleanupParams(op, "session_id", "version/another/session"); ok {
		t.Fatal("unbound journal tuple accepted")
	}
}
