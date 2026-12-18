import {useEffect, useRef, useState, type FormEvent, type ReactNode} from "react";
import {AuthFailure, type AuthClient} from "./auth-client";
import {ErrorCard, type ObservedErrorMetadata} from "./components/error-card";
import {FirstRunSetup} from "./first-run-setup";
import {ko} from "./i18n/ko";
import {useImeSubmitGuard} from "./ime-submit";

export function AuthenticatedApp({client, children, locale, logoutInContent = false}: {client: Omit<AuthClient, "stepUp">; children: ReactNode | ((signOut: () => Promise<void>) => ReactNode); locale?: "ko"; logoutInContent?: boolean}) {
  const [state, setState] = useState<"loading" | "setup" | "login" | "authenticated" | "unavailable">("loading");
  const [reload, setReload] = useState(0);
  const [logoutError, setLogoutError] = useState<{failed: boolean; meta?: ObservedErrorMetadata}>({failed: false});
  const [sessionError, setSessionError] = useState<ObservedErrorMetadata | undefined>();
  const [authRejection, setAuthRejection] = useState<ObservedErrorMetadata | undefined>(() => client.getLastRejection?.());
  const [loggingOut, setLoggingOut] = useState(false);
  useEffect(() => {
    let current = true;
    setState("loading");
    setSessionError(undefined);
    void client.getSession().then(session => {
      if (current) setState(session.authenticated ? "authenticated" : session.accountConfigured ? "login" : "setup");
    }).catch(err => {
      if (current) {
        setSessionError(err instanceof AuthFailure ? err.metadata : undefined);
        setState("unavailable");
      }
    });
    const unsubscribe = client.subscribe(authenticated => {
      if (current) setState(previous => authenticated ? "authenticated" : previous === "setup" ? "setup" : "login");
    });
    const unsubscribeRejection = client.subscribeRejection?.(rejection => {
      if (current) setAuthRejection(rejection);
    });
    return () => { current = false; unsubscribe(); unsubscribeRejection?.(); };
  }, [client, reload]);
  async function logout() {
    if (loggingOut) return;
    setLoggingOut(true); setLogoutError({failed: false});
    try { await client.logout(); } catch (err) {
      setLogoutError({failed: true, ...(err instanceof AuthFailure && err.metadata ? {meta: err.metadata} : {})});
    } finally { setState("login"); setLoggingOut(false); }
  }
  if (state === "loading") return <p role="status">{locale === "ko" ? ko.authLoading : "Checking your Gul session…"}</p>;
  if (loggingOut) return <p role="status">{locale === "ko" ? ko.logout : "Signing out…"}</p>;
  if (state === "unavailable") return <section className="read-setup-auth">
    <ErrorCard message={locale === "ko" ? ko.authError : "Gul authentication is unavailable."} error={sessionError}>
      <button type="button" onClick={() => setReload(value => value + 1)}>{locale === "ko" ? ko.retry : "Retry session check"}</button>
    </ErrorCard>
  </section>;
  if (state === "setup") return <FirstRunSetup {...(locale ? {locale} : {})} localSetupAllowed={client.localSetupAllowed} onSetup={async password => {
    await client.setup(password); setState("login");
  }} />;
  if (state === "login") return <>
    {authRejection && <AuthRejectionNotice rejection={authRejection} {...(locale ? {locale} : {})} onDismiss={() => {
      client.clearRejection?.();
      setAuthRejection(undefined);
    }} />}
    <LoginForm {...(locale ? {locale} : {})} onLogin={async password => {
      client.clearRejection?.();
      setAuthRejection(undefined);
      await client.login(password);
    }} />
    {logoutError.failed && <section className="read-setup-auth">
      <ErrorCard
        message={locale === "ko" ? "로그아웃을 확인하지 못했습니다. 다시 시도해 저장된 세션을 해제해 주세요." : "Sign-out could not be confirmed. Retry sign-out to revoke the saved session."}
        error={logoutError.meta}
      >
        <button type="button" onClick={() => void logout()} disabled={loggingOut}>{locale === "ko" ? "로그아웃 다시 시도" : "Retry sign-out"}</button>
      </ErrorCard>
    </section>}
  </>;
  return <>{!logoutInContent && <button className="read-auth-logout" onClick={() => void logout()} disabled={loggingOut}>{locale === "ko" ? ko.logout : loggingOut ? "Signing out…" : "Sign out"}</button>}{typeof children === "function" ? children(logout) : children}</>;
}

export function AuthRejectionNotice({
  rejection,
  locale,
  onDismiss,
}: {
  rejection: ObservedErrorMetadata;
  locale?: "ko";
  onDismiss?: () => void;
}) {
  return <section className="read-setup-auth" aria-label={locale === "ko" ? "인증 만료 안내" : "Session expired notice"}>
    <ErrorCard
      message={locale === "ko" ? "세션이 만료되었거나 인증이 거부되어 로그인 화면으로 이동했습니다." : "Your session expired or was rejected. Sign in again."}
      error={rejection}
    >
      {onDismiss && <button type="button" onClick={onDismiss}>{locale === "ko" ? "닫기" : "Dismiss"}</button>}
    </ErrorCard>
  </section>;
}

export function LoginForm({onLogin, locale}: {onLogin: (password: string) => Promise<void>; locale?: "ko"}) {
  const input = useRef<HTMLInputElement>(null);
  const pending = useRef(false);
  const ime = useImeSubmitGuard();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{message: string; meta?: ObservedErrorMetadata}>();
  useEffect(() => { if (error && !busy) input.current?.focus(); }, [error, busy]);
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (pending.current || !input.current || ime.blocksSubmit()) return;
    const password = input.current.value;
    input.current.value = "";
    pending.current = true; setBusy(true); setError(undefined);
    try { await onLogin(password); }
    catch (failure) {
      const message = failure instanceof AuthFailure && failure.kind === "credentials"
        ? (locale === "ko" ? ko.badPassword : "The password is incorrect. Try again.")
        : failure instanceof AuthFailure && failure.kind === "rate-limit"
          ? (locale === "ko" ? ko.rateLimit : "Too many sign-in attempts. Wait a minute before trying again.")
          : (locale === "ko" ? ko.authError : "Sign-in is unavailable. Try again later.");
      setError({message, ...(failure instanceof AuthFailure && failure.metadata ? {meta: failure.metadata} : {})});
    } finally { pending.current = false; setBusy(false); }
  }
  return <form className="read-setup-auth" aria-label={locale === "ko" ? ko.login : "Sign in to Gul"} onSubmit={submit} onKeyDown={ime.onKeyDown} onKeyUp={ime.onKeyUp}>
    <h1>{locale === "ko" ? ko.login : "Sign in to Gul"}</h1><label htmlFor="login-password">{locale === "ko" ? ko.password : "Password"}</label>
    <input id="login-password" ref={input} type="password" autoComplete="current-password" required disabled={busy} aria-describedby="login-password-error"
      onCompositionStart={ime.onCompositionStart} onCompositionEnd={ime.onCompositionEnd} onBlur={ime.onInputBlur} />
    <div id="login-password-error">{error && <ErrorCard message={error.message} error={error.meta} />}</div>
    <button type="submit" disabled={busy} onClick={ime.explicitSubmit} onKeyDown={ime.onSubmitButtonKeyDown}>{locale === "ko" ? busy ? ko.signingIn : ko.login : busy ? "Signing in…" : "Sign in"}</button>
  </form>;
}
