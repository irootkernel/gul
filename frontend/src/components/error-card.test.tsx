import {describe, expect, test} from "bun:test";
import {create} from "@bufbuild/protobuf";
import {Code, ConnectError} from "@connectrpc/connect";
import {renderToStaticMarkup} from "react-dom/server";
import {SettingsValidationErrorSchema} from "../../../api/generated/ts/gul/v2/gul_pb";
import {
  ErrorCard,
  extractConnectErrorMetadata,
  extractResponseErrorMetadata,
  extractSettingsValidationDetail,
} from "./error-card";

describe("ErrorCard & 1:1 request_id correlation", () => {
  test("renders observed fields cleanly without fabricating missing metadata", () => {
    const emptyHtml = renderToStaticMarkup(<ErrorCard message="요청 실패" />);
    expect(emptyHtml).toContain('role="alert"');
    expect(emptyHtml).toContain("요청 실패");
    expect(emptyHtml).not.toContain("gul-error-card__meta");
    expect(emptyHtml).not.toContain("요청 ID");

    const iframeHtml = renderToStaticMarkup(
      <ErrorCard
        message="뷰어 오류"
        error={{operation: "library.iframe.handshake", reason: "handshake_timeout", source: "iframe"}}
      />,
    );
    expect(iframeHtml).toContain('data-error-source="iframe"');
    expect(iframeHtml).toContain("뷰어 프레임/핸드셰이크 오류 (서버 API 오류가 아닙니다)");
    expect(iframeHtml).not.toContain("상태");
    expect(iframeHtml).not.toContain("요청 ID");
  });

  test("preserves 1:1 request_id correlation across 401/403/404/409/410/429/503 HTTP rejections and drops unsafe upstream text", () => {
    const statuses = [401, 403, 404, 409, 410, 429, 503] as const;
    for (const status of statuses) {
      const reqId = `11111111-2222-3333-4444-555555550${status}`;
      const canary = "RAW_UPSTREAM_PATH_/private/token=secret";
      const response = new Response(
        JSON.stringify({
          code: "tool_rejected",
          class: "denied",
          retryable: false,
          message: canary,
          details: canary,
          recovery: canary,
        }),
        {
          status,
          headers: {
            "Content-Type": "application/json",
            "X-Gul-Request-Id": reqId,
            "X-Gul-Error-Code": "gul_rejected",
            "X-Gul-Error-Reason": "access_denied",
          },
        },
      );
      const meta = extractResponseErrorMetadata(response, "cockpit.invoke", {
        code: "tool_rejected",
        class: "denied",
        retryable: false,
        message: canary,
      });
      expect(meta).toEqual({
        operation: "cockpit.invoke",
        status,
        code: "tool_rejected",
        reason: "access_denied",
        request_id: reqId,
        source: "api",
      });
      const html = renderToStaticMarkup(<ErrorCard message="거부됨" error={meta} />);
      expect(html).toContain(`data-request-id="${reqId}"`);
      expect(html).toContain(`data-http-status="${status}"`);
      expect(html).toContain(reqId);
      expect(html).toContain("tool_rejected");
      expect(html).toContain("access_denied");
      expect(html).not.toContain(canary);
    }
  });

  test("extracts ConnectError request_id and SettingsValidationError field/code", () => {
    const detail = create(SettingsValidationErrorSchema, {field: "port", code: "port_out_of_range"});
    const metadata = new Headers({
      "x-gul-request-id": "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
      "x-gul-error-code": "invalid_argument",
      "x-gul-error-reason": "port_out_of_range",
    });
    const ce = new ConnectError("invalid settings", Code.InvalidArgument, metadata, [
      {desc: SettingsValidationErrorSchema, value: detail},
    ]);
    expect(extractSettingsValidationDetail(ce)).toEqual({field: "port", code: "port_out_of_range"});
    expect(extractConnectErrorMetadata(ce, "settings.update")).toEqual({
      operation: "settings.update",
      status: 400,
      code: "invalid_argument",
      reason: "port_out_of_range",
      request_id: "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee",
      source: "api",
    });
  });

  test("does not synthesize unobserved HTTP status for HTTP 200 stream errors or unrejected Connect calls", () => {
    const streamError = new ConnectError(
      "stream ended",
      Code.PermissionDenied,
      new Headers({"x-gul-request-id": "bbbbbbbb-cccc-dddd-eeee-ffffffffffff"}),
    );
    const meta = extractConnectErrorMetadata(streamError, "events.watch");
    expect(meta.status).toBeUndefined();
    expect(meta.request_id).toBe("bbbbbbbb-cccc-dddd-eeee-ffffffffffff");
    expect(meta.code).toBe("permissiondenied");
    const html = renderToStaticMarkup(<ErrorCard message="스트림 종료" error={meta} />);
    expect(html).not.toContain("data-http-status=");
    expect(html).not.toContain("상태</dt>");

    const clientCancel = new ConnectError("aborted", Code.Canceled);
    const cancelMeta = extractConnectErrorMetadata(clientCancel, "sessions.list");
    expect(cancelMeta.status).toBeUndefined();
    expect(cancelMeta.source).toBe("client");

    const precond = new ConnectError(
      "precondition",
      Code.FailedPrecondition,
      new Headers({"x-gul-error-code": "failed_precondition", "x-gul-error-reason": "failed_precondition"}),
    );
    expect(extractConnectErrorMetadata(precond, "settings.completeSetup").status).toBe(400);
    const unimpl = new ConnectError(
      "unimplemented",
      Code.Unimplemented,
      new Headers({"x-gul-error-code": "unimplemented", "x-gul-error-reason": "not_found"}),
    );
    expect(extractConnectErrorMetadata(unimpl, "unknown.method").status).toBe(501);
  });
});
