import {useEffect, useRef, useState, type FormEvent} from "react";
import {useImeSubmitGuard} from "./ime-submit";
import {minimumPasswordCharacters, maximumPasswordBytes} from "../../api/generated/ts/gul/v2/bounds";

export const minPasswordCharacters = minimumPasswordCharacters;
export const maxPasswordBytes = maximumPasswordBytes;
const passwordPolicy = `Use at least ${minPasswordCharacters} characters and at most ${maxPasswordBytes} UTF-8 bytes.`;

// The transport maps only the service's closed error categories to this type.
// Raw exception messages never become setup UI text.
export class LocalSetupFailure extends Error {
  constructor(readonly kind: "unavailable" | "denied" | "already-configured" | "rate-limit") {
    super("Local Gul setup failed");
  }
}

export function validSetupPassword(password: string): boolean {
  return password.isWellFormed() && Array.from(password).length >= minPasswordCharacters &&
    new TextEncoder().encode(password).length <= maxPasswordBytes;
}

type Props = {
  locale?: "ko";
  localSetupAllowed: boolean;
  onSetup: (password: string) => Promise<void>;
};

// The host-authorized view is injected here. Its display flag grants no server
// authority: the service independently checks the native one-time permission.
export function FirstRunSetup({localSetupAllowed, onSetup, locale}: Props) {
  const policy = locale === "ko" ? `비밀번호는 ${minPasswordCharacters}자 이상, UTF-8 ${maxPasswordBytes}바이트 이하여야 합니다.` : passwordPolicy;
  const input = useRef<HTMLInputElement>(null);
  const ime = useImeSubmitGuard();
  const pending = useRef(false);
  const [busy, setBusy] = useState(false);
  const [complete, setComplete] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (error && !busy) input.current?.focus();
  }, [error, busy]);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!localSetupAllowed || pending.current || complete || !input.current || ime.blocksSubmit()) return;
    const password = input.current.value;
    input.current.value = "";
    if (!validSetupPassword(password)) {
      setError(policy);
      input.current.focus();
      return;
    }
    pending.current = true;
    setBusy(true);
    setError("");
    try {
      await onSetup(password);
      setComplete(true);
    } catch (failure) {
      // Never render a transport exception, request body or password.
      if (failure instanceof LocalSetupFailure && failure.kind === "unavailable") {
        setError(locale === "ko" ? "계정 데이터를 안전하게 읽을 수 없습니다. Gul을 닫고 검증된 백업을 확인한 뒤 다시 시도해 주세요." : "Gul cannot safely access its account data. Close Gul and check a verified backup before retrying.");
      } else if (failure instanceof LocalSetupFailure && failure.kind === "rate-limit") {
        setError(locale === "ko" ? "설정 시도가 너무 많습니다. 잠시 후 다시 시도해 주세요." : "Too many setup attempts. Wait a minute before trying again.");
      } else if (failure instanceof LocalSetupFailure && failure.kind === "already-configured") {
        setError(locale === "ko" ? "이미 비밀번호가 설정되어 있습니다. Mac에서 Gul을 다시 열어 로그인해 주세요." : "Gul already has a password. Close and reopen Gul locally to sign in.");
      } else {
        setError(locale === "ko" ? "설정을 마치지 못했습니다. Mac에서 Gul을 다시 열어 시도해 주세요." : "Setup could not finish. Reopen Gul locally to try again.");
      }
    } finally {
      pending.current = false;
      setBusy(false);
    }
  }

  if (complete) return <section className="read-setup-auth"><p role="status">{locale === "ko" ? "비밀번호를 설정했습니다." : "Your Gul password is configured."}</p></section>;
  if (!localSetupAllowed) return <section className="read-setup-auth"><p role="status">{locale === "ko" ? "이 Mac의 Gul에서 비밀번호를 설정해 주세요." : "Open Gul on this Mac to set your password."}</p></section>;
  return <form onSubmit={submit} onKeyDown={ime.onKeyDown} onKeyUp={ime.onKeyUp} className="read-setup-auth" aria-label={locale === "ko" ? "Gul 비밀번호 설정" : "Set your Gul password"}>
    <h1>{locale === "ko" ? "Gul 비밀번호 설정" : "Set your Gul password"}</h1>
    <p>{locale === "ko" ? "Gul은 하나의 계정을 사용합니다." : "Gul has one account."} {policy}</p>
    <label htmlFor="setup-password">{locale === "ko" ? "비밀번호" : "Password"}</label>
    <input id="setup-password" ref={input} type="password" autoComplete="new-password" required
      onCompositionStart={ime.onCompositionStart} onCompositionEnd={ime.onCompositionEnd} onBlur={ime.onInputBlur}
      aria-describedby="setup-password-error" disabled={busy} />
    <p id="setup-password-error" role="alert">{error}</p>
    <button type="submit" disabled={busy} onClick={ime.explicitSubmit} onKeyDown={ime.onSubmitButtonKeyDown}>{locale === "ko" ? busy ? "설정 중…" : "비밀번호 설정" : busy ? "Setting password…" : "Set password"}</button>
  </form>;
}
