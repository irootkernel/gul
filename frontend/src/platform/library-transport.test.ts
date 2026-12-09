import {expect, test} from "bun:test";
import type {MulgaeReads} from "./library-transport";

const run = "r_0190f000-0000-7000-8000-00000000000a";
const receipt = "sha256:" + "a".repeat(64);

test("MulgaeReads keys exactly the admitted Mulgae reads", () => {
  // The literal must name every key and no other, so typecheck pins the set.
  const reads: {[K in keyof MulgaeReads]-?: MulgaeReads[K]} = {
    "runs list": {Limit: 20},
    "status": {RunID: run},
    "inspect": {RunID: run, PublicationReceipt: receipt},
    "findings": {RunID: run, PublicationReceipt: receipt, Severity: "low"},
    "read-finding": {RunID: run, PublicationReceipt: receipt, FindingID: "F001", Offset: 64, ContentSHA256: receipt},
    "read-report": {RunID: run, PublicationReceipt: receipt, Role: "security"},
  };
  // @ts-expect-error findings needs a severity floor
  const noSeverity: MulgaeReads["findings"] = {RunID: run, PublicationReceipt: receipt};
  // @ts-expect-error a continuation needs the digest of the first part
  const noDigest: MulgaeReads["read-finding"] = {RunID: run, PublicationReceipt: receipt, FindingID: "F001", Offset: 64};
  // @ts-expect-error a report selects a role or a requirement, not both
  const both: MulgaeReads["read-report"] = {RunID: run, PublicationReceipt: receipt, Role: "security", Requirement: "R1"};
  expect(Object.keys(reads)).toEqual(["runs list", "status", "inspect", "findings", "read-finding", "read-report"]);
  expect([noSeverity, noDigest, both]).toHaveLength(3);
});
