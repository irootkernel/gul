import type {ReactNode} from "react";
import {maximumFileImageBytes, maximumFileMarkdownImages} from "../../api/generated/ts/gul/v2/bounds";
import {highlightCode} from "./code-highlight";

export type SafeImage = {mimeType: string; data: Uint8Array};

export function imageDataURL(image: SafeImage): string | undefined {
 const allowed = ["image/png", "image/jpeg", "image/webp", "image/gif"];
 if (!allowed.includes(image.mimeType) || image.data.byteLength > maximumFileImageBytes) return undefined;
 let binary = "";
 for (let offset = 0; offset < image.data.byteLength; offset += 8192) {
  binary += String.fromCharCode(...image.data.subarray(offset, offset + 8192));
 }
 return `data:${image.mimeType};base64,${btoa(binary)}`;
}

function inlineFormatting(text: string, keyPrefix: string): ReactNode[] {
 // Allowlist inline syntax: `code`, **bold**, *italic*. HTML and links stay literal text.
 const pattern = /`([^`\n]+)`|\*\*([^*\n]+?)\*\*|(?<!\*)\*([^*\n]+?)\*(?!\*)/g;
 const result: ReactNode[] = [];
 let start = 0;
 let part = 0;
 for (const match of text.matchAll(pattern)) {
  const index = match.index;
  if (index > start) result.push(text.slice(start, index));
  if (match[1] !== undefined) result.push(<code key={`${keyPrefix}-c-${part++}`}>{match[1]}</code>);
  else if (match[2] !== undefined) result.push(<strong key={`${keyPrefix}-b-${part++}`}>{match[2]}</strong>);
  else if (match[3] !== undefined) result.push(<em key={`${keyPrefix}-i-${part++}`}>{match[3]}</em>);
  start = index + match[0].length;
 }
 if (start < text.length) result.push(text.slice(start));
 return result.length ? result : [text];
}

function renderInline(
 text: string,
 images: ReadonlyMap<string, SafeImage> | undefined,
 remaining: {count: number},
 urls: Map<string, string>,
 keyPrefix = "in",
): ReactNode[] {
 if (!images?.size) return inlineFormatting(text, keyPrefix);
 const result: ReactNode[] = [];
 // Split around inline code spans first so image patterns inside backticks stay literal.
 const codeAndImage = /`([^`\n]+)`|!\[([^\]\n]{0,256})\]\(([^)\n]{1,512})\)/g;
 let start = 0;
 let part = 0;
 for (const match of text.matchAll(codeAndImage)) {
  const index = match.index;
  if (match[1] !== undefined) {
   if (index > start) result.push(...inlineFormatting(text.slice(start, index), `${keyPrefix}-t-${part++}`));
   result.push(<code key={`${keyPrefix}-c-${part++}`}>{match[1]}</code>);
   start = index + match[0].length;
   continue;
  }
  const alt = match[2]!;
  const reference = match[3]!;
  const image = images.get(reference);
  let src = urls.get(reference);
  if (!src && image && remaining.count > 0) {
   src = imageDataURL(image);
   if (src) urls.set(reference, src);
  }
  if (!src || remaining.count === 0) continue;
  if (index > start) result.push(...inlineFormatting(text.slice(start, index), `${keyPrefix}-t-${part++}`));
  result.push(<img key={`${keyPrefix}-img-${index}`} src={src} alt={alt} loading="lazy" />);
  remaining.count--;
  start = index + match[0].length;
 }
 if (start < text.length) result.push(...inlineFormatting(text.slice(start), `${keyPrefix}-end`));
 return result;
}

function splitTableRow(line: string): string[] | undefined {
 const trimmed = line.trim();
 if (!trimmed.includes("|")) return undefined;
 const stripped = trimmed.replace(/^\|/, "").replace(/\|$/, "");
 const cells = stripped.split("|").map(cell => cell.trim());
 return cells.length >= 2 ? cells : undefined;
}

function isTableSeparator(line: string, columnCount: number): boolean {
 const cells = splitTableRow(line);
 return Boolean(cells && cells.length === columnCount && cells.every(cell => /^:?-{3,}:?$/.test(cell)));
}

// A bounded presentation allowlist: text, paragraphs, headings, lists, blockquotes,
// tables, fenced/inline code, emphasis, and verified raster images.
// HTML, links, unverified images, and embedded resources remain literal text.
export function SafeMarkdown({text, images}: {text: string; images?: ReadonlyMap<string, SafeImage>}) {
 const blocks: ReactNode[] = [];
 const remaining = {count: maximumFileMarkdownImages};
 const urls = new Map<string, string>();
 const lines = text.split(/\r\n|\n|\r/);
 let paragraph: string[] = [];
 let code: {lang: string; lines: string[]} | undefined;

 const flushParagraph = () => {
  if (paragraph.length) {
   const key = blocks.length;
   blocks.push(<p key={key} className="read-text">{renderInline(paragraph.join("\n"), images, remaining, urls, `p${key}`)}</p>);
   paragraph = [];
  }
 };

 for (let i = 0; i < lines.length; i++) {
  const line = lines[i]!;
  if (line.startsWith("```")) {
   flushParagraph();
   if (code) {
    blocks.push(<pre key={blocks.length}><code>{highlightCode(code.lines.join("\n"), code.lang)}</code></pre>);
    code = undefined;
   } else {
    code = {lang: line.slice(3).trim(), lines: []};
   }
   continue;
  }
  if (code) {
   code.lines.push(line);
   continue;
  }
  if (line.trim() === "") {
   flushParagraph();
   continue;
  }
  const heading = /^(#{1,4})\s+(.*)$/.exec(line);
  if (heading) {
   flushParagraph();
   const depth = heading[1]!.length;
   const content = renderInline(heading[2]!, images, remaining, urls, `h${blocks.length}`);
   const key = blocks.length;
   blocks.push(depth === 1 ? <h2 key={key}>{content}</h2> : depth === 2 ? <h3 key={key}>{content}</h3> : depth === 3 ? <h4 key={key}>{content}</h4> : <h5 key={key}>{content}</h5>);
   continue;
  }
  if (/^(?:---+|\*\*\*+|___+)\s*$/.test(line.trim())) {
   flushParagraph();
   blocks.push(<hr key={blocks.length} />);
   continue;
  }
  if (line.startsWith("> ") || line === ">") {
   flushParagraph();
   const quoteLines: string[] = [];
   while (i < lines.length && (lines[i]!.startsWith("> ") || lines[i] === ">")) {
    quoteLines.push(lines[i]!.startsWith("> ") ? lines[i]!.slice(2) : "");
    i++;
   }
   i--;
   const key = blocks.length;
   blocks.push(<blockquote key={key}><p className="read-text">{renderInline(quoteLines.join("\n"), images, remaining, urls, `q${key}`)}</p></blockquote>);
   continue;
  }
  if (/^[-*+]\s+/.test(line)) {
   flushParagraph();
   const items: string[] = [];
   while (i < lines.length && /^[-*+]\s+/.test(lines[i]!)) {
    items.push(lines[i]!.replace(/^[-*+]\s+/, ""));
    i++;
   }
   i--;
   const key = blocks.length;
   blocks.push(<ul key={key}>{items.map((item, idx) => <li key={idx}>{renderInline(item, images, remaining, urls, `ul${key}-${idx}`)}</li>)}</ul>);
   continue;
  }
  if (/^\d+\.\s+/.test(line)) {
   flushParagraph();
   const items: string[] = [];
   while (i < lines.length && /^\d+\.\s+/.test(lines[i]!)) {
    items.push(lines[i]!.replace(/^\d+\.\s+/, ""));
    i++;
   }
   i--;
   const key = blocks.length;
   blocks.push(<ol key={key}>{items.map((item, idx) => <li key={idx}>{renderInline(item, images, remaining, urls, `ol${key}-${idx}`)}</li>)}</ol>);
   continue;
  }
  const headerCells = i + 1 < lines.length ? splitTableRow(line) : undefined;
  if (headerCells && isTableSeparator(lines[i + 1]!, headerCells.length)) {
   flushParagraph();
   i += 2;
   const rows: string[][] = [];
   while (i < lines.length) {
    const row = splitTableRow(lines[i]!);
    if (!row || row.length !== headerCells.length) break;
    rows.push(row);
    i++;
   }
   i--;
   const key = blocks.length;
   blocks.push(<div key={key} className="read-table-wrap"><table className="read-table">
    <thead><tr>{headerCells.map((cell, col) => <th key={col} scope="col">{renderInline(cell, images, remaining, urls, `th${key}-${col}`)}</th>)}</tr></thead>
    <tbody>{rows.map((row, r) => <tr key={r}>{row.map((cell, c) => <td key={c}>{renderInline(cell, images, remaining, urls, `td${key}-${r}-${c}`)}</td>)}</tr>)}</tbody>
   </table></div>);
   continue;
  }
  paragraph.push(line);
 }
 flushParagraph();
 if (code) blocks.push(<pre key={blocks.length}><code>{highlightCode(code.lines.join("\n"), code.lang)}</code></pre>);
 return <article aria-label="Verified content" className="read-markdown">{blocks}</article>;
}
