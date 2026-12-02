import {expect, test} from "bun:test";
import {create} from "@bufbuild/protobuf";
import {Code, ConnectError} from "@connectrpc/connect";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {renderToStaticMarkup} from "react-dom/server";
import {DomainErrorSchema, ErrorCode, GetCreationOptionsResponseSchema, ListSessionsResponseSchema, SessionMode, SessionSummarySchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {ko} from "./i18n/ko";
import {NewSessionView, resetSessionTreeQuery, SessionCard, sessionTreeQueryKey} from "./read-app";
import {createReadClients} from "./read-clients";
import {writeErrorMessage} from "./read-write";
import {SessionTreeView} from "./session-tree";

test("K1 creation options expose correlation inputs and legacy options keep them hidden", () => {
  const clients = createReadClients({unary: async () => {throw new Error("unexpected RPC");}, stream: async () => {throw new Error("unexpected stream");}});
  const query = new QueryClient();
  query.setQueryData(["creation-workspaces"], create(ListSessionsResponseSchema, {workspaces: [{workspaceId: "w", displayName: "Workspace"}]}));
  const key = ["creation-options", "w", SessionMode.CAN_EDIT, undefined];
  const render = (contextRefsSupported: boolean) => {
    query.setQueryData(key, create(GetCreationOptionsResponseSchema, {contextRefsSupported}));
    return renderToStaticMarkup(<QueryClientProvider client={query}><NewSessionView clients={clients} onCreated={() => {}} initialWorkspaceId="w" /></QueryClientProvider>);
  };
  const k1 = render(true);
  for (const label of [ko.contextRefsPerLine, ko.contextAnchorTask, ko.contextAnchorEpic]) {
    expect(k1).toContain(label);
    expect(render(false)).not.toContain(label);
  }
  const unsupported = new ConnectError("private error text", Code.FailedPrecondition, undefined, [{desc: DomainErrorSchema, value: {code: ErrorCode.PROTOCOL_INCOMPATIBLE}}]);
  expect(writeErrorMessage(unsupported)).toBe(ko.protocolIncompatible);
});

test("session tree apply and reset start each filter at its first page and leave the Inbox query intact", async () => {
  const query = new QueryClient();
  const inbox = ["sessions"];
  const selected = {workspaceId: "w", contextRef: "aq:gaori:run:one"};
  const filtered = sessionTreeQueryKey(selected);
  const unfiltered = sessionTreeQueryKey({});
  const pages = {pages: [{sessions: []}, {sessions: []}], pageParams: ["", "page-two"]};
  query.setQueryData(inbox, pages);
  query.setQueryData(filtered, pages);
  query.setQueryData(unfiltered, pages);
  expect(filtered).toEqual(["sessions", "tree", "w", selected.contextRef]);
  await resetSessionTreeQuery(query, selected);
  expect(query.getQueryData(filtered)).toBeUndefined();
  expect(query.getQueryData<typeof pages>(unfiltered)).toEqual(pages);
  await resetSessionTreeQuery(query, {});
  expect(query.getQueryData(unfiltered)).toBeUndefined();
  expect(query.getQueryData<typeof pages>(inbox)).toEqual(pages);

  const tree = (supported: boolean, errorMessage = "") => renderToStaticMarkup(<SessionTreeView
    allLoaded={[]} workspaceNames={new Map([["w", "Workspace"]])} hasNextPage={false} isPending={false}
    isError={Boolean(errorMessage)} errorMessage={errorMessage} isFetchingNextPage={false} fetchNextPage={() => {}}
    refetch={() => {}} renderCard={() => null} navigate={() => {}}
    contextFilter={{supported, applied: supported ? selected : {}, apply: () => {}}} />);
  const html = tree(true);
  expect(html).toContain(ko.contextFilterApply);
  expect(html).toContain(ko.contextFilterReset);
  expect(html).toContain(ko.contextFilterEmpty);
  expect(tree(false)).toContain(ko.protocolIncompatible);
  expect(tree(true, ko.contextFilterInvalid)).toContain(ko.contextFilterInvalid);
  expect(tree(true, ko.contextFilterInvalid)).not.toContain(ko.contextFilterEmpty);
});

test("long refs wrap as inert text outside the session link", () => {
  const long = `aq:gaori:run:${"x".repeat(187)}`;
  const foreign = "aq:dolgorae:session:foreign-instance";
  const s = create(SessionSummarySchema, {sessionId: "local", name: "Local", contextRefs: [long, foreign, "<a>inert</a>"]});
  const html = renderToStaticMarkup(<SessionCard s={s} navigate={() => {throw new Error("unexpected navigation");}} />);
  expect(html).toContain("overflow-wrap:anywhere");
  expect(html).toContain(`</a><ul aria-label="${ko.contextRefs}"`);
  expect(html).toContain(`<span>${long}</span>`);
  expect(html).toContain(`<span>${foreign}</span>`);
  expect(html).toContain("&lt;a&gt;inert&lt;/a&gt;");
  expect(html.match(/<a\b/g)?.length).toBe(1);
});
