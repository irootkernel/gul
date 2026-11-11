import {useEffect, useRef, useState} from "react";
import type {DraftAttachment} from "../../api/generated/ts/gul/v2/gul_pb";
import type {ReadClients} from "./read-clients";

export const maximumAttachmentBytes = 4 * 1024 * 1024;
export function resizedImageDimensions(width: number, height: number) {
  if (!Number.isFinite(width) || !Number.isFinite(height) || width < 1 || height < 1) throw new Error("invalid image");
  const scale = Math.min(1, 2048 / Math.max(width, height));
  return {width: Math.max(1, Math.round(width * scale)), height: Math.max(1, Math.round(height * scale))};
}
export async function resizeAttachment(file: Blob): Promise<Uint8Array> {
  if (!file.type.startsWith("image/") || file.size === 0) throw new Error("invalid image");
  const image = await createImageBitmap(file);
  try {
    const dimensions = resizedImageDimensions(image.width, image.height);
    const canvas = document.createElement("canvas");
    canvas.width = dimensions.width; canvas.height = dimensions.height;
    const context = canvas.getContext("2d");
    if (!context) throw new Error("image conversion unavailable");
    context.fillStyle = "#fff"; context.fillRect(0, 0, canvas.width, canvas.height);
    context.drawImage(image, 0, 0, canvas.width, canvas.height);
    const jpeg = await new Promise<Blob>((resolve, reject) => canvas.toBlob(value => value ? resolve(value) : reject(new Error("image conversion failed")), "image/jpeg", 0.9));
    if (jpeg.type !== "image/jpeg" || jpeg.size === 0 || jpeg.size > maximumAttachmentBytes) throw new Error("image exceeds staging limit");
    return new Uint8Array(await jpeg.arrayBuffer());
  } finally { image.close(); }
}
type DraftReply = {content: string; revision: bigint; conflict: boolean; attachments?: DraftAttachment[]};
export type AttachmentMutation = (operation: (revision: bigint) => Promise<DraftReply>, recover: () => Promise<Omit<DraftReply, "conflict">>) => Promise<boolean>;

export function AttachmentControls({clients, sessionId, attachments, disabled, uncertain, mutate, refresh, onBusyChange}: {
  clients: ReadClients; sessionId: string; attachments: DraftAttachment[]; disabled: boolean; uncertain: boolean; mutate: AttachmentMutation; refresh: () => void; onBusyChange: (busy: boolean) => void;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const reservation = useRef(false);
  const root = useRef<HTMLElement | null>(null);
  const recover = () => clients.sessions.getDraft({sessionId});
  async function stage(file?: File) {
    if (!file) return;
    if (disabled || uncertain || reservation.current) {setError("진행 중인 초안 변경을 확인한 뒤 다시 첨부해 주세요."); return;}
    if (attachments.length >= 8) {setError("초안에는 이미지 8개까지 첨부할 수 있습니다. 기존 이미지를 삭제한 뒤 다시 시도해 주세요."); return;}
    reservation.current = true; setBusy(true); onBusyChange(true); setError("");
    try {
      const jpeg = await resizeAttachment(file);
      const saved = await mutate(revision => clients.attachments.stageAttachment({sessionId, expectedRevision: revision, jpeg}), recover);
      if (!saved) setError("첨부 변경의 완료 응답을 받지 못했습니다. 현재 초안 상태와 안내를 확인해 주세요.");
    } catch { setError("이미지를 변환할 수 없습니다. 2048px 이하 JPEG로 변환한 후 4MiB 이내여야 합니다."); }
    finally { reservation.current = false; setBusy(false); onBusyChange(false); }
  }
  async function discard(attachmentId: string) {
    if (disabled || reservation.current) return;
    reservation.current = true; setBusy(true); onBusyChange(true); setError("");
    try {
      if (!await mutate(revision => clients.attachments.discardAttachment({sessionId, expectedRevision: revision, attachmentId}), recover)) {
        setError("첨부 삭제 결과를 확인해 주세요. 미해결 요청이 쓰는 원본은 보존됩니다.");
      }
    } catch { setError("첨부 상태를 확인할 수 없습니다."); }
    finally { reservation.current = false; setBusy(false); onBusyChange(false); }
  }
  useEffect(() => {
    const form = root.current?.closest("form");
    function pasted(event: ClipboardEvent) {
      if (disabled || busy || uncertain) return;
      const file = [...(event.clipboardData?.files ?? [])].find(file => file.type.startsWith("image/"));
      if (file) { event.preventDefault(); void stage(file); }
    }
    form?.addEventListener("paste", pasted);
    return () => form?.removeEventListener("paste", pasted);
  });
  const blocked = disabled || busy || uncertain;
  return <section className="read-attachments" aria-label="이미지 첨부" ref={root}>
    <div className="read-pill-group">
      <label className="read-attachment-input">사진 첨부<input type="file" accept="image/*" disabled={blocked || attachments.length >= 8} onChange={event => {void stage(event.target.files?.[0]); event.target.value = "";}} /></label>
      <label className="read-attachment-input">카메라<input type="file" accept="image/*" capture="environment" disabled={blocked || attachments.length >= 8} onChange={event => {void stage(event.target.files?.[0]); event.target.value = "";}} /></label>
      <small>지시사항 초안 입력창에 이미지를 붙여넣을 수 있습니다.</small>
    </div>
    <small>사진·카메라·붙여넣기는 최대 2048px JPEG로 변환됩니다. 이미지당 4MiB, 초안당 8개.</small>
    {attachments.length > 0 && <details><summary>첨부 이미지 {attachments.length}개{attachments.length === 8 ? " · 최대 개수" : ""}</summary><ul>{attachments.map((a, index) => <li key={a.attachmentId}>이미지 {index + 1} · {a.mediaType} · {String(a.byteLength)} bytes <button type="button" aria-label={`이미지 ${index + 1} 삭제`} disabled={blocked} onClick={() => void discard(a.attachmentId)}>삭제</button><details><summary>무결성 정보</summary><code>{a.sha256}</code></details></li>)}</ul></details>}
    {busy && <p role="status">이미지를 처리하고 있습니다.</p>}
    {error && <p role="alert">{error}</p>}
    {uncertain && <p role="alert">첨부 요청의 결과가 불확실하여 첨부 변경·텍스트 저장·새 전송을 중지했습니다. 계속하기 전에 <button type="button" onClick={refresh}>초안 상태 확인</button>을 눌러 주세요.</p>}
  </section>;
}
