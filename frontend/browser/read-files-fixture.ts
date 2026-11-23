import {create} from "@bufbuild/protobuf";
import {CompareFixedRevisionsResponseSchema, FileChangeKind, FileGitState, FileNodeKind, FilePreviewKind, GetGitStatusResponseSchema, ListChangedFilesResponseSchema, ListDirectoryResponseSchema, ReadPreviewResponseSchema, RefreshFilesResponseSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import type {FileClient} from "../src/file-pane";

export const fileCalls = {directory: 0, comparison: 0, preview: 0};
export const comparisonControl = {pause: false, pending: [] as (() => void)[], release() {for (const resolve of this.pending.splice(0)) resolve();}};
export const readFilesFixture: FileClient = {
  async listDirectory({relativePath}) {
    fileCalls.directory++;
    return create(ListDirectoryResponseSchema, {entries: relativePath === "docs" ? [{name: "README.md", kind: FileNodeKind.REGULAR_FILE}] : [{name: ".git", kind: FileNodeKind.DIRECTORY}, {name: "docs", kind: FileNodeKind.DIRECTORY}, {name: "code.ts", kind: FileNodeKind.REGULAR_FILE}, {name: ".dolgorae", providerManagedDenied: true}]});
  },
  async readPreview({relativePath}) {
    fileCalls.preview++;
    return create(ReadPreviewResponseSchema, {kind: relativePath.endsWith(".md") ? FilePreviewKind.MARKDOWN : FilePreviewKind.TEXT, language: "typescript", text: relativePath.endsWith(".md") ? "# 안전한 파일 미리보기\n\n[unsafe](javascript:alert(1))" : "const answer = 43;\n"});
  },
  async getGitStatus() {return create(GetGitStatusResponseSchema, {state: FileGitState.AVAILABLE, direct: FileChangeKind.MODIFIED, aggregate: FileChangeKind.MIXED, unstaged: true});},
  async compareFixedRevisions({relativePath}) {
    fileCalls.comparison++;
    if (comparisonControl.pause) await new Promise<void>(resolve => comparisonControl.pending.push(resolve));
    const prefix = new URLSearchParams(location.search).has("long-diff") ? "const " + "x".repeat(1200) + " = " : "const answer = ";
    return create(CompareFixedRevisionsResponseSchema, {state: FileGitState.AVAILABLE, change: FileChangeKind.MODIFIED, head: {kind: FilePreviewKind.TEXT, text: prefix + "42;\n"}, working: {kind: FilePreviewKind.TEXT, text: prefix + "43;\n// " + relativePath + "\n"}});
  },
  async refreshFiles() {return create(RefreshFilesResponseSchema);},
  async listChangedFiles() {
    return create(ListChangedFilesResponseSchema, {
      gitState: FileGitState.AVAILABLE,
      entries: [
        {relativePath: "code.ts", kind: FileChangeKind.MODIFIED, unstaged: true, additions: 2, deletions: 1, countsAvailable: true},
        {relativePath: "docs/README.md", kind: FileChangeKind.ADDED, staged: true, additions: 5, deletions: 0, countsAvailable: true},
      ],
    });
  },
};
