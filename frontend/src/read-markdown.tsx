import {Fragment, type ReactNode} from "react";
import {marked, type Token} from "marked";
import {createLowlight} from "lowlight";
import javascript from "highlight.js/lib/languages/javascript";
import json from "highlight.js/lib/languages/json";
import bash from "highlight.js/lib/languages/bash";
import type {Element, Root, Text} from "hast";

const lowlight = createLowlight({javascript, js: javascript, json, bash, sh: bash});
function tree(node: Root | Element | Text, index = 0): ReactNode {
  if (node.type === "text") return node.value;
  if (node.type === "root") return node.children.map((child, i) => tree(child as Element | Text, i));
  const classes = node.properties.className;
  const className = Array.isArray(classes) ? classes.filter(value => typeof value === "string" && /^hljs-[a-z-]+$/.test(value)).join(" ") : undefined;
  return <span key={index} className={className}>{node.children.map((child, i) => tree(child as Element | Text, i))}</span>;
}
export function CodeBlock({text, language}: {text: string; language: string}) {
  const known = language.split(/\s/)[0] ?? "";
  return <pre><code>{lowlight.registered(known) ? tree(lowlight.highlight(known, text)) : text}</code></pre>;
}
function safeLink(href: string) {try {const url = new URL(href, "https://gul.invalid"); return ["https:", "http:"].includes(url.protocol) ? href : undefined;} catch {return undefined;}}
function tokens(values: Token[], depth = 0): ReactNode {
  if (depth > 32) return "";
  return values.map((token, index) => {
    const children = "tokens" in token && token.tokens ? tokens(token.tokens, depth + 1) : "text" in token ? token.text : token.raw;
    let node: ReactNode;
    switch (token.type) {
      case "heading": {const title = token as Token & {depth: number}; node = title.depth <= 2 ? <h2>{children}</h2> : <h3>{children}</h3>; break;}
      case "paragraph": node = <p>{children}</p>; break;
      case "strong": node = <strong>{children}</strong>; break;
      case "em": node = <em>{children}</em>; break;
      case "del": node = <del>{children}</del>; break;
      case "codespan": node = <code>{"text" in token ? token.text : token.raw}</code>; break;
      case "code": node = <CodeBlock text={"text" in token ? token.text : token.raw} language={"lang" in token ? token.lang ?? "" : ""} />; break;
      case "link": {const link = token as Token & {href: string}; const href = safeLink(link.href); node = href ? <a href={href} rel="noopener noreferrer">{children}</a> : children; break;}
      case "blockquote": node = <blockquote>{children}</blockquote>; break;
      case "list": {const list = token as Token & {ordered: boolean; items: {tokens: Token[]}[]}; const items = list.items.map((item, i) => <li key={i}>{tokens(item.tokens, depth + 1)}</li>); node = list.ordered ? <ol>{items}</ol> : <ul>{items}</ul>; break;}
      case "br": node = <br />; break;
      case "hr": node = <hr />; break;
      case "space": node = null; break;
      // HTML and images are plain text in this initial read slice.
      case "html": case "image": node = token.raw; break;
      default: node = children;
    }
    return <Fragment key={index}>{node}</Fragment>;
  });
}
export function ReadMarkdown({text}: {text: string}) {
  if (new TextEncoder().encode(text).length > 256 * 1024) return <pre>{text.slice(0, 4096)}</pre>;
  return <div className="read-markdown">{tokens(marked.lexer(text))}</div>;
}
