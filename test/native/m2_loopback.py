"""Loopback Responses/MCP transport and execution orchestrator for M2 native campaign."""
import hashlib
import http.server
import json
import os
import pathlib
import re
import subprocess
import threading
import time

import cleanup
import live
import loopback
import m2_cleanup
import m2_live
import m2_provisioning


class M2Transport(loopback.Transport):
    """Extends T3 loopback Transport with monotonic S emission stamps and M2 fault hooks."""

    def __init__(self, request, packet, registry):
        super().__init__(request)
        self.packet = packet
        self.registry = registry
        self.emissions = {}
        self.mid_submit_killed_keys = set()
        self.worker_loss_killed_runs = set()
        self.busy_hold_event = threading.Event()
        self.busy_hold_entered = threading.Event()
        self.secondary_gateway_pid = None
        self.active_owned_gateways = {}

    def record_emission(self, token, kind, extra=None, stage=None):
        stamp_ns = time.monotonic_ns()
        with self.lock:
            entry = {
                "token": token,
                "kind": kind,
                "loopback_emit_ns": stamp_ns,
            }
            if stage:
                entry["stage"] = stage
            if extra:
                entry.update(extra)
            self.emissions[token] = entry
            if stage:
                self.emissions[f"{token}:{stage}"] = dict(entry)
        return stamp_ns

    def frames_with_emission(self, handler, identifier, items, token, stage=None):
        frames = [{"type": "response.created", "response": {"id": identifier}}]
        for item in items:
            frames.append({"type": "response.output_item.done", "item": item})
        frames.append(
            {
                "type": "response.completed",
                "response": {
                    "id": identifier,
                    "usage": {
                        "input_tokens": 0,
                        "input_tokens_details": None,
                        "output_tokens": 0,
                        "output_tokens_details": None,
                        "total_tokens": 0,
                    },
                },
            }
        )
        payload = b"".join(loopback.event(frame["type"], frame) for frame in frames)
        # Record monotonic emission S right before flushing the final SSE bytes to socket.
        self.record_emission(token, "responses_sse", {"response_id": identifier, "item_count": len(items)}, stage=stage)
        self.respond(handler, 200, payload, "text/event-stream")

    def responses(self, handler, body):
        inputs = body.get("input", [])
        user = [item for item in inputs if isinstance(item, dict) and item.get("role") == "user"]
        text = json.dumps(user[-1] if user else inputs, ensure_ascii=False)
        token = hashlib.sha256(text.encode()).hexdigest()[:16]
        call_id = "m2-" + token
        answered = any(
            isinstance(item, dict)
            and item.get("call_id") == call_id
            and item.get("type") in {"custom_tool_call_output", "function_call_output"}
            for item in inputs
        )

        # Case 2: Responses proves native handoff. The actual pending RPC
        # supplies the Run/key/digest; prompt text never supplies identities.
        if "M2_MID_SUBMIT_KILL_GATEWAY" in text:
            pending = m2_cleanup.read_mid_submit_pending(
                self.request["home"], self.packet["approval_sha256"]
            )
            idem_key = pending["idempotency_key"]
            with self.lock:
                should_kill = idem_key not in self.mid_submit_killed_keys
                self.mid_submit_killed_keys.add(idem_key)
            if should_kill:
                gul_image = self.request["images"]["gul"]
                m2_cleanup.kill_owned_h3_gateway_mid_submit(
                    home=self.request["home"],
                    registry=self.registry,
                    approval_sha256=self.packet["approval_sha256"],
                    run_id=pending["run_id"],
                    idempotency_key=idem_key,
                    request_sha256=pending["request_sha256"],
                    gul_image_path=gul_image["path"],
                    gul_image_sha256=gul_image["sha256"],
                )

        # Case 3: Actual owned worker loss / orphaned admission while turn is active.
        if "M2_HOLD_FOR_WORKER_LOSS|" in text:
            marker = text.split("M2_HOLD_FOR_WORKER_LOSS|", 1)[1]
            run_id = marker.split("|")[0].strip('"} ]')
            should_kill_worker = False
            with self.lock:
                if run_id not in self.worker_loss_killed_runs:
                    self.worker_loss_killed_runs.add(run_id)
                    should_kill_worker = True
            if should_kill_worker:
                m2_cleanup.kill_owned_run_worker(
                    request=self.request,
                    packet=self.packet,
                    registry=self.registry,
                    run_id=run_id,
                )
                return

        # Case 4: Secondary TASK-093 busy-state hold for different-build handoff blocker test.
        if "M2_HANDOFF_BUSY_HOLD" in text:
            self.busy_hold_entered.set()
            self.busy_hold_event.wait(timeout=60.0)

        with self.lock:
            self.calls += 1
            ordinal = self.calls

        # Case 6: one actual final conversation item per accepted native Turn.
        if "M2_LARGE_TIMELINE_TURN" in text:
            items = [
                {
                    "type": "message",
                    "role": "assistant",
                    "id": f"m2-tl-{ordinal}-{idx}",
                    "content": [{"type": "output_text", "text": f"M2_TIMELINE_ITEM_{ordinal}_{idx} {token}"}],
                }
                for idx in range(1)
            ]
            self.frames_with_emission(handler, f"m2-response-{ordinal}", items, token)
            return

        if "GUL_GATE_B_WRITE" in text or "M2_FIRST_WRITE_APPROVAL" in text or "M2_PARTIAL_HISTORY_APPROVAL" in text:
            permission_id = "m2-permission-" + token
            permission_answered = any(isinstance(item, dict) and item.get("call_id") == permission_id
                                      and item.get("type") in {"custom_tool_call_output", "function_call_output"}
                                      for item in inputs)
            if not permission_answered:
                workspace = self.request["workspace"]
                slot = re.search(r"M2_POOL_WORKSPACE_INDEX=(\d+)", text)
                if slot:
                    index = int(slot.group(1))
                    pool = self.request.get("pool_workspaces", [])
                    if len(pool) != 10 or index >= len(pool):
                        raise ValueError("permission fixture selected an unapproved pool workspace")
                    workspace = pool[index]
                arguments = {"permissions": {"file_system": {"write": [workspace]}},
                             "reason": "Bounded isolated M2 workspace write m2-once-" + token + ".txt"}
                code = "text(await tools.request_permissions(" + json.dumps(arguments, separators=(",", ":")) + "));"
                item = {"type": "custom_tool_call", "call_id": permission_id, "name": "exec",
                        "namespace": "functions", "input": code}
                self.frames_with_emission(handler, f"m2-response-{ordinal}", [item], token, stage="approval")
                return
            command = "printf '%s' 'write-once' >> m2-once-" + token + ".txt"
            code = "text(await tools.exec_command(" + json.dumps({"cmd": command, "shell": "/bin/sh", "login": False, "yield_time_ms": 1000}, separators=(",", ":")) + "));"
            if not answered:
                item = {"type": "custom_tool_call", "call_id": call_id, "name": "exec", "namespace": "functions", "input": code}
                self.frames_with_emission(handler, f"m2-response-{ordinal}", [item], token)
                return

        item = {
            "type": "message",
            "role": "assistant",
            "id": f"m2-final-{ordinal}",
            "content": [{"type": "output_text", "text": f"M2_FINAL {token}"}],
        }
        self.frames_with_emission(handler, f"m2-response-{ordinal}", [item], token, stage="answer")

    def start(self):
        owner = self

        class Handler(http.server.BaseHTTPRequestHandler):
            def log_message(self, *_args):
                pass

            def do_GET(self):
                if self.path == "/v1/models":
                    owner.respond(
                        self,
                        200,
                        json.dumps({"data": [{"id": "gpt-5.6-luna", "object": "model", "owned_by": "bounded-loopback"}]}).encode(),
                    )
                elif self.path == "/v1/m2-emissions":
                    with owner.lock:
                        snapshot = dict(owner.emissions)
                    owner.respond(self, 200, json.dumps({"emissions": snapshot, "host_now_ns": time.monotonic_ns()}).encode())
                elif self.path == "/v1/m2-busy-status":
                    owner.respond(
                        self,
                        200,
                        json.dumps({"busy_entered": owner.busy_hold_entered.is_set(), "busy_released": owner.busy_hold_event.is_set()}).encode(),
                    )
                else:
                    owner.respond(self, 404, b"{}")

            def do_POST(self):
                try:
                    value = loopback.read_json(self)
                    if self.server.kind == "responses" and self.path == "/v1/responses":
                        owner.responses(self, value)
                    elif self.server.kind == "responses" and self.path == "/v1/m2-release-busy-hold":
                        owner.busy_hold_event.set()
                        owner.respond(self, 200, b'{"released":true}')
                    elif self.server.kind == "responses" and self.path == "/v1/m2-register-owned-gateway":
                        role = str(value["role"])
                        pid = int(value["pid"])
                        pgid = int(value["pgid"])
                        argv = list(value["argv"])
                        image_key = str(value.get("image_key", "h3"))
                        expected_sha = m2_live.TASK093_H3_SHA if image_key == "secondary_h3" else live.H3_SHA
                        entry = owner.registry.register(
                            role,
                            pid,
                            pgid,
                            argv,
                            owner.request["images"][image_key]["path"],
                            expected_sha,
                        )
                        owner.active_owned_gateways[(role, pid)] = True
                        owner.respond(self, 200, json.dumps({"registered": entry}).encode())
                    elif self.server.kind == "responses" and self.path == "/v1/m2-stop-owned-gateway":
                        role = str(value["role"])
                        pid = int(value["pid"])
                        receipt = m2_cleanup.stop_owned_gateway_process(
                            home=owner.request["home"],
                            registry=owner.registry,
                            role=role,
                            pid=pid,
                        )
                        owner.active_owned_gateways.pop((role, pid), None)
                        owner.respond(self, 200, json.dumps(receipt).encode())
                    elif self.server.kind == "responses" and self.path == "/v1/m2-register-secondary-gateway":
                        pid = int(value["pid"])
                        pgid = int(value["pgid"])
                        argv = list(value["argv"])
                        entry = owner.registry.register(
                            "secondary_h3_gateway",
                            pid,
                            pgid,
                            argv,
                            owner.request["images"]["secondary_h3"]["path"],
                            m2_live.TASK093_H3_SHA,
                        )
                        owner.secondary_gateway_pid = pid
                        owner.respond(self, 200, json.dumps({"registered": entry}).encode())
                    elif self.server.kind == "responses" and self.path == "/v1/m2-stop-secondary-gateway":
                        if owner.secondary_gateway_pid is None:
                            raise ValueError("no secondary_h3_gateway registered")
                        receipt = m2_cleanup.stop_secondary_h3_gateway_only(
                            home=owner.request["home"],
                            registry=owner.registry,
                            pid=owner.secondary_gateway_pid,
                        )
                        owner.secondary_gateway_pid = None
                        owner.respond(self, 200, json.dumps(receipt).encode())
                    elif self.server.kind == "mcp" and self.path == "/mcp":
                        owner.mcp(self, value)
                    else:
                        raise ValueError("unadvertised loopback route")
                except Exception as error:
                    with owner.lock:
                        owner.failures.append(type(error).__name__ + ": " + str(error))
                    try:
                        owner.respond(self, 400, b'{"error":"bounded fixture protocol failure"}')
                    except OSError:
                        pass

        for kind in ("responses", "mcp"):
            server = http.server.ThreadingHTTPServer(("127.0.0.1", self.request["ports"][kind]), Handler)
            server.kind = kind
            server.daemon_threads = True
            thread = threading.Thread(target=server.serve_forever, daemon=True)
            thread.start()
            self.servers.append((server, thread))


def _run_v013_cli(cmd, env, cwd, command_log):
    step = subprocess.run(
        cmd,
        env=env,
        cwd=cwd,
        capture_output=True,
        text=True,
        timeout=60,
    )
    command_log.append(
        {
            "argv": cmd,
            "returncode": step.returncode,
            "stdout_sha256": hashlib.sha256(step.stdout.encode()).hexdigest(),
        }
    )
    try:
        envelope = json.loads(step.stdout)
    except json.JSONDecodeError as exc:
        raise ValueError(f"published v0.1.3 command returned invalid JSON: argv={cmd} exit={step.returncode}") from exc
    if step.returncode != 0:
        code = envelope.get("error", {}).get("code", "UNKNOWN")
        raise ValueError(f"published v0.1.3 seed command failed: argv={cmd} exit={step.returncode} code={code}")
    if envelope.get("schema_version") != 2 or envelope.get("ok") is not True:
        raise ValueError(f"published v0.1.3 command returned non-ok envelope: argv={cmd}")
    return envelope["data"]


def _resolve_manifest_sha256(request, packet=None):
    if packet and isinstance(packet.get("legacy_prepared_input_manifest_sha256"), str):
        return packet["legacy_prepared_input_manifest_sha256"]
    manifest_path = live.private(request["legacy_seed"]["prepared_input_manifest"], False)
    return live.digest(manifest_path)


def seed_legacy_v013_records(request, packet=None):
    """Executes published v0.1.3 CLI commands in isolated seed_home/seed_workspace and writes OUTPUT seed_receipt_path."""
    legacy = request["legacy_seed"]
    v013_bin = request["images"]["legacy_v013"]["path"]
    if live.digest(pathlib.Path(v013_bin)) != m2_live.V013_EXECUTABLE_SHA:
        raise ValueError("published v0.1.3 binary digest changed before seeding")

    seed_home = live.private(legacy["seed_home"], True)
    seed_workspace = live.private(legacy["seed_workspace"], True)
    seed_codex_home, _seed_observer_codex_home, seed_tmp = m2_provisioning.ensure_isolated_root_codex_and_tmp(
        seed_home, pathlib.Path(request["codex_home"])
    )

    base_env = (
        dict(packet["environment"])
        if packet and isinstance(packet.get("environment"), dict)
        else {
            "PATH": "/usr/bin:/bin:/usr/sbin:/sbin",
            "LANG": "C",
            "LC_ALL": "C",
            "NO_COLOR": "1",
        }
    )
    seed_env = {
        **base_env,
        "HOME": str(seed_home),
        "TMPDIR": str(seed_tmp),
        "CODEX_HOME": str(seed_codex_home),
        "DOLGORAE_HOME": str(seed_home / ".dolgorae"),
    }
    command_log = []
    profile_started = False
    profile_stopped = False
    body_error = None
    seed_config = live.private(str(seed_codex_home / "config.toml"), False)
    original_config = seed_config.read_bytes()
    # Released v0.1.3 rejects this newer root field before any launch. Keep
    # primary/observer bytes intact and restore the legacy copy after Stop.
    legacy_config = original_config.replace(b'cli_auth_credentials_store = "file"\n', b"")
    seed_config.write_bytes(legacy_config)
    operator_path = seed_home / "v013-operator-carrier.json"
    try:
        workspace_args = (["workspace", "inspect", "--workspace", str(seed_workspace)]
                          if (seed_workspace / ".dolgorae" / "config.yaml").exists()
                          else ["init", str(seed_workspace), "--non-git"])
        ws_data = _run_v013_cli([v013_bin] + workspace_args, seed_env, str(seed_workspace), command_log)
        workspace_id = ws_data["workspace_id"]
        canonical_path = ws_data["canonical_path"]

        profiles = _run_v013_cli([v013_bin, "profile", "list"], seed_env, str(seed_workspace), command_log)["profiles"]
        matching = [p for p in profiles if p.get("name") == live.PROFILE]
        if not matching:
            _run_v013_cli(
                [
                    v013_bin,
                    "profile",
                    "add",
                    live.PROFILE,
                    "--codex-home",
                    str(seed_codex_home),
                    "--native-subagents",
                    "enabled",
                    "--env",
                    "PATH=/usr/bin:/bin:/usr/sbin:/sbin",
                    "--env",
                    "LANG=C",
                    "--env",
                    "LC_ALL=C",
                    "--",
                    request["images"]["codex"]["path"],
                ],
                seed_env,
                str(seed_workspace),
                command_log,
            )

        shown = _run_v013_cli([v013_bin, "profile", "show", live.PROFILE], seed_env, str(seed_workspace), command_log)
        if (shown.get("argv") != [request["images"]["codex"]["path"]]
                or shown.get("codex_home") != str(seed_codex_home)
                or shown.get("environment") != {"PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "LANG": "C", "LC_ALL": "C"}
                or shown.get("native_subagents") != "enabled"):
            raise ValueError("existing legacy Profile differs from the approved seed runtime")
        status = _run_v013_cli([v013_bin, "profile", "server", "status", live.PROFILE], seed_env, str(seed_workspace), command_log)
        resume_started = status.get("lifecycle") == "ready" and isinstance(status.get("state"), dict)
        if resume_started:
            progress = live.checked_json(live.private(str(seed_home / "m2-legacy-seed-progress.json"), False))
            prior_commands = progress.get("commands_executed", [])
            if (progress.get("legacy_config_sha256") != hashlib.sha256(legacy_config).hexdigest()
                    or not any(c.get("argv") == [v013_bin, "profile", "server", "start", live.PROFILE]
                               and c.get("returncode") == 0 for c in prior_commands)):
                raise ValueError("running legacy Profile Server lacks this seed operation custody")
            credential = live.checked_json(live.private(str(seed_home / "v013-interactive-carrier.json"), False))
            members = _run_v013_cli([v013_bin, "run", "list", "--workspace", str(seed_workspace)],
                                    seed_env, str(seed_workspace), command_log)["items"]
            if (len(members) > len(legacy["seed_specs"])
                    or any(r.get("controller", {}).get("controller_id") != credential.get("controller_id")
                           or r.get("profile") != live.PROFILE or r.get("active_turn_id") is not None for r in members)):
                raise ValueError("legacy server has members outside the retained idle seed operation")
        elif status.get("lifecycle") != "stopped" or status.get("state") is not None:
            raise ValueError("legacy Profile Server state requires reconciliation before retry")
        if not operator_path.exists():
            _run_v013_cli([v013_bin, "operator", "credential", "initialize", "--output", str(operator_path)],
                          seed_env, str(seed_workspace), command_log)
        live.private(str(operator_path), False)
        if not resume_started:
            _run_v013_cli([v013_bin, "profile", "server", "start", live.PROFILE], seed_env, str(seed_workspace), command_log)
        profile_started = True

        carrier_path = seed_home / "v013-interactive-carrier.json"
        if carrier_path.exists():
            credential = live.checked_json(live.private(str(carrier_path), False))
            if (credential.get("kind") != "interactive_client"
                    or credential.get("instance_id") != "m2-v013-seed-client"
                    or credential.get("subject_id") != "m2-v013-seed-subject"):
                raise ValueError("existing legacy Controller carrier differs from the original seed operation")
            ctrl_data = {"controller": {"controller_id": credential["controller_id"]}}
        else:
            ctrl_data = _run_v013_cli(
                [
                    v013_bin,
                    "controller",
                    "credential",
                    "create",
                    "--kind",
                    "interactive-client",
                    "--instance-id",
                    "m2-v013-seed-client",
                    "--subject-id",
                    "m2-v013-seed-subject",
                    "--output",
                    str(carrier_path),
                ],
                seed_env,
                str(seed_workspace),
                command_log,
            )
        live.private(str(carrier_path), False)
        controller_id = ctrl_data["controller"]["controller_id"]

        seeded_records = []
        for spec in legacy["seed_specs"]:
            # Exact v0.1.3 CLI order from source: `run --controller-file <C> start ...`
            run_data = _run_v013_cli(
                [
                    v013_bin,
                    "run",
                    "--controller-file",
                    str(carrier_path),
                    "start",
                    "--workspace",
                    str(seed_workspace),
                    "--profile",
                    spec["profile_name"],
                    "--control-mode",
                    spec["control_mode"],
                    "--execution-lane",
                    spec["execution_lane"],
                    "--required-assurance",
                    spec["required_assurance"],
                    "--purpose",
                    spec["purpose"],
                    "--idempotency-key",
                    spec["idempotency_key"],
                    "--instructions",
                    "Retain this idle compatibility record. Do not start a Turn or perform any task.",
                ],
                seed_env,
                str(seed_workspace),
                command_log,
            )
            seeded_records.append(
                {
                    "label": spec["label"],
                    "run_id": run_data["run_id"],
                    "workspace_id": run_data["workspace_id"],
                    "controller_id": run_data["controller"]["controller_id"],
                    "controller_generation": int(run_data["controller"]["generation"]),
                    "idempotency_key": spec["idempotency_key"],
                    "initial_state": run_data["state"],
                    "initial_state_variant": run_data["state_variant"],
                    "expected_compatibility": spec["expected_compatibility"],
                }
            )
    except Exception as exc:
        body_error = exc
        raise
    finally:
        try:
            if profile_started:
                try:
                    status = _run_v013_cli([v013_bin, "profile", "server", "status", live.PROFILE],
                                          seed_env, str(seed_workspace), command_log)
                    _run_v013_cli(
                        [v013_bin, "profile", "server", "stop", live.PROFILE, "--operator-file", str(operator_path),
                         "--interrupt", "--confirm-server-key", status["server_key"]],
                        seed_env, str(seed_workspace), command_log,
                    )
                    status = _run_v013_cli([v013_bin, "profile", "server", "status", live.PROFILE],
                                          seed_env, str(seed_workspace), command_log)
                    if status.get("lifecycle") != "stopped" or status.get("state") is not None:
                        raise ValueError("legacy Profile Server stop did not converge to stopped")
                    profile_stopped = True
                except Exception as stop_exc:
                    if body_error is None:
                        raise
                    raise ValueError(
                        f"{body_error}; additionally v0.1.3 profile server stop failed: {stop_exc}"
                    ) from stop_exc
        finally:
            seed_config.write_bytes(original_config)
            m2_cleanup.write_private_receipt(seed_home / "m2-legacy-seed-progress.json", {
                "commands_executed": command_log, "profile_server_stopped": profile_stopped,
                "original_config_sha256": hashlib.sha256(original_config).hexdigest(),
                "legacy_config_sha256": hashlib.sha256(legacy_config).hexdigest(),
                "config_restored": seed_config.read_bytes() == original_config,
            })

    seed_receipt = {
        "schema": "gul.native-m2-legacy-seed-receipt/v1",
        "source_commit": legacy["source_commit"],
        "source_binary_path": v013_bin,
        "source_binary_sha256": request["images"]["legacy_v013"]["sha256"],
        "prepared_input_manifest": legacy["prepared_input_manifest"],
        "prepared_input_manifest_sha256": _resolve_manifest_sha256(request, packet),
        "seed_workspace": str(seed_workspace),
        "seed_home": str(seed_home),
        "seed_codex_home": str(seed_codex_home),
        "seed_tmpdir": str(seed_tmp),
        "workspace_id": workspace_id,
        "canonical_workspace_path": canonical_path,
        "controller_id": controller_id,
        "carrier_path": str(carrier_path),
        "carrier_sha256": live.digest(carrier_path),
        "profile_server_stopped": profile_stopped,
        "synthetic_records": False,
        "seeded_records": seeded_records,
        "commands_executed": command_log,
    }
    receipt_out = pathlib.Path(legacy["seed_receipt_path"])
    m2_cleanup.write_private_receipt(receipt_out, seed_receipt)
    return seed_receipt


def validate_or_reuse_legacy_v013_seed_receipt(request, packet=None):
    """Validates and reuses an existing prelude-produced v0.1.3 seed receipt, or seeds once if absent."""
    legacy = request["legacy_seed"]
    receipt_path = pathlib.Path(legacy["seed_receipt_path"])
    if not receipt_path.exists():
        return seed_legacy_v013_records(request, packet)

    checked_receipt = live.private(str(receipt_path), False)
    receipt = live.checked_json(checked_receipt)
    v013_bin = request["images"]["legacy_v013"]["path"]
    if live.digest(pathlib.Path(v013_bin)) != m2_live.V013_EXECUTABLE_SHA:
        raise ValueError("published v0.1.3 binary digest changed before receipt verification")

    seed_home = live.private(legacy["seed_home"], True)
    seed_workspace = live.private(legacy["seed_workspace"], True)
    seed_codex_home, _seed_observer_codex, seed_tmp = m2_provisioning.ensure_isolated_root_codex_and_tmp(
        seed_home, pathlib.Path(request["codex_home"])
    )
    expected_manifest_sha = _resolve_manifest_sha256(request, packet)

    if (
        not isinstance(receipt, dict)
        or receipt.get("schema") != "gul.native-m2-legacy-seed-receipt/v1"
        or receipt.get("source_commit") != m2_live.V013_SOURCE_COMMIT
        or receipt.get("source_commit") != legacy["source_commit"]
        or receipt.get("source_binary_path") != v013_bin
        or receipt.get("source_binary_sha256") != m2_live.V013_EXECUTABLE_SHA
        or receipt.get("prepared_input_manifest") != legacy["prepared_input_manifest"]
        or receipt.get("prepared_input_manifest_sha256") != expected_manifest_sha
        or receipt.get("seed_home") != str(seed_home)
        or receipt.get("seed_workspace") != str(seed_workspace)
        or receipt.get("seed_codex_home") != str(seed_codex_home)
        or receipt.get("seed_tmpdir") != str(seed_tmp)
        or receipt.get("profile_server_stopped") is not True
        or receipt.get("synthetic_records") is not False
    ):
        raise ValueError("existing legacy v0.1.3 seed receipt failed identity, isolation, or stop verification")

    ws_id = receipt.get("workspace_id")
    if not m2_provisioning.is_hex64(ws_id) or receipt.get("canonical_workspace_path") != str(seed_workspace):
        raise ValueError("existing legacy v0.1.3 seed receipt has invalid workspace_id or canonical_workspace_path")

    ctrl_id = receipt.get("controller_id")
    if not isinstance(ctrl_id, str) or not ctrl_id:
        raise ValueError("existing legacy v0.1.3 seed receipt missing controller_id")

    carrier_path = live.private(str(receipt.get("carrier_path", "")), False)
    if carrier_path.parent != seed_home or live.digest(carrier_path) != receipt.get("carrier_sha256"):
        raise ValueError("existing legacy v0.1.3 seed carrier failed private path or digest verification")

    records = receipt.get("seeded_records")
    specs = legacy["seed_specs"]
    if not isinstance(records, list) or len(records) != len(specs):
        raise ValueError("existing legacy v0.1.3 seed receipt record count differs from seed_specs")
    for rec, spec in zip(records, specs):
        if (
            not isinstance(rec, dict)
            or rec.get("label") != spec["label"]
            or not isinstance(rec.get("run_id"), str)
            or not rec["run_id"]
            or rec.get("workspace_id") != ws_id
            or rec.get("controller_id") != ctrl_id
            or int(rec.get("controller_generation", 0)) < 1
            or rec.get("idempotency_key") != spec["idempotency_key"]
            or rec.get("expected_compatibility") != spec["expected_compatibility"]
        ):
            raise ValueError(f"existing legacy v0.1.3 seeded record mismatch for {spec['label']!r}")

    commands = receipt.get("commands_executed")
    expected_stop_prefix = [v013_bin, "profile", "server", "stop", live.PROFILE,
                            "--operator-file", str(seed_home / "v013-operator-carrier.json"),
                            "--interrupt", "--confirm-server-key"]
    expected_status = [v013_bin, "profile", "server", "status", live.PROFILE]
    if (
        not isinstance(commands, list)
        or len(commands) < 4 + len(specs)
        or any(not isinstance(c, dict) or c.get("returncode") != 0 for c in commands)
        or commands[-2].get("argv", [])[:-1] != expected_stop_prefix
        or not m2_provisioning.is_hex64(commands[-2].get("argv", [""])[-1])
        or commands[-1].get("argv") != expected_status
    ):
        raise ValueError("existing legacy v0.1.3 seed receipt command log missing verified profile server stop")

    return receipt


def _verify_profile_binding(h3_bin, profile_name, expected_codex_home, expected_codex_bin, env, cwd):
    shown = subprocess.run(
        [h3_bin, "profile", "show", profile_name],
        env=env,
        cwd=cwd,
        capture_output=True,
        timeout=30,
    )
    profile = json.loads(shown.stdout).get("data", {}) if shown.returncode == 0 else {}
    if (
        profile.get("argv") != [expected_codex_bin]
        or profile.get("codex_home") != expected_codex_home
        or profile.get("environment") != {"PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "LANG": "C", "LC_ALL": "C"}
        or profile.get("native_subagents") != "enabled"
    ):
        raise ValueError(f"ordinary read-only Profile capture for {profile_name} in {cwd} differs from the approved pinned runtime")


def _run_checked_h3_step(h3_bin, args, env, cwd, bootstrap_log, receipt_path):
    step = subprocess.run(
        [h3_bin] + args,
        env=env,
        cwd=cwd,
        capture_output=True,
        timeout=60,
    )
    envelope = json.loads(step.stdout)
    bootstrap_log.append({"binary": h3_bin, "argv": args, "exit_code": step.returncode, "public_envelope": envelope})
    m2_cleanup.write_private_receipt(receipt_path, bootstrap_log)
    if step.returncode or not envelope.get("ok"):
        raise ValueError("approved M2 Profile/Policy bootstrap failed: " + str(envelope.get("error", {}).get("code", "invalid_output")))
    return envelope.get("data", {})


def _ensure_private_policy(h3_bin, workspace, policy_file, env, cwd, bootstrap, receipt_path):
    validated = _run_checked_h3_step(h3_bin, ["specialist", "policy", "validate", "--workspace", workspace,
                                           "--file", policy_file], env, cwd, bootstrap, receipt_path)
    items = _run_checked_h3_step(h3_bin, ["specialist", "policy", "list", "--workspace", workspace],
                                 env, cwd, bootstrap, receipt_path)["items"]
    matching = [item for item in items if item.get("policy", {}).get("policy_name") == live.PROFILE]
    if matching:
        if matching != [validated]:
            raise ValueError("existing private Specialist Policy differs from the approved policy and role captures")
    else:
        _run_checked_h3_step(h3_bin, ["specialist", "policy", "add", live.PROFILE, "--workspace", workspace,
                                     "--file", policy_file], env, cwd, bootstrap, receipt_path)
    shown = _run_checked_h3_step(h3_bin, ["specialist", "policy", "show", live.PROFILE, "--workspace", workspace],
                                 env, cwd, bootstrap, receipt_path)
    if shown != validated:
        raise ValueError("private Specialist Policy readback differs from the approved policy and role captures")


def _private_profile_candidates(observed, env, name):
    prefix = pathlib.Path(env["DOLGORAE_HOME"])
    return [c for c in observed["candidates"] if c.get("profile") == name
            and c.get("verdict") != "absent" and isinstance(c.get("owner_root"), str)
            and pathlib.Path(c["owner_root"]).is_relative_to(prefix)]


def _ensure_isolated_observer_profile(h3_bin, codex_bin, home, env, cwd, bootstrap, receipt_path, profile_contexts, server_keys):
    observer_codex = pathlib.Path(home) / "observer-codex"
    profiles = _run_checked_h3_step(h3_bin, ["profile", "list"], env, cwd, bootstrap, receipt_path)["profiles"]
    if not any(p.get("name") == live.OBSERVER_PROFILE for p in profiles):
        _run_checked_h3_step(h3_bin, [
            "profile", "add", live.OBSERVER_PROFILE, "--codex-home", str(observer_codex),
            "--native-subagents", "enabled", "--env", "PATH=/usr/bin:/bin:/usr/sbin:/sbin",
            "--env", "LANG=C", "--env", "LC_ALL=C", "--", codex_bin,
        ], env, cwd, bootstrap, receipt_path)
    _verify_profile_binding(h3_bin, live.OBSERVER_PROFILE, str(observer_codex), codex_bin, env, cwd)
    operator = pathlib.Path(home) / "v013-operator-carrier.json"
    if not operator.exists():
        operator = pathlib.Path(home) / "m2-operator-carrier.json"
        if not operator.exists():
            _run_checked_h3_step(h3_bin, ["operator", "credential", "initialize", "--output", str(operator)],
                                 env, cwd, bootstrap, receipt_path)
    live.private(str(operator), False)
    observed = _run_checked_h3_step(h3_bin, ["runtime", "orphan", "inspect"], env, cwd, bootstrap, receipt_path)
    if _private_profile_candidates(observed, env, live.OBSERVER_PROFILE):
        raise ValueError("isolated observer already running before this attempt; reconcile ownership first")
    profile_contexts.append((h3_bin, env, cwd, str(operator), server_keys))
    started = _run_checked_h3_step(h3_bin, ["profile", "server", "start", live.OBSERVER_PROFILE,
                                          "--confirm-server-key", server_keys["observer"]],
                                  env, cwd, bootstrap, receipt_path)
    if started.get("state", {}).get("server_key") != server_keys["observer"]:
        raise ValueError("isolated observer launch did not bind the approved qualified key")


def _stop_isolated_profiles(request, packet, baseline_identity, profile_contexts, bootstrap, receipt_path, cleanup_errors):
    for binary, env, cwd, operator, server_keys in reversed(profile_contexts):
        for role, name in (("primary", live.PROFILE), ("observer", live.OBSERVER_PROFILE)):
            try:
                observed = _run_checked_h3_step(binary, ["runtime", "orphan", "inspect"], env, cwd, bootstrap, receipt_path)
                candidates = _private_profile_candidates(observed, env, name)
                if role == "primary":
                    if candidates:
                        image = next(img for img in request["images"].values() if img["path"] == binary)
                        isolated_request = {**request, "home": env["HOME"], "workspace": cwd,
                                            "images": {**request["images"], "h3": image}}
                        cleanup.stop_primary_fixture(isolated_request, {**packet, "environment": env},
                                                     baseline_identity, direct_drainer=True)
                    continue
                expected_owner = str(pathlib.Path(env["DOLGORAE_HOME"]) / "profiles" / server_keys[role])
                if any(c.get("verdict") != "owned" or c.get("owner_root") != expected_owner
                       or c.get("kind") not in ("profile_server", "profile_log_drainer") for c in candidates):
                    raise ValueError("isolated Profile census differs from the approved idle qualified server")
                if candidates:
                    _run_checked_h3_step(binary, ["profile", "server", "stop", name, "--operator-file", operator,
                                                 "--confirm-server-key", server_keys[role]],
                                         env, cwd, bootstrap, receipt_path)
                    observed = _run_checked_h3_step(binary, ["runtime", "orphan", "inspect"], env, cwd, bootstrap, receipt_path)
                    if _private_profile_candidates(observed, env, name):
                        raise ValueError("isolated qualified Profile remains after public Stop")
            except Exception as error:
                cleanup_errors.append(f"isolated Profile stop ({cwd}, {name}): {error}")


class FunctionalTransport(M2Transport):
    """Finite native faults with the original Gate B responses; no measurements."""

    def record_emission(self, token, kind, extra=None, stage=None):
        return 0

    def mcp(self, handler, body):
        case = self.packet.get("functional_case")
        if case in live.OBSERVATION_CASES and body.get("method") == "tools/call":
            if case != live.HISTORY_FAULT_CASE:
                raise ValueError("this observation case does not permit MCP tool calls")
            if body.get("params", {}).get("name") != "ask":
                raise ValueError("history fault permits only the fixture input tool")
            with self.lock:
                if self.calls != 2 or getattr(self, "history_mcp_called", False):
                    raise ValueError("history fault permits one fixture input call on its second Turn")
                self.history_mcp_called = True
        if case == live.HISTORY_FAULT_CASE and "method" not in body:
            with self.lock:
                if body.get("id") in self.pending:
                    result = body.get("result")
                    self.history_mcp_accepted = isinstance(result, dict) and result.get("action") == "accept"
        return super().mcp(handler, body)

    def stop(self):
        probe = getattr(self, "specialist_probe", None)
        if self.packet.get("functional_case") == "specialist-queue" and probe is not None:
            probe.stop()
            self.failures.extend("queue observation: " + reason for reason in probe.failures)
        return super().stop()

    def _reserve_response(self, body):
        if self.packet.get("functional_case") == live.RELEASE_LIFECYCLE_CASE:
            with self.lock:
                if self.calls >= 16:
                    raise ValueError("release lifecycle exceeded its 16-response budget")
                self.calls += 1
                return self.calls
        return super()._reserve_response(body)

    def responses(self, handler, body):
        case = self.packet.get("functional_case")
        if case == live.RELEASE_LIFECYCLE_CASE:
            return loopback.Transport.responses(self, handler, body)
        user = [item for item in body.get("input", [])
                if isinstance(item, dict) and item.get("role") == "user"]
        text = json.dumps(user[-1] if user else body.get("input", []), ensure_ascii=False)
        if case in live.OBSERVATION_CASES:
            return self.observation_response(case, handler, body, text)
        if self.packet.get("functional_case") in live.SPECIALIST_CASES:
            from specialist_results import Probe, QueueProbe
            if not hasattr(self, "specialist_probe"):
                selected = QueueProbe if self.packet["functional_case"] == "specialist-queue" else Probe
                self.specialist_probe = selected(self.request)
            try:
                item = self.specialist_probe.next(body)
            except (ValueError, TypeError, KeyError) as error:
                self.failures.append("specialist protocol: " + type(error).__name__)
                case = getattr(self.specialist_probe, "active_case",
                               "disabled" if self.specialist_probe.disabled else "inline")
                item = self.specialist_probe.finish(case, {"kind": type(error).__name__,
                                                         "code": "invalid_native_output"})
            with self.lock:
                self.calls += 1
                ordinal = self.calls
            return self.frames(handler, "gul-f7-response-" + str(ordinal), item)
        if self.packet.get("functional_case") == "specialist-bootstrap":
            if "GUL_F7_BOOTSTRAP" not in text:
                raise ValueError("bootstrap prompt identity differs")
            from specialist_bootstrap import Probe
            if not hasattr(self, "bootstrap_probe"):
                self.bootstrap_probe = Probe(self.request)
            try:
                item = self.bootstrap_probe.next(body)
            except (ValueError, TypeError) as error:
                self.failures.append("bootstrap protocol: " + type(error).__name__)
                stage = self.bootstrap_probe.stage
                item = self.bootstrap_probe.finish("protocol_failure", protocol_error={
                    "stage": stage, "call_id": "gul-f7-status" if stage == 2 else "gul-f7-metadata",
                    "kind": type(error).__name__, "code": "invalid_native_output"})
            with self.lock:
                self.calls += 1
                ordinal = self.calls
            return self.frames(handler, "gul-f7-response-" + str(ordinal), item)
        if "GUL_GATE_B_" in text:
            return loopback.Transport.responses(self, handler, body)
        return super().responses(handler, body)

    def observation_response(self, case, handler, body, text):
        limit = live.observation_limits(case)["responses_requests"]
        with self.lock:
            if self.calls >= limit:
                raise ValueError("history or observation response budget exhausted")
            self.calls += 1
            ordinal = self.calls
        if case == live.RELEASE_HISTORY_CASE:
            marker = f"GUL_E16_HISTORY_TURN_{ordinal:03d}"
            if marker not in text:
                raise ValueError("history received an unapproved Turn or a duplicate request")
            final = self.history_final(marker, oversized=ordinal == 1)
        elif case == live.OBSERVATION_CASE and ordinal == 1 and "GUL_E16_WATCH_BACKGROUND" in text:
            final = "GUL_GATE_B_FINAL GUL_E16_WATCH_BACKGROUND"
        elif case == live.HISTORY_FAULT_CASE and ordinal == 1 and "GUL_E16_HISTORY_BASELINE" in text:
            final = self.history_final("GUL_E16_HISTORY_BASELINE", oversized=True)
        elif case == live.HISTORY_FAULT_CASE and "GUL_E16_HISTORY_PROTECTED_INPUT" in text:
            call_id = "gul-e16-history-input"
            answered = any(isinstance(item, dict) and item.get("call_id") == call_id and
                           item.get("type") in {"custom_tool_call_output", "function_call_output"}
                           for item in body.get("input", []))
            if ordinal != (3 if answered else 2):
                raise ValueError("history input differs from the approved response sequence")
            if not answered:
                item = {"type": "custom_tool_call", "call_id": call_id, "name": "exec",
                        "namespace": "functions", "input": "text(await tools.mcp__fixture__ask({}));"}
                return self.frames(handler, f"gul-e16-response-{ordinal}", item)
            with self.lock:
                if self.decisions != 1 or not getattr(self, "history_mcp_accepted", False):
                    raise ValueError("history fixture input did not receive its protected answer")
            final = "GUL_GATE_B_FINAL GUL_E16_HISTORY_PROTECTED_INPUT"
        else:
            raise ValueError("unapproved observation Turn")
        item = {"type": "message", "role": "assistant", "id": f"gul-e16-final-{ordinal}",
                "content": [{"type": "output_text", "text": final}]}
        self.frames(handler, f"gul-e16-response-{ordinal}", item)

    @staticmethod
    def history_final(marker, *, oversized):
        final = "GUL_GATE_B_FINAL " + marker
        if oversized:
            final += "\n" + "isolated original data\n" * 12000 + "end of isolated original"
        return final


def run_functional_native(request, packet):
    if packet.get("functional_case") != live.functional_case(request):
        raise ValueError("functional case differs from the approved packet")

    def transport_factory(request, packet, baseline):
        if packet.get("functional_case") == live.COLLABORATION_CASE:
            from collaboration_results import CollaborationTransport
            return CollaborationTransport(request, packet, baseline)
        registry = m2_cleanup.OwnedProcessRegistry(baseline, allowed_root="/private/tmp")
        return FunctionalTransport(request, packet, registry)

    return loopback.run_native(request, packet, transport_factory=transport_factory,
                               driver_args=("-functional",))


def run_m2_native(request, packet):
    home = pathlib.Path(request["home"])
    baseline = subprocess.run(
        ["/bin/ps", "-ww", "-axo", "uid=,pid=,lstart=,command="],
        capture_output=True,
        check=True,
        text=True,
    ).stdout
    baseline_identity = {
        int(fields[1]): " ".join(fields[2:7])
        for line in baseline.splitlines()
        if len(fields := line.strip().split(None, 7)) == 8 and fields[0] == str(os.getuid())
    }
    registry = m2_cleanup.OwnedProcessRegistry(baseline_identity, allowed_root="/private/tmp")
    approved_request = home / "m2-approved-request.json"
    temporary_before = loopback.platform_temporary_inventory(request)
    transport = M2Transport(request, packet, registry)
    result = None
    driver_report = {}
    cleanup_errors = []
    primary_cleanup = None
    execution_error = None
    legacy_seed_receipt = None
    profile_contexts = []
    bootstrap = []
    bootstrap_receipt_path = home / "m2-policy-bootstrap.json"
    try:
        descriptor = os.open(approved_request, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(descriptor, "wb") as output:
            output.write(live.canonical(request))

        transport.start()

        # Step 1: Validate and reuse prelude-seeded v0.1.3 receipt (or seed once if absent).
        legacy_seed_receipt = validate_or_reuse_legacy_v013_seed_receipt(request, packet)

        # Step 2: Verify all 13 provisioning entries and distinct per-home profile bindings.
        provisioned_ws_map = m2_provisioning.verify_provisioning_coverage_for_request(
            request,
            expected_legacy_workspace_id=legacy_seed_receipt["workspace_id"],
        )

        # Step 3: Verify primary and observer Profiles under fixed H3.
        h3_bin = request["images"]["h3"]["path"]
        codex_bin = request["images"]["codex"]["path"]
        for name, home_key in ((live.PROFILE, "codex_home"), (live.OBSERVER_PROFILE, "observer_codex_home")):
            _verify_profile_binding(h3_bin, name, request[home_key], codex_bin, packet["environment"], request["workspace"])

        _run_checked_h3_step(
            h3_bin,
            ["profile", "server", "start", live.OBSERVER_PROFILE, "--confirm-server-key", request["qualified_profile_server_key"]],
            packet["environment"],
            request["workspace"],
            bootstrap,
            bootstrap_receipt_path,
        )

        # Step 4: Verify/initialize primary + 10 pool workspaces against provisioned workspace IDs and bind policy.
        for ws in [request["workspace"]] + list(request["pool_workspaces"]):
            ws_cmd = ["workspace", "inspect", "--workspace", ws] if (pathlib.Path(ws) / ".dolgorae" / "config.yaml").exists() else ["init", ws, "--non-git"]
            ws_data = _run_checked_h3_step(h3_bin, ws_cmd, packet["environment"], request["workspace"], bootstrap, bootstrap_receipt_path)
            if ws_data.get("workspace_id") != provisioned_ws_map[ws]:
                raise ValueError(
                    f"workspace {ws} identity {ws_data.get('workspace_id')} differs from provisioned expected_workspace_id {provisioned_ws_map[ws]}"
                )
            _ensure_private_policy(h3_bin, ws, request["policy_file"], packet["environment"],
                                   request["workspace"], bootstrap, bootstrap_receipt_path)

        pool_config = m2_provisioning.ensure_pool_configuration(home, request["workload"]["active_sessions"])
        if pool_config["configuration"] != packet["pool_configuration"]:
            raise ValueError("operator pool configuration differs from the approved effect packet")

        # Step 5: Verify secondary TASK-093 root isolation, profile binding, and workspace identity.
        sec_home = live.private(request["secondary_handoff"]["home"], True)
        sec_ws = request["secondary_handoff"]["workspace"]
        sec_bin = request["images"]["secondary_h3"]["path"]
        sec_codex, _sec_obs_codex, sec_tmp = m2_provisioning.ensure_isolated_root_codex_and_tmp(
            sec_home, pathlib.Path(request["codex_home"])
        )
        sec_env = {
            **packet["environment"],
            "HOME": str(sec_home),
            "TMPDIR": str(sec_tmp),
            "CODEX_HOME": str(sec_codex),
            "DOLGORAE_HOME": str(sec_home / ".dolgorae"),
        }
        _verify_profile_binding(sec_bin, live.PROFILE, str(sec_codex), codex_bin, sec_env, sec_ws)
        sec_ws_cmd = ["workspace", "inspect", "--workspace", sec_ws] if (pathlib.Path(sec_ws) / ".dolgorae" / "config.yaml").exists() else ["init", sec_ws, "--non-git"]
        sec_ws_data = _run_checked_h3_step(sec_bin, sec_ws_cmd, sec_env, sec_ws, bootstrap, bootstrap_receipt_path)
        if sec_ws_data.get("workspace_id") != provisioned_ws_map[sec_ws]:
            raise ValueError(
                f"secondary_handoff workspace {sec_ws} identity {sec_ws_data.get('workspace_id')} differs from provisioned {provisioned_ws_map[sec_ws]}"
            )

        _ensure_isolated_observer_profile(sec_bin, codex_bin, sec_home, sec_env, sec_ws,
                                          bootstrap, bootstrap_receipt_path, profile_contexts,
                                          request["isolated_profile_server_keys"]["secondary"])
        _ensure_private_policy(sec_bin, sec_ws, request["policy_file"], sec_env, sec_ws,
                               bootstrap, bootstrap_receipt_path)

        # Step 6: Verify legacy root instruction templates exist without running `h3 init` before Case 5.
        leg_home = live.private(request["legacy_seed"]["seed_home"], True)
        m2_provisioning.ensure_isolated_root_codex_and_tmp(leg_home, pathlib.Path(request["codex_home"]))
        m2_provisioning.ensure_instruction_templates_without_workspace_init(leg_home)
        leg_env = {**packet["environment"], "HOME": str(leg_home),
                   "TMPDIR": str(leg_home / "tmp"), "CODEX_HOME": str(leg_home / "codex"),
                   "DOLGORAE_HOME": str(leg_home / ".dolgorae")}
        _ensure_isolated_observer_profile(h3_bin, codex_bin, leg_home, leg_env,
                                          request["legacy_seed"]["seed_workspace"], bootstrap, bootstrap_receipt_path, profile_contexts,
                                          request["isolated_profile_server_keys"]["legacy"])

        environment = {
            **packet["environment"],
            "GUL_NATIVE_APPROVED_REQUEST": str(approved_request),
            "GUL_NATIVE_APPROVED_PACKET": packet["approval_sha256"],
            "GUL_NATIVE_APPROVED_REQUEST_SHA256": packet["request_sha256"],
            "GUL_M2_BROWSER_SCRIPT": str(pathlib.Path(__file__).resolve().parent / "m2_browser.py"),
            "GUL_M2_BROWSER_SCRIPT_SHA256": packet["harness_sources"]["test/native/m2_browser.py"],
        }
        result = subprocess.run(
            [request["images"]["driver"]["path"], "-m2"],
            env=environment,
            cwd=request["workspace"],
            capture_output=True,
        )
        if result and result.stdout:
            try:
                driver_report = json.loads(result.stdout.decode("utf-8", errors="replace").strip().splitlines()[-1])
            except Exception:
                driver_report = {}
    except Exception as error:
        execution_error = type(error).__name__ + ": " + str(error)
    finally:
        try:
            transport.stop()
        except Exception as error:
            cleanup_errors.append("loopback settlement: " + type(error).__name__)
        for role, pid in list(transport.active_owned_gateways.keys()):
            try:
                m2_cleanup.stop_owned_gateway_process(
                    home=request["home"],
                    registry=registry,
                    role=role,
                    pid=pid,
                )
            except Exception as error:
                cleanup_errors.append(f"owned gateway cleanup ({role}, {pid}): " + type(error).__name__ + ": " + str(error))
        if transport.secondary_gateway_pid is not None:
            try:
                m2_cleanup.stop_secondary_h3_gateway_only(
                    home=request["home"],
                    registry=registry,
                    pid=transport.secondary_gateway_pid,
                )
            except Exception as error:
                cleanup_errors.append("secondary H3 gateway cleanup: " + type(error).__name__ + ": " + str(error))
        try:
            status = subprocess.run(
                [request["images"]["h3"]["path"], "profile", "server", "status", live.OBSERVER_PROFILE],
                env=packet["environment"],
                cwd=request["workspace"],
                capture_output=True,
                timeout=30,
            )
            if status.returncode:
                raise RuntimeError("private Profile status failed")
            server_key = request["qualified_profile_server_key"]
            if server_key:
                stopped = subprocess.run(
                    [
                        request["images"]["h3"]["path"],
                        "profile",
                        "server",
                        "stop",
                        live.OBSERVER_PROFILE,
                        "--operator-file",
                        request["operator_file"],
                        "--confirm-server-key",
                        server_key,
                    ],
                    env=packet["environment"],
                    cwd=request["workspace"],
                    capture_output=True,
                    timeout=120,
                )
                if stopped.returncode:
                    cleanup_errors.append("private native Profile server stop failed")
        except Exception as error:
            cleanup_errors.append("private Profile stop: " + type(error).__name__)
        _stop_isolated_profiles(request, packet, baseline_identity, profile_contexts,
                                bootstrap, bootstrap_receipt_path, cleanup_errors)
        try:
            primary_cleanup = cleanup.stop_primary_fixture(request, packet, baseline_identity)
        except Exception as error:
            cleanup_errors.append("Primary fixture termination: " + type(error).__name__ + ": " + str(error))

    evidence = home / "m2-evidence"
    evidence.mkdir(mode=0o700, exist_ok=True)
    for name, body in (("driver.stdout", result.stdout if result else b""), ("driver.stderr", result.stderr if result else b"")):
        descriptor = os.open(evidence / name, os.O_WRONLY | os.O_CREAT | os.O_TRUNC | os.O_NOFOLLOW, 0o600)
        with os.fdopen(descriptor, "wb") as output:
            output.write(body)

    temporary_after = loopback.platform_temporary_inventory(request)
    additions = {name: ident for name, ident in temporary_after.items() if temporary_before.get(name) != ident}
    m2_cleanup.write_private_receipt(
        evidence / "platform-temporary-additions.json",
        {
            "entries": additions,
            "ownership": "unattributed; never deleted by filename",
            "scope": "direct-child metadata only; not a whole-filesystem write trace",
        },
    )

    absence_check = m2_cleanup.sample_owned_physical_absence(request, baseline_identity, required_samples=5)
    cleanup_receipt = {
        "schema": "gul.native-m2-cleanup-receipt/v1",
        "approval_sha256": packet["approval_sha256"],
        "public_logical_settlement": {
            "driver_exit_zero": bool(result and result.returncode == 0),
            "primary_public_runs_closed": primary_cleanup.get("public_runs_closed") if primary_cleanup else None,
        },
        "owned_fixture_teardown": {
            "signal_log": registry.signal_log,
            "primary_fixture_cleanup": primary_cleanup,
            "cleanup_errors": cleanup_errors,
        },
        "five_sample_physical_absence": absence_check,
    }
    m2_cleanup.write_private_receipt(home / "m2-cleanup-receipt.json", cleanup_receipt)

    report = {
        "schema": "gul.native-m2-result/v1",
        "approval_sha256": packet["approval_sha256"],
        "driver_exit": result.returncode if result else None,
        "driver_functional_complete": bool(driver_report.get("functional_complete")),
        "driver_evidence_needed": driver_report.get("evidence_needed", []),
        "responses_requests": transport.calls,
        "mcp_decisions": transport.decisions,
        "protocol_failures": transport.failures,
        "legacy_v013_seed_verified": bool(legacy_seed_receipt),
        "physical_owned_processes_remaining": absence_check["remaining_pids"],
        "five_sample_physical_absence": absence_check["physical_absence"],
        "preexisting_pid_start_baseline_count": len(baseline_identity),
        "unattributed_platform_temporary_additions": len(additions),
        "cleanup_errors": cleanup_errors,
        "cleanup_receipt": {
            "path": str(home / "m2-cleanup-receipt.json"),
            "sha256": live.digest(home / "m2-cleanup-receipt.json"),
        },
        "execution_error": execution_error,
        "evidence": str(evidence),
        "evidence_class": "actual Gul native_gate_b M2 campaign / fixed H3 / secondary TASK-093 handoff / published v0.1.3 seed / pinned Codex / scripted loopback",
        "native_pass": bool(
            result
            and result.returncode == 0
            and driver_report.get("functional_complete") is True
            and not driver_report.get("evidence_needed")
            and not transport.failures
            and absence_check["physical_absence"]
            and not cleanup_errors
            and not execution_error
        ),
    }
    print(json.dumps(report), flush=True)
    if not report["native_pass"]:
        raise RuntimeError("actual M2 native campaign or owned cleanup did not pass; retain original evidence")
