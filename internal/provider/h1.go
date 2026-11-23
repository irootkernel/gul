package provider

import (
	"encoding/hex"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"connectrpc.com/connect"
	clientv2 "github.com/rootkernel/gul/contract/generated/go/clientv2"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

const H1Descriptor = "89610f4d3434bed95626ee7d495e0c3a8712f7354d3e385598e121a485e0e8f8"

// Admission belongs to one server instance and selected feature. Publication
// of H1 does not attach a provider or populate a successful admission.
type Admission struct{ instance string }

func (a *Admission) Negotiate(caps *pb.GetCapabilitiesResponse, methods ...string) error {
	a.instance = ""
	if len(methods) == 0 || caps == nil || !known(caps.ProtoReflect()) {
		return ErrInvalid
	}
	descriptor := caps.GetDescriptorSha256()
	if descriptor != H1Descriptor && descriptor != clientv2.StartReconciliationDescriptorSHA256 {
		return ErrInvalid
	}
	if err := clientv2.RequireMethods(caps, descriptor, methods...); err != nil {
		return err
	}
	a.instance = caps.GetContext().GetServerInstanceId()
	return nil
}
func (a *Admission) CheckInstance(instance string) error {
	if instance == "" || a.instance == "" || instance != a.instance {
		a.instance = ""
		return ErrInvalid
	}
	return nil
}

type AttemptContext struct {
	Method       string
	Mutation     bool
	Original     *pb.OperationRef
	PriorUnknown bool
}

// Classify describes this attempt's typed effect. Prior uncertainty is
// a separate durable fact and cannot be erased by a new request's refusal.
func Classify(err error, attempt AttemptContext) Classification {
	if !attempt.Mutation {
		return classifyRead(err)
	}
	if !validOriginal(attempt.Method, attempt.Original) {
		return Unknown
	}
	var rpc *connect.Error
	if !errors.As(err, &rpc) {
		return Unknown
	}
	var detail *pb.DolgoraeErrorDetail
	for _, d := range rpc.Details() {
		v, e := d.Value()
		if e != nil {
			return Unknown
		}
		if typed, ok := v.(*pb.DolgoraeErrorDetail); ok {
			if detail != nil {
				return Unknown
			}
			detail = typed
		}
	}
	if detail == nil || !known(detail.ProtoReflect()) || !proto.Equal(detail.GetOperation(), attempt.Original) || detail.GetOperationKind() != attempt.Original.GetOperationKind() {
		return Unknown
	}
	if detail.GetDolgoraeErrorCode() == "INTERNAL_ERROR" {
		return Unknown
	}
	// The pinned descriptor and mutation-policy bind method to operation kind.
	if !methodKind(attempt.Method, attempt.Original.GetOperationKind()) {
		return Unknown
	}
	classification := clientv2.MutationClassification(detail)
	if attempt.PriorUnknown && classification == pb.FailureClassification_FAILURE_CLASSIFICATION_REJECTED {
		return Unknown
	}
	switch classification {
	case pb.FailureClassification_FAILURE_CLASSIFICATION_REJECTED:
		return Rejected
	case pb.FailureClassification_FAILURE_CLASSIFICATION_RETRY_SAME_KEY:
		if !clientv2.AllowsKeyedRetry(attempt.Method) {
			return Unknown
		}
		return RetrySameKey
	case pb.FailureClassification_FAILURE_CLASSIFICATION_RECOVERY_NEEDED:
		return RecoveryNeeded
	default:
		return Unknown
	}
}
func validOriginal(method string, op *pb.OperationRef) bool {
	if op == nil || !known(op.ProtoReflect()) || op.IdempotencyKey == "" || !methodKind(method, op.OperationKind) {
		return false
	}
	s := op.GetCallerScope()
	if s.GetControllerKind() == pb.ControllerKind_CONTROLLER_KIND_UNSPECIFIED || s.GetControllerGeneration() == 0 || s.GetPrincipalRef() == "" || s.GetWorkspaceId() == "" {
		return false
	}
	switch method {
	case "RunService.StartRun":
		return s.GetProvisioningScope() == "run-start"
	case "ProvisioningService.InstallProvisioning":
		return s.GetProvisioningScope() == "provisioning-install"
	case "SpecialistService.OpenExternalEngagement":
		return s.GetProvisioningScope() == "external-engagement-open"
	}
	if op.OperationKind > pb.OperationKind_OPERATION_KIND_APPLY_MAINTENANCE {
		return false // Reads cannot acquire mutation classification authority.
	}
	switch strings.Split(method, ".")[0] {
	case "RunService", "WriterService", "InteractionService":
		return s.GetRunId() != ""
	case "BrokerService":
		return s.GetOrchestratedSessionId() != ""
	case "GroupService":
		return s.GetExternalEngagementId() != "" || s.GetOrchestratedSessionId() != ""
	case "SpecialistService":
		return s.GetExternalEngagementId() != ""
	default:
		return false
	}
}

func methodKind(method string, kind pb.OperationKind) bool {
	parts := strings.Split(method, ".")
	if len(parts) != 2 {
		return false
	}
	service := pb.File_dolgorae_public_v2_dolgorae_proto.Services().ByName(protoreflect.Name(parts[0]))
	if service == nil || service.Methods().ByName(protoreflect.Name(parts[1])) == nil {
		return false
	}
	// Public method names are CamelCase; OperationKind is its uppercase form.
	name := method[strings.LastIndex(method, ".")+1:]
	var canonical strings.Builder
	for i, r := range name {
		if unicode.IsUpper(r) && i > 0 {
			canonical.WriteByte('_')
		}
		canonical.WriteRune(unicode.ToUpper(r))
	}
	return "OPERATION_KIND_"+canonical.String() == kind.String()
}

// ValidateTimelineV2 enforces a complete normal encoded page before any page
// checkpoint is committed. Paging tokens are opaque and independent of events.
func ValidateTimelineV2(page *pb.ListRunTimelineItemsResponse, run, after string) error {
	if page == nil || !known(page.ProtoReflect()) || proto.Size(page) > MaximumPage || !page.CompletePage || page.EncodedByteLength != uint32(proto.Size(page)) || len(page.Items) > 100 || page.CapturedHeadCursor == "" || len(page.CapturedHeadCursor) > 2048 || len(page.GetNextAfterCursor()) > 2048 || page.GetNextAfterCursor() != "" && page.GetNextAfterCursor() == after {
		return ErrInvalid
	}
	metadata := proto.Clone(page).(*pb.ListRunTimelineItemsResponse)
	metadata.Items = nil
	if proto.Size(metadata) > 1<<20 {
		return ErrInvalid
	}
	for _, item := range page.Items {
		if item == nil || item.RunId != run || item.Cursor == "" || item.OccurredAt == nil || !item.OccurredAt.IsValid() {
			return ErrInvalid
		}
		switch content := item.Content.(type) {
		case *pb.TimelineItem_InlineText:
			if !utf8.ValidString(content.InlineText) || len(content.InlineText) > 1<<20 {
				return ErrInvalid
			}
		case *pb.TimelineItem_Artifact:
			a := content.Artifact
			if a == nil || a.ArtifactId == "" || a.ByteLength > 32<<20 || len(a.Sha256) != 64 || a.Sha256 != strings.ToLower(a.Sha256) {
				return ErrInvalid
			}
			if _, err := hex.DecodeString(a.Sha256); err != nil {
				return ErrInvalid
			}
		case nil:
			switch item.Type {
			case pb.TimelineItemType_TIMELINE_ITEM_TYPE_TURN_TERMINAL:
				if item.TurnId == "" || (item.GetStatus() != pb.TimelineItemStatus_TIMELINE_ITEM_STATUS_COMPLETED && item.GetStatus() != pb.TimelineItemStatus_TIMELINE_ITEM_STATUS_FAILED && item.GetStatus() != pb.TimelineItemStatus_TIMELINE_ITEM_STATUS_INTERRUPTED && item.GetStatus() != pb.TimelineItemStatus_TIMELINE_ITEM_STATUS_OUTCOME_UNKNOWN) {
					return ErrInvalid
				}
			case pb.TimelineItemType_TIMELINE_ITEM_TYPE_INTERACTION_OPENED, pb.TimelineItemType_TIMELINE_ITEM_TYPE_INTERACTION_RESOLVED:
				_, knownKind := pb.InteractionKind_name[int32(item.GetInteractionKind())]
				if item.TurnId == "" || item.GetInteractionId() == "" || len(item.GetInteractionId()) > 256 || !utf8.ValidString(item.GetInteractionId()) || strings.IndexByte(item.GetInteractionId(), 0) >= 0 || !knownKind || item.GetInteractionKind() == pb.InteractionKind_INTERACTION_KIND_UNSPECIFIED || item.InteractionSafeTitle == nil || len(item.GetInteractionSafeTitle()) > 512 || !utf8.ValidString(item.GetInteractionSafeTitle()) || strings.IndexByte(item.GetInteractionSafeTitle(), 0) >= 0 {
					return ErrInvalid
				}
				if item.Type == pb.TimelineItemType_TIMELINE_ITEM_TYPE_INTERACTION_OPENED {
					if item.GetStatus() != pb.TimelineItemStatus_TIMELINE_ITEM_STATUS_OPENED || item.GetInteractionStatus() != pb.InteractionStatus_INTERACTION_STATUS_PENDING {
						return ErrInvalid
					}
				} else if item.GetStatus() != pb.TimelineItemStatus_TIMELINE_ITEM_STATUS_RESOLVED || (item.GetInteractionStatus() != pb.InteractionStatus_INTERACTION_STATUS_RESOLVED && item.GetInteractionStatus() != pb.InteractionStatus_INTERACTION_STATUS_STALE) {
					return ErrInvalid
				}
			default:
				return ErrInvalid
			}
		default:
			return ErrInvalid
		}
	}
	return nil
}

// SafeCommand accepts only the producer's bounded projection. Raw argv has no
// input channel here. Invalid/private path projections are refused in full.
func safeCommand(command []string) ([]string, error) {
	if len(command) > 32 {
		return nil, ErrInvalid
	}
	for _, part := range command {
		lower := strings.ToLower(part)
		if !utf8.ValidString(part) || len(part) > 256 || strings.HasPrefix(part, "/") || strings.Contains(lower, ".dolgorae") || strings.Contains(lower, ".git/") || lower == ".git" || strings.HasSuffix(lower, "/.git") || strings.ContainsAny(part, "\x00\r\n") {
			return nil, ErrInvalid
		}
	}
	return append([]string(nil), command...), nil
}
