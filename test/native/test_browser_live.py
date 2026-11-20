"""Offline admission and no-tool responder checks for the single browser case."""
import copy
import os
from pathlib import Path
import socket
import tempfile
import time
import unittest
from unittest.mock import patch
import browser_live
import live


class BrowserTests(unittest.TestCase):
    def request(self):
        return {"development_candidate": live.SPECIALIST_CANDIDATE,
                "h3_commit": live.SPECIALIST_COMMIT, "images": {
                    name: {"sha256": digest} for name, digest in (
                        ("h3", live.SPECIALIST_H3_SHA), ("codex", live.CURRENT_CODEX_SHA),
                        ("companion", live.CURRENT_COMPANION_SHA))}}

    def test_chrome_socket_cleanup_requires_own_profile_birth_and_physical_absence(self):
        with tempfile.TemporaryDirectory(prefix="gul-chrome-test-", dir="/tmp") as directory:
            root = Path(directory).resolve()
            tmp = root / "os-tmp"
            tmp.mkdir(mode=0o700)
            profile = root / "browser" / "chrome-user-data"
            profile.mkdir(parents=True, mode=0o700)
            started = time.time() - 1
            owned = tmp / "com.google.Chrome.fixture"
            owned.mkdir(mode=0o700)
            channel = socket.socket(socket.AF_UNIX)
            channel.bind(str(owned / "SingletonSocket"))
            (owned / "SingletonCookie").symlink_to("synthetic-lock")
            (profile / "SingletonCookie").symlink_to("synthetic-lock")
            (profile / "SingletonSocket").symlink_to(owned / "SingletonSocket")
            request = {"account_environment": {"TMPDIR": str(tmp)}}
            try:
                with self.assertRaises(ValueError):
                    browser_live.remove_chrome_temporary(root, request, started, {"physical_absence": False})
                with self.assertRaises(ValueError):
                    browser_live.owned_chrome_temporary(root, request, time.time() + 10)
                (owned / "unexpected").touch()
                with self.assertRaises(ValueError):
                    browser_live.owned_chrome_temporary(root, request, started)
                (owned / "unexpected").unlink()
                (profile / "SingletonCookie").unlink()
                (profile / "SingletonCookie").symlink_to("different")
                with self.assertRaises(ValueError):
                    browser_live.owned_chrome_temporary(root, request, started)
                (profile / "SingletonCookie").unlink()
                (profile / "SingletonCookie").symlink_to("synthetic-lock")
                channel.close()
                result = browser_live.remove_chrome_temporary(root, request, started, {"physical_absence": True})
                self.assertTrue(result["removed"])
                self.assertFalse(owned.exists())
            finally:
                channel.close()

    def test_tuple_cannot_expand_other_modes(self):
        request = self.request()
        self.assertEqual(live.native_runtime(request, browser=True, selected=live.BROWSER_CASE)[1],
                         live.SPECIALIST_COMMIT)
        for change in ({}, {"functional": True}, {"functional": True, "browser": True},
                       {"browser": True, "selected": "core"}):
            with self.assertRaises(ValueError):
                live.native_runtime(request, **change)
        for key in ("h3_commit", "development_candidate"):
            changed = {**request, key: "wrong"}
            with self.assertRaises(ValueError):
                live.native_runtime(changed, browser=True, selected=live.BROWSER_CASE)
        for name in request["images"]:
            changed = copy.deepcopy(request)
            changed["images"][name]["sha256"] = "0" * 64
            with self.assertRaises(ValueError):
                live.native_runtime(changed, browser=True, selected=live.BROWSER_CASE)
        with self.assertRaises(ValueError):
            live.functional_case({"cases": [live.BROWSER_CASE]})

    def test_fresh_creation_requires_closed_successor_tuple(self):
        request = {"development_candidate": live.CODEX169_CANDIDATE,
                   "h3_commit": live.CODEX169_COMMIT, "images": {
                       name: {"sha256": digest} for name, digest in (
                           ("h3", live.CODEX169_H3_SHA), ("codex", live.CODEX169_SHA),
                           ("companion", live.CODEX169_COMPANION_SHA))}}
        self.assertEqual(live.native_runtime(request, browser=True, selected=live.FRESH_BROWSER_CASE)[1],
                         live.CODEX169_COMMIT)
        self.assertEqual(live.native_runtime(request, functional=True, selected="core")[1],
                         live.CODEX169_COMMIT)
        for options in ({"browser": True, "selected": live.BROWSER_CASE},
                        {"browser": True, "selected": live.PUBLICATION_CASE},
                        {"group": True, "selected": live.GROUP_CASE},
                        {"functional": True, "selected": "specialist-bootstrap"}):
            with self.assertRaises(ValueError):
                live.native_runtime(request, **options)
        for name in request["images"]:
            wrong = copy.deepcopy(request)
            wrong["images"][name]["sha256"] = "0" * 64
            with self.assertRaises(ValueError):
                live.native_runtime(wrong, browser=True, selected=live.FRESH_BROWSER_CASE)
        with self.assertRaises(ValueError):
            live.native_runtime(self.request(), browser=True, selected=live.FRESH_BROWSER_CASE)

    def test_schema_rejection_never_starts_native(self):
        with patch.object(live.subprocess, "run", side_effect=AssertionError("native start")):
            for request in ({}, {"schema": live.SCHEMA}, {"schema": live.FUNCTIONAL_SCHEMA},
                            {"schema": live.BROWSER_SCHEMA, "unexpected": True}):
                with self.assertRaises(ValueError):
                    live.preflight(request, browser=True)
            with self.assertRaises(ValueError):
                live.preflight({}, browser=True, functional=True)

    def test_responder_is_ordered_finite_and_never_emits_tools(self):
        transport = browser_live.BrowserTransport({})
        frames = []
        transport.frames = lambda handler, identifier, item: frames.append(item)
        def body(text):
            return {"input": [{"role": "user", "content": [{"type": "input_text", "text": text}]}]}
        with self.assertRaises(ValueError):
            transport.responses(None, body(browser_live.SECOND))
        self.assertEqual(transport.calls, 0)
        for text in (browser_live.FIRST, browser_live.SECOND):
            transport.responses(None, body(text))
        self.assertEqual(transport.calls, 2)
        self.assertEqual(transport.prompts, [browser_live.FIRST, browser_live.SECOND])
        self.assertTrue(all(frame["type"] == "message" for frame in frames))
        for text in (browser_live.SECOND, "GUL_GATE_B_WRITE", "other"):
            with self.assertRaises(ValueError):
                transport.responses(None, body(text))
        self.assertEqual(transport.calls, 2)


if __name__ == "__main__":
    unittest.main()
