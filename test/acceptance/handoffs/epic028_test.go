package handoffs_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/handoffs"
)

func TestSorageEPIC028FixtureInvariants(t *testing.T) {
	fx := handoffs.Start(t, handoffs.Options{EnableEPIC028: true})
	client := udsHTTPClient(fx.SocketPath)

	pubRef := "aq:git:repo:" + strings.Repeat("b", 64)
	podwayRef := "aq:podway:session:22222222-2222-4222-8222-222222222222"
	channelRef := "aq:sorage:channel:33333333-3333-4333-8333-333333333333"
	handleCanary := "aq:haepari:lock-request:req-sorage-secret-42"

	doReq := func(method, path, ct string, headers map[string]string, body []byte) (*http.Response, []byte) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, "http://localhost"+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		req.Header.Set("Authorization", "Bearer "+handoffs.StateTokenCanary)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp, raw
	}

	// 1. JSON POST /api/v1/handoffs persists explicit context_refs verbatim (R3-09)
	// while ignoring Aquarium-Context header (R1-28/SVC-009).
	jsonBody, _ := json.Marshal(map[string]any{
		"title":        "EPIC-028 JSON Handoff",
		"summary":      "Tests verbatim context_refs",
		"context_refs": []string{pubRef, channelRef, handleCanary},
	})
	resp, raw := doReq(http.MethodPost, "/api/v1/handoffs", "application/json", map[string]string{
		"Aquarium-Context": podwayRef, // Audit-only: MUST NOT be persisted.
	}, jsonBody)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("JSON handoff create status=%d body=%s", resp.StatusCode, raw)
	}
	var createRes struct {
		Data struct {
			ID          string   `json:"id"`
			ContextRefs []string `json:"context_refs"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &createRes); err != nil {
		t.Fatal(err)
	}
	wantVerbatim := []string{pubRef, channelRef, handleCanary}
	if !slices.Equal(createRes.Data.ContextRefs, wantVerbatim) {
		t.Fatalf("expected verbatim refs %v (excluding audit-only Aquarium-Context), got %v", wantVerbatim, createRes.Data.ContextRefs)
	}

	// 2. Multipart POST /api/v1/handoffs persists explicit context_refs and ignores Aquarium-Context.
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	_ = mw.WriteField("title", "EPIC-028 Multipart Handoff")
	refsJSON, _ := json.Marshal([]string{podwayRef})
	_ = mw.WriteField("context_refs", string(refsJSON))
	fw, _ := mw.CreateFormFile("artifact", "note.md")
	_, _ = fw.Write([]byte("# Multipart artifact\n"))
	_ = mw.Close()
	resp, raw = doReq(http.MethodPost, "/api/v1/handoffs", mw.FormDataContentType(), map[string]string{
		"Aquarium-Context": pubRef,
	}, mpBuf.Bytes())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("multipart handoff create status=%d body=%s", resp.StatusCode, raw)
	}
	var mpRes struct {
		Data struct {
			ContextRefs []string `json:"context_refs"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &mpRes); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(mpRes.Data.ContextRefs, []string{podwayRef}) {
		t.Fatalf("multipart refs = %v, want [%s]", mpRes.Data.ContextRefs, podwayRef)
	}

	// 3. Gul's single Sorage projection strips handleCanary while preserving public refs & channel ref.
	_, detailRaw := doReq(http.MethodGet, "/api/v1/handoffs/"+createRes.Data.ID, "", nil, nil)
	reg := contracts.ReadRegistration{
		Tool:    domain.ToolSorage,
		ID:      "handoff.get",
		Profile: contracts.ProfileSorage,
		Schemas: []string{"sorage.envelope/v1"},
		Remote:  true,
	}
	readRes, err := contracts.DecodeRead(reg, contracts.ReadInput{Body: detailRaw, HTTPStatus: http.StatusOK})
	if err != nil {
		t.Fatalf("DecodeRead(handoff.get): %v", err)
	}
	projected, err := contracts.ProjectRemote(readRes)
	if err != nil {
		t.Fatalf("ProjectRemote(handoff.get): %v", err)
	}
	if strings.Contains(string(projected), "req-sorage-secret-42") || strings.Contains(string(projected), "lock-request") {
		t.Fatalf("Gul projection leaked handle canary: %s", projected)
	}
	var projDoc struct {
		ContextRefs []string `json:"context_refs"`
	}
	if err := json.Unmarshal(projected, &projDoc); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(projDoc.ContextRefs, []string{pubRef, channelRef}) {
		t.Fatalf("projected handoff refs = %v, want [%s %s]", projDoc.ContextRefs, pubRef, channelRef)
	}

	// 4. Memo add: explicit context_refs persisted, Aquarium-Context audit-only,
	// AND D11 idempotency excludes context_refs from payload hash!
	memo1, _ := json.Marshal(map[string]any{
		"projectId":    "11111111-1111-4111-8111-111111111111",
		"title":        "EPIC-028 Memo",
		"body":         "Idempotency invariant body",
		"context_refs": []string{pubRef},
	})
	resp, raw1 := doReq(http.MethodPost, "/api/v1/memos", "application/json", map[string]string{
		"Idempotency-Key":  "idem-epic028-1",
		"Aquarium-Context": podwayRef,
	}, memo1)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("memo.add status=%d body=%s", resp.StatusCode, raw1)
	}
	// Replay same key with different context_refs -> MUST replay cleanly (200 replayed=true), NOT 409!
	memoReplay, _ := json.Marshal(map[string]any{
		"projectId":    "11111111-1111-4111-8111-111111111111",
		"title":        "EPIC-028 Memo",
		"body":         "Idempotency invariant body",
		"context_refs": []string{podwayRef},
	})
	resp, raw2 := doReq(http.MethodPost, "/api/v1/memos", "application/json", map[string]string{
		"Idempotency-Key": "idem-epic028-1",
	}, memoReplay)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw2), `"replayed":true`) {
		t.Fatalf("D11 idempotency replay failed (context_refs must be excluded from hash): status=%d body=%s", resp.StatusCode, raw2)
	}

	// 5. Verify Gul's router.SoragePolicies()["memo.add"] keeps 3-field policy (D56: no context_refs write yet).
	policies := router.SoragePolicies()
	if memoAdd, ok := policies["memo.add"]; !ok {
		t.Fatalf("missing memo.add policy")
	} else if slices.Contains(memoAdd.BodyFields, "context_refs") {
		t.Fatalf("D56 violated: Gul router memo.add must NOT expose context_refs write field yet")
	}

	// 6. Verify default Options{EnableEPIC028: false} preserves EPIC-026 3-field strictness (rejects context_refs).
	fxLegacy := handoffs.Start(t, handoffs.Options{})
	legacyClient := udsHTTPClient(fxLegacy.SocketPath)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://localhost/api/v1/memos", bytes.NewReader(memo1))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+handoffs.StateTokenCanary)
	legacyResp, err := legacyClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = legacyResp.Body.Close()
	if legacyResp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("legacy EPIC-026 fixture should reject context_refs on memo.add with 422, got %d", legacyResp.StatusCode)
	}
}
