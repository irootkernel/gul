package composition

import (
	"context"
	"os"
	"testing"
)

type countedControllerPicker struct {
	selected string
	calls    int
}

func (p *countedControllerPicker) PickFile(context.Context, string) (string, error) {
	p.calls++
	return p.selected, nil
}
func TestV2AdoptionNativeGuardPrecedesPickerAndVerifyFileReplacementRefused(t *testing.T) {
	r, db, p, b, selected, _ := adoptionV2Fixture(t)
	picker := &countedControllerPicker{selected: selected}
	if err := r.AdoptControllerFromPicker(t.Context(), "foreign", b.ID, picker); err == nil || picker.calls != 0 {
		t.Fatal("untrusted subject opened picker", err, picker.calls)
	}
	port := r.config.V2Port
	r.config.V2Port = nil
	if err := r.AdoptControllerFromPicker(t.Context(), "owner", b.ID, picker); err == nil || picker.calls != 0 {
		t.Fatal("legacy runtime exposed new native action", err, picker.calls)
	}
	r.config.V2Port = port
	body, err := os.ReadFile(selected)
	if err != nil {
		t.Fatal(err)
	}
	p.verifyHook = func() error {
		if err := os.Rename(selected, selected+".previous"); err != nil {
			return err
		}
		return os.WriteFile(selected, body, 0600)
	}
	if err = r.AdoptControllerFromPicker(t.Context(), "owner", b.ID, picker); err == nil {
		t.Fatal("file identity changed during provider verification")
	}
	current, err := db.Presentation().Binding(t.Context(), "owner", b.ID)
	if err != nil || current.ControllerBindingID != b.ControllerBindingID {
		t.Fatal("file replacement passed CAS", current, err)
	}
}
func TestV2AdoptionSameFileRetryCompletesExistingRefreshWithoutNewBinding(t *testing.T) {
	r, db, p, b, selected, _ := adoptionV2Fixture(t)
	p.fail = "profile"
	if err := r.AdoptControllerFromPicker(t.Context(), "owner", b.ID, selectedController(selected)); err == nil {
		t.Fatal("failed refresh accepted")
	}
	first, err := db.Presentation().Binding(t.Context(), "owner", b.ID)
	if err != nil {
		t.Fatal(err)
	}
	blocked, err := r.Reads.OperatorState(t.Context(), "owner", b.ID)
	if err != nil || !blocked.ControllerRefreshPending || blocked.CanClose || blocked.CanResolve || blocked.CanReleaseWriter {
		t.Fatal("post-CAS failure permitted mutations", blocked, err)
	}
	p.fail = ""
	if err = r.AdoptControllerFromPicker(t.Context(), "owner", b.ID, selectedController(selected)); err != nil {
		t.Fatal("same file retry failed", err)
	}
	again, err := db.Presentation().Binding(t.Context(), "owner", b.ID)
	if err != nil || again.ControllerBindingID != first.ControllerBindingID {
		t.Fatal("retry allocated another binding", again, err)
	}
	if pending, err := db.Presentation().ControllerRefreshPending(t.Context(), again.ControllerBindingID); err != nil || pending {
		t.Fatal("retry did not settle exact refresh", pending, err)
	}
}
