package engine_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
)

type publicationAdmissionPort struct {
	*resultAdmissionPort
	cursor      string
	limit       uint32
	lengthDelta uint64
	revoke      bool
	afterList   func()
}

func (p *publicationAdmissionPort) ListOrchestratedSessionResults(ctx context.Context, q *pb.ListOrchestratedSessionResultsRequest) (*pb.ListOrchestratedSessionResultsResponse, error) {
	p.cursor, p.limit = q.GetPageCursor(), q.Limit
	page, err := p.resultAdmissionPort.ListOrchestratedSessionResults(ctx, q)
	if err != nil {
		return nil, err
	}
	a := page.Items[0].Artifact
	a.MediaType = "text/plain"
	a.ByteLength += p.lengthDelta
	page.Items[0].ByteLength = a.ByteLength
	if p.afterList != nil {
		hook := p.afterList
		p.afterList = nil
		hook()
	}
	return page, nil
}
func (p *publicationAdmissionPort) VerifyController(ctx context.Context, q *pb.VerifyControllerRequest) (*pb.VerifyControllerResponse, error) {
	if p.revoke {
		return nil, errors.New("controller revoked")
	}
	return p.resultAdmissionPort.VerifyController(ctx, q)
}
func TestPublishedBytesNeverUseBrokerAndRevalidateBeforeWarmCache(t *testing.T) {
	e, base, id := resultAdmissionFixture(t)
	p := &publicationAdmissionPort{resultAdmissionPort: base}
	e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	p.omit = "BrokerService.CollectSpecialistTask"
	read := func() ([]byte, error) {
		return e.PublishedResultBytes(t.Context(), "sub-1", id, "result", "original-page", 23)
	}
	if data, err := read(); err != nil || !bytes.Equal(data, p.data) || p.cursor != "original-page" || p.limit != 23 || p.calls["individual"] != 0 {
		t.Fatal(data, err, p.cursor, p.limit, p.calls)
	}
	chunks := p.calls["chunk"]
	if data, err := read(); err != nil || !bytes.Equal(data, p.data) || p.calls["chunk"] != chunks {
		t.Fatal(data, err, p.calls)
	}
	p.lengthDelta = 1
	if data, err := read(); data != nil || !errors.Is(err, provider.ErrInvalid) {
		t.Fatal("warm cache ignored current length", data, err)
	}
	p.lengthDelta = 0
	p.revoke = true
	listed := p.calls["list"]
	if data, err := read(); data != nil || err == nil || p.calls["list"] != listed {
		t.Fatal("revoked Controller used cache", data, err, p.calls)
	}
	p.revoke = false
	p.afterList = func() { p.revoke = true }
	if data, err := read(); data != nil || !errors.Is(err, engine.ErrProviderBlocked) || p.calls["chunk"] != chunks {
		t.Fatal("Controller revoked during listing used warm cache", data, err, p.calls)
	}
	p.revoke = false
	p.afterList = func() { p.server = "B" }
	if data, err := read(); data != nil || !errors.Is(err, provider.ErrResultReadReplaced) || p.calls["chunk"] != chunks {
		t.Fatal("replaced publication used cache", data, err, p.calls)
	}
}
func TestPublishedBytesMissingReferenceAndSelectedMethodFailClosed(t *testing.T) {
	e, base, id := resultAdmissionFixture(t)
	p := &publicationAdmissionPort{resultAdmissionPort: base}
	e.AttachV2(p, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
	if data, err := e.PublishedResultBytes(t.Context(), "sub-1", id, "missing", "", 50); data != nil || !errors.Is(err, engine.ErrNotFound) {
		t.Fatal(data, err)
	}
	p.omit = "OrchestrationService.ListOrchestratedSessionResults"
	listed := p.calls["list"]
	if data, err := e.PublishedResultBytes(t.Context(), "sub-1", id, "result", "", 50); data != nil || !errors.Is(err, engine.ErrResultUnavailable) || p.calls["list"] != listed {
		t.Fatal(data, err, p.calls)
	}
	if p.calls["chunk"] != 0 || p.calls["individual"] != 0 {
		t.Fatal("failed lookup dispatched content or Broker", p.calls)
	}
}
