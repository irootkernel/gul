"""Offline checks for the no-effect native admission and loopback framing."""
import importlib.util
import io
import json
import os
import pathlib
import tempfile
import unittest
from unittest.mock import patch

ROOT=pathlib.Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location("native_live",ROOT/"live.py")
live=importlib.util.module_from_spec(spec)
spec.loader.exec_module(live)

class PreflightTests(unittest.TestCase):
    def test_duplicate_and_unknown_fields_fail_without_execution(self):
        with tempfile.TemporaryDirectory(prefix="gul-native-preflight-",dir="/tmp") as directory:
            request=pathlib.Path(directory)/"request.json"
            request.write_text('{"schema":"one","schema":"two"}')
            with self.assertRaisesRegex(ValueError,"duplicate"):
                live.checked_json(request)
        with patch.object(live.subprocess,"run",side_effect=AssertionError("preflight spawned a process")):
            with self.assertRaisesRegex(ValueError,"closed"):
                live.preflight({"schema":live.SCHEMA,"arbitrary_home_exception":True})

    def test_current_account_roots_are_private_distinct_and_cannot_escape(self):
        with tempfile.TemporaryDirectory(prefix="gul-native-home-",dir="/tmp") as directory:
            root=pathlib.Path(directory).resolve()
            root.chmod(0o700)
            request={"run_root":str(root)}
            for name in ("home","tmpdir","workspace","data","codex_home","observer_codex_home"):
                path=root/name
                path.mkdir(mode=0o700)
                request[name]=str(path)
            with patch.object(live.subprocess,"run",side_effect=AssertionError("native command executed")):
                self.assertEqual(live.isolated_roots(request)[0],root)
                with self.assertRaisesRegex(ValueError,"overlap"):
                    live.isolated_roots({**request,"observer_codex_home":request["codex_home"]})
                bad={**request,"data":request["home"]}
                with self.assertRaisesRegex(ValueError,"overlap"):
                    live.isolated_roots(bad)
                nested=root/"home/nested";nested.mkdir(mode=0o700)
                with self.assertRaisesRegex(ValueError,"overlap"):
                    live.isolated_roots({**request,"data":str(nested)})
                with self.assertRaises(ValueError):
                    live.isolated_roots({**request,"home":str(pathlib.Path.home())})
                (root/"workspace").chmod(0o755)
                with self.assertRaisesRegex(ValueError,"0700"):
                    live.isolated_roots(request)

    def test_observer_configuration_is_separate_identical_and_accountless(self):
        with tempfile.TemporaryDirectory(prefix="gul-native-config-",dir="/tmp") as directory:
            root=pathlib.Path(directory).resolve()
            roots={name:root/name for name in ("codex_home","observer_codex_home")}
            for home in roots.values():
                home.mkdir(mode=0o700)
                (home/"config.toml").write_text("private fixture")
                (home/"config.toml").chmod(0o600)
            with patch.object(live.subprocess,"run",side_effect=AssertionError("preflight spawned a process")):
                self.assertEqual(live.native_configuration_files(roots),(roots["codex_home"]/"config.toml",roots["observer_codex_home"]/"config.toml"))
                (roots["observer_codex_home"]/"config.toml").write_text("different transport")
                with self.assertRaisesRegex(ValueError,"identical"):
                    live.native_configuration_files(roots)
                (roots["observer_codex_home"]/"config.toml").write_text("private fixture")
                (roots["observer_codex_home"]/"auth.json").write_text("{}")
                with self.assertRaisesRegex(ValueError,"credentials"):
                    live.native_configuration_files(roots)
        self.assertEqual(live.native_policy()["roles"][0]["agent_configuration"]["selected_profile"],live.OBSERVER_PROFILE)

    def test_native_auth_and_shell_instrumentation_names_are_refused(self):
        names={"OPENAI_API_KEY":"do-not-record","https_proxy":"private","DYLD_LIBRARY_PATH":"private","BASH_ENV":"private","ENV":"private","ZDOTDIR":"private"}
        self.assertEqual(live.forbidden_environment(names),sorted(names))
        self.assertEqual(live.forbidden_environment({"HOME":"/actual","CODEX_HOME":"/private","PATH":"/bin"}),[])

    def test_path_alias_and_public_root_are_refused(self):
        with tempfile.TemporaryDirectory(prefix="gul-native-roots-",dir="/tmp") as directory:
            root=pathlib.Path(directory).resolve()
            alias=root/"alias";alias.symlink_to(root,target_is_directory=True)
            for path in (str(alias),str(root)+"/../"+root.name,str(root)+"//"):
                with self.assertRaises(ValueError):
                    live.private(path)
            root.chmod(0o755)
            with self.assertRaisesRegex(ValueError,"0700"):
                live.private(str(root))

class FramingTests(unittest.TestCase):
    def test_shared_platform_temp_can_have_thousands_of_preexisting_entries(self):
        import loopback
        class Entry:
            def __init__(self,index):
                self.name="preexisting-"+str(index)
            def lstat(self):
                return type("Metadata",(),{"st_ino":7,"st_uid":502})()
        request={"account_environment":{"TMPDIR":"/not-read"}}
        with patch.object(pathlib.Path,"iterdir",return_value=(Entry(i) for i in range(7000))):
            rows=loopback.platform_temporary_inventory(request)
        self.assertEqual(len(rows),7000)
        self.assertEqual(rows["preexisting-6999"],[7,502])
        with patch.object(loopback,"MAX_PLATFORM_TEMP_ENTRIES",3):
            with patch.object(pathlib.Path,"iterdir",return_value=(Entry(i) for i in range(4))):
                with self.assertRaisesRegex(ValueError,"metadata bound"):
                    loopback.platform_temporary_inventory(request)

    def test_physical_cleanup_detects_private_gateway_copy(self):
        import loopback
        request={"home":"/isolated","images":{"h3":{"path":"/isolated/images/h3"}},"data":"/isolated/data","codex_home":"/isolated/codex","observer_codex_home":"/isolated/observer","workspace":"/isolated/workspace"}
        table="501 11 Sun Nov 8 12:00:00 2026 /isolated/Library/Caches/Gul/runtime/g-abc/dolgorae serve\n502 12 Sun Nov 8 12:00:00 2026 /isolated/Library/Caches/Gul/runtime/g-abc/dolgorae serve\n501 13 Sun Nov 8 12:00:00 2026 /usr/bin/unrelated\n501 14 Sun Nov 8 12:00:00 2026 /isolated/images/h3 profile stop"
        self.assertEqual(loopback.remaining_processes(request,table+"\n501 15 Sun Nov 8 12:00:00 2026 /isolated/observer/app-server",501,14),[11,15])
        self.assertEqual(loopback.remaining_processes(request,table,501,14),[11])
        self.assertEqual(loopback.remaining_processes(request,table,501,14,{11:"Sun Nov 8 12:00:00 2026"}),[])
        self.assertEqual(loopback.remaining_processes(request,table,501,14,{11:"Sun Nov 8 11:00:00 2026"}),[11])

    def test_mcp_initialize_uses_the_pinned_reference_negotiation(self):
        import loopback
        class Capture:
            def __init__(self):
                self.wfile=io.BytesIO()
            def send_response(self,*_args):
                pass
            def send_header(self,*_args):
                pass
            def end_headers(self):
                pass
        transport=loopback.Transport({})
        capture=Capture()
        transport.mcp(capture,{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}})
        self.assertEqual(json.loads(capture.wfile.getvalue())["result"]["protocolVersion"],"2025-06-18")

    def test_permission_frame_stays_inside_the_accepted_workspace(self):
        import loopback
        transport=loopback.Transport({"workspace":"/isolated/workspace","home":"/isolated/home"})
        frames=[]
        transport.frames=lambda handler,identifier,item:frames.append(item)
        transport.responses(None,{"input":[{"role":"user","content":[{"type":"input_text","text":"GUL_GATE_B_PERMISSION"}]}]})
        code=frames[0]["input"]
        start=code.index("tools.request_permissions(")+len("tools.request_permissions(")
        arguments=json.loads(code[start:code.rindex("));")])
        self.assertEqual(arguments["permissions"],{"file_system":{"read":["/isolated/workspace"]}})

    def test_write_frames_require_nonlogin_sh_without_sandbox_override(self):
        import loopback
        transport=loopback.Transport({})
        frames=[]
        transport.frames=lambda handler,identifier,item:frames.append(item)
        transport.responses(None,{"input":[{"role":"user","content":[{"type":"input_text","text":"GUL_GATE_B_WRITE bounded"}]}]})
        code=frames[0]["input"]
        start=code.index("tools.exec_command(")+len("tools.exec_command(")
        arguments=json.loads(code[start:code.rindex("));")])
        self.assertEqual(arguments["shell"],"/bin/sh")
        self.assertIs(arguments["login"],False)
        self.assertNotIn("sandbox_permissions",arguments)
        self.assertRegex(arguments["cmd"],r"^printf '%s' 'write-once' >> gate-b-once-[0-9a-f]{16}\.txt$")

    def test_pinned_reference_tool_frames_then_final_do_not_echo_answers(self):
        import loopback
        class Capture:
            def __init__(self):
                self.wfile=io.BytesIO()
                self.status=None
            def send_response(self,status):
                self.status=status
            def send_header(self,*_args):
                pass
            def end_headers(self):
                pass
        transport=loopback.Transport({"home":"/isolated/home","workspace":"/isolated/workspace"})
        first=Capture()
        user={"role":"user","content":[{"type":"input_text","text":"GUL_GATE_B_PERMISSION bounded"}]}
        transport.responses(first,{"input":[user]})
        frames=[json.loads(line[6:]) for line in first.wfile.getvalue().decode().splitlines() if line.startswith("data: ")]
        self.assertEqual(first.status,200)
        self.assertEqual([frame["type"] for frame in frames],["response.created","response.output_item.done","response.completed"])
        item=frames[1]["item"]
        self.assertEqual((item["type"],item["namespace"],item["name"]),("custom_tool_call","functions","exec"))
        self.assertIn("request_permissions",item["input"])
        second=Capture()
        transport.responses(second,{"input":[user,{"type":"custom_tool_call_output","call_id":item["call_id"],"output":"protected-do-not-reflect"}]})
        self.assertNotIn(b"protected-do-not-reflect",second.wfile.getvalue())
        self.assertIn(b"GUL_GATE_B_FINAL",second.wfile.getvalue())

if __name__=="__main__":
    unittest.main()
