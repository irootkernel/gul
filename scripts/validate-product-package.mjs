import fs from "node:fs";
import path from "node:path";
import {fileURLToPath} from "node:url";

const requiredScriptKeys = ["build", "check:bundle", "test", "typecheck", "dev"];
const bannedLifecycleScripts = ["preinstall", "install", "postinstall", "preprepare", "prepare", "postprepare"];
const expectedDependencies = ["@bufbuild/protobuf", "@connectrpc/connect", "@connectrpc/connect-web", "react", "react-dom", "@tanstack/react-query", "marked", "lowlight", "highlight.js", "qrcode-generator"];
const expectedDevDependencies = ["@bufbuild/protoc-gen-es", "@types/bun", "@types/react", "@types/react-dom", "typescript", "axe-core"];

export function validateProductPackage(manifest, versions) {
  if (manifest.name !== "@rootkernel/gul" || manifest.private !== true || manifest.type !== "module") {
    throw new Error("product package identity must remain private @rootkernel/gul ESM");
  }
  if (!manifest.scripts || typeof manifest.scripts !== "object" || Array.isArray(manifest.scripts)) {
    throw new Error("product package scripts must be an object");
  }
  for (const key of requiredScriptKeys) {
    if (typeof manifest.scripts[key] !== "string" || !manifest.scripts[key].trim()) {
      throw new Error(`product package script key missing or empty: ${key}`);
    }
  }
  for (const key of bannedLifecycleScripts) {
    if (key in manifest.scripts) {
      throw new Error(`lifecycle script ${key} is not allowed in the product package`);
    }
  }
  requireVersion(manifest.dependencies, "react", versions.GUL_REACT_VERSION);
  requireVersion(manifest.dependencies, "react-dom", versions.GUL_REACT_DOM_VERSION);
  requireVersion(manifest.dependencies, "@bufbuild/protobuf", versions.GUL_PROTOBUF_ES_VERSION);
  requireVersion(manifest.dependencies, "@connectrpc/connect", versions.GUL_CONNECT_ES_VERSION);
  requireVersion(manifest.dependencies, "@connectrpc/connect-web", versions.GUL_CONNECT_WEB_VERSION);
  requireVersion(manifest.devDependencies, "typescript", versions.GUL_TYPESCRIPT_VERSION);
  requireVersion(manifest.devDependencies, "@types/react", versions.GUL_REACT_TYPES_VERSION);
  requireVersion(manifest.devDependencies, "@types/react-dom", versions.GUL_REACT_DOM_TYPES_VERSION);
  requireVersion(manifest.devDependencies, "@types/bun", versions.GUL_BUN_TYPES_VERSION);
  requireNames(manifest.dependencies, expectedDependencies, "dependencies");
  requireNames(manifest.devDependencies, expectedDevDependencies, "devDependencies");
  for (const field of ["trustedDependencies", "overrides", "resolutions"]) {
    if (field in manifest) throw new Error(`${field} is not allowed in the product package`);
  }

  for (const group of [manifest.dependencies, manifest.devDependencies]) {
    for (const [name, version] of Object.entries(group ?? {})) {
      if (!/^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$/.test(version)) {
        throw new Error(`${name} must use an exact version`);
      }
    }
  }
}

function requireVersion(group, name, expected) {
  if (group?.[name] !== expected) throw new Error(`${name} must be exactly ${expected}`);
}

function requireNames(group, expected, label) {
  const actual = Object.keys(group ?? {}).sort();
  if (JSON.stringify(actual) !== JSON.stringify([...expected].sort())) {
    throw new Error(`product package ${label} drifted`);
  }
}

if (process.argv[1] && fileURLToPath(import.meta.url) === path.resolve(process.argv[1])) {
  const sourceRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
  const versions = Object.fromEntries(
    fs.readFileSync(path.join(sourceRoot, "toolchain/versions.env"), "utf8")
      .split("\n")
      .filter(line => line.startsWith("GUL_"))
      .map(line => line.split("=", 2)),
  );
  const manifest = JSON.parse(fs.readFileSync(path.join(sourceRoot, "package.json"), "utf8"));
  validateProductPackage(manifest, versions);
}
