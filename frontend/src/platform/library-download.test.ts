import {expect, test} from "bun:test";
import {LibraryAttachmentError, prepareLibraryBlob, type LibraryRequest} from "./library-transport";

const target = {workspace: "scope", version_id: "10000000-0000-0000-0000-000000000001"};
const headers = {"Content-Type": "application/octet-stream", "X-Content-Type-Options": "nosniff",
  "Content-Disposition": "attachment; filename=report.txt; filename*=UTF-8''%EC%9E%90%EB%A3%8C.txt"};

test("the Blob path saves a complete verified attachment with its UTF-8 filename", async () => {
  const request: LibraryRequest = async (op, input) => {
    expect(op).toBe("Download");
    expect(input).toEqual({workspace: target.workspace, tool: "haeryong", operation: "library-file",
      arguments: {params: {id: target.version_id}, query: {path: "files/자료.txt"}}});
    return new Response("file", {headers: {...headers, "Content-Length": "4"}});
  };
  const file = await prepareLibraryBlob(request, target, {path: "files/자료.txt", size_bytes: 4}, new AbortController().signal);
  try {
    expect(file.name).toBe("자료.txt");
    expect(await (await fetch(file.url)).text()).toBe("file");
  } finally {
    URL.revokeObjectURL(file.url);
  }
});

test("Blob limits reject a known large file before POST and cancel an oversized stream", async () => {
  const limit = 16 * 1024 * 1024;
  const signal = new AbortController().signal;
  let calls = 0, cancelled = false, first = true;
  const request: LibraryRequest = async () => {
    calls++;
    return new Response(new ReadableStream({
      pull(controller) {
        controller.enqueue(new Uint8Array(first ? limit : 1));
        first = false;
      },
      cancel() { cancelled = true; },
    }), {headers});
  };
  await expect(prepareLibraryBlob(request, target, {path: "file", size_bytes: limit + 1}, signal)).rejects.toThrow("too large");
  expect(calls).toBe(0);
  await expect(prepareLibraryBlob(request, target, {path: "file", size_bytes: limit}, signal)).rejects.toThrow("too large");
  expect(calls).toBe(1);
  expect(cancelled).toBe(true);
});

test("R18: JSON download rejection preserves LibraryAttachmentError metadata without locked-stream TypeError", async () => {
  const reqId = "44444444-4290-4290-4290-444444444444";
  const request: LibraryRequest = async () => Response.json(
    {code: "rate_limited", class: "retry"},
    {status: 429, headers: {"X-Gul-Request-Id": reqId}},
  );
  let caught: unknown;
  try {
    await prepareLibraryBlob(request, target, {path: "file", size_bytes: 10}, new AbortController().signal);
  } catch (error) {
    caught = error;
  }
  expect(caught).toBeInstanceOf(LibraryAttachmentError);
  expect((caught as LibraryAttachmentError).metadata).toEqual({
    operation: "cockpit.Download",
    status: 429,
    code: "rate_limited",
    reason: "retry_required",
    request_id: reqId,
    source: "api",
  });
});
