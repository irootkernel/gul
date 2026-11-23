package gateway

import (
	"errors"
	"strings"
	"testing"

	contract "github.com/rootkernel/gul/contract"
	clientv2 "github.com/rootkernel/gul/contract/generated/go/clientv2"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/contract/port"
	"github.com/rootkernel/gul/internal/provider"
	"google.golang.org/protobuf/proto"
)

// Constructed policy inputs, never publication or installed-provider evidence.
func productionPolicyFixture() (*pb.GetCapabilitiesResponse, contract.ReleaseIdentity) {
	release := contract.ReleaseIdentity{Version: "0.1.4", ProtocolVersion: 2, DescriptorSHA256: provider.H1Descriptor, ContractManifestSHA256: strings.Repeat("b", 64)}
	release.Executable.SHA256 = strings.Repeat("a", 64)
	c := &pb.GetCapabilitiesResponse{
		Context:         &pb.ResponseContext{ProtocolVersion: 2, ServerInstanceId: "published-fixture"},
		DolgoraeVersion: "0.1.4", DescriptorSha256: provider.H1Descriptor, ContractManifestSha256: release.ContractManifestSHA256,
		Protocol:              &pb.ProtocolCapabilities{RpcProtocolVersion: 2, MinimumClientProtocolVersion: 2, MaximumClientProtocolVersion: 2, EventProtocolVersion: 1, TimelineProtocolVersion: 1, EventProjectionVersion: 1, GrpcErrorDetailVersion: 2, ProjectionProfiles: []pb.ProjectionProfile{pb.ProjectionProfile_PROJECTION_PROFILE_OPERATIONAL}},
		ControllerCarrier:     &pb.CredentialCarrierCapabilities{SchemaId: contract.Admission().CredentialSchemaID, SchemaVersion: 1, SchemaSha256: port.ControllerCredentialSchemaSHA256, CarrierRootPolicy: pb.ControllerCarrierRootPolicy_CONTROLLER_CARRIER_ROOT_POLICY_DOLGORAE_OWNED_HOME, CarrierRootLocator: "home/.dolgorae/controller-carriers", ClientDescendantPattern: "<client>/<installation-id>/", SameUidRequired: true, RegularFileRequired: true, SymlinksForbidden: true, CreateExclusiveRequired: true, CapabilityByteLength: 32, CapabilityEncoding: pb.ControllerCapabilityEncoding_CONTROLLER_CAPABILITY_ENCODING_BASE64URL_NO_PADDING, NormalizedPrincipalRule: pb.ControllerPrincipalRule_CONTROLLER_PRINCIPAL_RULE_KIND_SUBJECT_ID_ELSE_KIND_INSTANCE_ID, ParentDirectoryMode: 0700, CredentialFileMode: 0600, MaximumFileBytes: 4096, InitialGeneration: 1, AcceptedControllerKinds: []pb.ControllerKind{pb.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT}},
		Features:              &pb.RuntimeFeatureCapabilities{PersistentRuns: true, EventReplay: true, ControllerTimeline: true, SafeClientProjection: true, ControllerBinding: true, PublicLocalSocket: true, ArtifactRetrieval: true, ControlModes: true, ReaderWriterAccess: true, DurableWriterAuthority: true},
		SupportedControlModes: []pb.ControlMode{pb.ControlMode_CONTROL_MODE_DIRECT_INTERACTIVE}, SupportedTransports: []pb.PublicTransport{pb.PublicTransport_PUBLIC_TRANSPORT_LOCAL_GRPC},
		ProfileLaunchMode: pb.ProfileLaunchMode_PROFILE_LAUNCH_MODE_DOLGORAE_OWNED_DIRECT_EXECUTABLE, NativeSubagentPolicy: pb.NativeSubagentPolicy_NATIVE_SUBAGENT_POLICY_ENABLED,
		Bounds:           &pb.SuccessorBounds{TimelinePageBytes: 4 << 20, ArtifactBytes: 32 << 20, ChunkBytes: 1 << 20},
		Artifacts:        &pb.ArtifactCapabilities{MaximumArtifactSize: 32 << 20, MaximumChunkSize: 1 << 20, DigestVerificationRequired: true, ExactByteLengthReported: true},
		Interactions:     &pb.InteractionCapabilities{MaximumResponseBytes: 65536, MaximumSafePayloadBytes: 8 << 20},
		SupportedMethods: provider.RequiredT8MethodsV2(),
	}
	return c, release
}

func TestProductionV2MissingReleaseIdentityHasDistinctHealth(t *testing.T) {
	g := New(Config{})
	g.setFailure(ErrReleaseIdentityMissing)
	if status := g.Status(); status.Health != "release_identity_missing" || status.ChannelReady {
		t.Fatal("missing identity mislabeled", status)
	}
}

func TestProductionV2RequiresPublishedIdentityAndExactRuntimeContract(t *testing.T) {
	valid, release := productionPolicyFixture()
	if err := productionAdmissionV2(valid, contract.QualifiedRelease()); !errors.Is(err, ErrReleaseIdentityMissing) {
		t.Fatal("historical v1 ledger admitted v2", err)
	}
	if err := productionAdmissionV2(valid, release); err != nil {
		t.Fatal("constructed exact policy", err)
	}
	// Verify both 64-method (H1Descriptor) and 65-method (StartReconciliationDescriptorSHA256) descriptors are admitted.
	valid65 := proto.Clone(valid).(*pb.GetCapabilitiesResponse)
	valid65.DescriptorSha256 = clientv2.StartReconciliationDescriptorSHA256
	valid65.SupportedMethods = append(append([]string(nil), valid.SupportedMethods...), "OperationService.ReconcileStartOperation")
	release65 := release
	release65.DescriptorSHA256 = clientv2.StartReconciliationDescriptorSHA256
	if err := productionAdmissionV2(valid65, release65); err != nil {
		t.Fatal("65-method start-reconciliation descriptor refused", err)
	}
	for _, row := range []struct {
		name   string
		change func(*pb.GetCapabilitiesResponse)
	}{
		{"version", func(c *pb.GetCapabilitiesResponse) { c.DolgoraeVersion = "0.1.5" }},
		{"descriptor", func(c *pb.GetCapabilitiesResponse) { c.DescriptorSha256 = strings.Repeat("d", 64) }},
		{"manifest", func(c *pb.GetCapabilitiesResponse) { c.ContractManifestSha256 = strings.Repeat("e", 64) }},
		{"protocol range", func(c *pb.GetCapabilitiesResponse) { c.Protocol.MinimumClientProtocolVersion = 3 }},
		{"event projection version", func(c *pb.GetCapabilitiesResponse) { c.Protocol.EventProjectionVersion = 2 }},
		{"no instance", func(c *pb.GetCapabilitiesResponse) { c.Context.ServerInstanceId = "" }},
		{"credential schema", func(c *pb.GetCapabilitiesResponse) { c.ControllerCarrier.SchemaSha256 = strings.Repeat("f", 64) }},
		{"credential security", func(c *pb.GetCapabilitiesResponse) { c.ControllerCarrier.SameUidRequired = false }},
		{"missing method", func(c *pb.GetCapabilitiesResponse) { c.SupportedMethods = c.SupportedMethods[1:] }},
		{"missing feature", func(c *pb.GetCapabilitiesResponse) { c.Features.SafeClientProjection = false }},
		{"zero bounds", func(c *pb.GetCapabilitiesResponse) { c.Bounds.ChunkBytes = 0 }},
		{"bad launch policy", func(c *pb.GetCapabilitiesResponse) {
			c.ProfileLaunchMode = pb.ProfileLaunchMode_PROFILE_LAUNCH_MODE_UNSPECIFIED
		}},
		{"future enum", func(c *pb.GetCapabilitiesResponse) { c.NativeSubagentPolicy = pb.NativeSubagentPolicy(99) }},
	} {
		t.Run(row.name, func(t *testing.T) {
			c := proto.Clone(valid).(*pb.GetCapabilitiesResponse)
			row.change(c)
			if err := productionAdmissionV2(c, release); err == nil {
				t.Fatal("unqualified runtime admitted")
			}
		})
	}
	extra := proto.Clone(valid).(*pb.GetCapabilitiesResponse)
	extra.SupportedMethods = append(extra.SupportedMethods, "Optional.FutureMethod")
	extra.Features.ReaderWriterAccess = false // Non-admission feature; durable authority remains required.
	if err := productionAdmissionV2(extra, release); err != nil {
		t.Fatal("extra optional method invalidated required subset", err)
	}
	var admitted provider.Admission
	if err := admitted.Negotiate(valid, provider.RequiredT8MethodsV2()...); err != nil {
		t.Fatal(err)
	}
	if err := admitted.CheckInstance("replacement"); err == nil {
		t.Fatal("replacement reused previous admission")
	}
	if err := admitted.CheckInstance(valid.Context.ServerInstanceId); err == nil {
		t.Fatal("invalidated admission survived")
	}
	if err := admitted.Negotiate(valid, provider.RequiredT8MethodsV2()...); err != nil {
		t.Fatal(err)
	}
}
