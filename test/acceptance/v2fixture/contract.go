// Package v2fixture is an explicit, server-owned public-v2 test provider.
// Production code never imports it; controls are available only to the driver.
package v2fixture

import (
	"context"
	"strings"

	contract "github.com/rootkernel/gul/contract"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/contract/port"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"google.golang.org/protobuf/proto"
)

func capabilities() *pb.GetCapabilitiesResponse {
	kinds := []pb.InteractionKind{
		pb.InteractionKind_INTERACTION_KIND_USER_INPUT,
		pb.InteractionKind_INTERACTION_KIND_COMMAND_EXECUTION_APPROVAL,
		pb.InteractionKind_INTERACTION_KIND_FILE_CHANGE_APPROVAL,
		pb.InteractionKind_INTERACTION_KIND_PERMISSION_REQUEST,
		pb.InteractionKind_INTERACTION_KIND_MCP_ELICITATION,
	}
	interactions := &pb.InteractionCapabilities{KnownKinds: kinds, MaximumResponseBytes: 65536, MaximumSafePayloadBytes: 16 << 20}
	for _, kind := range kinds {
		interactions.Items = append(interactions.Items, &pb.InteractionCapability{Kind: kind, Support: pb.InteractionSupport_INTERACTION_SUPPORT_SUPPORTED})
	}
	return &pb.GetCapabilitiesResponse{
		Context:         &pb.ResponseContext{ProtocolVersion: 2, ServerInstanceId: "assembled-v2-fixture"},
		DolgoraeVersion: "0.1.4", DescriptorSha256: provider.H1Descriptor,
		SupportedMethods: provider.RequiredT2MethodsV2(), Interactions: interactions,
		Features: &pb.RuntimeFeatureCapabilities{},
		ControllerCarrier: &pb.CredentialCarrierCapabilities{
			SchemaId: contract.Admission().CredentialSchemaID, SchemaVersion: 1,
			SchemaSha256:            port.ControllerCredentialSchemaSHA256,
			CarrierRootLocator:      "home/.dolgorae/controller-carriers",
			CarrierRootPolicy:       pb.ControllerCarrierRootPolicy_CONTROLLER_CARRIER_ROOT_POLICY_DOLGORAE_OWNED_HOME,
			ClientDescendantPattern: "<client>/<installation-id>/",
			AcceptedControllerKinds: []pb.ControllerKind{pb.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT},
			CapabilityByteLength:    32, CapabilityEncoding: pb.ControllerCapabilityEncoding_CONTROLLER_CAPABILITY_ENCODING_BASE64URL_NO_PADDING,
			NormalizedPrincipalRule: pb.ControllerPrincipalRule_CONTROLLER_PRINCIPAL_RULE_KIND_SUBJECT_ID_ELSE_KIND_INSTANCE_ID,
			ParentDirectoryMode:     0700, CredentialFileMode: 0600, MaximumFileBytes: 4096, InitialGeneration: 1,
			SameUidRequired: true, RegularFileRequired: true, SymlinksForbidden: true, CreateExclusiveRequired: true,
		},
	}
}

func provisioning(_ context.Context, id, root, mode, model, effort string) (*pb.ProvisioningInput, error) {
	access := pb.CreationMode_CREATION_MODE_WRITABLE
	if mode == "read_only" {
		access = pb.CreationMode_CREATION_MODE_READ_ONLY
	}
	if mode != "can_edit" && mode != "read_only" {
		return nil, engine.ErrSetupRequired
	}
	if model == "" {
		model = "fixture-model"
	}
	if effort == "" {
		effort = "low"
	}
	return &pb.ProvisioningInput{
		Workspace: &pb.WorkspaceRef{ExpectedWorkspaceId: id, AbsolutePath: root},
		Selection: &pb.ProvisioningSelection{
			ProfileName: "fixture", RoleName: "general", PolicyName: "fixture",
			PolicySnapshotDigest:     "sha256:" + strings.Repeat("3", 64),
			AgentConfigurationDigest: "sha256:" + strings.Repeat("1", 64),
			Configuration: &pb.AdmittedConfiguration{
				ExecutionLane:   pb.ExecutionLane_EXECUTION_LANE_DEDICATED,
				PurposeKind:     pb.PurposeKind_PURPOSE_KIND_INTERACTIVE,
				RequestedAccess: access, Model: model, Effort: effort,
				InstructionIdentityDigest: "sha256:" + strings.Repeat("2", 64),
			},
		},
		Instructions: &pb.CapturedInstructions{RoleName: "general", RoleSnapshotDigest: "sha256:" + strings.Repeat("4", 64), InstructionIdentityDigest: "sha256:" + strings.Repeat("2", 64)},
	}, nil
}

func clone[T proto.Message](message T) T { return proto.Clone(message).(T) }
