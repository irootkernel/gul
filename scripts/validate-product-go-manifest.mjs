import {execFileSync} from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import {fileURLToPath} from "node:url";

const retiredModules = [
  "github.com/rootkernel/gul/contract",
  "google.golang.org/grpc",
];

/** Parses a `go.mod` file structurally via `go mod edit -json`. */
export function loadGoManifestJson(goModPath) {
  const raw = execFileSync("go", ["mod", "edit", "-json", goModPath], {
    encoding: "utf8",
    env: {...process.env, GOTOOLCHAIN: "local"},
    stdio: ["ignore", "pipe", "pipe"],
  });
  return JSON.parse(raw);
}

/** Validates a structured `go mod edit -json` representation against version pins. */
export function validateProductGoManifest(goModInput, versionManifest) {
  const parsed = typeof goModInput === "string" ? JSON.parse(goModInput) : goModInput;
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
    throw new Error("product Go manifest JSON must be an object");
  }
  const goParts = versionManifest.GUL_GO_VERSION?.split(".") ?? [];
  if (goParts.length !== 3) throw new Error("GUL_GO_VERSION must contain major.minor.patch");

  if (parsed.Module?.Path !== "github.com/rootkernel/gul") {
    throw new Error("product module identity must be exactly github.com/rootkernel/gul");
  }
  const expectedGo = `${goParts[0]}.${goParts[1]}.0`;
  if (parsed.Go !== expectedGo) {
    throw new Error(`product Go language version must be exactly ${expectedGo}`);
  }
  const expectedToolchain = `go${versionManifest.GUL_GO_VERSION}`;
  if (parsed.Toolchain !== expectedToolchain) {
    throw new Error(`product Go toolchain must be exactly ${expectedToolchain}`);
  }

  const requires = Array.isArray(parsed.Require) ? parsed.Require : [];
  requireDependency(requires, "connectrpc.com/connect", `v${versionManifest.GUL_CONNECT_GO_VERSION}`, "product Connect Go pin");
  requireDependency(requires, "github.com/wailsapp/wails/v3", `v${versionManifest.GUL_WAILS_GO_VERSION}`, "product Wails Go pin");
  requireDependency(requires, "google.golang.org/protobuf", `v${versionManifest.GUL_PROTOBUF_GO_VERSION}`, "product Protobuf Go pin");
  requireDependency(requires, "modernc.org/sqlite", `v${versionManifest.GUL_MODERNC_SQLITE_VERSION}`, "product SQLite pin");
  requireDependency(requires, "golang.org/x/crypto", `v${versionManifest.GUL_CRYPTO_GO_VERSION}`, "product crypto pin");

  if ((Array.isArray(parsed.Replace) && parsed.Replace.length > 0)
      || (Array.isArray(parsed.Exclude) && parsed.Exclude.length > 0)) {
    throw new Error("product Go manifest contains an unapproved replace or exclude directive");
  }
  for (const entry of requires) {
    const modPath = entry?.Path ?? "";
    if (retiredModules.some(retired => modPath === retired || modPath.startsWith(`${retired}/`))) {
      throw new Error("product Go manifest must not depend on retired v0.1 contract or gRPC");
    }
  }
}

function requireDependency(requires, modPath, expectedVersion, label) {
  const matches = requires.filter(entry => entry?.Path === modPath);
  if (matches.length !== 1 || matches[0].Version !== expectedVersion) {
    throw new Error(`${label} must be exactly ${modPath} ${expectedVersion}`);
  }
}

if (process.argv[1] && fileURLToPath(import.meta.url) === path.resolve(process.argv[1])) {
  const sourceRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
  const versions = Object.fromEntries(
    fs.readFileSync(path.join(sourceRoot, "toolchain", "versions.env"), "utf8")
      .split("\n")
      .filter(line => line.startsWith("GUL_"))
      .map(line => line.split("=", 2)),
  );
  validateProductGoManifest(loadGoManifestJson(path.join(sourceRoot, "go.mod")), versions);
}
