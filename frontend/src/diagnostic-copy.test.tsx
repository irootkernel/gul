import {expect, test} from "bun:test";
import {create} from "@bufbuild/protobuf";
import {DiagnosticHealth, GetSummaryResponseSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {diagnosticCopyText, diagnosticProjection} from "./diagnostic-copy";

test("diagnostic view and copy share the bounded public projection", () => {
  const canary = "/private/controller-capability prompt answer push-auth";
  const summary = create(GetSummaryResponseSchema, {
    gulVersion: "v0.1.0", toolchainVersion: "go1.27.1", databaseVersion: 19,
    tailscaleVersion: "1.102.4", providerVersion: "0.1.4", providerProtocol: 2,
    providerHealth: "ready", providerReady: true, persistenceReady: true,
    providerChannelReady: true, compatibility: DiagnosticHealth.READY,
    checkpointState: DiagnosticHealth.STORED, controllerBindingHealth: DiagnosticHealth.STORED,
    safeErrors: ["PROVIDER_UNAVAILABLE", canary, "PROVIDER_UNAVAILABLE"],
    providerCapabilities: {persistentRuns: true, controllerBinding: true},
  });
  Object.assign(summary, {unknownPrivateField: canary});
  const text = diagnosticCopyText(summary);
  expect(JSON.parse(text)).toEqual(diagnosticProjection(summary));
  expect(text).not.toContain(canary);
  expect(text).not.toContain("unknownPrivateField");
  expect(JSON.parse(text).safeErrors).toEqual(["PROVIDER_UNAVAILABLE"]);
  summary.providerVersion = "1.2.3" + canary;
  summary.toolchainVersion = "go1.27.1\n" + canary;
  summary.providerHealth = canary.repeat(4096);
  summary.tailscaleVersion = canary.repeat(4096);
  summary.certificateHealth = 999 as DiagnosticHealth;
  summary.providerProtocol = 999;
  summary.databaseVersion = 999999;
  summary.providerRestartsRemaining = 999;
  const closed = diagnosticCopyText(summary);
  expect(closed).not.toContain(canary);
  expect(closed.length).toBeLessThan(2048);
  expect(JSON.parse(closed)).toMatchObject({providerVersion: "unknown", toolchainVersion: "unknown", tailscaleVersion: "unknown", providerHealth: "unavailable", certificateHealth: "unknown", providerProtocol: "unknown", databaseVersion: "unknown", providerRestartsRemaining: 0});
  summary.serveReason = "foreground_serve_unsupported";
  expect(diagnosticProjection(summary).serveReason).toBe("foreground_serve_unsupported");
  summary.serveReason = "not_tested";
  expect(diagnosticProjection(summary).serveReason).toBe("not_tested");
});
