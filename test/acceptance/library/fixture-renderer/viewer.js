(async () => {
  const {document: documentId, version, page, shell, session: sessionId} = document.body.dataset;
  let announcement, binding, port, sequence, hostSequence, logical;
  const fixture = window.fixture = {messages: [], context: "", refused: false, opaqueOrigin: window.origin === "null", nestedReady: false};
  const locationReport = () => ({page_path: page, page_query: location.search.slice(1), page_fragment: location.hash.slice(1)});
  const hex = hash => Array.from(new Uint8Array(hash), n => n.toString(16).padStart(2, "0")).join("");

  async function computeSessionProof() {
    const m = /^\/rd?\/([^/]+)\//.exec(location.pathname);
    if (!m) return "";
    const bytes = new TextEncoder().encode("haeryong.viewer.session.v1:" + m[1]);
    return hex(await crypto.subtle.digest("SHA-256", bytes));
  }

  async function hydrateNested() {
    for (const child of document.querySelectorAll("iframe[src]")) {
      const raw = child.getAttribute("src");
      if (!raw || raw.startsWith("data:") || raw.startsWith("javascript:")) continue;
      const target = new URL(raw, location.href);
      try {
        const res = await fetch(target.href, {credentials: "omit"});
        if (res.ok) {
          const text = await res.text();
          const base = `<base href="${target.href.replace(/"/g, "&quot;")}">`;
          const fresh = document.createElement("iframe");
          if (child.id) fresh.id = child.id;
          fresh.setAttribute("sandbox", "allow-scripts allow-forms allow-popups");
          fresh.srcdoc = text.includes("<head>") ? text.replace("<head>", "<head>" + base) : base + text;
          child.replaceWith(fresh);
          fixture.nestedReady = true;
        }
      } catch {}
    }
  }

  async function announce() {
    if (parent === window) return;
    port?.close();
    announcement = crypto.randomUUID();
    const sessionProof = await computeSessionProof();
    binding = {document_id: documentId, version_id: version, page_path: page, render_instance_id: crypto.randomUUID()};
    parent.postMessage({
      type: "viewer.loaded",
      announcement_id: announcement,
      ...binding,
      ...(sessionId ? {session_id: sessionId} : {}),
      ...(sessionProof ? {session_proof: sessionProof} : {}),
      document_loaded: document.readyState === "complete",
      location: locationReport(),
    }, "*");
  }
  function send(type, payload, transfer = []) {
    port?.postMessage({protocol_version: "1.0", ...binding, sequence: ++sequence, type, payload}, transfer);
  }
  let pending;
  window.addEventListener("message", event => {
    const message = event.data;
    if (event.source !== parent || event.origin !== shell || message?.type !== "host.connect" ||
        message.parent_origin !== shell || (sessionId && message.session_id !== sessionId) ||
        message.announcement_id !== announcement || !event.ports[0] ||
        !Object.entries(binding).every(([k, v]) => message.binding?.[k] === v)) return;
    fixture.messages.push(message);
    port?.close();
    port = event.ports[0];
    sequence = hostSequence = 0;
    port.onmessage = ({data}) => {
      if (data?.protocol_version !== "1.0" || !Object.entries(binding).every(([k, v]) => data[k] === v) ||
          !Number.isSafeInteger(data.sequence) || data.sequence <= hostSequence) return;
      hostSequence = data.sequence;
      fixture.messages.push(data);
      const payload = data.payload;
      if (data.type === "reader.logical_route") logical = payload.template;
      if (data.type === "reader.position.request") {
        send("reader.position.snapshot", {correlation_id: "unrelated", position: {scroll_x: 999, scroll_y: 999}});
        send("reader.position.snapshot", {correlation_id: payload.correlation_id, position: {scroll_x: scrollX, scroll_y: scrollY}});
      }
      if (data.type === "reader.position.apply") {
        const fragment = document.getElementById(payload.fragment);
        if (fragment) fragment.scrollIntoView();
        else scrollTo(payload.position.scroll_x, payload.position.scroll_y);
        send("reader.position.applied", {correlation_id: payload.correlation_id, applied: fragment ? "fragment" : "scroll"});
      }
      if (data.type === "region.focus") {
        const target = document.getElementById(payload.region_id);
        if (target) { target.tabIndex = -1; target.focus(); }
        send("region.focused", {region_id: payload.region_id, found: !!target, focused: !!target && document.activeElement === target});
      }
      if (pending && payload.transfer_id === pending.id && data.type === "context.transfer.ack") {
        if (!payload.next_offset) send("context.transfer.chunk", {transfer_id: pending.id, bytes_sha256: pending.hash, offset: 0, bytes: pending.buffer}, [pending.buffer]);
        else send("context.transfer.end", {transfer_id: pending.id, bytes_sha256: pending.hash});
      }
      if (pending && payload.transfer_id === pending.id && data.type === "context.transfer.ready") {
        fixture.context = payload.context_ref;
        send("state.changed", {region_id: "region", context_ref: fixture.context});
        pending = undefined;
      }
    };
    send("viewer.ready", {profile: "html_js_v1", ...locationReport()});
  });
  addEventListener("hashchange", () => send("viewer.location", locationReport()));
  addEventListener("pageshow", event => { if (event.persisted) void announce(); });
  function logicalReturn(event, target) {
    event.preventDefault();
    const url = new URL(event.currentTarget.href, location.href);
    const pagePath = decodeURIComponent(url.pathname.replace(/^\/rd?\/[^/]+\//, ""));
    if (target === "_blank") {
      send("reader.open_tab", {page_path: pagePath, page_query: url.search.slice(1), page_fragment: url.hash.slice(1)});
      return;
    }
    if (!logical) return;
    const route = new URL(logical);
    route.search = new URLSearchParams({page: pagePath, page_query: url.search.slice(1), page_fragment: url.hash.slice(1)});
    window.top.location = route.href;
  }
  document.getElementById("blank").onclick = event => logicalReturn(event, "_blank");
  document.getElementById("top").onclick = event => {
    if (logical?.includes("/route/w/")) logicalReturn(event, "_top");
  };
  document.getElementById("select").onclick = () => send("region.selected", {region_id: "region", selected_text: "Fixture selection"});
  document.getElementById("context").onclick = async () => {
    const buffer = new TextEncoder().encode(JSON.stringify({selected_text: "Fixture café"})).buffer;
    pending = {buffer, hash: hex(await crypto.subtle.digest("SHA-256", buffer)), id: crypto.randomUUID()};
    send("context.transfer.begin", {transfer_id: pending.id, media_type: "application/json"});
  };
  document.getElementById("probe").onclick = async () => {
    try {
      await fetch(shell + "/gul.v2.Library/Open", {method: "POST", credentials: "include", body: "{}"});
    } catch { fixture.refused = true; }
    send("native.call", {method: "Gul.Settings"});
  };
  await hydrateNested();
  await announce();
})();
