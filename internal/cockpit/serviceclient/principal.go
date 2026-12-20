package serviceclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

const PrincipalRefHeader = "Aquarium-Principal-Ref"

func (c *Client) InstanceID() string { return c.instanceID }

func (c *Client) IsPrincipalOpen(id string) bool {
	return c.operations[id].PrincipalBound && len(c.required.Values(PrincipalRefHeader)) == 0
}

// PrincipalEndOperation returns the manifest's sole bulk cleanup operation.
// Ambiguous or unsafe declarations are rejected before any open is dispatched.
func (c *Client) PrincipalEndOperation() (string, error) {
	var id string
	for _, op := range c.operations {
		if !op.PrincipalEnd {
			continue
		}
		if id != "" || !c.AllowsPrincipalCleanup(op.ID, "") ||
			c.tool == domain.ToolHaeryong && (op.ID != "render-principal-end" || op.Method != http.MethodPost ||
				op.Path != HaeryongPrincipalEndPath || op.Response != "none" || op.Remote == nil || *op.Remote) {
			return "", ErrOperation
		}
		id = op.ID
	}
	return id, nil
}

func (c *Client) AllowsPrincipalCleanup(id, handleParam string) bool {
	op, ok := c.operations[id]
	if !ok || op.Method == "" || op.PrincipalBound || op.Blocking || op.Cost != "" ||
		op.Actor == "project" || op.Class == "admin_config" || op.Confirm != nil || len(op.Preconditions) != 0 ||
		op.Body == "json" || op.Body == "stream" ||
		len(c.required.Values(PrincipalRefHeader)) != 0 || len(c.required.Values("Idempotency-Key")) != 0 ||
		c.credential != nil && !c.credential.permitsOperation(op) {
		return false
	}
	switch op.Idempotency {
	case "natural", "key-optional", "key-required":
	default:
		return false
	}
	params := map[string]string{}
	if c.tool == domain.ToolHaeryong && isRenderCloseOp(op) {
		sample := "version/session"
		if op.Path == DraftRenderClosePath {
			sample = "draft:draft/session"
		}
		params, _ = renderCleanupParams(op, handleParam, sample)
	} else if handleParam != "" {
		params[handleParam] = "handle"
	}
	_, err := routePath(op.Path, params)
	return err == nil
}

// CleanupPrincipal sends only Gul's opaque principal ref and the verified
// operation's handle, when applicable. A keyed cleanup reuses its journal key.
func (c *Client) CleanupPrincipal(ctx context.Context, id, principal, handleParam, handle string, key uuid.UUID) (string, error) {
	if !c.AllowsPrincipalCleanup(id, handleParam) {
		return "cleanup_contract_not_retryable", nil
	}
	headers := make(http.Header)
	headers.Set(PrincipalRefHeader, principal)
	switch c.operations[id].Idempotency {
	case "key-optional", "key-required":
		headers.Set("Idempotency-Key", key.String())
	}
	request := Request{TrustedHeader: headers}
	if c.tool == domain.ToolHaeryong && isRenderCloseOp(c.operations[id]) {
		var ok bool
		request.Params, ok = renderCleanupParams(c.operations[id], handleParam, handle)
		if !ok {
			return "invalid_render_session_handle", nil
		}
	} else if handleParam != "" {
		request.Params = map[string]string{handleParam: handle}
	}
	response, err := c.Do(ctx, id, request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	status := response.StatusCode
	if status >= 200 && status < 300 && status != http.StatusAccepted &&
		(c.tool != domain.ToolHaeryong || status == http.StatusNoContent) {
		return "", nil
	}
	raw, _ := readControl(response.Body)
	if rejection, ok := contracts.ClassifyServiceError(c.errorProfile, c.operationErrors, status, raw); ok {
		if rejection.Retryable {
			return "", errors.New("tool requested principal cleanup retry")
		}
		if rejection.Class == contracts.ActionRetry {
			return "tool_cleanup_retry_not_authorized", nil
		}
		return "tool_cleanup_" + string(rejection.Class), nil
	}
	switch status {
	case http.StatusAccepted, http.StatusRequestTimeout, http.StatusTooManyRequests,
		http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return "", errors.New("tool did not acknowledge principal cleanup")
	default:
		return fmt.Sprintf("tool_cleanup_http_%d", status), nil
	}
}
