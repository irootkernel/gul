import {expect, test} from "bun:test";
import {create} from "@bufbuild/protobuf";
import {renderToStaticMarkup} from "react-dom/server";
import {AttemptStatus, AttemptSubstate, DraftAttachmentSchema, SubmitAttemptSummarySchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {createDraftSaveMachine} from "./read-app";
import {SubmitRecovery, writeErrorMessage} from "./read-write";
import {ko} from "./i18n/ko";

test("late acceptance applies an empty authoritative draft only when local edits are saved", async () => {
  const machine = createDraftSaveMachine(async req => ({content: req.content, revision: req.expectedRevision + 1n, conflict: false}));
  const attachment = create(DraftAttachmentSchema, {attachmentId: "shared", mediaType: "image/png", byteLength: 12n});
  machine.hydrateFromServer("A", 1n, [attachment]);
  machine.hydrateFromServer("", 2n, []);
  expect(machine.getSnapshot()).toMatchObject({text: "", revision: 2n, dirty: false, attachments: []});
  machine.edit("B typed while A was pending");
  machine.hydrateFromServer("", 3n, []);
  expect(machine.getSnapshot()).toMatchObject({text: "B typed while A was pending", revision: 2n, status: "conflict", dirty: true});
  expect(await machine.save()).toBe(false);
  expect(await machine.keepLocalOverConflict()).toBe(true);
  expect(machine.getSnapshot()).toMatchObject({text: "B typed while A was pending", revision: 4n, dirty: false});
  machine.hydrateFromServer("late stale A", 1n);
  expect(machine.getSnapshot().text).toBe("B typed while A was pending");
});

test("accepted lookup racing a delayed save acknowledgment preserves B and requires explicit CAS reconciliation", async () => {
  let finish!: (value: {content: string; revision: bigint; conflict: boolean}) => void;
  let calls = 0;
  const machine = createDraftSaveMachine(() => {calls++; return new Promise(resolve => {finish = resolve;});});
  machine.hydrateFromServer("old", 1n);
  machine.edit("A");
  const saving = machine.save();
  machine.hydrateFromServer("", 3n);
  machine.edit("B unsaved");
  finish({content: "A", revision: 2n, conflict: false});
  expect(await saving).toBe(false);
  expect(machine.getSnapshot()).toMatchObject({text: "B unsaved", revision: 2n, status: "conflict", conflict: {content: "", revision: 3n}});
  expect(await machine.save()).toBe(false);
  expect(calls).toBe(1);
});

test("initial draft load cannot overwrite edits made before the response", () => {
  const machine = createDraftSaveMachine(async req => ({content: req.content, revision: req.expectedRevision + 1n, conflict: false}));
  machine.edit("local input");
  machine.hydrateFromServer("server input", 7n);
  expect(machine.getSnapshot()).toMatchObject({text: "local input", status: "conflict", conflict: {content: "server input", revision: 7n}});
  machine.acceptServerConflict();
  expect(machine.getSnapshot()).toMatchObject({text: "server input", revision: 7n, dirty: false});
});

test("old Controller scope keeps the unknown record without unusable recovery controls", () => {
  const attempt = create(SubmitAttemptSummarySchema, {status: AttemptStatus.UNKNOWN, substate: AttemptSubstate.NONE, replayAllowed: true});
  const render = () => renderToStaticMarkup(<SubmitRecovery attempt={attempt} busy={false} recover={() => {}} />);
  expect(render()).toContain("<button");
  attempt.originalScopeUnavailable = true;
  expect(render()).not.toContain("<button");
  expect(render()).toContain(ko.originalScopeUnavailable);
});

test("recovery controls fail closed on unknown enums and keep manual rows separate", () => {
  const props = {busy: false, recover: () => {}};
  const unknown = create(SubmitAttemptSummarySchema, {status: AttemptStatus.UNKNOWN, substate: 999 as AttemptSubstate, replayAllowed: true, dismissAllowed: true});
  const html = renderToStaticMarkup(<SubmitRecovery attempt={unknown} {...props} />);
  expect(html).not.toContain("<button");
  const manual = create(SubmitAttemptSummarySchema, {status: AttemptStatus.MANUAL, substate: AttemptSubstate.NONE, dismissAllowed: true});
  const manualHtml = renderToStaticMarkup(<SubmitRecovery attempt={manual} {...props} />);
  expect(manualHtml).toContain(ko.recordManual);
  expect(manualHtml).not.toContain(ko.dismissRefused);
  expect(manualHtml).not.toContain(ko.checkOutcome);
  expect(manualHtml).not.toContain(ko.retryOriginal);
  expect(writeErrorMessage(new Error("/private/secret/carrier.json"))).toBe(ko.writeUnknown);
});
