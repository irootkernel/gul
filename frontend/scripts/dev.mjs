import fs from "node:fs";
import html from "./dev.html";

// The development proxy is loopback-only and uses explicitly supplied TLS
// material. It never disables certificate verification or starts a provider.
const upstream = new URL(process.env.GUL_DEV_ORIGIN ?? "https://127.0.0.1:17424");
if (upstream.protocol !== "https:" || upstream.hostname !== "127.0.0.1" || upstream.port !== "17424" || upstream.username || upstream.password || upstream.pathname !== "/") throw new Error("expected Gul-dev loopback origin on port 17424");
const required = name => {const value = process.env[name]; if (!value) throw new Error(`${name} is required`); return fs.readFileSync(value);};
const cert = required("GUL_DEV_CERT"), key = required("GUL_DEV_KEY"), ca = required("GUL_DEV_CA");
const server = Bun.serve({
  hostname: "127.0.0.1", port: 17425, tls: {cert, key}, development: {hmr: true, console: false},
  routes: {"/": html, "/sessions": html, "/s/*": html},
  async fetch(request) {
    const url = new URL(request.url);
    if (!url.pathname.startsWith("/gul.v1.") && !url.pathname.startsWith("/gul.v2.")) return new Response("Not found", {status: 404});
    if (request.headers.get("origin") !== "https://127.0.0.1:17425") return new Response("Origin denied", {status: 403});
    const headers = new Headers(request.headers); headers.set("origin", upstream.origin); headers.delete("host");
    return Bun.fetch(new URL(url.pathname, upstream), {method: request.method, headers, body: request.body, redirect: "manual", tls: {ca}});
  },
});
console.log(`Gul development UI: ${server.url}`);
