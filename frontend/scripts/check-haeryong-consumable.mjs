import {createHash} from "node:crypto";
import {lstatSync, readdirSync, readFileSync} from "node:fs";
import {join} from "node:path";
import {fileURLToPath} from "node:url";

const root = fileURLToPath(new URL("../vendor/haeryong-k2/consumable", import.meta.url));
const hash = bytes => createHash("sha256").update(bytes).digest("hex");
const pins = {
  "index.d.ts": "3290fd084e869ff19dfd7843b3ddbd830de1a249957c45783c6bab9ad676a736",
  "index.mjs": "3dfbddb502964bcd8f0f706fb2d073b00cda522213fa66d0502945736c931ba0",
  "screens.css": "16caa5c1917673f81189eb8ae1c8caf7978e6f0420ad5520129985cfeaffdd8f",
  "screens.json": "35958aa974920790aedd98598262a24bd27c04527a90228083ca0fab626232bf",
};
const build = "sha256:c299906fed2f448ed40a9fbd5bdfc72de2d1f58e35a22b815caf55327fca5a03";
const manifestPin = "44fb005c74122a7a1534c641bf6aeb454fbf0bb58b6efb63f3a91c2114a4621a";
const inputs = "b6ee80c0d489325b7eec8df63028f6754bda903023d4117202d8403dc35b9998";

export function verifyHaeryongConsumable(directory = root) {
  const payloads = Object.keys(pins).sort();
  const expected = [...payloads, "manifest.json"].sort();
  if (!lstatSync(directory).isDirectory() ||
      readdirSync(directory).sort().join("\0") !== expected.join("\0")) throw new Error("K2 inventory mismatch");
  for (const name of expected) {
    if (!lstatSync(join(directory, name)).isFile()) throw new Error("K2 input must be a regular file: " + name);
  }
  const raw = readFileSync(join(directory, "manifest.json"));
  const manifest = JSON.parse(raw);
  if (hash(raw) !== manifestPin ||
      Object.keys(manifest).sort().join() !== "build_sha256,files,inputs_digest,interface_sha256,kind,version" ||
      manifest.kind !== "haeryong-consumable/v1" || manifest.version !== "1.0.0" ||
      manifest.inputs_digest !== inputs || Object.keys(manifest.files).sort().join() !== payloads.join()) {
    throw new Error("K2 manifest mismatch");
  }
  const aggregate = createHash("sha256");
  for (const name of payloads) {
    const digest = hash(readFileSync(join(directory, name)));
    if (digest !== pins[name] || digest !== manifest.files[name]) throw new Error("K2 input pin mismatch: " + name);
    aggregate.update(name + "\0" + digest + "\n");
  }
  const computed = "sha256:" + aggregate.digest("hex");
  if (computed !== build || computed !== manifest.build_sha256 ||
      manifest.interface_sha256 !== "sha256:" + pins["index.d.ts"]) throw new Error("K2 build or interface mismatch");
  return manifest;
}
