import {expect, test} from "bun:test";
import {create} from "@bufbuild/protobuf";
import {renderToStaticMarkup} from "react-dom/server";
import {AttemptStatus, AttemptSubstate, SubmitAttemptSummarySchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {SubmitRecovery, attemptMessage} from "./read-write";
import {formatObservedAccess, hasVerifiedAutonomousAccess, ko} from "./i18n/ko";
import {SessionMode} from "../../api/generated/ts/gul/v2/gul_pb";

test("recovery preserves named host actions without raw provider enum display", () => {
  for (const [action, copy] of Object.entries({
    REQUIRED_CLIENT_ACTION_RECONCILE_OPERATION: ko.reconcileOperation,
    REQUIRED_CLIENT_ACTION_RECONCILE_RUN: ko.reconcileRun,
    REQUIRED_CLIENT_ACTION_RECOVER_RUN: ko.recoverRun,
    REQUIRED_CLIENT_ACTION_RESTORE_STATE: ko.restoreState,
    REQUIRED_CLIENT_ACTION_RESUME_MAINTENANCE: ko.resumeMaintenance,
  })) {
    const attempt = create(SubmitAttemptSummarySchema, {status: AttemptStatus.UNKNOWN, substate: AttemptSubstate.RECOVERY_NEEDED, refusalAction: action, replayAllowed: true, dismissAllowed: true});
    const html = renderToStaticMarkup(<SubmitRecovery attempt={attempt} busy={false} recover={() => {}} />);
    expect(html).toContain(copy);
    expect(html).not.toContain(action);
    expect(html).not.toContain(ko.retryOriginal);
    expect(html).not.toContain(ko.dismissRefused);
  }
  expect(attemptMessage(AttemptStatus.UNKNOWN, AttemptSubstate.RECOVERY_NEEDED, "", "PRIVATE_OR_FUTURE_ACTION")).toBe(ko.recoveryNeeded);
});

test("writer contention renders only bounded safe holder fields", () => {
  const attempt = create(SubmitAttemptSummarySchema, {status: AttemptStatus.REJECTED, substate: AttemptSubstate.NONE, refusalCode: "WRITER_BUSY", holderRunId: "busy-run", holderProfile: "public-profile"});
  const render = () => renderToStaticMarkup(<SubmitRecovery attempt={attempt} busy={false} recover={() => {}} />);
  expect(render()).toContain("busy-run (public-profile)");
  attempt.holderRunId = "/private/credential.json";
  attempt.holderProfile = "/private/profile";
  expect(render()).not.toContain("/private/");
});

test("non-writable observations never claim autonomous writing", () => {
  for (const access of ["write_policy_verified", "write_policy_unverified", "read_only_unverified", "writer_read_only"]) {
    expect(hasVerifiedAutonomousAccess({mode: SessionMode.CAN_EDIT, effectiveAccess: access, pendingApprovals: 0})).toBe(false);
    expect(formatObservedAccess(access)).not.toContain(access);
  }
});
