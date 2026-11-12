import {expect, test} from "bun:test";
import {renderToString} from "react-dom/server";
import type {ReadClients} from "./read-clients";
import {NotificationSettings} from "./notifications";

test("native shell omits browser permission and installation controls", () => {
  const clients = new Proxy({}, {get() {throw Error("native shell accessed browser notification client");}}) as ReadClients;
  expect(renderToString(<NotificationSettings clients={clients} desktop />)).toBe("");
});
