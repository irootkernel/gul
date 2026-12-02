import {expect, test} from "bun:test";
import {renderToStaticMarkup} from "react-dom/server";
import {UntrustedText} from "./untrusted-text";

test("tool output stays one text node with visible control and bidi characters", () => {
  const text = "<script>alert(1)</script> [링크](https://example.test)\u0000\n\u007f\u009b\u061c\u202e\u2069";
  const html = renderToStaticMarkup(<UntrustedText text={text} />);
  expect(html).toBe("<span>&lt;script&gt;alert(1)&lt;/script&gt; [링크](https://example.test)\\u{0000}\\u{000A}\\u{007F}\\u{009B}\\u{061C}\\u{202E}\\u{2069}</span>");
});
