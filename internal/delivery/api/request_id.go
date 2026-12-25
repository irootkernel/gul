package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/logging"
)

const (
	RequestIDHeader   = "X-Gul-Request-Id"
	ErrorCodeHeader   = "X-Gul-Error-Code"
	ErrorReasonHeader = "X-Gul-Error-Reason"
)

type requestObservationKey struct{}

type requestObservation struct {
	id           string
	routePattern string

	mu           sync.Mutex
	code         string
	reason       string
	ingressClass string
	recorded     bool
}

func (o *requestObservation) setIngress(ingressClass string) {
	if o == nil || ingressClass == "" {
		return
	}
	o.mu.Lock()
	o.ingressClass = ingressClass
	o.mu.Unlock()
}

func (o *requestObservation) setRejection(code, reason, ingressClass string) {
	if o == nil {
		return
	}
	o.mu.Lock()
	if code != "" {
		o.code = code
	}
	if reason != "" {
		o.reason = reason
	}
	if ingressClass != "" {
		o.ingressClass = ingressClass
	}
	o.mu.Unlock()
}

func (o *requestObservation) snapshot(status int) (code, reason, ingressClass string, shouldLog bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	code, reason, ingressClass = o.code, o.reason, o.ingressClass
	if code == "" {
		code = defaultHTTPCode(status)
	}
	if reason == "" {
		reason = defaultHTTPReason(status)
	}
	if ingressClass == "" {
		ingressClass = "unknown"
	}
	if logging.ShouldRecordHTTPRejection(status) && !o.recorded {
		o.recorded = true
		shouldLog = true
	}
	return code, reason, ingressClass, shouldLog
}

// RequestID returns the outermost HTTP request_id bound to ctx, or a fresh UUID
// when called outside an HTTP boundary.
func RequestID(ctx context.Context) string {
	if obs, ok := ctx.Value(requestObservationKey{}).(*requestObservation); ok && obs != nil && obs.id != "" {
		return obs.id
	}
	return uuid.NewString()
}

// SetIngressClass records the resolved ingress class on the active request observation.
func SetIngressClass(ctx context.Context, ingressClass string) {
	if obs, ok := ctx.Value(requestObservationKey{}).(*requestObservation); ok && obs != nil {
		obs.setIngress(ingressClass)
	}
}

// ObserveRejection attaches closed safe rejection metadata to the active request.
func ObserveRejection(ctx context.Context, code, reason, ingressClass string) {
	if obs, ok := ctx.Value(requestObservationKey{}).(*requestObservation); ok && obs != nil {
		obs.setRejection(code, reason, ingressClass)
	}
}

// ObserveHTTP mints one outermost HTTP request_id per incoming request and
// records scrubbed http.rejected events for HTTP rejection statuses.
func ObserveHTTP(logger *logging.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if existing, ok := r.Context().Value(requestObservationKey{}).(*requestObservation); ok && existing != nil {
			if w.Header().Get(RequestIDHeader) == "" {
				w.Header().Set(RequestIDHeader, existing.id)
			}
			next.ServeHTTP(w, r)
			return
		}
		obs := &requestObservation{
			id:           uuid.NewString(),
			routePattern: knownRoutePattern(r.URL.Path),
		}
		w.Header().Set(RequestIDHeader, obs.id)
		recorder := &statusRecorder{
			ResponseWriter: w,
			obs:            obs,
			logger:         logger,
		}
		next.ServeHTTP(recorder, r.WithContext(context.WithValue(r.Context(), requestObservationKey{}, obs)))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	obs         *requestObservation
	logger      *logging.Logger
	wroteHeader bool
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *statusRecorder) FlushError() error {
	return http.NewResponseController(r.ResponseWriter).Flush()
}

func (r *statusRecorder) Flush() {
	_ = r.FlushError()
}

func (r *statusRecorder) WriteHeader(status int) {
	if r.wroteHeader {
		return
	}
	r.wroteHeader = true
	if status >= 400 {
		code, reason, ingressClass, shouldLog := r.obs.snapshot(status)
		if code != "" && r.Header().Get(ErrorCodeHeader) == "" {
			r.Header().Set(ErrorCodeHeader, code)
		}
		if reason != "" && r.Header().Get(ErrorReasonHeader) == "" {
			r.Header().Set(ErrorReasonHeader, reason)
		}
		if shouldLog && r.logger != nil {
			_ = r.logger.RecordHTTPRejected(logging.HTTPRejectedMetadata{
				Status:       status,
				Code:         code,
				Reason:       reason,
				RequestID:    r.obs.id,
				RoutePattern: r.obs.routePattern,
				IngressClass: ingressClass,
			})
		}
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(p []byte) (int, error) {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	return r.ResponseWriter.Write(p)
}

type requestObservationInterceptor struct {
	boundary *BrowserBoundary
}

func (i requestObservationInterceptor) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		resp, err := next(ctx, req)
		if err != nil {
			observeConnectError(ctx, i.boundary, err)
		}
		return resp, err
	}
}

func (i requestObservationInterceptor) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return next
}

func (i requestObservationInterceptor) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return func(ctx context.Context, conn connect.StreamingHandlerConn) error {
		err := next(ctx, conn)
		if err != nil {
			observeConnectError(ctx, i.boundary, err)
		}
		return err
	}
}

func observeConnectError(ctx context.Context, boundary *BrowserBoundary, err error) {
	var ingressClass string
	if boundary != nil {
		ingressClass = string(boundary.requestIngress(ctx))
	}
	code, reason := classifyConnectError(err)
	ObserveRejection(ctx, code, reason, ingressClass)
}

func classifyConnectError(err error) (code, reason string) {
	var connectErr *connect.Error
	if errors.As(err, &connectErr) {
		for _, detail := range connectErr.Details() {
			msg, err := detail.Value()
			if err != nil {
				continue
			}
			switch v := msg.(type) {
			case *gulv2.SettingsValidationError:
				return "invalid_argument", v.Code
			case *gulv2.DomainError:
				return strings.ToLower(strings.TrimPrefix(v.Code.String(), "ERROR_CODE_")), safeActionReason(v.Action)
			}
		}
	}
	c := connect.CodeOf(err)
	return c.String(), safeConnectCodeReason(c)
}

func safeActionReason(action gulv2.ActionClass) string {
	switch action {
	case gulv2.ActionClass_ACTION_CLASS_ABORT:
		return "aborted"
	case gulv2.ActionClass_ACTION_CLASS_FIX_REQUEST:
		return "fix_request"
	case gulv2.ActionClass_ACTION_CLASS_REFRESH_CAPABILITIES, gulv2.ActionClass_ACTION_CLASS_REFRESH_SNAPSHOT:
		return "refresh_required"
	case gulv2.ActionClass_ACTION_CLASS_OPERATOR_REPAIR:
		return "operator_repair"
	case gulv2.ActionClass_ACTION_CLASS_FIX_SOCKET_PATH:
		return "socket_path_too_long"
	default:
		return "domain_rejected"
	}
}

func safeConnectCodeReason(code connect.Code) string {
	switch code {
	case connect.CodeUnauthenticated:
		return "session_unauthenticated"
	case connect.CodePermissionDenied:
		return "permission_denied"
	case connect.CodeNotFound, connect.CodeUnimplemented:
		return "not_found"
	case connect.CodeAlreadyExists, connect.CodeAborted:
		return "conflict"
	case connect.CodeFailedPrecondition:
		return "failed_precondition"
	case connect.CodeResourceExhausted:
		return "rate_limited"
	case connect.CodeUnavailable:
		return "unavailable"
	case connect.CodeInvalidArgument:
		return "invalid_argument"
	default:
		return "rpc_rejected"
	}
}

func safeCockpitReason(failure contracts.RemoteError) string {
	switch failure.Class {
	case contracts.ActionEmpty:
		return "empty"
	case contracts.ActionRetry:
		return "retry_required"
	case contracts.ActionRefresh:
		return "refresh_required"
	case contracts.ActionReconcile:
		return "reconcile_required"
	case contracts.ActionFixRequest:
		return "fix_request"
	case contracts.ActionDenied:
		return "permission_denied"
	case contracts.ActionUnavailable:
		return "unavailable"
	case contracts.ActionTargetMissing:
		return "target_missing"
	case contracts.ActionTargetIncompatible:
		return "target_incompatible"
	case contracts.ActionIncompatible:
		return "incompatible"
	case contracts.ActionOperatorRepair:
		return "operator_repair"
	default:
		return "cockpit_rejected"
	}
}

func defaultHTTPCode(status int) string {
	switch status {
	case http.StatusUnauthorized:
		return "unauthenticated"
	case http.StatusForbidden:
		return "permission_denied"
	case http.StatusNotFound:
		return "not_found"
	case http.StatusConflict:
		return "conflict"
	case http.StatusGone:
		return "gone"
	case http.StatusTooManyRequests:
		return "resource_exhausted"
	case http.StatusServiceUnavailable:
		return "unavailable"
	case http.StatusBadRequest:
		return "invalid_request"
	default:
		return "rejected"
	}
}

func defaultHTTPReason(status int) string {
	switch status {
	case http.StatusUnauthorized:
		return "unauthenticated"
	case http.StatusForbidden:
		return "forbidden"
	case http.StatusNotFound:
		return "route_not_found"
	case http.StatusConflict:
		return "conflict"
	case http.StatusGone:
		return "resource_gone"
	case http.StatusTooManyRequests:
		return "rate_limited"
	case http.StatusServiceUnavailable:
		return "unavailable"
	case http.StatusBadRequest:
		return "invalid_request"
	default:
		return "rejected"
	}
}

var knownStaticRoutes = map[string]string{
	"/":                                                            "/",
	"/_gul/verify":                                                 "/_gul/verify",
	"/_gul/native-bootstrap":                                       "/_gul/native-bootstrap",
	"/cockpit/library/view":                                        "/cockpit/library/view",
	cockpitInvokePath:                                              cockpitInvokePath,
	cockpitDownloadPath:                                            cockpitDownloadPath,
	cockpitListWorktreesPath:                                       cockpitListWorktreesPath,
	cockpitListWorkspaceRefsPath:                                   cockpitListWorkspaceRefsPath,
	cockpitGetCorrelationLinksPath:                                 cockpitGetCorrelationLinksPath,
	cockpitWatchPath:                                               cockpitWatchPath,
	cockpitFocusPath:                                               cockpitFocusPath,
	libraryOpenPath:                                                libraryOpenPath,
	libraryGrantPath:                                               libraryGrantPath,
	libraryContextStagePath:                                        libraryContextStagePath,
	LibraryWatchPath:                                               LibraryWatchPath,
	LibraryPrefix + "Renew":                                        LibraryPrefix + "Renew",
	LibraryPrefix + "Close":                                        LibraryPrefix + "Close",
	LibraryPrefix + "Context":                                      LibraryPrefix + "Context",
	LibraryPrefix + "ReadBootstrap":                                LibraryPrefix + "ReadBootstrap",
	LibraryPrefix + "ReadPagePosition":                             LibraryPrefix + "ReadPagePosition",
	LibraryPrefix + "SavePagePosition":                             LibraryPrefix + "SavePagePosition",
	LibraryConsolePath:                                             LibraryConsolePath,
	LibraryConsoleIdentityPath:                                     LibraryConsoleIdentityPath,
	LibraryConsoleEventsPath:                                       LibraryConsoleEventsPath,
	LibrarySavePositionPath:                                        LibrarySavePositionPath,
	gulv2connect.AuthServiceFirstRunSetupProcedure:                 gulv2connect.AuthServiceFirstRunSetupProcedure,
	gulv2connect.AuthServiceLoginProcedure:                         gulv2connect.AuthServiceLoginProcedure,
	gulv2connect.AuthServiceLogoutProcedure:                        gulv2connect.AuthServiceLogoutProcedure,
	gulv2connect.AuthServiceGetSessionProcedure:                    gulv2connect.AuthServiceGetSessionProcedure,
	gulv2connect.AuthServiceStepUpProcedure:                        gulv2connect.AuthServiceStepUpProcedure,
	gulv2connect.AuthServiceListDeviceSessionsProcedure:            gulv2connect.AuthServiceListDeviceSessionsProcedure,
	gulv2connect.AuthServiceRevokeDeviceSessionProcedure:           gulv2connect.AuthServiceRevokeDeviceSessionProcedure,
	gulv2connect.SessionServiceListSessionsProcedure:               gulv2connect.SessionServiceListSessionsProcedure,
	gulv2connect.SessionServiceGetSessionProcedure:                 gulv2connect.SessionServiceGetSessionProcedure,
	gulv2connect.SessionServiceGetDraftProcedure:                   gulv2connect.SessionServiceGetDraftProcedure,
	gulv2connect.SessionServiceSaveDraftProcedure:                  gulv2connect.SessionServiceSaveDraftProcedure,
	gulv2connect.SessionServiceUpdateSessionProcedure:              gulv2connect.SessionServiceUpdateSessionProcedure,
	gulv2connect.SessionServiceGetCreationOptionsProcedure:         gulv2connect.SessionServiceGetCreationOptionsProcedure,
	gulv2connect.SessionServiceCreateSessionProcedure:              gulv2connect.SessionServiceCreateSessionProcedure,
	gulv2connect.SessionServiceRecoverCreationProcedure:            gulv2connect.SessionServiceRecoverCreationProcedure,
	gulv2connect.SessionServiceSubmitProcedure:                     gulv2connect.SessionServiceSubmitProcedure,
	gulv2connect.SessionServiceResolveUnknownSubmitProcedure:       gulv2connect.SessionServiceResolveUnknownSubmitProcedure,
	gulv2connect.SessionServiceListRolesProcedure:                  gulv2connect.SessionServiceListRolesProcedure,
	gulv2connect.SessionServiceGetRoleProcedure:                    gulv2connect.SessionServiceGetRoleProcedure,
	gulv2connect.SessionServiceSaveWorkspaceRoleProcedure:          gulv2connect.SessionServiceSaveWorkspaceRoleProcedure,
	gulv2connect.OperatorServiceListInteractionsProcedure:          gulv2connect.OperatorServiceListInteractionsProcedure,
	gulv2connect.OperatorServiceGetInteractionProcedure:            gulv2connect.OperatorServiceGetInteractionProcedure,
	gulv2connect.OperatorServiceResolveInteractionProcedure:        gulv2connect.OperatorServiceResolveInteractionProcedure,
	gulv2connect.OperatorServiceRecoverInteractionProcedure:        gulv2connect.OperatorServiceRecoverInteractionProcedure,
	gulv2connect.OperatorServiceGetOperatorStateProcedure:          gulv2connect.OperatorServiceGetOperatorStateProcedure,
	gulv2connect.OperatorServiceInterruptProcedure:                 gulv2connect.OperatorServiceInterruptProcedure,
	gulv2connect.OperatorServiceCloseProcedure:                     gulv2connect.OperatorServiceCloseProcedure,
	gulv2connect.OperatorServiceRecoverRunProcedure:                gulv2connect.OperatorServiceRecoverRunProcedure,
	gulv2connect.OperatorServiceReconcileRunProcedure:              gulv2connect.OperatorServiceReconcileRunProcedure,
	gulv2connect.OperatorServiceReleaseWriterProcedure:             gulv2connect.OperatorServiceReleaseWriterProcedure,
	gulv2connect.OperatorServiceResumeSessionProcedure:             gulv2connect.OperatorServiceResumeSessionProcedure,
	gulv2connect.FileServiceStageAttachmentProcedure:               gulv2connect.FileServiceStageAttachmentProcedure,
	gulv2connect.FileServiceDiscardAttachmentProcedure:             gulv2connect.FileServiceDiscardAttachmentProcedure,
	gulv2connect.FileServiceInspectPathProcedure:                   gulv2connect.FileServiceInspectPathProcedure,
	gulv2connect.FileServiceListDirectoryProcedure:                 gulv2connect.FileServiceListDirectoryProcedure,
	gulv2connect.FileServiceReadPreviewProcedure:                   gulv2connect.FileServiceReadPreviewProcedure,
	gulv2connect.FileServiceRefreshFilesProcedure:                  gulv2connect.FileServiceRefreshFilesProcedure,
	gulv2connect.FileServiceGetGitStatusProcedure:                  gulv2connect.FileServiceGetGitStatusProcedure,
	gulv2connect.FileServiceCompareFixedRevisionsProcedure:         gulv2connect.FileServiceCompareFixedRevisionsProcedure,
	gulv2connect.FileServiceWatchFileChangesProcedure:              gulv2connect.FileServiceWatchFileChangesProcedure,
	gulv2connect.FileServiceListChangedFilesProcedure:              gulv2connect.FileServiceListChangedFilesProcedure,
	gulv2connect.ConversationServiceListConversationProcedure:      gulv2connect.ConversationServiceListConversationProcedure,
	gulv2connect.ConversationServiceReadOriginalProcedure:          gulv2connect.ConversationServiceReadOriginalProcedure,
	gulv2connect.ConversationServiceListResultsProcedure:           gulv2connect.ConversationServiceListResultsProcedure,
	gulv2connect.ConversationServiceGetResultProcedure:             gulv2connect.ConversationServiceGetResultProcedure,
	gulv2connect.ConversationServiceGetResultGroupProcedure:        gulv2connect.ConversationServiceGetResultGroupProcedure,
	gulv2connect.ConversationServiceGetMergedResultProcedure:       gulv2connect.ConversationServiceGetMergedResultProcedure,
	gulv2connect.ConversationServiceReadResultChunkProcedure:       gulv2connect.ConversationServiceReadResultChunkProcedure,
	gulv2connect.EventsServiceWatchProcedure:                       gulv2connect.EventsServiceWatchProcedure,
	gulv2connect.EventsServiceFocusProcedure:                       gulv2connect.EventsServiceFocusProcedure,
	gulv2connect.PushServiceGetVapidKeyProcedure:                   gulv2connect.PushServiceGetVapidKeyProcedure,
	gulv2connect.PushServiceSubscribeProcedure:                     gulv2connect.PushServiceSubscribeProcedure,
	gulv2connect.PushServiceUnsubscribeProcedure:                   gulv2connect.PushServiceUnsubscribeProcedure,
	gulv2connect.PushServiceSendTestProcedure:                      gulv2connect.PushServiceSendTestProcedure,
	gulv2connect.SettingsServiceGetProcedure:                       gulv2connect.SettingsServiceGetProcedure,
	gulv2connect.SettingsServiceUpdateProcedure:                    gulv2connect.SettingsServiceUpdateProcedure,
	gulv2connect.SettingsServiceListProfilesProcedure:              gulv2connect.SettingsServiceListProfilesProcedure,
	gulv2connect.SettingsServiceGetHealthProcedure:                 gulv2connect.SettingsServiceGetHealthProcedure,
	gulv2connect.SettingsServiceRetryProviderProcedure:             gulv2connect.SettingsServiceRetryProviderProcedure,
	gulv2connect.SettingsServiceChooseHostFileProcedure:            gulv2connect.SettingsServiceChooseHostFileProcedure,
	gulv2connect.SettingsServiceCompleteSetupProcedure:             gulv2connect.SettingsServiceCompleteSetupProcedure,
	gulv2connect.SettingsServiceAdoptControllerProcedure:           gulv2connect.SettingsServiceAdoptControllerProcedure,
	gulv2connect.SettingsServiceListToolsProcedure:                 gulv2connect.SettingsServiceListToolsProcedure,
	gulv2connect.SettingsServiceSaveToolProcedure:                  gulv2connect.SettingsServiceSaveToolProcedure,
	gulv2connect.WorkspaceServiceListProcedure:                     gulv2connect.WorkspaceServiceListProcedure,
	gulv2connect.WorkspaceServiceListRootsProcedure:                gulv2connect.WorkspaceServiceListRootsProcedure,
	gulv2connect.WorkspaceServiceBrowseProcedure:                   gulv2connect.WorkspaceServiceBrowseProcedure,
	gulv2connect.WorkspaceServiceRegisterProcedure:                 gulv2connect.WorkspaceServiceRegisterProcedure,
	gulv2connect.WorkspaceServiceRegisterFromNativePickerProcedure: gulv2connect.WorkspaceServiceRegisterFromNativePickerProcedure,
	gulv2connect.WorkspaceServiceUpdateProcedure:                   gulv2connect.WorkspaceServiceUpdateProcedure,
	gulv2connect.WorkspaceServiceRemoveProcedure:                   gulv2connect.WorkspaceServiceRemoveProcedure,
	gulv2connect.DiagnosticsServiceGetSummaryProcedure:             gulv2connect.DiagnosticsServiceGetSummaryProcedure,
}

func knownRoutePattern(path string) string {
	if route, ok := knownStaticRoutes[path]; ok {
		return route
	}
	if strings.HasPrefix(path, LibraryPanelPrefix) {
		method := strings.TrimPrefix(path, LibraryPanelPrefix)
		if _, ok := libraryPanelRoutes[method]; ok {
			return LibraryPanelPrefix + method
		}
		return LibraryPanelPrefix + "*"
	}
	if strings.HasPrefix(path, LibraryManagerPrefix) {
		method := strings.TrimPrefix(path, LibraryManagerPrefix)
		if _, ok := libraryManagerRoutes[method]; ok {
			return LibraryManagerPrefix + method
		}
		return LibraryManagerPrefix + "*"
	}
	if strings.HasPrefix(path, contracts.LibraryLogicalPrefix) {
		return contracts.LibraryLogicalPrefix + "*"
	}
	if strings.HasPrefix(path, contracts.LibrarySavePrefix) {
		return contracts.LibrarySavePrefix + "*"
	}
	if path == contracts.RenderLoaderPath {
		return contracts.RenderLoaderPath
	}
	if strings.HasPrefix(path, contracts.RenderProxyVersionPrefix) {
		return contracts.RenderProxyVersionPrefix + "*"
	}
	if strings.HasPrefix(path, contracts.RenderProxyDraftPrefix) {
		return contracts.RenderProxyDraftPrefix + "*"
	}
	if strings.HasPrefix(path, "/assets/") {
		return "/assets/*"
	}
	if strings.HasPrefix(path, "/gul.v2.") {
		return "/gul.v2.*"
	}
	return "/unmatched"
}
