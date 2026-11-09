package main

import (
	"context"
	"errors"

	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
)

// Recover only the original creation identity. UNKNOWN never starts a new Create.
func (r *runner) recoverCreation(original *v2.CreateSessionResponse) *v2.CreateSessionResponse {
	first := original.GetCreation()
	if first.GetClientAttemptId() == "" || first.GetAttemptId() == "" {
		panic("unknown creation lacks original identity")
	}
	recover := func(action v2.CreationRecoveryAction) *v2.RecoverCreationResponse {
		response, err := r.mutationSessionClient().RecoverCreation(context.Background(), auth(r, &v2.RecoverCreationRequest{ClientAttemptId: first.ClientAttemptId, Action: action}, true))
		must(err)
		r.record("original-creation-"+action.String(), response.Msg)
		current := response.Msg.GetCreation()
		if current.GetClientAttemptId() != first.ClientAttemptId || current.GetAttemptId() != first.AttemptId {
			panic("creation recovery changed original identity")
		}
		return response.Msg
	}
	checked := recover(v2.CreationRecoveryAction_CREATION_RECOVERY_ACTION_CHECK_STATUS)
	current := checked.GetCreation()
	if current.GetRetryAllowed() && (current.GetSubstate() == v2.AttemptSubstate_ATTEMPT_SUBSTATE_RETRY_SAME_KEY || current.GetSubstate() == v2.AttemptSubstate_ATTEMPT_SUBSTATE_NOT_ACCEPTED_RETRYABLE) {
		checked = recover(v2.CreationRecoveryAction_CREATION_RECOVERY_ACTION_RETRY_SAME_KEY)
	}
	if checked.GetCreation().GetStatus() != v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED || checked.GetSession() == nil {
		panic(errors.New("original native creation remains unresolved; no new key or fixture repair"))
	}
	return &v2.CreateSessionResponse{Session: checked.Session, Creation: checked.Creation}
}
