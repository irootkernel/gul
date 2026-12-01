import {expect, test} from "bun:test";
import {AuthService, SessionService, OperatorService, WorkspaceService, FileService, DiagnosticsService, file_gul_v2_gul} from "./generated/ts/gul/v2/gul_pb.ts";

test("browser services use v2 and retain one authenticated file boundary", () => {
  for (const service of [AuthService, SessionService, OperatorService, WorkspaceService, FileService, DiagnosticsService]) {
    expect(service.typeName.startsWith("gul.v2.")).toBe(true);
  }
  expect(Object.keys(AuthService.method)).toEqual(["firstRunSetup", "login", "logout", "getSession", "stepUp", "listDeviceSessions", "revokeDeviceSession"]);
  expect(Object.keys(FileService.method)).toEqual(["stageAttachment", "discardAttachment", "inspectPath", "listDirectory", "readPreview", "refreshFiles", "getGitStatus", "compareFixedRevisions", "watchFileChanges", "listChangedFiles"]);
  expect(Object.keys(DiagnosticsService.method)).toEqual(["getSummary"]);
  expect(FileService.method.watchFileChanges.methodKind).toBe("server_streaming");
  const names = file_gul_v2_gul.messages.flatMap(message => message.fields.map(field => field.name));
  for (const forbidden of ["provider_cursor", "run_id", "controller_carrier", "socket_path", "worker_id", "operation_id", "workspace_absolute_path"]) {
    expect(names).not.toContain(forbidden);
  }
});
