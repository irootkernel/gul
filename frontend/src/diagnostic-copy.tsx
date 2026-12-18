import {useState} from "react";
import {useQuery} from "@tanstack/react-query";
import {DiagnosticHealth, type GetSummaryResponse} from "../../api/generated/ts/gul/v2/gul_pb";
import {ErrorCard, extractConnectErrorMetadata} from "./components/error-card";
import type {ReadClients} from "./read-clients";
import {diagnosticCapabilityCopy, diagnosticErrorCopy, diagnosticHealthCopy, diagnosticVersionCopy, type DiagnosticHealthToken} from "./i18n/ko";

const healthNames: Record<DiagnosticHealth, DiagnosticHealthToken> = {
  [DiagnosticHealth.UNSPECIFIED]: "unknown",
  [DiagnosticHealth.READY]: "ready",
  [DiagnosticHealth.UNAVAILABLE]: "unavailable",
  [DiagnosticHealth.BLOCKED]: "blocked",
  [DiagnosticHealth.INCOMPATIBLE]: "incompatible",
  [DiagnosticHealth.STORED]: "stored",
  [DiagnosticHealth.NOT_PRESENT]: "not_present",
};
const providerHealth = new Set(["ready", "unavailable", "incompatible", "release_identity_missing", "collision", "restart_exhausted", "restarting", "cooldown", "stopped"]);
const safeErrors = new Set(["PROVIDER_UNAVAILABLE", "PROVIDER_INCOMPATIBLE", "SOCKET_CLEANUP_BLOCKED", "CONTROLLER_BINDING_UNVERIFIED"]);
const safeServeReasons = new Set([
  "disabled_clean", "not_tested", "verified", "stale_serve_when_disabled",
  "foreground_serve_unsupported", "wrong_upstream", "funnel_enabled",
  "serve_missing", "node_mismatch", "tailscale_unavailable",
  "serve_unsafe", "proof_expired",
]);
export const serveReasonCopy: Record<string, string> = {
  disabled_clean: "원격 접속이 꺼져 있으며 Gul 포트를 가리키는 Serve 매핑이 없습니다.",
  not_tested: "원격 접속 상태가 아직 검사되지 않았습니다.",
  verified: "백그라운드 Tailscale Serve가 검증되었습니다.",
  stale_serve_when_disabled: "원격 접속이 꺼져 있지만 Gul 포트를 가리키는 Tailscale Serve(--bg) 매핑이 남아 있습니다.",
  foreground_serve_unsupported: "포그라운드 tailscale serve 설정은 지원되지 않습니다. tailscale serve --bg로 전환해 주세요.",
  wrong_upstream: "Tailscale Serve 대상이 현재 Gul 로컬 HTTPS 포트와 일치하지 않습니다.",
  funnel_enabled: "Tailscale Funnel이 활성화되어 차단되었습니다.",
  serve_missing: "Tailscale Serve 매핑을 찾지 못했습니다.",
  node_mismatch: "Tailscale 노드 호스트가 설정된 Tailnet 주소와 일치하지 않습니다.",
  tailscale_unavailable: "Tailscale 상태를 확인할 수 없습니다.",
  serve_unsafe: "Tailscale Serve 구성이 안전 기준에 맞지 않아 차단되었습니다.",
  proof_expired: "Tailscale Serve 검증 증명이 만료되었습니다.",
};
function serveReason(value: string) {return safeServeReasons.has(value) ? value : "";}
function version(value: string) {return value.length <= 24 && /^(go|v)?[0-9]{1,5}\.[0-9]{1,5}(\.[0-9]{1,5})?$/.test(value) ? value : "unknown";}
function health(value: DiagnosticHealth) {return healthNames[value] ?? "unknown";}

// Copy exactly the public diagnostic projection. Never serialize a message,
// unknown field, transport exception, identity or host configuration wholesale.
export function diagnosticProjection(summary: GetSummaryResponse) {
  const c = summary.providerCapabilities;
  return {
    gulVersion: version(summary.gulVersion), toolchainVersion: version(summary.toolchainVersion),
    databaseVersion: Number.isSafeInteger(summary.databaseVersion) && summary.databaseVersion > 0 && summary.databaseVersion < 100000 ? summary.databaseVersion : "unknown",
    tailscaleVersion: version(summary.tailscaleVersion), providerVersion: version(summary.providerVersion),
    providerProtocol: summary.providerProtocol === 1 || summary.providerProtocol === 2 ? summary.providerProtocol : "unknown",
    providerHealth: providerHealth.has(summary.providerHealth) ? summary.providerHealth : "unavailable",
    providerReady: summary.providerReady === true, persistenceReady: summary.persistenceReady === true,
    providerChannelReady: summary.providerChannelReady === true,
    providerRestartsRemaining: Number.isInteger(summary.providerRestartsRemaining) && summary.providerRestartsRemaining >= 0 && summary.providerRestartsRemaining <= 5 ? summary.providerRestartsRemaining : 0,
    providerSocketCleanupUnsafe: summary.providerSocketCleanupUnsafe === true,
    compatibility: health(summary.compatibility), reachability: health(summary.reachability),
    checkpointState: health(summary.checkpointState), controllerBindingHealth: health(summary.controllerBindingHealth),
    certificateHealth: health(summary.certificateHealth), serveHealth: health(summary.serveHealth),
    serveReason: serveReason(summary.serveReason),
    capabilities: {
      persistentRuns: c?.persistentRuns === true, eventReplay: c?.eventReplay === true,
      controllerBinding: c?.controllerBinding === true, artifactRetrieval: c?.artifactRetrieval === true,
      readerWriterAccess: c?.readerWriterAccess === true, dedicatedWriterSupport: c?.dedicatedWriterSupport === true,
      durableWriterAuthority: c?.durableWriterAuthority === true, firstWriteViaSubmitTurn: c?.firstWriteViaSubmitTurn === true,
    },
    safeErrors: [...new Set(summary.safeErrors.filter(value => safeErrors.has(value)))].slice(0, 4),
  };
}
export function diagnosticCopyText(summary: GetSummaryResponse): string {
  return JSON.stringify(diagnosticProjection(summary), null, 2);
}

export function DiagnosticSettings({clients}: {clients: ReadClients}) {
  const query = useQuery({queryKey: ["diagnostics"], queryFn: ({signal}) => clients.diagnostics.getSummary({}, {signal}), retry: 0});
  const [copy, setCopy] = useState<"idle" | "copied" | "failed">("idle");
  const summary = query.data && diagnosticProjection(query.data);
  const text = query.data ? diagnosticCopyText(query.data) : "";
  async function copySummary() {
    try {await navigator.clipboard.writeText(text); setCopy("copied");}
    catch {setCopy("failed");}
  }
  return <section className="read-form-card read-diagnostics" aria-label="진단 요약">
    <h2>진단 요약</h2>
    <p>이미 확인한 연결 상태와 이 Mac에 저장된 상태입니다. 저장된 체크포인트와 Controller 기록은 현재 권한을 보장하지 않습니다.</p>
    {query.isPending && <p role="status">진단을 불러오는 중입니다.</p>}
    {query.isError && <ErrorCard message="진단을 불러오지 못했습니다." error={extractConnectErrorMetadata(query.error, "gul.v2.DiagnosticsService/GetSummary")}>
      <button type="button" onClick={() => void query.refetch()}>다시 불러오기</button>
    </ErrorCard>}
    {summary && <><dl>
      <dt>Gul / Go</dt><dd>{diagnosticVersionCopy(summary.gulVersion)} / {diagnosticVersionCopy(summary.toolchainVersion)}</dd>
      <dt>데이터베이스 / Tailscale / Dolgorae</dt><dd>{diagnosticVersionCopy(summary.databaseVersion)} / {diagnosticVersionCopy(summary.tailscaleVersion)} / {diagnosticVersionCopy(summary.providerVersion)}</dd>
      <dt>호환성 / 연결</dt><dd>{diagnosticHealthCopy[summary.compatibility]} / {diagnosticHealthCopy[summary.reachability]}</dd>
      <dt>체크포인트 / Controller 기록</dt><dd>{diagnosticHealthCopy[summary.checkpointState]} / {diagnosticHealthCopy[summary.controllerBindingHealth]}</dd>
      <dt>인증서 / Serve</dt><dd>{diagnosticHealthCopy[summary.certificateHealth]} / {diagnosticHealthCopy[summary.serveHealth]}{summary.serveReason && serveReasonCopy[summary.serveReason] ? ` (${serveReasonCopy[summary.serveReason]})` : ""}</dd>
      <dt>공개 기능</dt><dd>{Object.entries(summary.capabilities).filter(([, enabled]) => enabled).map(([name]) => diagnosticCapabilityCopy[name as keyof typeof diagnosticCapabilityCopy]).join(", ") || "없음"}</dd>
      <dt>안전한 오류 코드</dt><dd>{summary.safeErrors.map(code => diagnosticErrorCopy[code]).join(", ") || "없음"}</dd>
    </dl>
    <button type="button" onClick={() => void copySummary()}>진단 요약 복사</button>
    {copy === "copied" && <p role="status">진단 요약을 복사했습니다.</p>}
    {copy === "failed" && <><p role="alert">복사하지 못했습니다. 아래 내용을 선택해 복사해 주세요.</p><label className="read-field">복사할 진단 요약<textarea readOnly rows={12} value={text} onFocus={event => event.currentTarget.select()} /></label></>}
    </>}
  </section>;
}
