package main

import (
	"context"
	"errors"
	"path/filepath"

	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/engine"
)

// Prepare only host setup from the exact supplied capture; never seed a Session.
func prepareBrowserDefaults(input request) error {
	items, err := engine.LoadProvisioningInputs(filepath.Join(input.Data, "provisioning-input.json"))
	if err != nil {
		return err
	}
	for _, item := range items {
		sel := item.GetSelection()
		cfg := sel.GetConfiguration()
		if cfg.GetRequestedAccess() != pb.CreationMode_CREATION_MODE_READ_ONLY {
			continue
		}
		_, err := config.Open(input.Data, config.Record{Schema: config.Schema, Revision: 1,
			Port: input.Ports["gul"], DolgoraeExecutable: input.Images["h3"].Path,
			WorkspaceRoots: []string{input.Workspace}, Policies: []string{sel.GetPolicyName()},
			ProvisioningFile: "provisioning-input.json", Defaults: config.Defaults{
				Profile: sel.GetProfileName(), Role: sel.GetRoleName(), Policy: sel.GetPolicyName(),
				Model: cfg.GetModel(), Effort: cfg.GetEffort(), EnterToSend: true}})
		return err
	}
	return errors.New("browser managed setup lacks read-only capture")
}

// An unresolved creation retains fixture custody; it never permits a new key.
func (r *runner) freshBrowserBinding(workspace string) (string, error) {
	listed, err := r.sessionClient().ListSessions(context.Background(), auth(r, &v2.ListSessionsRequest{Limit: 20}, false))
	if err != nil {
		return "", err
	}
	if len(listed.Msg.OpenCreations) != 0 || listed.Msg.NextBeforeSessionId != "" || len(listed.Msg.Sessions) > 1 {
		return "", errors.New("fresh browser creation identity unresolved")
	}
	if len(listed.Msg.Sessions) == 0 {
		return "", nil
	}
	s := listed.Msg.Sessions[0]
	if s.Name != "browser-fresh-session" || s.Mode != v2.SessionMode_SESSION_MODE_READ_ONLY ||
		s.WorkspaceId != workspace || s.SessionId == "" {
		return "", errors.New("fresh browser Session differs from owned intent")
	}
	return s.SessionId, nil
}

func (r *runner) freshBrowserFirst(id string) string {
	state, err := r.sessionClient().GetSession(context.Background(), auth(r, &v2.GetSessionRequest{SessionId: id}, false))
	must(err)
	first := ""
	for _, attempt := range state.Msg.SubmitAttempts {
		if attempt.Status == v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED && attempt.AcceptedTurnId != "" {
			if first != "" {
				panic("fresh browser first observation contains more than one accepted Turn")
			}
			first = attempt.AcceptedTurnId
		}
	}
	if first == "" {
		panic("fresh UI creation lacks accepted first Turn")
	}
	r.record("browser-fresh-creation", state.Msg)
	r.lastTurn[id] = first
	r.final(id)
	return first
}
