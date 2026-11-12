import {create} from "@bufbuild/protobuf";
import {ConnectError, Code} from "@connectrpc/connect";
import {GetVapidKeyResponseSchema, SubscribeResponseSchema, UnsubscribeResponseSchema, SendTestResponseSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import type {ReadClients} from "../src/read-clients";

// UI fixture only. No browser subscription or external vendor request occurs.
export function createPushFixture() {
  const state = {registered: false, subscribeCalls: 0, unsubscribeCalls: 0, testCalls: 0, loseSubscribe: false, loseUnsubscribe: false};
  const publicKey = Uint8Array.from(atob("BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4".replaceAll("-", "+").replaceAll("_", "/")), c => c.charCodeAt(0));
  const push: ReadClients["push"] = {
    async getVapidKey() {return create(GetVapidKeyResponseSchema, {publicKey, subscriptionId: state.registered ? "push-registration" : ""});},
    async subscribe(request) {
      if (!request.endpoint || request.publicKey?.length !== 65 || request.authSecret?.length !== 16) throw new ConnectError("invalid fixture registration", Code.InvalidArgument);
      state.subscribeCalls++;state.registered = true;
      if (state.loseSubscribe) throw new ConnectError("fixture response lost", Code.Unavailable);
      return create(SubscribeResponseSchema, {subscriptionId: "push-registration"});
    },
    async unsubscribe() {
      state.unsubscribeCalls++;state.registered = false;
      if (state.loseUnsubscribe) throw new ConnectError("fixture response lost", Code.Unavailable);
      return create(UnsubscribeResponseSchema);
    },
    async sendTest(request) {
      if (!state.registered || request.subscriptionId !== "push-registration" || !request.sessionId) throw new ConnectError("fixture registration unavailable", Code.NotFound);
      state.testCalls++;return create(SendTestResponseSchema, {queued: true});
    },
  };
  return {state, push};
}
