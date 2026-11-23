import {expect, test} from "bun:test";
import {renderToStaticMarkup} from "react-dom/server";
import {SafeMarkdown} from "./safe-markdown";

test("verified content renders only inert markdown elements", () => {
 const text = '# Result\r\n\r\n<script>window.pwned=1</script>\n<img src="https://example.invalid/leak">\n![image](https://example.invalid/image)\n[run](javascript:alert(1))\n../../etc/passwd\n\n```html\n<iframe src="file:///etc/passwd"></iframe>\n```';
 const html = renderToStaticMarkup(<SafeMarkdown text={text} />);
 expect(html).toContain("<h2>Result</h2>"); expect(html).toContain("<pre><code>");
 expect(html).toContain("&lt;script&gt;"); expect(html).toContain("../../etc/passwd");
 expect(html).not.toMatch(/<(script|img|iframe|a|object|embed)\b/);
 expect(html).not.toMatch(/<[^>]+\bsrc=/);
});
test("Unicode and text remain visible without HTML interpretation", () => {
 const html = renderToStaticMarkup(<SafeMarkdown text={'한글 原文\n\n## Detail\nA & B < C'} />);
 expect(html).toContain("한글 原文");expect(html).toContain("<h3>Detail</h3>");expect(html).toContain("A &amp; B &lt; C");
});
test("image reference grammar preserves the server's 256/512 bounds", () => {
 const image = {mimeType: "image/png", data: new Uint8Array([1])};
 const valid = ["a.png", "a".repeat(512)];
 for (const reference of valid) {
  const html = renderToStaticMarkup(<SafeMarkdown text={`![${"a".repeat(256)}](${reference})`} images={new Map([[reference, image]])} />);
  expect(html).toContain("<img");
 }
 const longAlt = renderToStaticMarkup(<SafeMarkdown text={`![${"a".repeat(257)}](a.png)`} images={new Map([["a.png", image]])} />);
 const longReference = renderToStaticMarkup(<SafeMarkdown text={`![x](${"a".repeat(513)})`} images={new Map([["a".repeat(513), image]])} />);
 expect(longAlt).not.toContain("<img");
 expect(longReference).not.toContain("<img");
});

test("richer block and inline markdown renders safely without enabling HTML or links", () => {
 const md = [
  "### 소제목",
  "",
  "> 인용문 **굵게** *기울임* `inline()`",
  "",
  "- 항목 A",
  "- 항목 B",
  "",
  "1. 첫째",
  "2. 둘째",
  "",
  "| 키 | 값 |",
  "| --- | --- |",
  "| A | `ok` |",
  "",
  "[link](https://example.invalid)",
 ].join("\n");
 const html = renderToStaticMarkup(<SafeMarkdown text={md} />);
 expect(html).toContain("<h4>소제목</h4>");
 expect(html).toContain("<blockquote>");
 expect(html).toContain("<strong>굵게</strong>");
 expect(html).toContain("<em>기울임</em>");
 expect(html).toContain("<code>inline()</code>");
 expect(html).toContain("<ul><li>항목 A</li><li>항목 B</li></ul>");
 expect(html).toContain("<ol><li>첫째</li><li>둘째</li></ol>");
 expect(html).toContain("<table");
 expect(html).toContain('<th scope="col">키</th>');
 expect(html).toContain("<td><code>ok</code></td>");
 expect(html).not.toContain("<a ");
});
