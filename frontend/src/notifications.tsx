import {useEffect, useRef, useState} from "react";
import {useQuery} from "@tanstack/react-query";
import {Code, ConnectError} from "@connectrpc/connect";
import type {ReadClients} from "./read-clients";
import {SessionState} from "../../api/generated/ts/gul/v2/gul_pb";
import {UnsupportedPushService, attentionBadge, currentPushSubscription, disablePush, enablePush, notificationPermission, pushRegistration, pushSupport, requestNotificationPermission, subscriptionKeys} from "./platform/pwa";

function notificationError(error: unknown): string {
  if (error instanceof UnsupportedPushService) return "이 브라우저의 알림 서비스는 지원하지 않습니다. 알림을 끄고 지원되는 브라우저에서 Gul을 열어 주세요.";
  switch (ConnectError.from(error).code) {
    case Code.Unauthenticated: return "로그인이 만료되었습니다. 다시 로그인해 주세요.";
    case Code.NotFound: return "알림 등록이나 세션이 바뀌었습니다. 다시 확인해 주세요.";
    case Code.InvalidArgument: return "이 브라우저의 알림 설정을 등록하지 못했습니다. 이전 알림을 해제한 뒤 다시 켜 주세요.";
    default: return "알림 설정을 확인하지 못했습니다. 연결과 브라우저 권한을 확인한 뒤 다시 시도해 주세요.";
  }
}
export function NotificationSettings({clients, desktop, dolgoraeEnabled = false}: {clients: ReadClients; desktop: boolean; dolgoraeEnabled?: boolean}) {
  return desktop ? null : <BrowserNotifications clients={clients} dolgoraeEnabled={dolgoraeEnabled} />;
}
function BrowserNotifications({clients, dolgoraeEnabled}: {clients: ReadClients; dolgoraeEnabled: boolean}) {
  const support = pushSupport();
  const [permission, setPermission] = useState(notificationPermission);
  const [registration, setRegistration] = useState<ServiceWorkerRegistration>();
  const [subscription, setSubscription] = useState<PushSubscription | null>(null);
  const [busy, setBusy] = useState(false), [error, setError] = useState(""), [notice, setNotice] = useState("");
  const [selected, setSelected] = useState("");
  const pending = useRef(false);
  const status = useQuery({queryKey: ["push-registration"], queryFn: ({signal}) => clients.push.getVapidKey({}, {signal}), enabled: support === "ready", retry: 0});
  const id = status.data?.subscriptionId ?? "";
  const sessions = useQuery({queryKey: ["push-test-sessions"], queryFn: ({signal}) => clients.sessions.listSessions({limit: 100}, {signal}), enabled: dolgoraeEnabled && support === "ready" && Boolean(id), retry: 0});
  useEffect(() => {
    if (support !== "ready") return;
    let live = true;
    void pushRegistration().then(async value => {
      const current = await currentPushSubscription(value);
      if (live) {setRegistration(value);setSubscription(current);}
    }).catch(() => {if (live) setError("알림 준비를 마치지 못했습니다. 연결한 상태에서 Gul을 다시 열어 주세요.");});
    return () => {live = false;};
  }, [support]);
  useEffect(() => {
    if (!dolgoraeEnabled || !sessions.data || sessions.isFetching || sessions.isError) return;
    void attentionBadge(sessions.data.sessions.some(s => s.pendingApprovals > 0 || s.unread || s.state === SessionState.NEEDS_ATTENTION), !sessions.data.nextBeforeSessionId);
  }, [dolgoraeEnabled, sessions.dataUpdatedAt, sessions.isFetching]);
  function action(work: () => Promise<void>) {
    if (pending.current) return;
    pending.current = true;setBusy(true);setError("");setNotice("");
    void work().catch(error => {setError(notificationError(error));void status.refetch();}).finally(() => {pending.current = false;setBusy(false);});
  }
  function refresh() {
    action(async () => {
      const value = await pushRegistration();
      const current = await currentPushSubscription(value);
      setRegistration(value);setSubscription(current);setPermission(notificationPermission());
      const result = await status.refetch();
      if (result.isError) throw result.error;
    });
  }
  function allow() {
    // Start the permission request synchronously in this user gesture.
    action(async () => {
      const permission = await requestNotificationPermission();
      setPermission(permission);
      setNotice(permission === "granted" ? "권한을 허용했습니다. 이 브라우저에서 알림을 켜 주세요." : "알림 권한을 허용하지 않았습니다. 브라우저 설정에서 바꿀 수 있습니다.");
    });
  }
  function enable() {
    if (!registration || !status.data?.publicKey.length) return;
    action(async () => {
      // Already granted: subscribe is the first async operation in this gesture.
      const next = await enablePush(registration, status.data!.publicKey);
      setSubscription(next);
      await clients.push.subscribe(subscriptionKeys(next));
      await status.refetch();
      setNotice("이 브라우저의 알림을 켰습니다. 보고 있는 세션의 알림은 보내지 않습니다.");
    });
  }
  function disable() {
    action(async () => {
      // Disable server delivery first. A browser-unsubscribe failure cannot
      // silently preserve an active server registration.
      const current = await status.refetch();
      if (current.isError || !current.data) throw new Error("registration status unavailable");
      if (current.data.subscriptionId) await clients.push.unsubscribe({subscriptionId: current.data.subscriptionId});
      await status.refetch();
      if (subscription && !await disablePush(subscription)) throw new Error("browser unsubscribe unavailable");
      setSubscription(null);setNotice("이 브라우저의 알림을 껐습니다.");
    });
  }
  function test() {
    if (!dolgoraeEnabled || !id || !selected) return;
    action(async () => {
      const result = await clients.push.sendTest({subscriptionId: id, sessionId: selected});
      if (!result.queued) throw new Error("test notification unavailable");
      setNotice("테스트 알림을 요청했습니다. 실제 표시 여부를 확인해 주세요. 테스트는 작업 완료나 승인을 뜻하지 않습니다.");
    });
  }
  return <section className="read-form-card read-notifications" aria-label="알림 설정">
    <h2>알림</h2>
    <p>확인이 필요한 작업과 세션 업데이트를 알려 드립니다. 알림에는 세션의 내용이나 답변을 넣지 않습니다.</p>
    {support === "install" ? <><h3>홈 화면에 Gul 추가</h3><ol><li>Safari의 공유 버튼을 누르세요.</li><li>홈 화면에 추가를 선택하세요.</li><li>추가한 Gul을 열고 설정에서 알림을 허용하세요.</li></ol></> :
      support === "unsupported" ? <p>이 브라우저에서는 알림을 지원하지 않습니다. HTTPS로 연결한 최신 지원 브라우저에서 열어 주세요.</p> : <>
        <p role="status">{permission === "denied" ? "알림 권한이 거부되어 있습니다. 브라우저 설정에서 허용한 뒤 Gul을 다시 열어 주세요." : id && subscription ? "이 브라우저의 알림이 켜져 있습니다." : "이 브라우저의 알림이 꺼져 있습니다."}</p>
        {error && <p role="alert">{error}</p>}
        {notice && <p role="status">{notice}</p>}
        {status.isError && <p role="alert">알림 등록 상태를 확인할 수 없습니다. <button type="button" disabled={busy} onClick={refresh}>다시 확인</button></p>}
        {permission === "default" && <button type="button" disabled={busy || !registration || !status.data} onClick={allow}>알림 허용</button>}
        {!id && subscription && <p>브라우저 구독이 Gul에 등록되지 않았습니다. 알림을 끈 뒤 다시 켜 주세요.</p>}
        {id && !subscription && <p>브라우저의 알림 구독이 없습니다. 알림을 끈 뒤 다시 켜 주세요.</p>}
        <button type="button" disabled={busy || status.isFetching} onClick={refresh}>알림 상태 다시 확인</button>
        {permission === "granted" && !id && !subscription && <button type="button" disabled={busy || !registration || !status.data} onClick={enable}>이 브라우저에서 알림 켜기</button>}
        {(id || subscription) && <button type="button" disabled={busy} onClick={disable}>알림 끄기</button>}
        {dolgoraeEnabled && id && subscription && <div className="read-push-test">
          <label className="read-field">테스트할 세션<select aria-label="테스트할 세션" value={selected} disabled={busy} onChange={e => setSelected(e.target.value)}><option value="">세션을 선택해 주세요</option>{sessions.data?.sessions.map(s => <option key={s.sessionId} value={s.sessionId}>{s.name}</option>)}</select></label>
          {sessions.data?.sessions.length === 0 && <p>세션을 만든 뒤 테스트 알림을 보낼 수 있습니다.</p>}
          {sessions.isError && <p role="alert">테스트할 세션을 불러오지 못했습니다. <button type="button" onClick={() => void sessions.refetch()}>다시 확인</button></p>}
          <button type="button" disabled={busy || !selected} onClick={test}>테스트 알림</button>
        </div>}
      </>}
  </section>;
}
