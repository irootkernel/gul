"""One bounded public specialist bootstrap observation on the current native pair."""
import json
import os
import pathlib
import re

import live

NAMES = ("dolgorae_orchestration", "dolgorae_specialists_native", "dolgorae_specialist_consumer")
STATUS = {"schema": "dolgorae.consumer-control/v1", "action": "status", "target": {"kind": "context"}}
LIMIT = 16 << 10
META_CALL = "gul-f7-metadata"
STATUS_CALL = "gul-f7-status"


def decode(raw, limit=LIMIT):
    def unique(pairs):
        result = {}
        for key, value in pairs:
            if key in result:
                raise ValueError("duplicate bootstrap output field")
            result[key] = value
        return result
    if len(raw.encode()) > limit:
        raise ValueError("bootstrap output exceeds byte bound")
    return json.loads(raw, object_pairs_hook=unique)


def returned(body, call_id, preserve=None, *, limit=LIMIT):
    matches = [item for item in body.get("input", [])
               if item.get("type") == "custom_tool_call_output" and item.get("call_id") == call_id]
    if len(matches) != 1:
        raise ValueError("bootstrap return correlation missing or duplicate")
    blocks = matches[0].get("output")
    if (not isinstance(blocks, list) or len(blocks) != 2
            or any(not isinstance(block, dict) or block.get("type") != "input_text"
                   or not isinstance(block.get("text"), str) for block in blocks)
            or re.fullmatch(r"Script completed\nWall time [0-9]+(?:\.[0-9]+)? seconds\nOutput:\n",
                            blocks[0]["text"]) is None):
        raise ValueError("bootstrap code-mode execution did not complete")
    if len(blocks[1]["text"].encode()) > limit:
        raise ValueError("bootstrap output exceeds byte bound")
    if preserve is not None:
        preserve(blocks[1]["text"])
    value = decode(blocks[1]["text"], limit)
    if not isinstance(value, dict) or set(value) != {"label", "result"} or value["label"] != call_id:
        raise ValueError("bootstrap output label differs")
    return value["result"]


def consumer_name(names):
    if (not isinstance(names, list) or len(names) > 3
            or any(not isinstance(name, str) or len(name) > 128
                   or not any(name == target or name == "mcp__dolgorae__" + target for target in NAMES)
                   for name in names) or len(set(names)) != len(names)):
        raise ValueError("bootstrap tool inventory malformed or ambiguous")
    matches = [name for name in names
               if name in ("dolgorae_specialist_consumer", "mcp__dolgorae__dolgorae_specialist_consumer")]
    if len(matches) > 1:
        raise ValueError("bootstrap consumer advertisement ambiguous")
    return matches[0] if matches else None


def context_outcome(result):
    # Only the current correlated native result is evidence, never prompt text.
    # The actual pinned Codex code-mode return is the public JSON text,
    # not the worker callback envelope or an external MCP result wrapper.
    if not isinstance(result, str):
        raise ValueError("bootstrap native JSON text missing")
    response = decode(result)
    if (not isinstance(response, dict) or response.get("schema") != "dolgorae.consumer-control-response/v1"
            or response.get("action") != "status" or type(response.get("ok")) is not bool):
        raise ValueError("bootstrap status identity differs")
    expected = {"schema", "action", "ok", "request_id", "data" if response["ok"] else "error"}
    if set(response) != expected or response["request_id"] is not None:
        raise ValueError("bootstrap status envelope conflicts with context request")
    if response["ok"] is False:
        error = response.get("error")
        if (not isinstance(error, dict) or set(error) != {"code", "phase", "effect", "recovery"}
                or any(not isinstance(error.get(key), str) or not error[key]
                       for key in ("code", "phase", "effect", "recovery"))):
            raise ValueError("bootstrap refusal lacks typed detail")
        return "typed_refusal", response
    data = response.get("data")
    if (not isinstance(data, dict) or set(data) != {"kind", "mode", "context_ref"}
            or data.get("kind") != "context"):
        raise ValueError("bootstrap context missing")
    if data.get("mode") == "native_only" and data.get("context_ref") is None:
        return "native_only", response
    if data.get("mode") == "delegated" and isinstance(data.get("context_ref"), str) and data["context_ref"]:
        return "delegated", response
    raise ValueError("bootstrap context mode differs")


class Probe:
    def __init__(self, request):
        self.request = request
        self.stage = 0
        self.names = None
        self.consumer = None
        self.status_calls = 0

    def call(self, body, call_id, code):
        definitions = [tool for item in body.get("input", []) if item.get("type") == "additional_tools"
                       for namespace in item.get("tools", []) if namespace.get("name") == "functions"
                       for tool in namespace.get("tools", [])
                       if tool.get("type") == "custom" and tool.get("name") == "exec"]
        if len(definitions) != 1 or "ALL_TOOLS" not in definitions[0].get("description", ""):
            raise ValueError("bootstrap code-mode advertisement missing")
        return {"type": "custom_tool_call", "call_id": call_id, "name": "exec",
                "namespace": "functions", "input": code}

    def retain(self, name, call_id, result):
        value = {"call_id": call_id, "returned_result": result}
        raw = live.canonical(value)
        if len(raw) > LIMIT:
            raise ValueError("bootstrap retained output exceeds byte bound")
        path = pathlib.Path(self.request["home"]) / name
        with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600), "wb") as output:
            output.write(raw)

    def finish(self, outcome, original=None, protocol_error=None):
        receipt = {"schema": "gul.native-specialist-bootstrap/v1", "outcome": outcome,
                   "tools": self.names, "tool": self.consumer, "status_calls": self.status_calls,
                   "status_request": STATUS if self.consumer else None,
                   "original_native_result": original, "protocol_error": protocol_error, "full_f7_pass": False}
        path = pathlib.Path(self.request["home"]) / "specialist-bootstrap.json"
        with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600), "wb") as output:
            output.write(live.canonical(receipt))
        self.stage = 3
        return {"type": "message", "role": "assistant", "id": "gul-f7-final",
                "content": [{"type": "output_text", "text": "GUL_GATE_B_FINAL specialist-bootstrap"}]}

    def next(self, body):
        if self.stage == 0:
            names = json.dumps(list(NAMES))
            code = ("const names=" + names + ";text({label:" + json.dumps(META_CALL)
                    + ",result:ALL_TOOLS.filter(t=>names.some(n=>t.name===n||t.name==='mcp__dolgorae__'+n)).map(t=>t.name)});")
            item = self.call(body, META_CALL, code)
            self.stage = 1
            return item
        if self.stage == 1:
            self.names = returned(body, META_CALL, lambda raw:
                                  self.retain("specialist-bootstrap-metadata-raw.json", META_CALL, raw))
            self.retain("specialist-bootstrap-metadata.json", META_CALL, self.names)
            self.consumer = consumer_name(self.names)
            if self.consumer is None:
                return self.finish("not_advertised")
            code = ("text({label:" + json.dumps(STATUS_CALL) + ",result:await tools."
                    + self.consumer + "(" + json.dumps(STATUS, separators=(",", ":")) + ")});")
            item = self.call(body, STATUS_CALL, code)
            self.stage = 2
            self.status_calls = 1
            return item
        if self.stage == 2:
            result = returned(body, STATUS_CALL, lambda raw:
                              self.retain("specialist-bootstrap-status-raw.json", STATUS_CALL, raw))
            self.retain("specialist-bootstrap-status.json", STATUS_CALL, result)
            outcome, _ = context_outcome(result)
            return self.finish(outcome, result)
        raise ValueError("bootstrap response budget exceeded")
