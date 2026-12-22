import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import {fileURLToPath} from "node:url";
import {loadGoManifestJson, validateProductGoManifest} from "./validate-product-go-manifest.mjs";

const versions = {
  GUL_GO_VERSION: "1.27.1",
  GUL_CONNECT_GO_VERSION: "1.20.0",
  GUL_WAILS_GO_VERSION: "3.0.0-beta.24",
  GUL_PROTOBUF_GO_VERSION: "1.36.12",
  GUL_MODERNC_SQLITE_VERSION: "1.57.0",
  GUL_CRYPTO_GO_VERSION: "0.57.0",
};
const valid = {
  Module: {Path: "github.com/rootkernel/gul"},
  Go: "1.27.0",
  Toolchain: "go1.27.1",
  Require: [
    {Path: "connectrpc.com/connect", Version: "v1.20.0"},
    {Path: "github.com/wailsapp/wails/v3", Version: "v3.0.0-beta.24"},
    {Path: "google.golang.org/protobuf", Version: "v1.36.12"},
    {Path: "modernc.org/sqlite", Version: "v1.57.0"},
    {Path: "golang.org/x/crypto", Version: "v0.57.0"},
  ],
  Replace: null,
  Exclude: null,
};

assert.doesNotThrow(() => validateProductGoManifest(valid, versions));
assert.doesNotThrow(() => validateProductGoManifest(JSON.stringify(valid), versions));

const sourceRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const currentVersions = Object.fromEntries(
  fs.readFileSync(path.join(sourceRoot, "toolchain", "versions.env"), "utf8")
    .split("\n")
    .filter(line => line.startsWith("GUL_"))
    .map(line => line.split("=", 2)),
);
assert.doesNotThrow(() => validateProductGoManifest(
  loadGoManifestJson(path.join(sourceRoot, "go.mod")),
  currentVersions,
));

const mutate = fn => {
  const copy = structuredClone(valid);
  fn(copy);
  return copy;
};
const setVersion = (modPath, nextVersion) => doc => {
  const entry = doc.Require.find(item => item.Path === modPath);
  entry.Version = nextVersion;
};

for (const [name, manifest, pattern] of [
  ["wrong module", mutate(d => { d.Module.Path = "example.test/gul"; }), /module identity/],
  ["wrong language version", mutate(d => { d.Go = "1.28.0"; }), /language version/],
  ["wrong toolchain patch", mutate(d => { d.Toolchain = "go1.27.2"; }), /toolchain/],
  ["wrong Connect pin", mutate(setVersion("connectrpc.com/connect", "v1.21.0")), /Connect Go pin/],
  ["wrong Wails pin", mutate(setVersion("github.com/wailsapp/wails/v3", "v3.0.0-beta.25")), /Wails Go pin/],
  ["wrong Protobuf pin", mutate(setVersion("google.golang.org/protobuf", "v1.36.11")), /Protobuf Go pin/],
  ["wrong SQLite pin", mutate(setVersion("modernc.org/sqlite", "v1.57.1")), /SQLite pin/],
  ["wrong crypto pin", mutate(setVersion("golang.org/x/crypto", "v0.58.0")), /crypto pin/],
  ["duplicate pin", mutate(d => { d.Require.push({Path: "connectrpc.com/connect", Version: "v1.20.0"}); }), /Connect Go pin/],
  ["retired contract dependency", mutate(d => { d.Require.push({Path: "github.com/rootkernel/gul/contract", Version: "v0.0.0"}); }), /retired v0\.1 contract or gRPC/],
  ["retired gRPC dependency", mutate(d => { d.Require.push({Path: "google.golang.org/grpc", Version: "v1.70.0"}); }), /retired v0\.1 contract or gRPC/],
  ["replace directive", mutate(d => { d.Replace = [{Old: {Path: "example.test/a"}, New: {Path: "../a"}}]; }), /unapproved replace or exclude/],
  ["exclude directive", mutate(d => { d.Exclude = [{Path: "example.test/a", Version: "v1.0.0"}]; }), /unapproved replace or exclude/],
]) {
  assert.throws(() => validateProductGoManifest(manifest, versions), pattern, name);
}

console.log("product Go manifest fixtures passed");
