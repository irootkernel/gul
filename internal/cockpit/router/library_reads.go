package router

import (
	"net/http"
	"slices"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

// LibraryInvoke identifies the bounded Library reads.
func (r *Router) LibraryInvoke(input Input) bool {
	if r == nil || input.Tool != domain.ToolHaeryong || input.Stream != nil {
		return false
	}
	_, registered := serviceclient.HaeryongLibraryReadByID(input.Operation)
	return registered
}

type LibraryCapabilities struct {
	Operations map[string]LibraryOperation `json:"operations"`
	Events     bool                        `json:"events"`
	Viewer     bool                        `json:"viewer"`
}

type LibraryOperation struct {
	Cost bool `json:"cost"`
}

// HaeryongLibraryPolicies binds Gul-reviewed K2 reads and local upload.
func HaeryongLibraryPolicies() map[string]Policy {
	policies := make(map[string]Policy)
	for _, read := range serviceclient.HaeryongLibraryReads() {
		policy := Policy{RemoteClass: "read", QueryFields: read.Query, ResponseSchemas: []string{contracts.HaeryongLibrarySchema}}
		if read.File {
			policy.DownloadName = "library-file"
			if read.ID == "get-drafts-id-file" {
				policy.DownloadName = "draft-file"
			}
		}
		policies[read.ID] = policy
	}
	policies["post-drafts-id-publish"] = Policy{RemoteClass: "action", Requires: "features.drafts", ResponseSchemas: []string{contracts.HaeryongLibrarySchema}}
	policies["post-drafts-id-reject"] = Policy{RemoteClass: "action", Requires: "features.drafts", ResponseSchemas: []string{contracts.HaeryongLibrarySchema}}
	policies["post-drafts-id-retry"] = Policy{RemoteClass: "action", Requires: "features.ai", ResponseSchemas: []string{contracts.HaeryongLibrarySchema}}
	policies["get-configuration"] = Policy{ResponseSchemas: []string{"haeryong.configuration/v1"}}
	policies["head-configuration"] = Policy{}
	policies["upload-entry-put"] = Policy{QueryFields: []string{"path", "kind"}, ResponseSchemas: []string{"haeryong.upload-entry/v1"}}
	return policies
}

func (c invocation) isLibraryRead(op contracts.Operation, policy Policy) bool {
	return c.target.Registration.ID == domain.ToolHaeryong &&
		slices.Contains(policy.ResponseSchemas, contracts.HaeryongLibrarySchema) && op.Class == "read"
}

func (c invocation) checkLibraryOperation(op contracts.Operation, policy Policy, read serviceclient.HaeryongLibraryRead) bool {
	expected := read.Operation()
	return c.isLibraryRead(op, policy) && op.Path == expected.Path && op.Method == expected.Method &&
		op.Body == "none" && op.Response == expected.Response && !op.PrincipalBound && op.Confirm == nil &&
		(op.Idempotency == "" || op.Idempotency == "natural") &&
		len(op.Effects) == 0 && len(op.Preconditions) == 0 &&
		(read.ID != "get-drafts-id-files" || read.ValidArguments(map[string]string{"id": "10000000-0000-0000-0000-000000000001"}, map[string]string{"revision": "1"}))
}

func (c invocation) libraryCapabilities() *LibraryCapabilities {
	info := &LibraryCapabilities{Operations: make(map[string]LibraryOperation)}
	for _, read := range serviceclient.HaeryongLibraryReads() {
		probe := c
		if read.File {
			probe.purpose = download
		}
		if op, policy, failure := probe.operation(read.ID); failure == nil && probe.isLibraryRead(op, policy) {
			info.Operations[read.ID] = LibraryOperation{Cost: op.Cost == "provider"}
		}
	}
	if c.target.OpenPrincipal != nil {
		op, found := c.target.Service.OperationAt(http.MethodPost, serviceclient.RenderOpenPath)
		info.Viewer = found && op.Class == "action" && op.PrincipalBound && op.Cost == "" &&
			(op.Requires == "" || c.target.Service.HasCapability(op.Requires)) &&
			(c.access.Ingress != Remote || remotePermitted(domain.ToolHaeryong, op, Policy{RemoteClass: "action"}))
	}
	info.Events = slices.Contains(c.target.Service.Events(), serviceclient.HaeryongLibraryEvents)
	return info
}
