import {StrictMode} from "react";
import {createRoot, type Root} from "react-dom/client";
import {FoundationApp} from "./app";
import {OperatorApp, type OperatorClients} from "./operator-app";
import {AuthenticatedApp} from "./auth-app";
import type {AuthClient} from "./auth-client";
import {createBrowserAuth} from "./auth-client";
import {createOperatorClients} from "./operator-clients";
import {consumeNativeBootstrap, consumeNativeDesktopCredential} from "./native-bootstrap";
export {createBrowserAuth} from "./auth-client";
import "./styles.css";
import {ReadApp} from "./read-app";
import {createReadClients} from "./read-clients";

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

export function mountOperator(root: HTMLElement | null, clients: OperatorClients, writerActive = false) {
  applicationRoot(root).render(<StrictMode><OperatorApp clients={clients} writerActive={writerActive} /></StrictMode>);
}

export function mountAuthenticated(root: HTMLElement | null, auth: AuthClient, clients: OperatorClients) {
  applicationRoot(root).render(<StrictMode><AuthenticatedApp client={auth}><OperatorApp clients={clients} /></AuthenticatedApp></StrictMode>);
}

export function startBrowser(root: HTMLElement | null) {
  try {
    const setup = consumeNativeBootstrap();
    const auth = createBrowserAuth(setup, consumeNativeDesktopCredential());
    const clients = createReadClients(auth.transport);
    applicationRoot(root).render(<StrictMode><AuthenticatedApp client={auth} locale="ko" logoutInContent>{signOut => <ReadApp clients={clients} onSignOut={signOut} />}</AuthenticatedApp></StrictMode>);
  } catch {
    mountFoundation(root);
  }
}

if (typeof document !== "undefined") {
  startBrowser(document.getElementById("root"));
  if ("serviceWorker" in navigator && location.protocol === "https:") {
    void navigator.serviceWorker.register("/service-worker.js", {scope: "/"}).catch(() => {});
  }
}
