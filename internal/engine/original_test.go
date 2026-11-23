package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/provider"
)

type originalRepo struct {
	*testRepo
	artifact provider.Artifact
}

type inlineOriginalHistory struct {
	testProvider
	page  provider.Timeline
	fault error
	reads int
}

func (p *inlineOriginalHistory) Snapshot(ctx context.Context, b provider.Bound) (provider.Snapshot, error) {
	return (&closedPagedProvider{}).Snapshot(ctx, b)
}

func (p *inlineOriginalHistory) Timeline(context.Context, provider.Bound, string) (provider.Timeline, error) {
	if p.fault != nil {
		return provider.Timeline{}, p.fault
	}
	return p.page, nil
}

func (p *inlineOriginalHistory) ReadOriginal(context.Context, provider.Bound, provider.Artifact) ([]byte, error) {
	p.reads++
	return nil, p.fault
}

func TestFirstInlineOriginalReadDuringHistoryDegradation(t *testing.T) {
	body := strings.Repeat("한 original\n", 24000)
	sum := sha256.Sum256([]byte(body))
	artifact := provider.Artifact{ID: "1", Length: uint64(len(body)), SHA256: hex.EncodeToString(sum[:])}
	r := &originalRepo{testRepo: repo("one"), artifact: artifact}
	p := &inlineOriginalHistory{page: provider.Timeline{
		Head: "1", Items: []provider.Item{{Cursor: "1", Kind: "assistant", Artifact: &artifact}},
		InlineOriginals: map[string]string{"1": body},
	}}
	e := New(r, p, testAuthority{}, nil)
	a := &actor{binding: session.Binding{SubjectID: "owner", ID: "one"}}
	b := provider.Bound{Binding: a.binding}
	if _, err := e.historyPages(t.Context(), a, b); err != nil {
		t.Fatal(err)
	}
	p.fault = errors.New("timeline unavailable")
	if _, err := e.historyPages(t.Context(), a, b); !errors.Is(err, p.fault) {
		t.Fatalf("history fault = %v", err)
	}
	state, err := r.Get(t.Context(), "owner", "one")
	if err != nil || state.HistoryStatus != "degraded" {
		t.Fatalf("history status = %q, %v", state.HistoryStatus, err)
	}
	got, err := e.Original(t.Context(), "owner", "one", "1")
	if err != nil || string(got) != body || p.reads != 0 {
		t.Fatalf("first complete original during timeline fault: bytes=%d provider_reads=%d err=%v", len(got), p.reads, err)
	}
	if _, err := e.Original(t.Context(), "foreign", "one", "1"); !errors.Is(err, ErrNotFound) {
		t.Fatal("retained original bypassed subject boundary", err)
	}
}

func TestClosedConversationPreviewsLargeInlineOriginal(t *testing.T) {
	body := strings.Repeat("한", provider.MaximumInline)
	sum := sha256.Sum256([]byte(body))
	artifact := provider.Artifact{ID: "1", Length: uint64(len(body)), SHA256: hex.EncodeToString(sum[:])}
	r := repo("closed")
	state := r.states["closed"]
	state.Snapshot.Closed = true
	r.states["closed"] = state
	p := &inlineOriginalHistory{page: provider.Timeline{
		Head: "1", Items: []provider.Item{{Cursor: "1", Kind: "user", Artifact: &artifact}},
		InlineOriginals: map[string]string{"1": body},
	}}
	e := New(r, p, testAuthority{}, nil)
	page, err := e.Conversation(t.Context(), "owner", "closed", "", "", 1)
	if err != nil || len(page.Items) != 1 || page.Items[0].Text != strings.Repeat("한", 180)+"…" {
		t.Fatalf("closed preview: items=%d, err=%v", len(page.Items), err)
	}
	data, err := e.Original(t.Context(), "owner", "closed", "1")
	if err != nil || string(data) != body || p.reads != 0 {
		t.Fatalf("closed original: bytes=%d, provider reads=%d, err=%v", len(data), p.reads, err)
	}
}

func (r *originalRepo) Conversation(ctx context.Context, subject, id, before, after string, limit int) (Page, error) {
	if _, err := r.Binding(ctx, subject, id); err != nil {
		return Page{}, err
	}
	return Page{Items: []provider.Item{{Cursor: "1", Kind: "assistant", Artifact: &r.artifact}}}, nil
}

type originalProvider struct {
	testProvider
	data  []byte
	reads int
}

func (p *originalProvider) ReadOriginal(context.Context, provider.Bound, provider.Artifact) ([]byte, error) {
	p.reads++
	return append([]byte(nil), p.data...), nil
}
func TestOriginalVerifiesLengthDigestAndUTF8BeforeMemoryCache(t *testing.T) {
	valid := []byte("검증된 원문")
	sum := sha256.Sum256(valid)
	artifact := provider.Artifact{ID: "fixture", Length: uint64(len(valid)), SHA256: hex.EncodeToString(sum[:])}
	for _, scenario := range []string{"length", "digest", "utf8", "valid"} {
		t.Run(scenario, func(t *testing.T) {
			r := &originalRepo{testRepo: repo("one"), artifact: artifact}
			p := &originalProvider{data: valid}
			switch scenario {
			case "length":
				r.artifact.Length++
			case "digest":
				p.data = []byte("wrong content")
			case "utf8":
				p.data = []byte{0xff}
				r.artifact.Length = 1
				s := sha256.Sum256(p.data)
				r.artifact.SHA256 = hex.EncodeToString(s[:])
			}
			e := New(r, p, testAuthority{}, nil)
			data, err := e.Original(t.Context(), "owner", "one", "1")
			if scenario != "valid" {
				if err == nil || len(e.originals.entries) != 0 {
					t.Fatal("invalid original retained", err)
				}
				return
			}
			if err != nil || string(data) != string(valid) {
				t.Fatal("valid original failed", err)
			}
			data[0] = 0
			again, err := e.Original(t.Context(), "owner", "one", "1")
			if err != nil || string(again) != string(valid) || p.reads != 1 {
				t.Fatal("cache aliases caller or refetches", err, p.reads)
			}
			if _, err = e.Original(t.Context(), "foreign", "one", "1"); err == nil {
				t.Fatal("cache bypassed subject boundary")
			}
			retained := e.originals.entries[0].data
			e.originals.clear()
			for _, v := range retained {
				if v != 0 {
					t.Fatal("clear retained original bytes")
				}
			}
		})
	}
}
