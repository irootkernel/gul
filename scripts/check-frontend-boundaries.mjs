import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import {fileURLToPath} from "node:url";

/**
 * Strips line and block comments while keeping newlines and string contents
 * intact for lightweight structural boundary scans.
 */
function stripComments(source) {
  let out = "";
  let i = 0;
  while (i < source.length) {
    const c = source[i];
    const next = source[i + 1];
    if (c === "/" && next === "/") {
      const end = source.indexOf("\n", i);
      i = end < 0 ? source.length : end;
      continue;
    }
    if (c === "/" && next === "*") {
      const end = source.indexOf("*/", i + 2);
      const stop = end < 0 ? source.length : end + 2;
      out += source.slice(i, stop).replace(/[^\n]/g, " ");
      i = stop;
      continue;
    }
    if (c === '"' || c === "'") {
      let j = i + 1;
      while (j < source.length && source[j] !== c && source[j] !== "\n") {
        j += source[j] === "\\" ? 2 : 1;
      }
      out += source.slice(i, Math.min(j + 1, source.length));
      i = j + 1;
      continue;
    }
    if (c === "`") {
      let j = i + 1;
      while (j < source.length && source[j] !== "`") {
        j += source[j] === "\\" ? 2 : 1;
      }
      out += source.slice(i, Math.min(j + 1, source.length));
      i = j + 1;
      continue;
    }
    out += c;
    i++;
  }
  return out;
}

/**
 * Masks comment bodies and string/template interiors with spaces so JSX element
 * and attribute boundary checks never match literal text or comments.
 */
function maskCode(source) {
  const out = source.split("");
  const blank = (from, to) => {
    for (let i = from; i < to; i++) if (out[i] !== "\n") out[i] = " ";
  };
  const quoted = start => {
    const quote = source[start];
    let j = start + 1;
    while (j < source.length && source[j] !== quote && source[j] !== "\n") {
      j += source[j] === "\\" ? 2 : 1;
    }
    return j + 1;
  };
  const template = start => {
    let j = start + 1;
    while (j < source.length && source[j] !== "`") {
      if (source[j] === "\\") j += 2;
      else if (source[j] === "$" && source[j + 1] === "{") {
        let depth = 1;
        j += 2;
        while (j < source.length && depth > 0) {
          const c = source[j];
          if (c === "`") j = template(j);
          else if (c === '"' || c === "'") j = quoted(j);
          else {
            if (c === "{") depth++;
            if (c === "}") depth--;
            j++;
          }
        }
      } else j++;
    }
    return j + 1;
  };
  let i = 0;
  while (i < source.length) {
    const c = source[i];
    if (c === "/" && source[i + 1] === "/") {
      const end = source.indexOf("\n", i);
      const stop = end < 0 ? source.length : end;
      blank(i, stop);
      i = stop;
    } else if (c === "/" && source[i + 1] === "*") {
      const end = source.indexOf("*/", i + 2);
      const stop = end < 0 ? source.length : end + 2;
      blank(i, stop);
      i = stop;
    } else if (c === "`") {
      const end = template(i);
      blank(i + 1, end - 1);
      i = end;
    } else if (c === '"' || c === "'") {
      const end = quoted(i);
      blank(i + 1, end - 1);
      i = end;
    } else i++;
  }
  return out.join("");
}

const bannedSinks = [
  ["dangerouslySetInnerHTML", /\bdangerouslySetInnerHTML\b/],
  ["innerHTML", /\binnerHTML\b/],
  ["outerHTML", /\bouterHTML\b/],
  ["document.write", /\bdocument\.write\b/],
  ["srcdoc", /\bsrcdoc\b/i],
];

const bannedStorageEverywhere = [
  ["localStorage", /\blocalStorage\b/],
  ["indexedDB", /\bindexedDB\b/],
];

const bannedSorageRoutes = [
  ["channel.create", /\bchannel\.create\b/],
  ["channel.add", /\bchannel\.add\b/],
  ["channel.remove", /\bchannel\.remove\b/],
  ["channel.post", /\bchannel\.post\b/],
  ["channel.ack", /\bchannel\.ack\b/],
  ["channel.close", /\bchannel\.close\b/],
  ["handoff.upload", /\bhandoff\.upload\b/],
  ["handoff.import_path", /\bhandoff\.import_path\b/],
  ["handoff.revise", /\bhandoff\.revise\b/],
  ["handoff.artifact.reveal", /\bhandoff\.artifact\.reveal\b/],
  ["diagnostics.get", /\bdiagnostics\.get\b/],
  ["vault.move", /\bvault\.move\b/],
  ["token.rotate", /\btoken\.rotate\b/],
  ["Idempotency-Mode header", /["']Idempotency-Mode["']/i],
];

const reviewsBannedImports = /from\s+["'][^"']*(safe-markdown|read-markdown|code-highlight)["']/;
const resourcesBannedImports = /from\s+["'][^"']*(safe-markdown|read-markdown)["']/;
const linkTagPattern = /<(a|area)[\s>/]/;
const createLinkPattern = /createElement\(\s*["']a["']/;

/**
 * Scans intrinsic JSX opening tags on masked source while tracking `{...}`
 * nesting so arrow functions (`=>`) inside attributes cannot terminate the tag
 * early and hide trailing `href=` or `src=` attributes.
 */
function hasForbiddenLinkAttr(masked) {
  const tag = /<[a-z][\w-]*/g;
  for (let match = tag.exec(masked); match; match = tag.exec(masked)) {
    const before = masked[match.index - 1] ?? "";
    if (/[\w$.]/.test(before)) continue;
    let i = match.index + match[0].length;
    let depth = 0;
    while (i < masked.length) {
      const c = masked[i];
      if (c === "{") {
        depth++;
        i++;
        continue;
      }
      if (c === "}" && depth > 0) {
        depth--;
        i++;
        continue;
      }
      if (depth === 0 && (c === ">" || (c === "/" && masked[i + 1] === ">"))) {
        break;
      }
      if (depth === 0 && /\s/.test(c)) {
        const rest = masked.slice(i);
        if (/^\s+(?:href|src)\s*=/.test(rest)) return true;
      }
      i++;
    }
    tag.lastIndex = i + 1;
  }
  return false;
}

function walkFiles(dir) {
  const out = [];
  for (const entry of fs.readdirSync(dir, {withFileTypes: true})) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) out.push(...walkFiles(full));
    else if (/\.(?:ts|tsx|js|mjs)$/.test(entry.name)) out.push(full);
  }
  return out.sort();
}

export function checkFrontendSourceText(relPath, source, {enforceNoSpawnSync = false} = {}) {
  const normalized = relPath.split(path.sep).join("/");
  const isTest = /\.test\.(?:ts|tsx|js|mjs)$/.test(normalized)
    || normalized.startsWith("frontend/src/test-support/");
  const violations = [];
  let testSpawnSyncCount = 0;

  const code = stripComments(source);
  if (isTest) {
    const matches = code.match(/\bBun\.spawnSync\b/g);
    testSpawnSyncCount = matches ? matches.length : 0;
    if (enforceNoSpawnSync && testSpawnSyncCount > 0) {
      violations.push(`${normalized}: Bun.spawnSync is forbidden in frontend tests (${testSpawnSyncCount})`);
    }
    return {violations, testSpawnSyncCount};
  }

  if (/\bBun\.spawnSync\b/.test(code)) {
    violations.push(`${normalized}: Bun.spawnSync is forbidden in frontend production code`);
  }
  for (const [label, pattern] of bannedSinks) {
    if (pattern.test(code)) violations.push(`${normalized}: forbidden DOM sink (${label})`);
  }
  for (const [label, pattern] of bannedStorageEverywhere) {
    if (pattern.test(code)) violations.push(`${normalized}: forbidden browser storage (${label})`);
  }
  if (normalized !== "frontend/src/memos-storage.ts" && /\bsessionStorage\b/.test(code)) {
    violations.push(`${normalized}: sessionStorage is confined strictly to frontend/src/memos-storage.ts`);
  }
  for (const [label, pattern] of bannedSorageRoutes) {
    if (pattern.test(code)) violations.push(`${normalized}: forbidden Sorage/Channel route (${label})`);
  }

  const base = path.posix.basename(normalized);
  if (/^reviews-.*\.tsx?$/.test(base)) {
    if (reviewsBannedImports.test(code)) {
      violations.push(`${normalized}: Reviews source must not import Markdown or highlighting helpers`);
    }
    const masked = maskCode(source);
    if (linkTagPattern.test(masked) || createLinkPattern.test(code) || hasForbiddenLinkAttr(masked)) {
      violations.push(`${normalized}: Reviews source must not emit <a>, <area>, href=, or src=`);
    }
  }
  if (/^(?:resources-|workspace-refs|cockpit-observation).*\.tsx?$/.test(base)) {
    if (resourcesBannedImports.test(code)) {
      violations.push(`${normalized}: Resources source must not import Markdown helpers`);
    }
  }

  return {violations, testSpawnSyncCount};
}

export function scanFrontendBoundaries(root, options = {}) {
  const srcRoot = path.join(root, "frontend", "src");
  const violations = [];
  let testSpawnSyncCount = 0;
  let filesChecked = 0;
  for (const full of walkFiles(srcRoot)) {
    const rel = path.relative(root, full);
    const result = checkFrontendSourceText(rel, fs.readFileSync(full, "utf8"), options);
    violations.push(...result.violations);
    testSpawnSyncCount += result.testSpawnSyncCount;
    filesChecked++;
  }
  return {violations, testSpawnSyncCount, filesChecked};
}

function runSelfTest() {
  // Positive fixtures
  assert.deepEqual(
    checkFrontendSourceText("frontend/src/memos-storage.ts", "export const s = () => window.sessionStorage.getItem('k');").violations,
    [],
  );
  assert.deepEqual(
    checkFrontendSourceText("frontend/src/example.ts", "// dangerouslySetInnerHTML innerHTML channel.post sessionStorage\nexport const ok = 1;").violations,
    [],
  );
  assert.deepEqual(
    checkFrontendSourceText("frontend/src/reviews-sample.tsx", "export const V = () => <p title={'<a href=x>'}>ok</p>;").violations,
    [],
  );
  // Test Bun.spawnSync is informational by default, enforced with flag.
  const testWithSpawn = checkFrontendSourceText("frontend/src/sample.test.tsx", "const r = Bun.spawnSync({cmd: ['bun']});");
  assert.deepEqual(testWithSpawn.violations, []);
  assert.equal(testWithSpawn.testSpawnSyncCount, 1);
  assert.equal(
    checkFrontendSourceText("frontend/src/sample.test.tsx", "const r = Bun.spawnSync({cmd: ['bun']});", {enforceNoSpawnSync: true}).violations.length,
    1,
  );

  // Negative fixtures
  const negativeCases = [
    ["frontend/src/a.tsx", "export const X = () => <div dangerouslySetInnerHTML={{__html: 'x'}} />;", /dangerouslySetInnerHTML/],
    ["frontend/src/a.ts", "el.innerHTML = 'x';", /innerHTML/],
    ["frontend/src/a.ts", "window.localStorage.setItem('a', 'b');", /localStorage/],
    ["frontend/src/a.ts", "window.sessionStorage.setItem('a', 'b');", /memos-storage\.ts/],
    ["frontend/src/a.ts", "send('channel.post');", /channel\.post/],
    ["frontend/src/a.ts", "send('handoff.upload');", /handoff\.upload/],
    ["frontend/src/a.ts", "const h = {'Idempotency-Mode': 'new'};", /Idempotency-Mode/],
    ["frontend/src/a.ts", "Bun.spawnSync({cmd: ['ls']});", /Bun\.spawnSync/],
    ["frontend/src/reviews-a.tsx", "import {SafeMarkdown} from './safe-markdown';", /Reviews source must not import/],
    ["frontend/src/reviews-a.tsx", "export const X = () => <a href='https://x.test'>x</a>;", /Reviews source must not emit/],
    ["frontend/src/reviews-a.tsx", "export const X = () => <img onError={() => retry()} src={row.url} />;", /Reviews source must not emit/],
    ["frontend/src/resources-a.tsx", "import {SafeMarkdown} from './safe-markdown';", /Resources source must not import/],
  ];
  for (const [rel, src, expected] of negativeCases) {
    const {violations} = checkFrontendSourceText(rel, src);
    assert.ok(violations.some(v => expected.test(v)), `${rel}: expected ${expected}, got ${JSON.stringify(violations)}`);
  }
  console.log(`check-frontend-boundaries self-test passed (${negativeCases.length} negative + 4 positive fixtures)`);
}

if (process.argv[1] && fileURLToPath(import.meta.url) === path.resolve(process.argv[1])) {
  const args = new Set(process.argv.slice(2));
  const unknown = [...args].filter(a => a !== "--self-test" && a !== "--enforce-no-spawn-sync");
  if (unknown.length > 0) {
    console.error(`Usage: node scripts/check-frontend-boundaries.mjs [--self-test] [--enforce-no-spawn-sync]`);
    process.exit(2);
  }
  if (args.has("--self-test")) {
    runSelfTest();
    process.exit(0);
  }
  const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
  const enforceNoSpawnSync = args.has("--enforce-no-spawn-sync");
  const {violations, testSpawnSyncCount, filesChecked} = scanFrontendBoundaries(root, {enforceNoSpawnSync});
  if (violations.length > 0) {
    console.error(`Frontend boundary checks failed:\n${violations.map(v => `- ${v}`).join("\n")}`);
    process.exit(1);
  }
  const spawnNote = enforceNoSpawnSync
    ? "0 Bun.spawnSync in tests (enforced)"
    : `${testSpawnSyncCount} Bun.spawnSync in tests (informational; enforced in E35-T3)`;
  console.log(`frontend boundary checks passed (${filesChecked} files scanned; ${spawnNote})`);
}
