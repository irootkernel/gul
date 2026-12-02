package anchors

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func sizedRefs(totalBytes int) ([]Ref, []string) {
	refs := make([]Ref, 16)
	values := make([]string, 16)
	for i := range refs {
		prefix := "aq:" + strings.Repeat("a", 32) + ":" + strings.Repeat("b", 32) + ":" + fmt.Sprintf("%02d", i)
		length := totalBytes / len(refs)
		if i < totalBytes%len(refs) {
			length++
		}
		values[i] = prefix + strings.Repeat("a", length-len(prefix))
		refs[i] = Ref(values[i])
	}
	return refs, values
}

func ambientFixture(t *testing.T, refs any) string {
	t.Helper()
	value, err := json.Marshal(struct {
		Version int `json:"v"`
		Refs    any `json:"refs"`
	}{1, refs})
	if err != nil {
		t.Fatal(err)
	}
	return string(value)
}

func TestExplicitValidationPrecedesDeduplication(t *testing.T) {
	first, next := "aq:tool:kind:first", "aq:tool:kind:next"
	values := []string{first, next, first}
	refs, err := ParseExplicit(values)
	if err != nil || !slices.Equal(refs, []Ref{Ref(first), Ref(next)}) {
		t.Fatalf("explicit parse = %v, %v", refs, err)
	}
	got, err := EncodeExplicit([]Ref{Ref(first), Ref(next), Ref(first)})
	if err != nil || !slices.Equal(got, []string{first, next}) {
		t.Errorf("explicit encode = %v, %v", got, err)
	}
	if got, err := ParseExplicit(slices.Repeat([]string{first}, 16)); err != nil || len(got) != 1 {
		t.Errorf("16 duplicates returned %v, %v", got, err)
	}
	if got, err := ParseExplicit(slices.Repeat([]string{first}, 17)); !errors.Is(err, errTooManyRefs) || got != nil {
		t.Errorf("17 duplicates returned %v, %v", got, err)
	}
	if got, err := EncodeExplicit(slices.Repeat([]Ref{Ref(first)}, 17)); !errors.Is(err, errTooManyRefs) || got != nil {
		t.Errorf("17 encoded duplicates returned %v, %v", got, err)
	}
	if got, err := ParseExplicit([]string{first, "bad"}); !errors.Is(err, errInvalidRef) || got != nil {
		t.Errorf("malformed explicit returned %v, %v", got, err)
	}
	if got, err := EncodeExplicit([]Ref{Ref(first), "bad"}); !errors.Is(err, errInvalidRef) || got != nil {
		t.Errorf("malformed explicit encoding returned %v, %v", got, err)
	}
}

func TestHeaderShape(t *testing.T) {
	const a, b = "aq:tool:kind:a", "aq:tool:kind:b"
	for _, value := range []string{a + "," + b, a + ", " + b, a + ", " + b + "," + a} {
		if got, err := ParseHeader([]string{value}); err != nil || !slices.Equal(got, []Ref{a, b}) {
			t.Errorf("header %q = %v, %v", value, got, err)
		}
	}
	for _, values := range [][]string{
		{""}, {a, b}, {" " + a}, {a + " "}, {a + " ," + b}, {a + ",\t" + b},
		{a + ",  " + b}, {a + ",\r\n" + b}, {a + ","}, {a + ",," + b}, {strings.Repeat(a+",", 16) + a},
	} {
		if got, err := ParseHeader(values); err == nil || got != nil {
			t.Errorf("invalid header %q returned %v, %v", values, got, err)
		}
	}
	if got, err := ParseHeader(nil); err != nil || len(got) != 0 {
		t.Errorf("missing header returned %v, %v", got, err)
	}
	if got, err := EncodeHeader(nil); err != nil || got != "" {
		t.Errorf("empty header encoded as %q, %v", got, err)
	}
}

func TestHeaderByteBoundsAndMerge(t *testing.T) {
	for size := 4095; size <= 4097; size++ {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			refs, raw := sizedRefs(size - 15)
			header := strings.Join(raw, ",")
			got, err := ParseHeader([]string{header})
			encoded, encodeErr := EncodeHeader(refs)
			exported, diag, exportErr := ExportHeader(refs)
			if size == 4097 {
				prefix := strings.Join(raw[:15], ",")
				if !errors.Is(err, errCarrierTooLarge) || got != nil ||
					!errors.Is(encodeErr, errCarrierTooLarge) || encoded != "" ||
					exportErr != nil || diag != ExportTruncated || exported != prefix {
					t.Fatalf("oversized header result: parse=%v encode=%v exportSize=%d diagnostic=%q error=%v",
						err, encodeErr, len(exported), diag, exportErr)
				}
				return
			}
			if err != nil || !slices.Equal(got, refs) || encodeErr != nil || encoded != header ||
				exportErr != nil || diag != "" || exported != header {
				t.Fatalf("valid header result: parse=%v encode=%v export=%v diagnostic=%q", err, encodeErr, exportErr, diag)
			}
			ambient := ambientFixture(t, []string{"aq:test:kind:ambient"})
			merged, diag, err := Merge(got, &ambient)
			if err != nil || diag != AmbientDropped || !slices.Equal(merged, refs) {
				t.Fatalf("valid header could not fill the in-memory record: %v, %q", err, diag)
			}
			if _, err := EncodeAmbient(merged); !errors.Is(err, errCarrierTooLarge) {
				t.Errorf("same refs should overflow compact JSON: %v", err)
			}
		})
	}
	refs, raw := sizedRefs(4095 - 16)
	header := strings.Join(raw, ",")
	for _, value := range []string{strings.Replace(header, ",", ", ", 1), strings.Replace(header, ",", ", ", 2)} {
		if got, err := ParseHeader([]string{value}); err != nil || !slices.Equal(got, refs) {
			t.Errorf("valid spaced header of %d bytes returned %v", len(value), err)
		}
	}
	if _, err := ParseHeader([]string{strings.Replace(header, ",", ", ", 3)}); !errors.Is(err, errCarrierTooLarge) {
		t.Errorf("spaces were not counted toward the received cap: %v", err)
	}
}

func TestAmbientByteBoundsAndExport(t *testing.T) {
	overhead := len(ambientFixture(t, make([]string, 0))) + 16*2 + 15
	for size := 4095; size <= 4097; size++ {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			refs, raw := sizedRefs(size - overhead)
			value := ambientFixture(t, raw)
			if len(value) != size {
				t.Fatalf("fixture has %d bytes, want %d", len(value), size)
			}
			got, parseDiag := ParseAmbient(&value)
			encoded, encodeErr := EncodeAmbient(refs)
			stored := slices.Clone(refs)
			exported, exportDiag, exportErr := ExportAmbient(refs)
			if size == 4097 {
				prefix := ambientFixture(t, raw[:15])
				if parseDiag != AmbientIgnored || got != nil || !errors.Is(encodeErr, errCarrierTooLarge) ||
					encoded != "" || exported != prefix || exportDiag != ExportTruncated || exportErr != nil {
					t.Fatalf("oversized ambient result: parse=%q encode=%v exportSize=%d diagnostic=%q error=%v",
						parseDiag, encodeErr, len(exported), exportDiag, exportErr)
				}
				if !slices.Equal(refs, stored) {
					t.Error("export changed the stored refs")
				}
				return
			}
			if parseDiag != "" || !slices.Equal(got, refs) || encoded != value || encodeErr != nil ||
				exported != value || exportDiag != "" || exportErr != nil {
				t.Fatalf("valid ambient result: parse=%q encode=%v export=%v diagnostic=%q",
					parseDiag, encodeErr, exportErr, exportDiag)
			}
		})
	}
	if got, err := EncodeAmbient(nil); err != nil || got != "{\"v\":1,\"refs\":[]}" {
		t.Errorf("empty ambient encoded as %q, %v", got, err)
	}
}

func TestAmbientEnvelopeVersusElementDiagnostics(t *testing.T) {
	if got, diag := ParseAmbient(nil); got != nil || diag != "" {
		t.Errorf("missing ambient returned %v, %q", got, diag)
	}
	for _, raw := range []string{
		"", "null", "[]", "1", "\"object\"", "{}", "{\"v\":1}", "{\"refs\":[]}",
		"{\"v\":1,\"refs\":null}", "{\"v\":1,\"refs\":{}}", "{\"v\":1,\"refs\":\"text\"}",
		"{\"v\":2,\"refs\":[]}", "{\"v\":1.0,\"refs\":[]}", "{\"v\":1e0,\"refs\":[]}",
		"{\"v\":\"1\",\"refs\":[]}", "{\"v\":1,\"refs\":[}", "{\"v\":1,\"refs\":[]}{ }",
		"{\"v\":1,\"refs\":[],\"unknown\":\"\xff\"}",
	} {
		if got, diag := ParseAmbient(&raw); got != nil || diag != AmbientIgnored {
			t.Errorf("invalid ambient %q returned %v, %q", raw, got, diag)
		}
	}
	const a, b = "aq:tool:kind:a", "aq:tool:kind:b"
	raw := ambientFixture(t, []any{a, 1, []int{}, map[string]string{}, true, nil, "bad", strings.Repeat("x", 257), b})
	if got, diag := ParseAmbient(&raw); !slices.Equal(got, []Ref{a, b}) || diag != AmbientDropped {
		t.Errorf("mixed array returned %v, %q", got, diag)
	}
	raw = "{\"unknown\":{\"x\":1},\"v\": 1 ,\"refs\":[\"aq:tool:kind:a\"]}"
	if got, diag := ParseAmbient(&raw); !slices.Equal(got, []Ref{a}) || diag != "" {
		t.Errorf("unknown key returned %v, %q", got, diag)
	}
}

func TestMergeOrderAndAmbientSlotCap(t *testing.T) {
	const a, b, c = "aq:tool:kind:a", "aq:tool:kind:b", "aq:tool:kind:c"
	raw := ambientFixture(t, []any{c, b, nil, a, c})
	if got, diag, err := Merge([]Ref{b, a, b}, &raw); !slices.Equal(got, []Ref{b, a, c}) || diag != AmbientDropped || err != nil {
		t.Fatalf("merged refs = %v, %q, %v", got, diag, err)
	}
	if got, diag, err := Merge([]Ref{b, "invalid"}, &raw); got != nil || diag != "" || !errors.Is(err, errInvalidRef) {
		t.Fatalf("invalid explicit with ambient = %v, %q, %v", got, diag, err)
	}
	values := make([]string, 0, 18)
	want := []Ref{b, a}
	for i := range 16 {
		value := fmt.Sprintf("aq:tool:kind:id%d", i)
		values = append(values, value)
		if i < 14 {
			want = append(want, Ref(value))
		}
	}
	values = append([]string{a, a}, values...)
	raw = ambientFixture(t, values)
	if got, diag, err := Merge([]Ref{b, a}, &raw); !slices.Equal(got, want) || diag != AmbientDropped || err != nil {
		t.Errorf("merged slot cap = %v, %q, %v", got, diag, err)
	}
	raw = ambientFixture(t, slices.Repeat([]string{b}, 17))
	if got, diag, err := Merge(want, &raw); !slices.Equal(got, want) || diag != "" || err != nil {
		t.Errorf("ambient duplicates used slots: %v, %q, %v", got, diag, err)
	}
}
