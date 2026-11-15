package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestQueueObservationFailureSettlesBeforeCallerCleanup(t *testing.T) {
	for _, failure := range []string{"none", "observe", "notice-error", "notice-panic", "final"} {
		t.Run(failure, func(t *testing.T) {
			var steps []string
			err := settleQueueObservation(func() {
				steps = append(steps, "observe")
				if failure == "observe" {
					panic("kernel observation")
				}
			}, func(observed bool) error {
				if !observed {
					steps = append(steps, "abort")
					return nil
				}
				steps = append(steps, "observed")
				if failure == "notice-error" {
					return errors.New("publication failed")
				}
				if failure == "notice-panic" {
					panic("notice failure")
				}
				return nil
			}, func() {
				steps = append(steps, "drain-release-root-final")
				if failure == "final" {
					panic("unverified final")
				}
			})
			steps = append(steps, "caller-close")
			expected := []string{"observe", "observed", "drain-release-root-final", "caller-close"}
			if failure == "observe" {
				expected[1] = "abort"
			}
			if failure == "notice-error" || failure == "notice-panic" {
				expected = []string{"observe", "observed", "abort", "drain-release-root-final", "caller-close"}
			}
			if !reflect.DeepEqual(steps, expected) {
				t.Fatalf("unsafe sequence: %v", steps)
			}
			if (err == nil) != (failure == "none") {
				t.Fatalf("failure lost: %v", err)
			}
		})
	}
}

func TestQueueNoticePublicationNeverReplacesExistingOrAlias(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "notice.json")
	if err := publishQueueNotice(path, map[string]string{"outcome": "observed"}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]string
	if err := readM2PrivateJSON(path, &value); err != nil || value["outcome"] != "observed" {
		t.Fatalf("incomplete or nonprivate notice: %v %v", value, err)
	}
	if err := publishQueueNotice(path, map[string]string{"outcome": "aborted"}); err == nil {
		t.Fatal("notice replaced")
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("original notice changed")
	}
	alias := filepath.Join(dir, "alias")
	if err := os.Symlink(path, alias); err != nil {
		t.Fatal(err)
	}
	if err := publishQueueNotice(alias, map[string]string{"outcome": "aborted"}); err == nil {
		t.Fatal("alias followed")
	}
	after, _ = os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("alias target changed")
	}
}

func queueTestReceipts() (*functionalSpecialistReceipt, *functionalSpecialistReceipt, queueOrder) {
	a := &functionalSpecialistReceipt{Member: &functionalSpecialistMember{Member: "member", Run: "worker"},
		Task: &functionalSpecialistTask{Task: "a", Member: "member", Accepted: "accepted-a"}}
	a.Scope.Kind, a.Scope.Ref = "orchestrated_session", "root"
	b := *a
	b.Task = &functionalSpecialistTask{Task: "b", Member: "member", Accepted: "accepted-b"}
	order := queueOrder{Schema: "gul.native-queue-order/v1", Request: "request", Scope: queueScope{"orchestrated_session", "root"},
		Member: "member", A: "a", B: "b", Environment: "observed", Assignment: *b.Task,
		Observations: map[string]queueWait{"observe-a": {Task: *a.Task, TimedOut: true}, "observe-b": {Task: *b.Task, TimedOut: true}}}
	order.Assignment.State = "queued"
	for key, state := range map[string]string{"observe-a": "running", "observe-b": "queued"} {
		entry := order.Observations[key]
		entry.Task.State = state
		order.Observations[key] = entry
	}
	for i, kind := range []string{"a-entered", "b-queued-observed", "gate-released", "b-entered"} {
		order.Events = append(order.Events, struct {
			Ordinal int    `json:"ordinal"`
			Kind    string `json:"kind"`
			Reason  string `json:"reason"`
		}{i + 1, kind, ""})
	}
	order.Events[2].Reason = "queue-observed"
	return a, &b, order
}

func TestQueueOrderRequiresOriginalNonterminalAndNativeOrder(t *testing.T) {
	a, b, order := queueTestReceipts()
	if err := validateQueueOrder(order, "request", a, b); err != nil {
		t.Fatal(err)
	}
	mutations := []func(*queueOrder){
		func(v *queueOrder) { v.Environment = "aborted" },
		func(v *queueOrder) { v.Failures = []string{"environment_observation_aborted"} },
		func(v *queueOrder) { v.Events[2], v.Events[3] = v.Events[3], v.Events[2] },
		func(v *queueOrder) { v.Events[0].Ordinal = 2 },
		func(v *queueOrder) { v.B = v.A },
		func(v *queueOrder) { v.Assignment.State = "running" },
		func(v *queueOrder) {
			x := v.Observations["observe-b"]
			x.Task.State = "completed"
			v.Observations["observe-b"] = x
		},
		func(v *queueOrder) {
			x := v.Observations["observe-a"]
			x.TimedOut = false
			v.Observations["observe-a"] = x
		},
		func(v *queueOrder) {
			x := v.Observations["observe-b"]
			x.Task.Accepted = "foreign"
			v.Observations["observe-b"] = x
		},
	}
	for i, mutate := range mutations {
		_, _, copy := queueTestReceipts()
		mutate(&copy)
		if err := validateQueueOrder(copy, "request", a, b); err == nil {
			t.Fatalf("unsafe observation %d admitted", i)
		}
	}
}

func TestQueueHeldRequiresCurrentRequestAndActualEntry(t *testing.T) {
	held := queueHeld{Schema: "gul.native-queue-held/v1", Request: "request", Scope: queueScope{"orchestrated_session", "root"},
		Member: functionalSpecialistMember{Member: "member", Run: "worker", ScopeKind: "orchestrated_session", Scope: "root", Role: "observer"},
		Task:   functionalSpecialistTask{Task: "a", Member: "member", Accepted: "accepted-a"}, Entered: true}
	if err := validateQueueHeld(held, "request"); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*queueHeld){
		func(v *queueHeld) { v.Entered = false }, func(v *queueHeld) { v.Request = "foreign" },
		func(v *queueHeld) { v.Task.Member = "foreign" }, func(v *queueHeld) { v.Member.Scope = "foreign" },
	} {
		copy := held
		change(&copy)
		if err := validateQueueHeld(copy, "request"); err == nil {
			t.Fatal("untrusted held proof admitted")
		}
	}
}
