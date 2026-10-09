package composition

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	publicv1 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1"
	"github.com/rootkernel/gul/contract/scenario"
	"github.com/rootkernel/gul/internal/storage"
)

type countedReadinessPort struct {
	*scenario.Harness
	calls int
}

func (p *countedReadinessPort) GetCapabilities(ctx context.Context, q *publicv1.GetCapabilitiesRequest) (*publicv1.GetCapabilitiesResponse, error) {
	p.calls++
	return p.Harness.GetCapabilities(ctx, q)
}
func TestCreationAndProductReadinessDoNotProbePerRequest(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(t.Context(), filepath.Join(root, "gul.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Auth().CreateAccount(t.Context(), "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	p := &countedReadinessPort{Harness: scenario.New(time.Now())}
	r := &Runtime{store: db, config: Config{Port: p}, providerReady: true}
	for i := 0; i < 20; i++ {
		if err := r.Ready(t.Context()); err != nil || !r.startReady("owner", "workspace") {
			t.Fatal("accepted readiness lost", err)
		}
	}
	if p.calls != 0 {
		t.Fatal("product gate sent capabilities RPC", p.calls)
	}
	r.providerReady = false
	if r.Ready(t.Context()) == nil || r.startReady("owner", "workspace") {
		t.Fatal("unavailable cached state admitted work")
	}
	r.providerReady = true
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(r.Ready(ctx), context.Canceled) {
		t.Fatal("canceled readiness admitted")
	}
	if r.startReady("foreign", "workspace") {
		t.Fatal("cache bypassed account ownership")
	}
}
