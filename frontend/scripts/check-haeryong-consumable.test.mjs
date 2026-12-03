import {expect, test} from "bun:test";
import {createHash} from "node:crypto";
import {cpSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync} from "node:fs";
import {join} from "node:path";
import {fileURLToPath} from "node:url";
import {verifyHaeryongConsumable} from "./check-haeryong-consumable.mjs";

const vendor = fileURLToPath(new URL("../vendor/haeryong-k2/consumable",import.meta.url));
const hash = bytes => createHash("sha256").update(bytes).digest("hex");

test("K2 build and interface digests match the checked bytes", () => {
  const manifest = verifyHaeryongConsumable();
  const recipe = Object.keys(manifest.files).sort().map(name => name+"\0"+hash(readFileSync(join(vendor,name)))+"\n").join("");
  expect("sha256:"+hash(recipe)).toBe("sha256:c299906fed2f448ed40a9fbd5bdfc72de2d1f58e35a22b815caf55327fca5a03");
  expect(hash(readFileSync(join(vendor,"index.d.ts")))).toBe("3290fd084e869ff19dfd7843b3ddbd830de1a249957c45783c6bab9ad676a736");
});

for (const mode of ["payload","manifest","missing","extra","symlink","consistent replacement"]) {
  test("K2 verifier rejects "+mode, () => {
    const root = mkdtempSync("/tmp/gul-e21-pin-");
    try {
      const copy = join(root,"consumable");
      cpSync(vendor,copy,{recursive:true});
      const file = join(copy,"screens.json");
      const manifestPath = join(copy,"manifest.json");
      if (mode === "payload" || mode === "consistent replacement") writeFileSync(file,"{}");
      if (mode === "missing" || mode === "symlink") rmSync(file);
      if (mode === "extra") writeFileSync(join(copy,"extra"),"");
      if (mode === "symlink") symlinkSync(join(vendor,"screens.json"),file);
      if (mode === "manifest" || mode === "consistent replacement") {
        const manifest = JSON.parse(readFileSync(manifestPath));
        if (mode === "manifest") manifest.inputs_digest = "0".repeat(64);
        else {
          manifest.files["screens.json"] = hash(readFileSync(file));
          manifest.build_sha256 = "sha256:"+hash(Object.keys(manifest.files).sort().map(name => name+"\0"+manifest.files[name]+"\n").join(""));
        }
        writeFileSync(manifestPath,JSON.stringify(manifest));
      }
      expect(() => verifyHaeryongConsumable(copy)).toThrow();
    } finally {rmSync(root,{force:true,recursive:true});}
  });
}
