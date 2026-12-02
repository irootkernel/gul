type NativeBootstrap = {setupCredential?: string; desktopCredential?: string};
declare global { interface Window { __GUL_NATIVE_BOOTSTRAP__?: NativeBootstrap; } }

let desktopCredential: string | undefined;
export function consumeNativeBootstrap(): string | undefined {
  const bootstrap = window.__GUL_NATIVE_BOOTSTRAP__;
  delete window.__GUL_NATIVE_BOOTSTRAP__;
  const local = location.protocol === "https:" && location.hostname === "127.0.0.1";
  desktopCredential = local && /^[A-Za-z0-9_-]{43}$/.test(bootstrap?.desktopCredential ?? "")
    ? bootstrap?.desktopCredential : undefined;
  return local ? bootstrap?.setupCredential || undefined : undefined;
}

export function consumeNativeDesktopCredential(): string | undefined {
  const value = desktopCredential;
  desktopCredential = undefined;
  return value;
}

declare global {
  interface Window { __GUL_LIBRARY_BOOTSTRAP__?: string; }
}

export function consumeLibraryGrant(): string | undefined {
  const grant = window.__GUL_LIBRARY_BOOTSTRAP__;
  delete window.__GUL_LIBRARY_BOOTSTRAP__;
  return location.protocol === "http:" && location.hostname === "127.0.0.1" &&
    window === window.top && typeof grant === "string" && /^[A-Za-z0-9_-]{43}$/.test(grant) ? grant : undefined;
}
