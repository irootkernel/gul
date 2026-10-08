import {useEffect, useRef, useState} from "react";
import type {RegistrableDirectory, RegistrableRoot, WorkspaceEntry} from "../../api/generated/ts/gul/v1/gul_pb";
import {operatorError} from "./domain-errors";

export type WorkspaceRegistrationClient = {
  listRegistrableRoots(request: object): Promise<{roots: RegistrableRoot[]}>;
  browseRegistrableRoot(request: {rootId: string; relativePath: string}): Promise<{directories: RegistrableDirectory[]}>;
  registerFromAllowlistPath(request: {rootId: string; relativePath: string}): Promise<{workspace?: WorkspaceEntry | undefined}>;
};

export function WorkspaceRegistration({client, onRegistered}: {client: WorkspaceRegistrationClient; onRegistered: (id: string) => Promise<void>}) {
  const [roots, setRoots] = useState<RegistrableRoot[]>([]);
  const [rootId, setRootId] = useState("");
  const [relativePath, setRelativePath] = useState(".");
  const [directories, setDirectories] = useState<RegistrableDirectory[]>([]);
  const [loading, setLoading] = useState(true);
  const [browsing, setBrowsing] = useState(false);
  const [registering, setRegistering] = useState(false);
  const [error, setError] = useState("");
  const [reload, setReload] = useState(0);
  const pending = useRef(false);

  useEffect(() => {
    let current = true;
    setLoading(true); setError(""); setRoots([]); setRootId(""); setRelativePath(".");
    void client.listRegistrableRoots({}).then(result => {
      if (current) setRoots(result.roots);
    }).catch(reason => {if (current) setError(operatorError(reason, "Allowed workspaces are unavailable. Retry workspace choices."));})
      .finally(() => {if (current) setLoading(false);});
    return () => {current = false;};
  }, [client, reload]);

  useEffect(() => {
    let current = true;
    setDirectories([]);
    if (!rootId) {setBrowsing(false); return () => {current = false;};}
    setBrowsing(true); setError("");
    void client.browseRegistrableRoot({rootId, relativePath}).then(result => {
      if (current) setDirectories(result.directories);
    }).catch(reason => {if (current) setError(operatorError(reason, "This directory is unavailable. Choose another allowed directory."));})
      .finally(() => {if (current) setBrowsing(false);});
    return () => {current = false;};
  }, [client, rootId, relativePath]);

  async function register() {
    if (!rootId || loading || browsing || pending.current) return;
    pending.current = true; setRegistering(true); setError("");
    try {
      const result = await client.registerFromAllowlistPath({rootId, relativePath});
      if (!result.workspace?.workspaceId || result.workspace.hidden) throw new Error("Workspace registration unavailable");
      await onRegistered(result.workspace.workspaceId);
    } catch (reason) {setError(operatorError(reason, "Workspace registration could not be confirmed. Refresh workspace choices before retrying."));}
    finally {pending.current = false; setRegistering(false);}
  }

  const busy = loading || browsing || registering;
  const root = roots.find(item => item.rootId === rootId);
  return <details><summary>Add workspace</summary>
    <p>Choose an initialized workspace within an allowed location.</p>
    <button type="button" disabled={busy} onClick={() => setReload(value => value + 1)}>Refresh workspace choices</button>
    {loading && <p role="status">Loading allowed locations…</p>}
    {!loading && !roots.length && !error && <p>No allowed locations. Configure a workspace root on this Mac before adding a workspace.</p>}
    <label>Allowed location <select value={rootId} disabled={busy} onChange={event => {setRootId(event.currentTarget.value); setRelativePath(".");}}>
      <option value="">Choose an allowed location</option>
      {roots.map(item => <option key={item.rootId} value={item.rootId}>{item.label}</option>)}
    </select></label>
    {root && <>
      <p>Selected directory: {root.label}{relativePath !== "." && `/${relativePath}`}</p>
      {relativePath !== "." && <button type="button" disabled={busy} onClick={() => setRelativePath(relativePath.includes("/") ? relativePath.slice(0, relativePath.lastIndexOf("/")) : ".")}>Parent directory</button>}
      {browsing && <p role="status">Loading directories…</p>}
      <ul>{directories.map(item => <li key={item.relativePath}><button type="button" disabled={busy} onClick={() => setRelativePath(item.relativePath)}>Open {item.name}</button></li>)}</ul>
      <button type="button" disabled={busy} onClick={() => void register()}>{registering ? "Adding workspace…" : "Add selected workspace"}</button>
    </>}
    {error && <p role="alert">{error}</p>}
  </details>;
}
