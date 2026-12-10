import {expect, test} from "bun:test";
import {readdirSync, readFileSync} from "node:fs";
import {join} from "node:path";

// The Reviews source guard (PLAN §1.12.3, rv1 N1). Archtest bans innerHTML
// and dangerouslySetInnerHTML but has no Markdown, link or attribute rule,
// so this scanner checks every non-test reviews-*.ts(x) source:
//   - no Markdown or highlighting import;
//   - no <a>/<area> element, createElement("a") or href=/src= attribute;
//   - no spread attribute on an intrinsic element;
//   - every other intrinsic-element attribute is a string literal, a
//     reviewsCopy/cockpitCopy member, a reviewsAttr(…) call, an event
//     handler, key or ref, or a boolean expression for disabled,
//     aria-expanded, aria-pressed or hidden.
// TypeScript 7 has no classic compiler API, so the scanner is hand-written.

const copyExports = ["reviewsCopy", "cockpitCopy"];
const booleanAttributes = ["disabled", "aria-expanded", "aria-pressed", "hidden"];
const bannedImports = /from\s+["'][^"']*(safe-markdown|read-markdown|code-highlight)["']/u;
const linkElement = /<(a|area)[\s>/]/u;

/** Comments become spaces; string and template contents become spaces too, delimiters kept. Offsets are preserved. */
export function mask(source: string): string {
  const out = source.split("");
  const blank = (from: number, to: number) => {
    for (let i = from; i < to; i++) if (out[i] !== "\n") out[i] = " ";
  };
  let i = 0;
  const template = (start: number): number => {
    // start is the opening backtick; returns the index after the closing one.
    let j = start + 1;
    while (j < source.length && source[j] !== "`") {
      if (source[j] === "\\") j += 2;
      else if (source[j] === "$" && source[j + 1] === "{") {
        let depth = 1;
        j += 2;
        while (j < source.length && depth > 0) {
          const c = source[j]!;
          if (c === "`") j = template(j);
          else if (c === "\"" || c === "'") j = quoted(j);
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
  const quoted = (start: number): number => {
    const quote = source[start];
    let j = start + 1;
    while (j < source.length && source[j] !== quote && source[j] !== "\n") j += source[j] === "\\" ? 2 : 1;
    return j + 1;
  };
  while (i < source.length) {
    const c = source[i]!;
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
    } else if (c === "\"" || c === "'") {
      const end = quoted(i);
      blank(i + 1, end - 1);
      i = end;
    } else i++;
  }
  return out.join("");
}

/** The index just after the brace that closes the one at start, on masked text. */
function closeBrace(masked: string, start: number): number {
  let depth = 0;
  for (let i = start; i < masked.length; i++) {
    if (masked[i] === "{") depth++;
    if (masked[i] === "}" && --depth === 0) return i + 1;
  }
  return masked.length;
}

/** The index just after the parenthesis that closes the one at start, on masked text. */
function closeParen(masked: string, start: number): number {
  let depth = 0;
  for (let i = start; i < masked.length; i++) {
    if (masked[i] === "(") depth++;
    if (masked[i] === ")" && --depth === 0) return i + 1;
  }
  return -1;
}

type Attribute = {element: string; name: string; value: string | undefined; spread: boolean; line: number};

/** Intrinsic JSX opening tags and their attributes. */
export function intrinsicAttributes(source: string): {elements: number; attributes: Attribute[]} {
  const masked = mask(source);
  const attributes: Attribute[] = [];
  let elements = 0;
  const tag = /<([a-z][\w-]*)/gu;
  for (let match = tag.exec(masked); match; match = tag.exec(masked)) {
    const before = masked[match.index - 1] ?? "";
    // A generic argument (Set<string>) follows an identifier; JSX never does.
    if (/[\w$.]/u.test(before)) continue;
    elements++;
    const element = match[1]!;
    let i = match.index + match[0].length;
    for (;;) {
      while (/\s/u.test(masked[i] ?? "")) i++;
      const c = masked[i];
      if (c === undefined || c === ">" || (c === "/" && masked[i + 1] === ">")) break;
      const line = masked.slice(0, i).split("\n").length;
      if (c === "{") {
        const end = closeBrace(masked, i);
        attributes.push({element, name: "", value: masked.slice(i, end), spread: /^\{\s*\.\.\./u.test(masked.slice(i, end)), line});
        i = end;
        continue;
      }
      const name = /^[A-Za-z_][\w:-]*/u.exec(masked.slice(i))?.[0];
      if (!name) break;
      i += name.length;
      while (/\s/u.test(masked[i] ?? "")) i++;
      let value: string | undefined;
      if (masked[i] === "=") {
        i++;
        while (/\s/u.test(masked[i] ?? "")) i++;
        if (masked[i] === "{") {
          const end = closeBrace(masked, i);
          value = masked.slice(i, end);
          i = end;
        } else {
          const quote = masked[i]!;
          const end = masked.indexOf(quote, i + 1) + 1;
          value = masked.slice(i, end);
          i = end;
        }
      }
      attributes.push({element, name, value, spread: false, line});
    }
    tag.lastIndex = i;
  }
  return {elements, attributes};
}

/** Local names bound to reviewsCopy or cockpitCopy by this module's imports. */
function copyAliases(masked: string, source: string): string[] {
  const aliases: string[] = [];
  const imports = /import\s*\{([^}]*)\}\s*from/gu;
  for (let match = imports.exec(masked); match; match = imports.exec(masked)) {
    for (const part of source.slice(match.index, match.index + match[0].length).replace(/^import\s*\{|\}\s*from$/gu, "").split(",")) {
      const [imported, local] = part.trim().split(/\s+as\s+/u);
      if (imported && copyExports.includes(imported)) aliases.push(local ?? imported);
    }
  }
  return aliases;
}

function allowed(attribute: Attribute, aliases: readonly string[]): boolean {
  const {name, value} = attribute;
  if (value === undefined) return booleanAttributes.includes(name);
  if (name === "key" || name === "ref") return true;
  if (/^["']/u.test(value)) return !/^on[A-Z]/u.test(name);
  const inner = value.slice(1, -1).trim();
  if (/^on[A-Z]/u.test(name)) return /^(\(?[\w$,\s{}]*\)?\s*=>)|^[A-Za-z_$][\w$.]*$/u.test(inner);
  if (/^["']\s*["']$/u.test(inner)) return true;
  if (booleanAttributes.includes(name)) return /^[\w$.!&|=<>()?:\s]+$/u.test(inner) && !/=>/u.test(inner);
  const member = /^([A-Za-z_$][\w$]*)(\.[A-Za-z_$][\w$]*)+$/u.exec(inner);
  if (member && aliases.includes(member[1]!)) return true;
  return inner.startsWith("reviewsAttr(") && closeParen(inner, "reviewsAttr".length) === inner.length;
}

/** Every rule violation in one source, as "<rule>: <detail>". */
export function guard(source: string): string[] {
  const masked = mask(source);
  const violations: string[] = [];
  if (bannedImports.test(source)) violations.push("import: Markdown or highlighting");
  if (linkElement.test(masked)) violations.push("link: <a> or <area>");
  if (/createElement\(\s*["']a["']/u.test(source)) violations.push("link: createElement(\"a\")");
  const aliases = copyAliases(masked, source);
  for (const attribute of intrinsicAttributes(source).attributes) {
    const where = `<${attribute.element}> line ${attribute.line}`;
    if (attribute.spread) violations.push(`spread: ${where}`);
    else if (attribute.name === "href" || attribute.name === "src") violations.push(`link: ${attribute.name}= on ${where}`);
    else if (!allowed(attribute, aliases)) violations.push(`attribute: ${attribute.name} on ${where}`);
  }
  return violations;
}

const sources = readdirSync(import.meta.dir)
  .filter(name => /^reviews-.*\.tsx?$/u.test(name) && !name.includes(".test."))
  .sort();

test("every Reviews source passes the guard", () => {
  expect(sources).toEqual(["reviews-client.ts", "reviews-content.tsx", "reviews-model.ts", "reviews-run-panel.tsx", "reviews-view.tsx",
    "reviews-watch.ts"]);
  let elements = 0, attributes = 0, dataAttributes = 0;
  for (const name of sources) {
    const source = readFileSync(join(import.meta.dir, name), "utf8");
    expect(guard(source), name).toEqual([]);
    const found = intrinsicAttributes(source);
    elements += found.elements;
    attributes += found.attributes.length;
    dataAttributes += found.attributes.filter(attribute => attribute.name.startsWith("data-reviews-")).length;
  }
  // The scanner really saw the views: a broken masker would find nothing.
  expect(elements).toBeGreaterThan(80);
  expect(attributes).toBeGreaterThan(120);
  expect(dataAttributes).toBeGreaterThanOrEqual(12);
});

test("each rule fires on its negative fixture", () => {
  const head = `import {reviewsCopy as copy, workflowsCopy} from "./i18n/ko";\nimport {reviewsAttr} from "./reviews-model";\n`;
  const fixtures: [string, string][] = [
    [`import {SafeMarkdown} from "./safe-markdown";`, "import"],
    [`import {ReadMarkdown} from "./read-markdown";`, "import"],
    [`import {highlight} from "./code-highlight";`, "import"],
    [`const x = <a className="x">y</a>;`, "link"],
    [`const x = <area shape="rect" />;`, "link"],
    [`const x = <a\n>y</a>;`, "link"],
    [`const x = createElement("a", {});`, "link"],
    [`const x = <span href="#">y</span>;`, "link"],
    [`const x = <img src="x" />;`, "link"],
    [`const x = <div {...props} />;`, "spread"],
    [`const x = <p title={finding.title}>y</p>;`, "attribute"],
    [`const x = <p data-reviews-x={row.run_id}>y</p>;`, "attribute"],
    [`const x = <p className={\`x \${state}\`}>y</p>;`, "attribute"],
    [`const x = <p aria-label={workflowsCopy.workspace}>y</p>;`, "attribute"],
    [`const x = <p style={{color: row.color}}>y</p>;`, "attribute"],
    [`const x = <p id={run}>y</p>;`, "attribute"],
    [`const x = <p title>y</p>;`, "attribute"],
    [`const x = <button disabled={\`\${x}\`}>y</button>;`, "attribute"],
    [`const x = <p data-reviews-x={reviewsAttr("area", a) + row.id}>y</p>;`, "attribute"],
    [`const x = <button onClick={"alert(1)"}>y</button>;`, "attribute"],
    [`const x = <button onClick="alert(1)">y</button>;`, "attribute"],
  ];
  for (const [fixture, rule] of fixtures) {
    const violations = guard(head + fixture);
    expect(violations.length, fixture).toBe(1);
    expect(violations[0]!.split(":")[0], fixture).toBe(rule);
  }
});

test("the allowed attribute forms pass", () => {
  const source = `import {reviewsCopy as copy} from "./i18n/ko";
import {cockpitCopy} from "./i18n/ko";
const view = (selected: boolean, cadence: boolean, rows: Set<string>, onClose: () => void) => <section className="a" aria-label={copy.runs}
  data-reviews-state={reviewsAttr("area", area)} title={cockpitCopy.x.y}>
  {/* <a href="x"> in a comment */}
  <p title="<a href='x'>">{"<img src=x>"}</p>
  <button type="button" disabled={cadence || !selected} aria-expanded={selected} hidden onClick={() => onClose()}
    onKeyDown={onClose} key={\`\${1}:x\`} ref={element => { if (element) element.focus(); }}>x</button>
  <option disabled>x</option>
</section>;`;
  expect(guard(source)).toEqual([]);
  expect(intrinsicAttributes(source).elements).toBe(4);
});
