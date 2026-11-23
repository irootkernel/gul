import type {ReactNode} from "react";
import {createLowlight} from "lowlight";
import go from "highlight.js/lib/languages/go";
import typescript from "highlight.js/lib/languages/typescript";
import javascript from "highlight.js/lib/languages/javascript";
import rust from "highlight.js/lib/languages/rust";
import python from "highlight.js/lib/languages/python";
import json from "highlight.js/lib/languages/json";
import bash from "highlight.js/lib/languages/bash";
import css from "highlight.js/lib/languages/css";
import yaml from "highlight.js/lib/languages/yaml";
import sql from "highlight.js/lib/languages/sql";
import diff from "highlight.js/lib/languages/diff";
import type {Element, Root, Text} from "hast";

const MAXIMUM_HIGHLIGHT_CHARS = 128 * 1024;

export const lowlight = createLowlight({
  go, golang: go,
  typescript, ts: typescript, tsx: typescript,
  javascript, js: javascript, jsx: javascript, mjs: javascript, cjs: javascript,
  rust, rs: rust,
  python, py: python,
  json,
  bash, sh: bash, shell: bash, zsh: bash,
  css,
  yaml, yml: yaml,
  sql,
  diff, patch: diff,
});

function renderTree(node: Root | Element | Text, index = 0): ReactNode {
  if (node.type === "text") return node.value;
  if (node.type === "root") return node.children.map((child, i) => renderTree(child as Element | Text, i));
  const classes = node.properties.className;
  const className = Array.isArray(classes)
    ? classes.filter(value => typeof value === "string" && /^hljs-[a-z0-9_-]+$/.test(value)).join(" ")
    : undefined;
  return <span key={index} className={className || undefined}>{node.children.map((child, i) => renderTree(child as Element | Text, i))}</span>;
}

export function normalizeLanguage(language: string): string {
  const token = language.trim().toLowerCase().split(/\s/)[0] ?? "";
  return token.startsWith("language-") ? token.slice("language-".length) : token;
}

export function highlightCode(text: string, language: string): ReactNode {
  const known = normalizeLanguage(language);
  if (!known || !lowlight.registered(known) || text.length > MAXIMUM_HIGHLIGHT_CHARS) return text;
  try {
    return renderTree(lowlight.highlight(known, text));
  } catch {
    return text;
  }
}
