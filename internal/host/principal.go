package host

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	settingsconfig "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/domain"
)

// PrincipalService binds the verified I1 registration to its individual close
// fallback. LostOpenLease bounds the interval from dispatch to expiry of a
// possibly accepted open, including when the tool declares principal_end.
type PrincipalService struct {
	Registration     serviceclient.Registration
	CloseOperation   string
	CloseHandleParam string
	LostOpenLease    time.Duration
}

// PrincipalServiceResolver supplies trusted, pinned I1 contracts for tools
// with principal-bound operations. The registry still owns tool selection.
type PrincipalServiceResolver func(domain.ToolID) (PrincipalService, bool, error)

type principalTools struct {
	sessions *auth.Sessions
	repo     auth.CleanupRepository
	registry *settingsconfig.Store
	resolve  PrincipalServiceResolver
}

func (p principalTools) registration(tool domain.ToolID) (PrincipalService, string, error) {
	var configured domain.ToolRegistration
	if p.registry != nil {
		record, err := p.registry.Get()
		if err != nil {
			return PrincipalService{}, "", err
		}
		var found bool
		configured, found = record.Tools[tool]
		if !found || !configured.Enabled {
			return PrincipalService{}, "registration_removed", nil
		}
	}
	if p.resolve == nil {
		return PrincipalService{}, "", auth.ErrUnavailable
	}
	reg, found, err := p.resolve(tool)
	switch {
	case err != nil:
		return PrincipalService{}, "", err
	case !found:
		if p.registry != nil {
			return PrincipalService{}, "", auth.ErrUnavailable
		}
		return PrincipalService{}, "registration_removed", nil
	case reg.Registration.Tool.ID != tool:
		return PrincipalService{}, "registration_changed", nil
	case p.registry != nil && (configured.Locator != reg.Registration.Tool.Locator || configured.Pin != reg.Registration.Tool.Pin):
		return PrincipalService{}, "registration_changed", nil
	default:
		return reg, "", nil
	}
}

func (r PrincipalService) target(instance, generation string) auth.CleanupTarget {
	reg := r.Registration
	// Keep the persisted endpoint hash shape for existing cleanup jobs.
	var encodedGeneration []string
	if generation != "" {
		encodedGeneration = []string{generation}
	}
	endpoint, _ := json.Marshal(struct {
		Generation []string `json:",omitempty"`
		Transport  serviceclient.TransportKind
		SocketPath string
		Origin     string
		Locator    domain.ToolLocator
	}{encodedGeneration, reg.Endpoint.Transport, reg.Endpoint.SocketPath, reg.Endpoint.Origin, reg.Tool.Locator})
	pin, _ := json.Marshal(struct {
		ToolPin          domain.ToolPin
		APIPin           contracts.APIPin
		OperationPin     string
		CloseOperation   string
		CloseHandleParam string
	}{reg.Tool.Pin, reg.APIPin, reg.ManifestContractPin, r.CloseOperation, r.CloseHandleParam})
	return auth.CleanupTarget{ToolID: string(reg.Tool.ID), EndpointID: contracts.RawDigest(endpoint), PinID: contracts.RawDigest(pin), InstanceID: instance}
}

func (r PrincipalService) clientTarget(client *serviceclient.Client) auth.CleanupTarget {
	return r.target(client.InstanceID(), client.BindingIdentity())
}

// Open is the host seam for a typed principal-bound consumer. The caller's
// decoder must return a confirmed opaque handle before it can be published.
func (p principalTools) Open(ctx context.Context, tool domain.ToolID, operation string, input serviceclient.Request,
	decode func(*serviceclient.Response) (string, error), publish func(string) error,
) error {
	if _, err := p.sessions.Current(ctx); err != nil {
		return err
	}
	reg, reason, err := p.registration(tool)
	if err != nil || reason != "" {
		return auth.ErrUnavailable
	}
	callCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	client, err := serviceclient.Connect(callCtx, reg.Registration)
	cancel()
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	return p.openVerified(ctx, reg, client, operation, input, decode, publish)
}

func (p principalTools) openVerified(ctx context.Context, reg PrincipalService, client *serviceclient.Client, operation string, input serviceclient.Request,
	decode func(*serviceclient.Response) (string, error), publish func(string) error,
) error {
	if !client.IsPrincipalOpen(operation) || client.InstanceID() == "" {
		return serviceclient.ErrOperation
	}
	endOperation, err := client.PrincipalEndOperation()
	if err != nil {
		return err
	}
	if reg.LostOpenLease <= 0 || endOperation == "" && (reg.CloseHandleParam == "" ||
		!client.AllowsPrincipalCleanup(reg.CloseOperation, reg.CloseHandleParam)) {
		return serviceclient.ErrOperation
	}
	return p.sessions.OpenPrincipal(ctx, p.repo, reg.clientTarget(client), endOperation != "", reg.LostOpenLease,
		func(openCtx context.Context, principal string) (string, error) {
			if err := openCtx.Err(); err != nil {
				return "", err
			}
			// Drain an already dispatched response within the tool call budget
			// so a revocation can close a confirmed handle. The open barrier
			// independently cancels its authority to publish.
			deadline, _ := openCtx.Deadline()
			dispatch, cancel := context.WithDeadline(context.WithoutCancel(openCtx), deadline)
			defer cancel()
			input.TrustedHeader = toolOpenHeaders(input.TrustedHeader)
			input.TrustedHeader.Set(serviceclient.PrincipalRefHeader, principal)
			response, err := client.Do(dispatch, operation, input)
			if err != nil {
				return "", err
			}
			defer response.Body.Close()
			return decode(response)
		}, publish)
}

func toolOpenHeaders(headers http.Header) http.Header {
	safe := make(http.Header)
	for name, values := range headers {
		key := strings.ToLower(name)
		if key != "cookie" && key != "set-cookie" && key != "aquarium-principal-ref" && !strings.HasPrefix(key, "x-gul-") {
			safe[name] = values
		}
	}
	return safe
}

func (p principalTools) CleanupPrincipal(ctx context.Context, job auth.CleanupJob) (string, error) {
	reg, reason, err := p.registration(domain.ToolID(job.Target.ToolID))
	if err != nil || reason != "" {
		return reason, err
	}
	registered := reg.target(job.Target.InstanceID, "")
	if registered.PinID != job.Target.PinID || reg.Registration.Tool.ID != domain.ToolHaeryong && registered != job.Target {
		return "registration_changed", nil
	}
	if job.Mode == auth.CleanupLease {
		return "", nil
	}
	client, err := serviceclient.Connect(ctx, reg.Registration)
	if errors.Is(err, serviceclient.ErrPinChanged) || errors.Is(err, serviceclient.ErrInstanceChanged) {
		return "tool_identity_changed", nil
	}
	if err != nil {
		return "", err
	}
	defer client.CloseIdleConnections()
	if client.InstanceID() == "" {
		return "", auth.ErrUnavailable
	}
	if client.InstanceID() != job.Target.InstanceID {
		return "tool_instance_changed", nil
	}
	if reg.clientTarget(client) != job.Target {
		return "registration_changed", nil
	}
	operation, handleParam := reg.CloseOperation, reg.CloseHandleParam
	if job.Mode == auth.CleanupPrincipalEnd {
		operation, err = client.PrincipalEndOperation()
		handleParam = ""
		if err != nil || operation == "" {
			return "cleanup_contract_changed", nil
		}
	} else if !client.AllowsPrincipalCleanup(operation, handleParam) || handleParam == "" || job.HandleID == "" {
		return "cleanup_contract_changed", nil
	}
	key := uuid.NewSHA1(uuid.NameSpaceOID, []byte(job.PrincipalRef+":"+strconv.FormatInt(job.ID, 10)))
	return client.CleanupPrincipal(ctx, operation, job.PrincipalRef, handleParam, job.HandleID, key)
}
