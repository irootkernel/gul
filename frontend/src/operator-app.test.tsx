import {afterEach, expect, test} from "bun:test";
import {renderToStaticMarkup} from "react-dom/server";
import {OperatorApp, type OperatorClients} from "./operator-app";

const originalStorage = Object.getOwnPropertyDescriptor(globalThis, "sessionStorage");
afterEach(() => {
  if (originalStorage) Object.defineProperty(globalThis, "sessionStorage", originalStorage);
  else Reflect.deleteProperty(globalThis, "sessionStorage");
});

test("presentation tabs never read browser persistent storage", () => {
  let reads = 0;
  Object.defineProperty(globalThis, "sessionStorage", {configurable: true, get() {reads++; throw new Error("persistent storage denied");}});
  const html = renderToStaticMarkup(<OperatorApp clients={{} as OperatorClients} />);
  expect(html).toContain('aria-current="page">Sessions</button>');
  expect(html).toContain("Loading workspaces");
  expect(reads).toBe(0);
});
