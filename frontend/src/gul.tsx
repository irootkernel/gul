import {StrictMode} from "react";
import {createRoot, type Root} from "react-dom/client";
import {FoundationApp} from "./app";
import {AuthenticatedApp} from "./auth-app";
import {createBrowserAuth, createLibraryAuth} from "./auth-client";
import {consumeLibraryGrant, consumeNativeBootstrap, consumeNativeDesktopCredential} from "./native-bootstrap";
export {createBrowserAuth} from "./auth-client";
import "./styles.css";
import {ReadApp} from "./read-app";
import {createReadClients} from "./read-clients";
import {LibraryViewerShell} from "./library-viewer-shell";
import {libraryViewPath} from "./read-router";
import {registerWorker} from "./platform/pwa";

let mountedRoot: Root | undefined;
let mountedElement: HTMLElement | undefined;

function applicationRoot(root: HTMLElement | null): Root {
  if (root === null) throw new Error("Gul frontend root is missing");
  if (mountedElement && mountedElement !== root) throw new Error("Gul frontend root changed");
  mountedElement = root;
  mountedRoot ??= createRoot(root);
  return mountedRoot;
}

export function mountFoundation(root: HTMLElement | null) {
  applicationRoot(root).render(
    <StrictMode>
      <FoundationApp />
    </StrictMode>,
  );
}

export function startBrowser(root: HTMLElement | null) {
  if (window.location.pathname.startsWith("/cockpit/library")) {
    const url = new URL(window.location.href);
    if (url.searchParams.has("q")) {
      url.searchParams.delete("q");
      window.history.replaceState(window.history.state, "", url);
    }
  }
  const library = window.location.pathname === libraryViewPath;
  if (window.location.protocol === "http:" && library) {
    const grant = consumeLibraryGrant();
    applicationRoot(root).render(grant ? <LibraryViewerShell request={createLibraryAuth(grant)} /> :
      <p role="alert">Gul 앱에서 Library를 다시 열어 주세요.</p>);
    return;
  }
  try {
    const setup = consumeNativeBootstrap();
    const auth = createBrowserAuth(setup, consumeNativeDesktopCredential());
    if (library) {
      applicationRoot(root).render(<AuthenticatedApp client={auth} locale="ko" logoutInContent>{signOut => <LibraryViewerShell request={auth.library} signOut={signOut} />}</AuthenticatedApp>);
      return;
    }
    window.addEventListener("gul-library-refresh", () => auth.openNativeLibrary());
    window.addEventListener("gul-library-logout", () => void auth.logout().catch(() => {}));
    const {transport, stepUp, cockpit, library: libraryRequest, openNativeLibrary} = auth;
    const clients = createReadClients(transport, stepUp, cockpit);
    applicationRoot(root).render(<StrictMode>
      <AuthenticatedApp client={auth} locale="ko" logoutInContent>
        {signOut => <ReadApp clients={clients} onSignOut={signOut} openNativeLibrary={openNativeLibrary} libraryRequest={libraryRequest} />}
      </AuthenticatedApp>
    </StrictMode>);
  } catch {
    mountFoundation(root);
  }
}

if (typeof document !== "undefined") {
  startBrowser(document.getElementById("root"));
  if (window.location.protocol === "https:") registerWorker();
}
