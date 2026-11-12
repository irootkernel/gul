import {useState} from "react";
import {useQuery} from "@tanstack/react-query";
import {DiagnosticHealth, type GetSummaryResponse} from "../../api/generated/ts/gul/v2/gul_pb";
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
    {query.isError && <p role="alert">진단을 불러오지 못했습니다. <button type="button" onClick={() => void query.refetch()}>다시 불러오기</button></p>}
    {summary && <><dl>
      <dt>Gul / Go</dt><dd>{diagnosticVersionCopy(summary.gulVersion)} / {diagnosticVersionCopy(summary.toolchainVersion)}</dd>
      <dt>데이터베이스 / Tailscale / Dolgorae</dt><dd>{diagnosticVersionCopy(summary.databaseVersion)} / {diagnosticVersionCopy(summary.tailscaleVersion)} / {diagnosticVersionCopy(summary.providerVersion)}</dd>
      <dt>호환성 / 연결</dt><dd>{diagnosticHealthCopy[summary.compatibility]} / {diagnosticHealthCopy[summary.reachability]}</dd>
      <dt>체크포인트 / Controller 기록</dt><dd>{diagnosticHealthCopy[summary.checkpointState]} / {diagnosticHealthCopy[summary.controllerBindingHealth]}</dd>
      <dt>인증서 / Serve</dt><dd>{diagnosticHealthCopy[summary.certificateHealth]} / {diagnosticHealthCopy[summary.serveHealth]}</dd>
      <dt>공개 기능</dt><dd>{Object.entries(summary.capabilities).filter(([, enabled]) => enabled).map(([name]) => diagnosticCapabilityCopy[name as keyof typeof diagnosticCapabilityCopy]).join(", ") || "없음"}</dd>
      <dt>안전한 오류 코드</dt><dd>{summary.safeErrors.map(code => diagnosticErrorCopy[code]).join(", ") || "없음"}</dd>
    </dl>
    <button type="button" onClick={() => void copySummary()}>진단 요약 복사</button>
    {copy === "copied" && <p role="status">진단 요약을 복사했습니다.</p>}
    {copy === "failed" && <><p role="alert">복사하지 못했습니다. 아래 내용을 선택해 복사해 주세요.</p><label className="read-field">복사할 진단 요약<textarea readOnly rows={12} value={text} onFocus={event => event.currentTarget.select()} /></label></>}
    </>}
  </section>;
}
