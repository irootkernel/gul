import {expect, test} from "bun:test";
import {existsSync, readdirSync, readFileSync} from "node:fs";
import {join} from "node:path";
import {fileURLToPath} from "node:url";

const frontendRoot = fileURLToPath(new URL("..", import.meta.url));

function walkSourceFiles(dir) {
  const out = [];
  for (const entry of readdirSync(dir, {withFileTypes: true})) {
    const full = join(dir, entry.name);
    if (entry.isDirectory()) out.push(...walkSourceFiles(full));
    else if (/\.(ts|tsx|css|mjs)$/.test(entry.name)) out.push(full);
  }
  return out;
}

test("legacy Haeryong K2 vendor bundle and consumable verifier are retired", () => {
  expect(existsSync(join(frontendRoot, "vendor/haeryong-k2"))).toBe(false);
  expect(existsSync(join(frontendRoot, "scripts/check-haeryong-consumable.mjs"))).toBe(false);
  for (const file of walkSourceFiles(join(frontendRoot, "src"))) {
    const text = readFileSync(file, "utf8");
    expect(text).not.toContain("vendor/haeryong-k2");
    expect(text).not.toContain("mountHaeryongScreens");
    expect(text).not.toContain("consumable/screens.css");
  }
});
