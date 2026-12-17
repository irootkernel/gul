package contracts

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/domain"
)

const manifestFixture = `{
 "schema":"aquarium.operation-manifest/v1","tool":"sorage","api":"/api/v1",
 "operations":[
  {"id":"read","method":"GET","path":"/items","class":"read","remote":true,"actor":"either",
   "blocking":true,"requires":"feature","response":"stream","response_headers":["ETag"],"principal_bound":true},
  {"id":"prepare","method":"POST","path":"/prepare","class":"read_with_effect","remote":false,
   "effects":["first-fetch","read-receipt"],"idempotency":"none"},
  {"id":"revise.inline","operation":"revise","method":"POST","path":"/items/{id}","class":"action",
   "actor":"user","remote":false,"shape":{"content_type":"Application/JSON; charset=utf-8","variant":"Inline"},
   "idempotency":"key-required","outcome_lookup":"read","cost":"provider","body":"json",
   "request_headers":["If-Match"],"preconditions":[{"in":"header","name":"If-Match"}],
   "confirm":{"plan":"prepare","impact_field":"impact"},"principal_end":true},
  {"id":"revise.path","operation":"revise","method":"POST","path":"/items/{id}","class":"local_only",
   "remote":false,"shape":{"content_type":"application/json","variant":"ByPath"}},
  {"id":"backup.restore","class":"local_only","remote":false}
 ],
 "errors":[{"code":"CONFLICT","http_status":409,"action_class":"refresh","retryable":false}]
}`

func manifestContract() ManifestContract {
	inline := json.RawMessage(`{"type":"object","required":["kind"],"properties":{"kind":{"const":"inline"}}}`)
	path := json.RawMessage(`{"type":"object","required":["kind"],"properties":{"kind":{"enum":["path","dir"]}}}`)
	return ManifestContract{
		Tool: domain.ToolSorage, Base: "/api/v1", Kind: "openapi-3.1",
		Operations: []ContractOperation{
			{Method: "GET", Path: "/items", OperationID: "read"},
			{Method: "POST", Path: "/prepare", OperationID: "prepare", Requests: map[string]RequestMedia{
				"application/json": {Variants: map[string]json.RawMessage{"OtherOperation": inline}},
			}},
			{Method: "POST", Path: "/items/{id}", OperationID: "revise", Requests: map[string]RequestMedia{
				"application/json":    {Schema: json.RawMessage("{}"), Variants: map[string]json.RawMessage{"Inline": inline, "ByPath": path}},
				"multipart/form-data": {Schema: json.RawMessage("{}"), Variants: map[string]json.RawMessage{"Upload": inline}},
			}},
		},
	}
}

func TestReadManifestPreservesAndBindsPolicy(t *testing.T) {
	got, err := ReadManifest([]byte(manifestFixture), manifestContract())
	if err != nil || len(got.Operations) != 5 || got.Errors[0].HTTPStatus == nil || *got.Errors[0].HTTPStatus != 409 {
		t.Fatalf("%+v %v", got, err)
	}
	first, entry := got.Operations[0], got.Operations[2]
	if first.Actor != "either" || !first.Blocking || first.Requires != "feature" || !first.PrincipalBound ||
		first.ResponseHeaders[0] != "ETag" || first.Response != "stream" || !*first.Remote ||
		entry.Operation != "revise" || entry.Method != "POST" || entry.Path != "/items/{id}" ||
		entry.Class != "action" || entry.Actor != "user" || *entry.Remote || entry.Body != "json" ||
		entry.Shape.ContentType != "Application/JSON; charset=utf-8" || entry.Shape.Variant != "Inline" ||
		entry.Idempotency != "key-required" || entry.OutcomeLookup != "read" || entry.Cost != "provider" ||
		entry.Preconditions[0] != (Precondition{"header", "If-Match"}) || entry.RequestHeaders[0] != "If-Match" ||
		*entry.Confirm != (Confirmation{"prepare", "impact"}) || !entry.PrincipalEnd {
		t.Fatalf("lost policy: %+v %+v", first, entry)
	}
}

func TestManifestUnknownPolicyKeys(t *testing.T) {
	raw := strings.NewReplacer(
		`"operations":`, `"future_manifest":{},"operations":`,
		`"id":"read"`, `"new_acl":{},"id":"read"`,
		`"variant":"Inline"`, `"variant":"Inline","new_rule":true`,
		`"in":"header"`, `"in":"header","new_guard":true`,
		`"plan":"prepare"`, `"plan":"prepare","new_approval":true`,
		`"http_status":`, `"new_retry":true,"http_status":`,
	).Replace(manifestFixture)
	got, err := ReadManifest([]byte(raw), manifestContract())
	expectPolicyKeys(t, err, UnknownPolicyKey{"new_retry", "/errors/0/new_retry"},
		UnknownPolicyKey{"future_manifest", "/future_manifest"}, UnknownPolicyKey{"new_acl", "/operations/0/new_acl"},
		UnknownPolicyKey{"new_approval", "/operations/2/confirm/new_approval"},
		UnknownPolicyKey{"new_guard", "/operations/2/preconditions/0/new_guard"},
		UnknownPolicyKey{"new_rule", "/operations/2/shape/new_rule"})
	if got.Operations != nil {
		t.Fatal("returned partial routing policy")
	}
}

func TestManifestRejectsUnboundOrInvalidPolicies(t *testing.T) {
	for _, tc := range []struct{ from, to string }{
		{`"id":"read"`, `"id":"notTheOperationID"`}, {`"id":"prepare"`, `"id":"read"`},
		{`"id":"read"`, `"id":"read","id":"prepare"`},
		{`"response":"stream"`, `"response":"raw"`}, {`"body":"json"`, `"body":null`},
		{`"class":"action"`, `"class":"write"`}, {`"actor":"user"`, `"actor":"owner"`},
		{`"remote":true`, `"remote":null`}, {`"remote":true,`, ""},
		{`"idempotency":"key-required",`, ""}, {`"idempotency":"key-required"`, `"idempotency":"retry"`},
		{`"in":"header"`, `"in":"cookie"`}, {`"read-receipt"`, `"filesystem-write"`},
		{`"impact_field":"impact"`, `"impact_field":""`},
		{`"variant":"Inline"`, `"variant":"OtherOperation"`},
		{`"variant":"Inline"`, `"variant":"Upload"`},
		{`"variant":"Inline"`, `"variant":"ByPath"`},
		{`,"variant":"Inline"`, ""},
		{`"operation":"revise"`, `"operation":"prepare"`},
		{`"operation":"revise",`, ""},
		{`"content_type":"application/json","variant":"ByPath"`, `"content_type":"application/*"`},
		{`"remote":true`, `"remote":true,"remote":false`},
	} {
		t.Run(tc.to+tc.from, func(t *testing.T) {
			raw := strings.Replace(manifestFixture, tc.from, tc.to, 1)
			if got, err := ReadManifest([]byte(raw), manifestContract()); !errors.Is(err, ErrIncompatible) || got.Operations != nil {
				t.Fatalf("accepted invalid policy: %+v %v", got, err)
			}
		})
	}
}

func TestStreamRequestShapesMatchNormalizedMedia(t *testing.T) {
	raw := strings.NewReplacer(
		`"content_type":"Application/JSON; charset=utf-8","variant":"Inline"`, `"content_type":"multipart/form-data","variant":"Upload"`,
		`"cost":"provider","body":"json"`, `"cost":"provider","body":"stream"`,
		`"effects":["first-fetch","read-receipt"],"idempotency":"none"`, `"effects":["first-fetch","read-receipt"],"idempotency":"none","body":"stream"`,
	).Replace(manifestFixture)
	contract := manifestContract()
	doc, err := ReadManifest([]byte(raw), contract)
	if err != nil {
		t.Fatal(err)
	}
	standalone, shaped := doc.Operations[1], doc.Operations[2]
	for _, tc := range []struct {
		op    Operation
		media string
		want  bool
	}{
		{standalone, "Application/Octet-Stream", true},
		{standalone, "", false},
		{standalone, "application/*", false},
		{shaped, "Multipart/Form-Data; boundary=golden", true},
		{shaped, "application/json", false},
	} {
		if got := MatchRequestShape(contract, tc.op, tc.media, []byte("the stream isn't inspected")); got != tc.want {
			t.Errorf("%s %q matched=%v", tc.op.ID, tc.media, got)
		}
	}
	overlap := strings.Replace(raw, `"content_type":"multipart/form-data","variant":"Upload"`, `"content_type":"application/json","variant":"Inline"`, 1)
	if _, err := ReadManifest([]byte(overlap), contract); !errors.Is(err, ErrIncompatible) {
		t.Fatalf("accepted indistinguishable streamed and JSON shapes: %v", err)
	}
}

func TestManifestShapeExclusivityProof(t *testing.T) {
	t.Run("different media types", func(t *testing.T) {
		raw := strings.Replace(manifestFixture, `"content_type":"application/json","variant":"ByPath"`, `"content_type":"multipart/form-data"`, 1)
		if _, err := ReadManifest([]byte(raw), manifestContract()); err != nil {
			t.Fatal(err)
		}
	})
	for _, tc := range []struct {
		name, variant string
		compatible    bool
	}{
		{"overlap", `{"type":"object","required":["kind"],"properties":{"kind":{"enum":["inline","path"]}}}`, false},
		{"optional discriminator", `{"type":"object","properties":{"kind":{"const":"path"}}}`, false},
		{"allows non-objects", `{"required":["kind"],"properties":{"kind":{"const":"path"}}}`, false},
		{"unresolved pointer", `{"$ref":"#/components/schemas/Missing"}`, false},
		{"resolved request schema", `{"$ref":"#/components/schemas/ByPath"}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			index := manifestContract()
			index.Operations[2].Requests["application/json"].Variants["ByPath"] = json.RawMessage(tc.variant)
			index.Document = json.RawMessage(`{"components":{"schemas":{"ByPath":{"type":"object","required":["kind"],"properties":{"kind":{"const":"path"}}}}}}`)
			_, err := ReadManifest([]byte(manifestFixture), index)
			if tc.compatible && err != nil || !tc.compatible && !errors.Is(err, ErrIncompatible) {
				t.Fatalf("compatibility=%t, got %v", tc.compatible, err)
			}
		})
	}
	t.Run("JSON numbers with different spellings overlap", func(t *testing.T) {
		index := manifestContract()
		jsonRequest := index.Operations[2].Requests["application/json"]
		for name, value := range map[string]string{"Inline": "1", "ByPath": "1.0e0"} {
			jsonRequest.Variants[name] = json.RawMessage(`{"type":"object","required":["kind"],"properties":{"kind":{"const":` + value + `}}}`)
		}
		if _, err := ReadManifest([]byte(manifestFixture), index); !errors.Is(err, ErrIncompatible) {
			t.Fatalf("accepted overlapping JSON numbers: %v", err)
		}
	})
}

func TestManifestShapeRejectsNestedSchemaIDs(t *testing.T) {
	const schema = `"type":"object","required":["kind"],"properties":{"kind":{"const":"path"}}`
	const pointer = `{"$ref":"#/components/schemas/ByPath"}`
	for _, tc := range []struct {
		name, variant, document string
		compatible              bool
	}{
		{"root document ID", pointer, `{"$id":"root.json","components":{"schemas":{"ByPath":{` + schema + `}}}}`, true},
		{"standalone root ID", `{"$id":"shape.json",` + schema + `}`, "", true},
		{"nested inline ID", `{"type":"object","required":["kind"],"properties":{"kind":{"$id":"kind.json","const":"path"}}}`, "", false},
		{"nested variant ID", `{"$id":"variant.json",` + schema + `}`, `{}`, false},
		{"referenced target ID", pointer, `{"components":{"schemas":{"ByPath":{"$id":"inner.json",` + schema + `}}}}`, false},
		{"referenced ancestor ID", pointer, `{"components":{"$id":"inner.json","schemas":{"ByPath":{` + schema + `}}}}`, false},
		{"anchor scope", `{"$ref":"#ByPath"}`, `{"components":{"$id":"inner.json","schemas":{"ByPath":{"$anchor":"ByPath",` + schema + `}}}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			contract := manifestContract()
			contract.Operations[2].Requests["application/json"].Variants["ByPath"] = json.RawMessage(tc.variant)
			contract.Document = json.RawMessage(tc.document)
			manifest, err := ReadManifest([]byte(manifestFixture), contract)
			if tc.compatible && err != nil || !tc.compatible && (!errors.Is(err, ErrIncompatible) || manifest.Operations != nil) {
				t.Fatalf("compatibility=%t, got %v (%+v)", tc.compatible, err, manifest)
			}
		})
	}
}

func TestManifestDisjointNotRequiredAndAnyOf(t *testing.T) {
	t.Run("not required makes variants disjoint and enforces forbidden keys", func(t *testing.T) {
		index := manifestContract()
		variants := index.Operations[2].Requests["application/json"].Variants
		variants["ByPath"] = json.RawMessage(`{"type":"object","required":["path"],"not":{"required":["noChange"]}}`)
		variants["Inline"] = json.RawMessage(`{"type":"object","required":["noChange","reason"],"not":{"required":["path"]}}`)
		manifest, err := ReadManifest([]byte(manifestFixture), index)
		if err != nil {
			t.Fatalf("ReadManifest rejected not-required disjoint variants: %v", err)
		}
		inline := manifest.Operations[2]
		byPath := manifest.Operations[3]
		if !MatchRequestShape(index, byPath, "application/json", []byte(`{"path":"/a"}`)) {
			t.Fatal("valid ByPath rejected")
		}
		if MatchRequestShape(index, byPath, "application/json", []byte(`{"path":"/a","noChange":true}`)) {
			t.Fatal("ByPath accepted forbidden key noChange")
		}
		if !MatchRequestShape(index, inline, "application/json", []byte(`{"noChange":true,"reason":"ok"}`)) {
			t.Fatal("valid Inline rejected")
		}
		if MatchRequestShape(index, inline, "application/json", []byte(`{"noChange":true,"reason":"ok","path":"/a"}`)) {
			t.Fatal("Inline accepted forbidden key path")
		}
	})

	t.Run("not anyOf required makes variants disjoint and enforces all forbidden keys", func(t *testing.T) {
		index := manifestContract()
		variants := index.Operations[2].Requests["application/json"].Variants
		variants["ByPath"] = json.RawMessage(`{"type":"object","required":["path"],"not":{"anyOf":[{"required":["noChange"]},{"required":["reason"]}]}}`)
		variants["Inline"] = json.RawMessage(`{"type":"object","required":["noChange","reason"],"properties":{"noChange":{"const":true}},"not":{"anyOf":[{"required":["path"]},{"required":["allowExternalSource"]}]}}`)
		manifest, err := ReadManifest([]byte(manifestFixture), index)
		if err != nil {
			t.Fatalf("ReadManifest rejected not-anyOf disjoint variants: %v", err)
		}
		inline := manifest.Operations[2]
		byPath := manifest.Operations[3]
		if MatchRequestShape(index, byPath, "application/json", []byte(`{"path":"/a","reason":"nope"}`)) {
			t.Fatal("ByPath accepted forbidden key reason")
		}
		if MatchRequestShape(index, inline, "application/json", []byte(`{"noChange":true,"reason":"ok","allowExternalSource":true}`)) {
			t.Fatal("Inline accepted forbidden key allowExternalSource")
		}
	})

	t.Run("not required with multi-key group requires full subset for disjointness", func(t *testing.T) {
		index := manifestContract()
		variants := index.Operations[2].Requests["application/json"].Variants
		// Forbidding {"a","b"} together does NOT make a variant requiring only {"a"} disjoint.
		variants["ByPath"] = json.RawMessage(`{"type":"object","required":["path"],"not":{"required":["a","b"]}}`)
		variants["Inline"] = json.RawMessage(`{"type":"object","required":["a"]}`)
		if _, err := ReadManifest([]byte(manifestFixture), index); !errors.Is(err, ErrIncompatible) {
			t.Fatalf("accepted overlapping multi-key not-required variants: %v", err)
		}
		// Once Inline requires both "a" and "b", the two variants are strictly disjoint.
		variants["Inline"] = json.RawMessage(`{"type":"object","required":["a","b"]}`)
		manifest, err := ReadManifest([]byte(manifestFixture), index)
		if err != nil {
			t.Fatalf("ReadManifest rejected provably disjoint multi-key not-required variants: %v", err)
		}
		byPath := manifest.Operations[3]
		if !MatchRequestShape(index, byPath, "application/json", []byte(`{"path":"/x","a":1}`)) {
			t.Fatal("ByPath rejected when only one of forbidden pair {a,b} present")
		}
		if MatchRequestShape(index, byPath, "application/json", []byte(`{"path":"/x","a":1,"b":2}`)) {
			t.Fatal("ByPath accepted when full forbidden pair {a,b} present")
		}
	})
}
