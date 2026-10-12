import { createHash } from "node:crypto";
import { readFile, readdir, mkdir, writeFile } from "node:fs/promises";
import { resolve, join, relative } from "node:path";

const root = resolve(import.meta.dir, "..");
const digest = (data) => createHash("sha256").update(data).digest("hex");
const pin = JSON.parse(await readFile(join(root, "h1/pin.json")));
if (pin.source_commit !== "55ba623fce231192226d29ba718153e18b6644a3" ||
    pin.lock_sha256 !== "4af0ff5ee310d25564541004a4a45ffd600e4a1ca1c0bacfa986ba8cac80f049" ||
    pin.production_runtime_available !== false || pin.entry_sha256 !== "61e366357906118acbc2bb9bcd052ce78dc216ef7ae90419a9b97737a20f3e60") throw new Error("H1 pin changed");
const source = join(root, "h1/source");
const raw = await readFile(join(source, pin.lock_path));
if (digest(raw) !== pin.lock_sha256) throw new Error("H1 lock checksum mismatch");
const lock = JSON.parse(raw);
// RFC 8785 uses UTF-16 key ordering and ECMAScript primitive serialization.
// This verifier exercises the producer's closed vectors; it does not invent
// admissible fields for future mutation payloads.
function jcs(value) {
  if (Array.isArray(value)) return `[${value.map(jcs).join(",")}]`;
  if (value !== null && typeof value === "object") return `{${Object.keys(value).sort().map(key => `${JSON.stringify(key)}:${jcs(value[key])}`).join(",")}}`;
  return JSON.stringify(value);
}
const vectors = JSON.parse(await readFile(join(source, "docs/protocol/dolgorae-v014-digest-vectors-v1.json")));
for (const vector of vectors.vectors) {
  const canonical = jcs(vector.input);
  if (canonical !== vector.canonical_utf8 || `sha256:${digest(`${vector.domain}\n${canonical}`)}` !== vector.expected_digest) throw new Error(`H1 digest vector failed: ${vector.id}`);
}
const entries = [...lock.artifacts, ...lock.frozen_v1_artifacts,
  { path: pin.lock_path, sha256: pin.lock_sha256 },
  { path: pin.entry_path, sha256: pin.entry_sha256 }];
const expected = new Map();
for (const entry of entries) {
  if (!entry.path || entry.path.startsWith("/") || entry.path.split("/").includes("..")) throw new Error("unsafe H1 path");
  if (expected.has(entry.path) && expected.get(entry.path) !== entry.sha256) throw new Error("conflicting H1 checksum");
  expected.set(entry.path, entry.sha256);
  if (digest(await readFile(join(source, entry.path))) !== entry.sha256) throw new Error(`H1 artifact mismatch: ${entry.path}`);
}
async function files(dir) {
  const out = [];
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isSymbolicLink()) throw new Error("H1 symlink rejected");
    if (entry.isDirectory()) out.push(...await files(path)); else out.push(relative(source, path));
  }
  return out.sort();
}
if (JSON.stringify(await files(source)) !== JSON.stringify([...expected.keys()].sort())) throw new Error("unlocked H1 source file");

// Producer bindings remain byte-identical under h1/source. Local bindings use
// Gul's pinned toolchain and module path; neither identity implies availability.
if (process.argv[2]) {
  const output = resolve(process.argv[2]);
  await mkdir(join(output, "go/clientv2"), { recursive: true });
  for (const name of ["contract.go", "contract_test.go", "known_error_codes.go"]) {
    const text = await readFile(join(source, "docs/protocol/generated/gul-consumer-v2/go/client", name), "utf8");
    await writeFile(join(output, "go/clientv2", name), text.replaceAll(
      "github.com/rootkernel/dolgorae/contracts/gul-consumer-v2/dolgorae/public/v2",
      "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2").replaceAll(
      "github.com/rootkernel/dolgorae/contracts/gul-consumer-v2/client",
      "github.com/rootkernel/gul/contract/generated/go/clientv2").replaceAll(
      '"docs/protocol/dolgorae-gul-consumer-v2.fixtures.json"',
      '"h1/source/docs/protocol/dolgorae-gul-consumer-v2.fixtures.json"').replaceAll(
      '"docs/protocol/examples/', '"h1/source/docs/protocol/examples/'));
  }
  await mkdir(join(output, "policy"), { recursive: true });
  const policy = JSON.parse(await readFile(join(source, "docs/protocol/dolgorae-rpc-mutation-policy-v2.json")));
  const keyed = Object.entries(policy.methods).filter(([, value]) => value.effect_class === "K" && value.keyed_lookup === "OperationService.LookupOperation").map(([method]) => method).sort();
  await writeFile(join(output, "go/clientv2/mutation_policy.go"), `// Code generated from the pinned H1 mutation policy. DO NOT EDIT.\npackage client\n\n// AllowsKeyedRetry requires a keyed mutation with its original-operation lookup.\nfunc AllowsKeyedRetry(method string) bool {\n\tswitch method {\n\tcase ${keyed.map(JSON.stringify).join(", ")}:\n\t\treturn true\n\tdefault:\n\t\treturn false\n\t}\n}\n`);
  await writeFile(join(output, "policy/h1-source.json"), JSON.stringify({ ...pin,
    artifacts: lock.artifacts.length, frozen_v1_artifacts: lock.frozen_v1_artifacts.length,
    runtime_availability: lock.runtime_availability, persisted_generations: lock.persisted_generations }, null, 2) + "\n");
}
console.log(`H1 verified: ${lock.artifacts.length} artifacts, ${lock.frozen_v1_artifacts.length} frozen v1 artifacts`);
