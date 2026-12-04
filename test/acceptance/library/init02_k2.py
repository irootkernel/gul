"""Owner setup and independent reads for the pinned scratch K2 profiles."""

import hashlib
import http.client
import json
import os
import signal
import socket
import struct
import time
from urllib.parse import urlencode
import uuid
import zlib

from init02_evidence import HOST, require

MANAGEMENT = "http://127.0.0.1:23481"
LOCAL = "http://127.0.0.1:17425"
REMOTE = f"https://{HOST}:24443"
RENDERER = f"https://{HOST}:24444"
ROUTE = "/cockpit/library/route/{document_id}/{version_id}"

OWNER_WRITES = {
    ("POST", "/api/v1/uploads"), ("PUT", "/api/v1/uploads/*/entries"),
    ("POST", "/api/v1/uploads/*/complete"), ("POST", "/api/v1/imports"),
    ("POST", "/api/v1/projects"), ("POST", "/api/v1/versions/*/annotations"),
    ("PUT", "/api/v1/versions/*/review"),
}
OWNER_READS = {
    "/aquarium/v1/describe", "/api/v1/capabilities", "/api/v1/configuration",
    "/api/v1/documents", "/api/v1/documents/*", "/api/v1/documents/*/versions", "/api/v1/documents/*/revisit",
    "/api/v1/versions/*", "/api/v1/versions/*/files", "/api/v1/versions/*/file",
    "/api/v1/versions/*/reading-position", "/api/v1/versions/*/review", "/api/v1/versions/*/review/history",
    "/api/v1/versions/*/references", "/api/v1/versions/*/backlinks", "/api/v1/versions/*/annotations",
    "/api/v1/annotations/*", "/api/v1/annotations/*/history",
    "/api/v1/uploads/*", "/api/v1/jobs", "/api/v1/jobs/*",
    "/api/v1/search", "/api/v1/trash", "/api/v1/operations/*",
}


def eventually(check, message, *, seconds=20):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        result = check()
        if result is not None and result is not False:
            return result
        time.sleep(0.06)
    raise ValueError(message)


class UnixHTTP(http.client.HTTPConnection):
    def __init__(self, path, timeout=5):
        super().__init__("localhost", timeout=timeout)
        self.path = path

    def connect(self):
        require(self.path.is_socket() and self.path.lstat().st_uid == os.getuid(),
                "owner probe requires the campaign-owned Unix socket")
        peer = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        peer.settimeout(self.timeout)
        try:
            peer.connect(str(self.path))
            # Darwin SOL_LOCAL / LOCAL_PEERCRED returns struct xucred.
            version, uid = struct.unpack_from("=II", peer.getsockopt(0, 1, 76))
            require(version == 0 and uid == os.getuid(), "owner probe producer peer UID mismatch")
        except BaseException:
            peer.close()
            raise
        self.sock = peer


class K2:
    def __init__(self, track, delivery, checked, sandbox_command):
        self.track = track
        self.root = track.root / "k2"
        self.socket = self.root / "cockpit/api.sock"
        self.binary = delivery / "bin" / ("haeryong" if track.name == "A" else "haeryong-test-state")
        self.checked = checked
        self.sandbox = sandbox_command
        self.client = track.root / "client"
        self.credential = self.client / "owner.json"
        self.daemon = None
        self.starts = 0

    def argv(self, *args):
        return [self.binary, *args, "--profile", "e21", "--data-dir", self.root, "--json", "--no-input"]

    def command(self, *args, body=None):
        require(args in (("init",), ("auth", "connect"), ("config", "show"))
                or args[:2] in (("auth", "approve"), ("config", "plan"), ("config", "apply")),
                "unexpected K2 owner subcommand")
        if args[0] == "config" or args == ("auth", "connect"):
            args = (*args, "--client-dir", self.client, "--credential", self.credential, "--endpoint", MANAGEMENT)
        raw = self.checked(self.sandbox(self.argv(*args)), cwd=self.track.root, env=self.track.env,
                           body=json.dumps(body).encode() if body is not None else None)
        envelope = json.loads(raw)
        return envelope.get("data")

    def launch(self):
        self.starts += 1
        self.daemon = self.track.start(self.argv("daemon", "run", "--port", "23481"),
                                       f"k2-{self.starts}", protected=True)

        def ready():
            require(self.daemon.poll() is None, "owned K2 daemon exited before Describe")
            if not self.socket.is_socket():
                return False
            try:
                return self.read("/aquarium/v1/describe")
            except (OSError, http.client.HTTPException):
                return False

        return eventually(ready, "owned K2 Describe did not become ready")

    def stop(self):
        require(self.daemon is not None, "no owned K2 daemon to stop")
        require(self.track.stop(self.daemon) in (0, -signal.SIGTERM), "owned K2 shutdown failure")
        self.daemon = None

    def pair(self):
        pending = self.command("auth", "connect")
        require(pending.get("origin") == MANAGEMENT, "K2 owner pairing returned another endpoint")
        self.command("auth", "approve", pending["pairing_id"], body={
            "code": pending["code"], "origin": MANAGEMENT, "etag": pending["etag"], "operation_id": str(uuid.uuid4()),
        })
        require(self.command("auth", "connect")["connected"] is True, "isolated K2 owner pairing failed")

    def patch(self, patch):
        previous = self.command("config", "show")["config_revision"]
        filename = self.track.root / f"config-{previous}.json"
        filename.write_text(json.dumps(patch))
        filename.chmod(0o600)
        revision = str(previous)
        plan = self.command("config", "plan", filename, "--expected-config-revision", revision)
        self.command("config", "apply", plan["result"]["plan_id"], "--expected-config-revision", revision, "--confirmed")

        def applied():
            try:
                current = self.command("config", "show")
                return current["config_revision"] > previous and self.read("/aquarium/v1/describe")
            except (OSError, ValueError, http.client.HTTPException):
                return False

        eventually(applied, "K2 did not return a fresh Describe after the controlled restart", seconds=35)
        return previous

    def request(self, method, path, *, body=None, query=None, headers=None, allowed=(200,), principal=None):
        ticket = []
        for part in path.split("/"):
            try:
                parsed = uuid.UUID(part)
            except ValueError:
                ticket.append(part)
            else:
                require(str(parsed) == part, "K2 path must use canonical fixture UUIDs")
                ticket.append("*")
        template = "/".join(ticket)
        require((method == "GET" and template in OWNER_READS) or (method, template) in OWNER_WRITES,
                "operation outside K2 owner setup or readback allowlist")
        if query:
            path += "?" + urlencode(query)
        merged = {
            "Aquarium-Principal-Ref": principal or "gul-session:init02-owner-readback",
            "Aquarium-Origin": "local", "Aquarium-Client": "gul/0.2.0", "Aquarium-Actor": "user",
            "Aquarium-Actor-Via": "gul", "Aquarium-Auth-Strength": "session",
            "Aquarium-Request-Id": str(uuid.uuid4()),
        }
        if isinstance(body, dict):
            body = json.dumps(body).encode()
            merged.update({"Content-Type": "application/json", "Idempotency-Key": str(uuid.uuid4())})
        merged.update(headers or {})
        conn = UnixHTTP(self.socket)
        try:
            conn.request(method, path, body=body, headers=merged)
            response = conn.getresponse()
            raw = response.read(8 * 1024 * 1024 + 1)
            require(len(raw) <= 8 * 1024 * 1024, "K2 readback exceeded its byte bound")
            require(response.status in allowed, f"K2 owner {method} {template} returned HTTP {response.status}")
            return raw, response.headers
        finally:
            conn.close()

    def read(self, path, **kwargs):
        raw, _ = self.request("GET", path, **kwargs)
        value = json.loads(raw)
        return value.get("data", value)

    def write(self, method, path, body, *, allowed=(200, 201, 202), **kwargs):
        raw, _ = self.request(method, path, body=body, allowed=allowed, **kwargs)
        value = json.loads(raw)
        return value.get("data", value)

    def install_fixtures(self):
        project = self.read("/api/v1/capabilities")["unfiled_project_id"]
        rows = {}
        files = {
            "plain": ("plain.txt", b"INIT02 plain text\n"),
            "guide": ("guide.md", b"# INIT02 guide\n\ninit02guideterm\n"),
            "pdf": ("sample.pdf", sample_pdf()),
            "image": ("pixel.png", sample_png()),
            "local": ("index.html", b"<!doctype html><title>INIT02 local</title><p>init02localmarker</p>"),
            "annotated": ("index.html", b"<!doctype html><title>INIT02</title><p>init02searchmarker</p>"),
            "mapped": ("index.html", b"<!doctype html><title>INIT02 remote</title><p>init02mappedmarker</p>"),
            "unmapped": ("index.html", b"<!doctype html><title>INIT02 attachment</title><p>init02unmappedmarker</p>"),
            "lifecycle": ("index.html", b"<!doctype html><p>init02lifecyclemarker</p>"),
        }
        for alias, (name, value) in files.items():
            metadata = {"schema_version": "1.0", "document": {"title": f"INIT02 {alias}"}}
            if alias == "annotated":
                metadata["document"]["title"] = "INIT02 <b>literal annotated</b>"
                metadata["references"] = [{
                    "id": "init02-reference", "label": "INIT02 reference", "document_id": rows["local"]["document"],
                    "version_id": rows["local"]["version"], "page_path": rows["local"]["file"], "region_id": None,
                    "from": {"page_path": "index.html", "region_id": None}, "resolution": "resolved",
                }]
            rows[alias] = self.import_files(project, {name: value}, metadata)
            rows[alias].update({"file": name, "bytes": value, "sha256": hashlib.sha256(value).hexdigest()})
            raw, _ = self.request("GET", f"/api/v1/versions/{rows[alias]['version']}/file", query={"path": name})
            require(raw == value, f"K2 fixture readback differs: {alias}")
        return rows

    def import_files(self, project, files, metadata):
        single = len(files) == 1
        selection = next(iter(files)) if single else "init02-corpus"
        upload = self.write("POST", "/api/v1/uploads", {
            "purpose": "result", "input_mode": "file" if single else "directory", "selection_name": selection,
            "target": {"project_id": project, "document_id": None},
        })
        scope = "/api/v1/uploads/" + upload["upload_id"]
        for name, value in files.items():
            target = upload["transport_entry"] if single else name
            self.write("PUT", scope + "/entries", value, query={"path": target, "kind": "file"}, headers={
                "Content-Type": "application/octet-stream", "Haeryong-Upload-Offset": "0",
                "Haeryong-Upload-Chunk-SHA256": hashlib.sha256(value).hexdigest(),
                "Haeryong-Upload-Length": str(len(value)), "Haeryong-Upload-Final": "true",
            })
        checkpoint = self.read(scope)["checkpoint"]
        checkpoint["generation"] += 1
        checkpoint["complete_input"] = True
        self.write("POST", scope + "/complete", {"checkpoint": checkpoint})
        eventually(lambda: self.read(scope)["state"] == "sealed", "K2 upload did not seal", seconds=60)
        receipt = self.write("POST", "/api/v1/imports", {
            "upload_id": upload["upload_id"], "document_id": None, "metadata": metadata,
        })
        title = metadata["document"]["title"]

        def published():
            rows = self.read("/api/v1/documents")["items"]
            return next((r for r in rows if r["title"] == title and r.get("latest_version_id")), None)

        row = eventually(published, "imported K2 fixture did not publish", seconds=60)
        return {"document": row["document_id"], "version": row["latest_version_id"], "receipt": receipt}

    def configure_origins(self, mapped):
        return self.patch({
            "shell_origins": [{"origin": origin, "scope": scope, "reader_route_template": ROUTE}
                              for origin, scope in ((LOCAL, "local"), ("http://127.0.0.1:17426", "local"), (REMOTE, "remote"))],
            "network": {
                "renderer_pool": {"base_port": 23488, "count": 8},
                "renderer_mappings": [{"version_id": mapped, "origin": RENDERER,
                                       "upstream": "http://127.0.0.1:23480", "reassignable": False}],
            },
        })


def sample_pdf():
    objects = [
        b"<< /Type /Catalog /Pages 2 0 R >>",
        b"<< /Type /Pages /Count 1 /Kids [3 0 R] >>",
        b"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>",
    ]
    body = bytearray(b"%PDF-1.4\n")
    offsets = []
    for number, obj in enumerate(objects, 1):
        offsets.append(len(body))
        body.extend(f"{number} 0 obj\n".encode() + obj + b"\nendobj\n")
    start = len(body)
    body.extend(b"xref\n0 4\n0000000000 65535 f \n")
    body.extend("".join(f"{offset:010d} 00000 n \n" for offset in offsets).encode())
    body.extend(f"trailer\n<< /Size 4 /Root 1 0 R >>\nstartxref\n{start}\n%%EOF\n".encode())
    return bytes(body)


def sample_png():
    def chunk(kind, payload):
        return struct.pack(">I", len(payload)) + kind + payload + struct.pack(">I", zlib.crc32(kind + payload))

    header = struct.pack(">IIBBBBB", 1, 1, 8, 2, 0, 0, 0)
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", header) + chunk(b"IDAT", zlib.compress(b"\0\x26\x65\x9f")) + chunk(b"IEND", b"")
