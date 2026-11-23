package gateway

import (
	"errors"
	"slices"

	contract "github.com/rootkernel/gul/contract"
	clientv2 "github.com/rootkernel/gul/contract/generated/go/clientv2"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/contract/port"
	"github.com/rootkernel/gul/internal/provider"
)

var ErrReleaseIdentityMissing = errors.Join(ErrIdentity, errors.New("matching published public-v2 release identity unavailable"))

// Production admission consumes the published ledger. The historical v1 release
// and the explicitly isolated H3 candidate do not supply a released v2 identity.
func productionAdmissionV2(caps *pb.GetCapabilitiesResponse, release contract.ReleaseIdentity) error {
	if release.Version != "0.1.4" || release.ProtocolVersion != 2 ||
		(release.DescriptorSHA256 != provider.H1Descriptor && release.DescriptorSHA256 != clientv2.StartReconciliationDescriptorSHA256) || !lowerSHA256(release.ContractManifestSHA256) ||
		!lowerSHA256(release.Executable.SHA256) {
		return ErrReleaseIdentityMissing
	}
	if err := provider.ValidateCapabilitiesV2(caps, provider.RequiredT8MethodsV2()...); err != nil {
		return err
	}
	if caps.DolgoraeVersion != release.Version || caps.DescriptorSha256 != release.DescriptorSHA256 || caps.ContractManifestSha256 != release.ContractManifestSHA256 {
		return provider.ErrIncompatible
	}
	p, c, f, b := caps.GetProtocol(), caps.GetControllerCarrier(), caps.GetFeatures(), caps.GetBounds()
	if p.GetRpcProtocolVersion() != 2 || p.GetMinimumClientProtocolVersion() == 0 || p.GetMinimumClientProtocolVersion() > 2 || p.GetMaximumClientProtocolVersion() < 2 ||
		p.GetEventProtocolVersion() != 1 || p.GetTimelineProtocolVersion() != 1 || p.GetEventProjectionVersion() != 1 || p.GetGrpcErrorDetailVersion() != 2 ||
		!slices.Contains(p.GetProjectionProfiles(), pb.ProjectionProfile_PROJECTION_PROFILE_OPERATIONAL) ||
		c.GetSchemaVersion() != 1 || c.GetSchemaId() != contract.Admission().CredentialSchemaID || c.GetSchemaSha256() != port.ControllerCredentialSchemaSHA256 ||
		c.GetCarrierRootPolicy() != pb.ControllerCarrierRootPolicy_CONTROLLER_CARRIER_ROOT_POLICY_DOLGORAE_OWNED_HOME ||
		c.GetCarrierRootLocator() != "home/.dolgorae/controller-carriers" || c.GetClientDescendantPattern() != "<client>/<installation-id>/" ||
		!c.GetSameUidRequired() || !c.GetRegularFileRequired() || !c.GetSymlinksForbidden() || !c.GetCreateExclusiveRequired() ||
		c.GetCapabilityByteLength() != 32 || c.GetCapabilityEncoding() != pb.ControllerCapabilityEncoding_CONTROLLER_CAPABILITY_ENCODING_BASE64URL_NO_PADDING ||
		c.GetNormalizedPrincipalRule() != pb.ControllerPrincipalRule_CONTROLLER_PRINCIPAL_RULE_KIND_SUBJECT_ID_ELSE_KIND_INSTANCE_ID ||
		c.GetParentDirectoryMode() != 0700 || c.GetCredentialFileMode() != 0600 || c.GetMaximumFileBytes() != 4096 || c.GetInitialGeneration() != 1 ||
		!slices.Contains(c.GetAcceptedControllerKinds(), pb.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT) ||
		!f.GetPersistentRuns() || !f.GetEventReplay() || !f.GetControllerTimeline() || !f.GetSafeClientProjection() || !f.GetControllerBinding() ||
		!f.GetPublicLocalSocket() || !f.GetArtifactRetrieval() || !f.GetControlModes() || !f.GetDurableWriterAuthority() ||
		!slices.Contains(caps.GetSupportedControlModes(), pb.ControlMode_CONTROL_MODE_DIRECT_INTERACTIVE) ||
		!slices.Contains(caps.GetSupportedTransports(), pb.PublicTransport_PUBLIC_TRANSPORT_LOCAL_GRPC) ||
		caps.GetProfileLaunchMode() != pb.ProfileLaunchMode_PROFILE_LAUNCH_MODE_DOLGORAE_OWNED_DIRECT_EXECUTABLE ||
		caps.GetNativeSubagentPolicy() == pb.NativeSubagentPolicy_NATIVE_SUBAGENT_POLICY_UNSPECIFIED ||
		b.GetTimelinePageBytes() == 0 || b.GetTimelinePageBytes() > provider.MaximumPage ||
		b.GetArtifactBytes() == 0 || b.GetArtifactBytes() > provider.MaximumOriginal ||
		b.GetChunkBytes() == 0 || b.GetChunkBytes() > 1<<20 ||
		caps.GetArtifacts().GetMaximumArtifactSize() == 0 || caps.GetArtifacts().GetMaximumChunkSize() == 0 ||
		!caps.GetArtifacts().GetDigestVerificationRequired() || !caps.GetArtifacts().GetExactByteLengthReported() ||
		caps.GetInteractions().GetMaximumResponseBytes() == 0 || caps.GetInteractions().GetMaximumSafePayloadBytes() == 0 {
		return provider.ErrIncompatible
	}
	return nil
}

func lowerSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, c := range value {
		if c < '0' || c > '9' && c < 'a' || c > 'f' {
			return false
		}
	}
	return true
}
