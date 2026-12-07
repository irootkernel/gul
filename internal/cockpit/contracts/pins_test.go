package contracts

import (
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/domain"
)

const (
	singleVectorDigest = "sha256:44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"
	bundleVectorDigest = "sha256:c66d071d7daa6365409cf185405b8fe39b8abe8e87ce904cd3e470ef543dd01e"
	bundleVectorFrame  = `4151434201 0000000000000001 61 0000000000000002
0000000000000001 61 000000000000000c
7b2224726566223a2262227d
0000000000000001 62 0000000000000002 7b7d`
)

func bundleVector() ContractFiles {
	return ContractFiles{Format: ContractBundle, Entrypoint: "a", Files: []ContractFile{
		{Path: "a", Bytes: []byte(`{"$ref":"b"}`)},
		{Path: "b", Bytes: []byte(`{}`)},
	}}
}

func TestContractPublicDigestVectors(t *testing.T) {
	frame, err := hex.DecodeString(strings.Join(strings.Fields(bundleVectorFrame), ""))
	if err != nil || RawDigest(frame) != bundleVectorDigest {
		t.Fatalf("published frame: %s %v", RawDigest(frame), err)
	}
	single := ContractFiles{Format: ContractSingle, Entrypoint: "a", Files: []ContractFile{{"a", []byte("{}")}}}
	if got, err := ContractDigest(single); err != nil || got != singleVectorDigest {
		t.Fatalf("single: %s %v", got, err)
	}
	single.Format = ContractBundle
	if got, err := ContractDigest(single); err != nil || got == singleVectorDigest {
		t.Fatalf("one-file bundle: %s %v", got, err)
	}
	bundle := bundleVector()
	for range 2 {
		if got, err := ContractDigest(bundle); err != nil || got != bundleVectorDigest {
			t.Fatalf("bundle: %s %v", got, err)
		}
		slices.Reverse(bundle.Files)
	}
}

func TestContractBundleMembershipAndReferenceValidation(t *testing.T) {
	valid := ContractFiles{Format: ContractBundle, Entrypoint: "a.json", Files: []ContractFile{
		{"a.json", []byte(`{"$ref":"dir/b.json#/target","local":{"$ref":"#/target"},"target":{}}`)},
		{"dir/b.json", []byte(`{"target":{"$ref":"../c.json"}}`)},
		{"c.json", []byte(`{"$ref":"a.json"}`)},
	}}
	first, err := ContractDigest(valid)
	if err != nil {
		t.Fatal(err)
	}
	valid.Entrypoint = "c.json"
	second, err := ContractDigest(valid)
	if err != nil || first == second {
		t.Fatalf("entrypoint not covered: %s %v", second, err)
	}
	valid.Files[2].Bytes = []byte(`{ "$ref":"a.json"}`)
	changed, err := ContractDigest(valid)
	if err != nil || second == changed {
		t.Fatalf("file bytes not covered: %s %v", changed, err)
	}
	explicit := ContractFiles{Format: ContractBundle, Entrypoint: "openapi.yaml", Files: []ContractFile{
		{"openapi.yaml", []byte("openapi: 3.1.0\n")}, {"z.yaml", []byte("type: object\n")}, {"ä.yaml", []byte("type: string\n")},
	}}
	before, err := ContractDigest(explicit)
	slices.Reverse(explicit.Files)
	after, err2 := ContractDigest(explicit)
	if err != nil || err2 != nil || before != after {
		t.Fatalf("explicit resolved paths: %q %q %v %v", before, after, err, err2)
	}
	for _, ref := range []string{"missing", "../b", "%2e%2e/b", "https://example.com/b", "//example.com/b", "/b", "b?q=1", "b#/missing"} {
		t.Run(ref, func(t *testing.T) {
			bundle := bundleVector()
			bundle.Files[0].Bytes = []byte(`{"$ref":"` + ref + `"}`)
			if _, err := ContractDigest(bundle); !errors.Is(err, ErrIncompatible) {
				t.Fatalf("accepted %q: %v", ref, err)
			}
		})
	}
	for _, file := range []string{"b", "./b", "dir/../b", "dir//b", "/b", "../b", "b\\c", "unused"} {
		bundle := bundleVector()
		bundle.Files = append(bundle.Files, ContractFile{file, []byte("{}")})
		if _, err := ContractDigest(bundle); !errors.Is(err, ErrIncompatible) {
			t.Fatalf("accepted extra path %q: %v", file, err)
		}
	}
	single := bundleVector()
	single.Format, single.Files = ContractSingle, single.Files[:1]
	if _, err := ContractDigest(single); !errors.Is(err, ErrIncompatible) {
		t.Fatalf("accepted reference outside single file: %v", err)
	}
}

func TestContractBundleRejectsNestedSchemaIDs(t *testing.T) {
	const entry = `{"$id":"a.json","$ref":"b.json#/target"}`
	const referenced = `{"$id":"b.json","target":{"type":"object"}}`
	for _, tc := range []struct {
		name, first, second string
		compatible          bool
	}{
		{"root IDs", entry, referenced, true},
		{"nested entrypoint scope", `{"allOf":[{"$id":"nested/a.json","$ref":"b.json#/target"}]}`, referenced, false},
		{"nested referenced scope", entry, `{"target":{"$id":"nested/b.json","type":"object"}}`, false},
		{"nested scope below reference", entry, `{"target":{"properties":{"kind":{"$id":"nested.json"}}}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			contract := ContractFiles{Format: ContractBundle, Entrypoint: "a.json",
				Files: []ContractFile{{Path: "a.json", Bytes: []byte(tc.first)}, {Path: "b.json", Bytes: []byte(tc.second)}}}
			digest, err := ContractDigest(contract)
			if tc.compatible && (digest == "" || err != nil) ||
				!tc.compatible && (digest != "" || !errors.Is(err, ErrIncompatible)) {
				t.Fatalf("digest=%q err=%v, want compatible=%t", digest, err, tc.compatible)
			}
		})
	}
}

func TestAPIPinsBindDescribeContractAndRawManifest(t *testing.T) {
	d, err := ReadDescribe([]byte(describeFixture), domain.ToolSorage)
	if err != nil {
		t.Fatal(err)
	}
	manifest := []byte(manifestFixture)
	pin := APIPin{Tool: domain.ToolSorage, Base: "/api/v1", ContractKind: "openapi-3.1", Envelope: sorageSchema,
		ContractDigest: singleVectorDigest, ManifestDigest: RawDigest(manifest)}
	files := ContractFiles{Format: ContractSingle, Entrypoint: "api.json", Files: []ContractFile{{"api.json", []byte("{}")}}}
	if err := VerifyAPIPin(pin, d, files, manifest); err != nil {
		t.Fatal(err)
	}
	if err := VerifyAPIPin(pin, d, files, append(slices.Clone(manifest), '\n')); !errors.Is(err, ErrIncompatible) {
		t.Fatalf("accepted formatting-only manifest change: %v", err)
	}
	files.Files[0].Bytes = []byte("{ }")
	if err := VerifyAPIPin(pin, d, files, manifest); !errors.Is(err, ErrIncompatible) {
		t.Fatalf("accepted different contract bytes: %v", err)
	}
	d.API[0].Digest = RawDigest(files.Files[0].Bytes)
	if err := VerifyAPIPin(pin, d, files, manifest); !errors.Is(err, ErrIncompatible) {
		t.Fatalf("trusted new announced pin: %v", err)
	}
}

func TestDolgoraeAndPodwayPinSemantics(t *testing.T) {
	if err := VerifyDolgoraePin([]byte("{}"), "v2", strings.TrimPrefix(singleVectorDigest, "sha256:"), "v2"); err != nil {
		t.Fatal(err)
	}
	if err := VerifyDolgoraePin([]byte("{}"), "v3", singleVectorDigest, "v2"); !errors.Is(err, ErrIncompatible) {
		t.Fatalf("accepted different API version: %v", err)
	}
	if err := VerifyDolgoraePin([]byte("{ }"), "v2", singleVectorDigest, "v2"); !errors.Is(err, ErrIncompatible) {
		t.Fatalf("accepted different OpenAPI bytes: %v", err)
	}
	identity := PodwayIdentity{Version: "v0.2.19", ManifestDigest: PodwayV0219Digest}
	if err := identity.CheckPin(PodwayV0219Digest); err != nil {
		t.Fatal(err)
	}
	var mismatch *PodwayPinMismatch
	if err := identity.CheckPin("other"); !errors.As(err, &mismatch) || !errors.Is(err, ErrIncompatible) || mismatch.ObservedDigest != PodwayV0219Digest {
		t.Fatalf("pin mismatch: %v", err)
	}
}
