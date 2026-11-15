package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
)

type queueScope struct {
	Kind string `json:"scope_kind"`
	Ref  string `json:"scope_ref"`
}

type queueHeld struct {
	Schema  string                     `json:"schema"`
	Request string                     `json:"request_sha256"`
	Scope   queueScope                 `json:"scope"`
	Member  functionalSpecialistMember `json:"member"`
	Task    functionalSpecialistTask   `json:"task"`
	Entered bool                       `json:"first_native_entered"`
}

type queueWait struct {
	Task     functionalSpecialistTask `json:"task"`
	TimedOut bool                     `json:"wait_timed_out"`
}

type queueOrder struct {
	Schema       string                   `json:"schema"`
	Request      string                   `json:"request_sha256"`
	Scope        queueScope               `json:"scope"`
	Member       string                   `json:"member_ref"`
	A            string                   `json:"task_a"`
	B            string                   `json:"task_b"`
	Assignment   functionalSpecialistTask `json:"assignment_b"`
	Observations map[string]queueWait     `json:"observations"`
	Environment  string                   `json:"environment_observation"`
	Events       []struct {
		Ordinal int    `json:"ordinal"`
		Kind    string `json:"kind"`
		Reason  string `json:"reason"`
	} `json:"events"`
	Failures []string `json:"failures"`
}

func validateQueueHeld(held queueHeld, request string) error {
	if held.Schema != "gul.native-queue-held/v1" || held.Request != request || !held.Entered ||
		held.Scope.Kind != "orchestrated_session" || held.Scope.Ref == "" ||
		held.Member.Member == "" || held.Member.Run == "" || held.Member.Run == held.Scope.Ref ||
		held.Member.Scope != held.Scope.Ref || held.Member.ScopeKind != held.Scope.Kind ||
		held.Member.Role != "observer" || held.Task.Task == "" ||
		held.Task.Member != held.Member.Member || held.Task.Accepted == "" {
		return errors.New("queue held proof identity differs")
	}
	return nil
}

// A closed, private file is linked into place without replacing an existing
// notice. Readers can never observe a partially written JSON document.
func publishQueueNotice(path string, value any) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".queue-notice-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err = file.Chmod(0600); err != nil {
		return err
	}
	if err = json.NewEncoder(file).Encode(value); err != nil {
		return err
	}
	if err = file.Sync(); err != nil {
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return os.Link(file.Name(), path)
}

func queueStepFailed(step func()) (failed bool) {
	defer func() {
		if recover() != nil {
			failed = true
		}
	}()
	step()
	return false
}

// Recover inside each step so the final observation still runs after a failed
// kernel observation or notice. The caller's Close defer runs only on return.
func settleQueueObservation(observe func(), notice func(bool) error, final func()) error {
	observationFailed := queueStepFailed(observe)
	noticeFailed := queueStepFailed(func() { must(notice(!observationFailed)) })
	if noticeFailed && !observationFailed {
		_ = queueStepFailed(func() { must(notice(false)) })
	}
	finalFailed := queueStepFailed(final)
	if observationFailed || noticeFailed || finalFailed {
		return errors.New("queue environment or final observation failed; original failure retained")
	}
	return nil
}

func validateQueueOrder(order queueOrder, request string, a, b *functionalSpecialistReceipt) error {
	if order.Schema != "gul.native-queue-order/v1" || order.Request != request ||
		order.Scope.Kind != a.Scope.Kind || order.Scope.Ref != a.Scope.Ref ||
		order.Member != a.Member.Member || order.A != a.Task.Task || order.B != b.Task.Task ||
		a.Scope != b.Scope || a.Member.Member != b.Member.Member || a.Member.Run != b.Member.Run ||
		a.Task.Task == b.Task.Task || order.Environment != "observed" || len(order.Failures) != 0 ||
		order.Assignment.Task != b.Task.Task || order.Assignment.Member != b.Member.Member ||
		order.Assignment.Accepted != b.Task.Accepted || order.Assignment.State != "queued" {
		return errors.New("queue original identity or observation differs")
	}
	for name, receipt := range map[string]*functionalSpecialistReceipt{"observe-a": a, "observe-b": b} {
		observation, ok := order.Observations[name]
		stateOK := observation.Task.State == "queued"
		if name == "observe-a" {
			stateOK = observation.Task.State == "running" || observation.Task.State == "dispatching" || observation.Task.State == "claimed"
		}
		if !ok || !observation.TimedOut || !stateOK || observation.Task.Task != receipt.Task.Task ||
			observation.Task.Member != receipt.Member.Member || observation.Task.Accepted != receipt.Task.Accepted {
			return errors.New("queue timeout0 did not preserve the original nonterminal Task")
		}
	}
	if len(order.Observations) != 2 || len(order.Events) != 4 {
		return errors.New("queue event or observation inventory differs")
	}
	for i, expected := range []string{"a-entered", "b-queued-observed", "gate-released", "b-entered"} {
		event := order.Events[i]
		if event.Ordinal != i+1 || event.Kind != expected || expected == "gate-released" && event.Reason != "queue-observed" {
			return errors.New("queue native event order differs")
		}
	}
	return nil
}

func readQueueJSON(path string, target any) error {
	var value json.RawMessage
	if err := readM2PrivateJSON(path, &value); err != nil {
		return err
	}
	return json.Unmarshal(value, target)
}

func (r *runner) runFunctionalQueue(workspace string) {
	created := r.createMode(workspace, "specialist-queue", "GUL_F7_PRIMARY_QUEUE", v2.SessionMode_SESSION_MODE_READ_ONLY)
	if created.Session.Mode != v2.SessionMode_SESSION_MODE_READ_ONLY {
		panic("queue Primary mode changed")
	}
	id := created.Session.SessionId
	request := digestFile(filepath.Join(r.input.Home, "gate-b-approved-request.json"))
	var held queueHeld
	observe := func() {
		var body json.RawMessage
		must(waitM2PrivateJSON(context.Background(), filepath.Join(r.input.Home, "specialist-queue-held.json"), &body, 120*time.Second))
		must(json.Unmarshal(body, &held))
		must(validateQueueHeld(held, request))
		r.observeNativeHome()
		r.observeNativeCodeHome(r.input.ObserverCodexHome)
	}
	notice := func(observed bool) error {
		outcome, name := "aborted", "abort"
		value := map[string]any{"schema": "gul.native-queue-observation/v1", "request_sha256": request}
		if observed {
			outcome, name = "observed", "observed"
			value["scope"] = held.Scope
			value["member_ref"] = held.Member.Member
			value["run_ref"] = held.Member.Run
		} else {
			value["reason"] = "held_or_environment_observation_failed"
		}
		value["outcome"] = outcome
		return publishQueueNotice(filepath.Join(r.input.Home, "specialist-queue-"+name+".json"), value)
	}
	must(settleQueueObservation(observe, notice, func() { r.final(id) }))
	// The Primary has completed both originals and released the member before
	// any queue or Gul result assertion below can terminate this driver case.
	a, b := r.specialistReceipt("queue-inline"), r.specialistReceipt("queue-artifact")
	var order queueOrder
	must(readQueueJSON(filepath.Join(r.input.Home, "specialist-queue-order.json"), &order))
	must(validateQueueOrder(order, request, a, b))
	must(json.NewEncoder(r.evidence).Encode(map[string]any{"kind": "specialist-queue-order", "order": order}))
	r.readSpecialistResult(id, a, []byte("GUL_F7_QUEUE_A"))
	r.readSpecialistResult(id, b, []byte("GUL_F7_QUEUE_B"))
}
