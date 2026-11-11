import {useEffect, useId, useRef, useState} from "react";
import {Code, ConnectError} from "@connectrpc/connect";
import {useQueryClient} from "@tanstack/react-query";
import type {ReadClients} from "./read-clients";
import {useSettings} from "./settings";
import {ConfirmSheet} from "./read-operator";

export function SessionManagement({clients, sessionId, name, changed}: {clients: ReadClients; sessionId: string; name: string; changed: () => void}) {
  const settings = useSettings(clients);
  const query = useQueryClient();
  const [draft, setDraft] = useState(name);
  const [editing, setEditing] = useState(false);
  const [adopting, setAdopting] = useState(false);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [failure, setFailure] = useState("");
  const nameInput = useRef<HTMLInputElement>(null);
  const renameButton = useRef<HTMLButtonElement>(null);
  const wasEditing = useRef(false);
  const nameHint = useId();
  useEffect(() => {if (!editing) setDraft(name);}, [name, editing]);
  useEffect(() => {
    if (editing) nameInput.current?.focus();
    else if (wasEditing.current) renameButton.current?.focus();
    wasEditing.current = editing;
  }, [editing]);
  async function rename() {
    if (busy || !draft.trim()) return;
    setBusy(true); setFailure("");
    try {
      await clients.sessions.updateSession({sessionId, name: draft.trim()});
      setEditing(false); setNotice("세션 이름을 저장했습니다."); changed();
      void query.invalidateQueries({queryKey: ["sessions"]});
    } catch {setFailure("이름을 저장하지 못했습니다. 입력한 이름을 확인하고 다시 시도해 주세요.");}
    finally {setBusy(false);}
  }
  async function adopt() {
    if (busy) return;
    setBusy(true); setFailure(""); setNotice("");
    try {
      await clients.settings.adoptController({sessionId, confirmed: true});
      setNotice("Controller를 적용하고 최신 작업 상태를 확인했습니다.");
      changed(); void query.invalidateQueries({queryKey: ["operator-state", sessionId]});
    } catch (error) {
      if (error instanceof ConnectError && error.code === Code.Canceled) setNotice("파일 선택을 취소했습니다. 변경된 내용은 없습니다.");
      else setFailure("Controller 적용을 완료하지 못했습니다. 준비된 파일과 연결을 확인한 뒤 다시 선택해 주세요. 미해결 작업 기록은 보존됩니다.");
      changed();
    }
    finally {setBusy(false); setAdopting(false);}
  }
  return <details aria-label="세션 관리" className="read-inspector-card">
    <summary>세션 관리</summary>
    {editing ? <form onSubmit={event => {event.preventDefault(); void rename();}} onKeyDown={event => {if (event.key === "Escape" && !busy) {event.preventDefault(); setEditing(false);}}}>
      <label className="read-field">세션 이름<input ref={nameInput} aria-label="세션 이름" value={draft} maxLength={128} disabled={busy} onChange={event => setDraft(event.target.value)} /></label>
      {!draft.trim() && <p id={nameHint}>세션 이름을 입력해 주세요.</p>}
      <div className="read-approval-actions"><button type="submit" aria-describedby={!draft.trim() ? nameHint : undefined} disabled={busy || !draft.trim()}>이름 저장</button><button type="button" disabled={busy} onClick={() => setEditing(false)}>취소</button></div>
    </form> : <button ref={renameButton} type="button" onClick={() => setEditing(true)}>이름 변경</button>}
    {settings.data?.desktop && settings.data.controllerAdoptionAvailable && <button type="button" disabled={busy} onClick={() => setAdopting(true)}>준비된 Controller 적용</button>}
    {notice && <p role="status">{notice}</p>}{failure && <p role="alert">{failure}</p>}
    {adopting && <ConfirmSheet title="Controller 파일을 선택할까요?" busy={busy} confirm={() => void adopt()} cancel={() => setAdopting(false)}>
      <p>이 Mac의 Gul 전용 보관함에 준비한 파일을 선택합니다. 현재 세션 권한을 확인한 뒤 적용하며, 이전 미해결 작업의 결과는 임의로 바꾸지 않습니다.</p>
    </ConfirmSheet>}
  </details>;
}
