package storage

import "testing"

func TestDiagnosticStateIsSubjectScopedAndContainsNoBindingIdentity(t *testing.T) {
	store, _ := openTestStore(t)
	seedSubjectFixture(t, store, "owner")
	seedSubjectFixture(t, store, "other")
	for _, row := range []struct{ id, subject, health string }{{"private-owner", "owner", "unknown"}, {"private-other", "other", "healthy"}} {
		if _, err := store.writer.ExecContext(t.Context(), "INSERT INTO controller_binding_references(binding_id,subject_id,credential_key,expected_controller_id,health) VALUES (?,?,?,?,?)",
			row.id, row.subject, "/private/carrier-secret", "private-controller", row.health); err != nil {
			t.Fatal(err)
		}
	}
	state, err := store.DiagnosticState(t.Context(), "owner")
	if err != nil || state.Version != schemaVersion || !state.HasBinding || !state.UnhealthyBinding || state.HasCheckpoint {
		t.Fatal("local diagnostics", state, err)
	}
	other, err := store.DiagnosticState(t.Context(), "other")
	if err != nil || !other.HasBinding || other.UnhealthyBinding {
		t.Fatal("subject isolation", other, err)
	}
	empty, err := store.DiagnosticState(t.Context(), "missing")
	if err != nil || empty.HasBinding || empty.UnhealthyBinding || empty.HasCheckpoint {
		t.Fatal("foreign binding leaked", empty, err)
	}
}
