"""Failure-only diagnostic artifact retention for Gul browser E2E harnesses.

On clean exit (no exception), 100% of temporary files are removed and zero
entries are written to the failure artifact root.

On failure (exception inside the context manager), sanitized diagnostic
artifacts are written under ``<failure_dir>/<run_id>/<sanitized_name>/``
(default ``/private/tmp/gul-test-failures``, overridable via
``GUL_TEST_FAILURE_DIR``) with ``0700`` directories and ``0600`` files:
  - excludes ``localhost.pem``, ``*.pem``, ``*.key``, carrier files, browser
    profile directories, and raw SQLite databases/sidecars;
  - writes non-sensitive SQLite summary JSON (``user_version``, migration
    versions, table row counts) using stdlib ``sqlite3`` read-only immutable URI;
  - redacts auth cookie/token/bearer headers in logs and text files;
  - prints exactly one ``FAILURE_ARTIFACTS=<path>`` line to stdout.
"""

from __future__ import annotations

from contextlib import contextmanager
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import sqlite3
import stat
import tempfile
from typing import Any, Iterator

DEFAULT_FAILURE_ROOT = "/private/tmp/gul-test-failures"
MAX_ARTIFACT_BYTES = 4 * 1024 * 1024
MAX_TOTAL_BYTES = 16 * 1024 * 1024
MAX_ARTIFACT_FILES = 128

_NON_SAFE_NAME = re.compile(r"[^a-zA-Z0-9._-]+")
_HEADER_REDACT = re.compile(
    r"(?im)^(\s*(?:authorization|cookie|set-cookie|x-gul-csrf|x-gul-desktop|"
    r"x-gul-setup|x-gul-native-host|x-gul-library-grant)\s*:\s*)(.+)$"
)
_BEARER_REDACT = re.compile(r"(?i)\bbearer\s+[a-z0-9._~+/=-]+")
_COOKIE_REDACT = re.compile(r"(__Host-gul-session=)[^;\s\"'&]+")
_CRED_KEYS = (
    r"cookie|set-cookie|authorization|x-gul-csrf|x-gul-desktop|"
    r"x-gul-setup|x-gul-native-host|x-gul-library-grant|"
    r"csrfToken|csrf_token|desktopCredential|desktop_credential|"
    r"setupCredential|setup_credential|capability"
)
_CRED_ARRAY_REDACT = re.compile(
    rf"(?i)([\"']?(?:{_CRED_KEYS})[\"']?\s*[:=]\s*\[)[^\]]*(\])"
)
_TOKEN_KV_REDACT = re.compile(
    rf"(?i)([\"']?(?:{_CRED_KEYS})[\"']?\s*[:=]\s*[\"']?)([^\"'\s,;\]\}}]+)"
)
_VALID_IDENT = re.compile(r"^[a-zA-Z_][a-zA-Z0-9_]*$")

_EXCLUDED_DIRS = frozenset({
    "browser",
    "browser-blocked",
    "profile",
    "browser-profile",
    "chrome-profile",
    "chromium-profile",
    "user-data-dir",
    "default",
    "cache",
    "code cache",
    "gpucache",
    "indexeddb",
    "local storage",
    "session storage",
    "service worker",
})
_SQLITE_SIDECARS = (
    ".sqlite-wal",
    ".sqlite-shm",
    ".sqlite-journal",
    ".sqlite3-wal",
    ".sqlite3-shm",
    ".sqlite3-journal",
    ".db-wal",
    ".db-shm",
    ".db-journal",
)
_BINARY_EXTS = (".png", ".jpg", ".jpeg", ".gif", ".webp", ".pdf", ".zip", ".gz")
_SQLITE_MAGIC = b"SQLite format 3\x00"

_DEFAULT_RUN_ID: str | None = None


def _sanitize_name(raw: str, fallback: str = "e2e") -> str:
    cleaned = _NON_SAFE_NAME.sub("_", raw).strip("._-")
    if not cleaned:
        return fallback
    return cleaned[:96]


def _default_run_id() -> str:
    global _DEFAULT_RUN_ID
    if _DEFAULT_RUN_ID is None:
        env = os.environ.get("GUL_TEST_RUN_ID", "").strip()
        if env:
            _DEFAULT_RUN_ID = _sanitize_name(env, "run")
        else:
            stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
            _DEFAULT_RUN_ID = f"{stamp}-{os.getpid()}-{secrets.token_hex(4)}"
    return _DEFAULT_RUN_ID


def _is_excluded_dir(name: str) -> bool:
    lower = name.lower()
    return lower in _EXCLUDED_DIRS or "carrier" in lower or "profile" in lower


def _is_browser_profile_dir(path: Path) -> bool:
    try:
        st = os.lstat(path / "Local State")
    except OSError:
        return False
    return stat.S_ISREG(st.st_mode)


def _is_log_filename(lower: str) -> bool:
    if lower.endswith(".log"):
        return True
    idx = lower.rfind(".log.")
    if idx < 0:
        return False
    suffix = lower[idx + 5 :]
    return bool(suffix) and suffix.isdigit()


def _is_excluded_secret_file(name: str) -> bool:
    lower = name.lower()
    if lower in {
        "localhost.pem",
        "cookies",
        "cookies-journal",
        "singletonlock",
        "core.json",
        "core.lock",
        "api-token",
    }:
        return True
    if lower.startswith((".gul-backup-", ".gul-state-")):
        return True
    if lower.endswith((".pem", ".key", ".p12", ".pfx")):
        return True
    if "carrier" in lower:
        return True
    return "token" in lower and not _is_log_filename(lower)


def _is_sqlite_sidecar(name: str) -> bool:
    return name.lower().endswith(_SQLITE_SIDECARS)


def _is_sqlite_db(name: str) -> bool:
    return name.lower().endswith((".sqlite", ".sqlite3", ".db"))


def _should_redact(name: str, data: bytes) -> bool:
    if name.lower().endswith(_BINARY_EXTS):
        return False
    return b"\x00" not in data


def redact_secrets(data: bytes) -> bytes:
    """Redact authentication cookies, bearer tokens, and Gul auth headers."""
    text = data.decode("utf-8", errors="replace")
    text = redact_text(text)
    return text.encode("utf-8")


def redact_text(text: str) -> str:
    """Redact authentication credentials from a text string."""
    text = _HEADER_REDACT.sub(r"\1[REDACTED]", text)
    text = _CRED_ARRAY_REDACT.sub(r'\1"[REDACTED]"\2', text)
    text = _BEARER_REDACT.sub("Bearer [REDACTED]", text)
    text = _COOKIE_REDACT.sub(r"\1[REDACTED]", text)
    text = _TOKEN_KV_REDACT.sub(r"\1[REDACTED]", text)
    return text


def _redact_value(value: Any) -> Any:
    if isinstance(value, str):
        return redact_text(value)
    if isinstance(value, list):
        return [_redact_value(item) for item in value]
    if isinstance(value, dict):
        return {k: _redact_value(v) for k, v in value.items()}
    return value


def _mkdir_private(path: Path) -> None:
    missing: list[Path] = []
    cur = path
    while not cur.exists():
        missing.append(cur)
        parent = cur.parent
        if parent == cur:
            break
        cur = parent
    for component in reversed(missing):
        component.mkdir(mode=0o700, exist_ok=True)
        os.chmod(component, 0o700)
    os.chmod(path, 0o700)


def _write_private(path: Path, data: bytes) -> None:
    _mkdir_private(path.parent)
    path.write_bytes(data)
    os.chmod(path, 0o600)


def _read_bounded(path: Path, limit: int = MAX_ARTIFACT_BYTES) -> tuple[bytes, bool]:
    with path.open("rb") as fh:
        data = fh.read(limit + 1)
    if len(data) > limit:
        return data[:limit] + b"\n...[truncated]...\n", True
    return data, False


def _summarize_sqlite(path: Path, rel: str) -> dict[str, Any]:
    summary: dict[str, Any] = {
        "file": rel,
        "size_bytes": path.stat().st_size,
        "inspection": "unavailable",
    }
    try:
        wal_st = os.lstat(f"{path}-wal")
        if stat.S_ISREG(wal_st.st_mode) and wal_st.st_size > 0:
            summary["wal_present"] = True
            summary["stale_risk"] = "non-empty WAL ignored by immutable=1"
    except OSError:
        pass
    uri = f"file:{path}?mode=ro&immutable=1"
    try:
        conn = sqlite3.connect(uri, uri=True, timeout=2.0)
    except sqlite3.Error:
        return summary
    try:
        row = conn.execute("PRAGMA user_version;").fetchone()
        if row is not None:
            summary["user_version"] = int(row[0])
            summary["inspection"] = "ok"
        try:
            migrations = conn.execute(
                "SELECT version FROM schema_migrations ORDER BY version;"
            ).fetchall()
            summary["migrations"] = [int(r[0]) for r in migrations]
        except sqlite3.Error:
            pass
        try:
            tables = conn.execute(
                "SELECT name FROM sqlite_master WHERE type='table' "
                "AND name NOT LIKE 'sqlite_%' ORDER BY name;"
            ).fetchall()
            counts: dict[str, int] = {}
            for (tbl,) in tables:
                if _VALID_IDENT.match(tbl):
                    cnt_row = conn.execute(f'SELECT COUNT(*) FROM "{tbl}";').fetchone()
                    if cnt_row is not None:
                        counts[tbl] = int(cnt_row[0])
            if counts:
                summary["table_row_counts"] = counts
        except sqlite3.Error:
            pass
    except sqlite3.Error:
        return summary
    finally:
        conn.close()
    return summary


class ArtifactSession:
    """Tracks temporary paths and browser diagnostics for one E2E campaign."""

    def __init__(self, name: str, work_dir: Path, failure_dir: str | None = None, run_id: str | None = None) -> None:
        self.name = name
        self.dir = work_dir
        self._failure_dir = failure_dir
        self._run_id = run_id
        self._extra_paths: list[Path] = []
        self._console: list[dict[str, str]] = []
        self._http_rejections: list[dict[str, Any]] = []
        self._last_url: str | None = None
        self._dom_html: str | None = None
        self._screenshot_bytes: bytes | None = None

    def add_path(self, path: str | os.PathLike[str]) -> None:
        self._extra_paths.append(Path(path))

    def record_url(self, url: str) -> None:
        self._last_url = url

    def record_console(self, level: str, text: str) -> None:
        self._console.append({"level": level, "text": text})

    def record_http_rejection(self, method: str, url: str, status: int, reason: str = "") -> None:
        self._http_rejections.append({
            "method": method,
            "url": url,
            "status": status,
            "reason": reason,
        })

    def record_dom(self, html: str) -> None:
        self._dom_html = html

    def record_screenshot(self, data_or_path: bytes | str | os.PathLike[str]) -> None:
        if isinstance(data_or_path, (bytes, bytearray)):
            self._screenshot_bytes = bytes(data_or_path)
        else:
            p = Path(data_or_path)
            try:
                st = os.lstat(p)
                if stat.S_ISREG(st.st_mode):
                    self._screenshot_bytes, _ = _read_bounded(p)
            except OSError:
                pass

    def capture_page(self, page: Any) -> None:
        """Best-effort Playwright page capture on failure."""
        try:
            self._last_url = str(page.url)
        except Exception:
            pass
        try:
            self._dom_html = page.content()
        except Exception:
            pass
        try:
            self._screenshot_bytes = page.screenshot(full_page=True)
        except Exception:
            pass

    def _retain(self, exc: BaseException) -> Path:
        root_str = (self._failure_dir or os.environ.get("GUL_TEST_FAILURE_DIR") or "").strip()
        root = Path(root_str) if root_str else Path(DEFAULT_FAILURE_ROOT)
        run_id = _sanitize_name(self._run_id, "run") if self._run_id else _default_run_id()
        dest = root / run_id / _sanitize_name(self.name, "e2e")
        _mkdir_private(dest)

        retained: list[str] = []
        sqlite_summaries: list[dict[str, Any]] = []
        excluded_count = 0
        skipped_count = 0
        truncated_count = 0
        total_bytes = 0
        seen: set[str] = set()

        def record_sqlite(src: Path, rel: str) -> None:
            nonlocal excluded_count
            excluded_count += 1
            try:
                summary = _summarize_sqlite(src, rel)
            except OSError:
                summary = {"file": rel, "inspection": "unavailable"}
            sqlite_summaries.append(summary)
            out_rel = f"{rel}.summary.json"
            _write_private(dest / out_rel, (json.dumps(summary, indent=2) + "\n").encode("utf-8"))
            retained.append(out_rel)

        def handle_file(src: Path, rel: str) -> None:
            nonlocal excluded_count, skipped_count, truncated_count, total_bytes
            try:
                st = os.lstat(src)
            except OSError:
                skipped_count += 1
                return
            if stat.S_ISLNK(st.st_mode):
                excluded_count += 1
                return
            if not stat.S_ISREG(st.st_mode):
                skipped_count += 1
                return
            base = src.name
            if _is_excluded_secret_file(base) or _is_sqlite_sidecar(base):
                excluded_count += 1
                return
            if _is_sqlite_db(base):
                record_sqlite(src, rel)
                return
            if len(retained) >= MAX_ARTIFACT_FILES or total_bytes >= MAX_TOTAL_BYTES:
                skipped_count += 1
                return
            try:
                raw, was_truncated = _read_bounded(src)
            except OSError:
                skipped_count += 1
                return
            if raw.startswith(_SQLITE_MAGIC):
                record_sqlite(src, rel)
                return
            if b"PRIVATE KEY" in raw:
                excluded_count += 1
                return
            if was_truncated:
                truncated_count += 1
            out_rel = rel.replace("\\", "/")
            if out_rel in seen:
                out_rel = f"{_sanitize_name(src.parent.name, 'dir')}/{out_rel}"
            seen.add(out_rel)
            if _should_redact(base, raw):
                raw = redact_secrets(raw)
            try:
                _write_private(dest / out_rel, raw)
            except OSError:
                skipped_count += 1
                return
            total_bytes += len(raw)
            retained.append(out_rel)

        def collect_path(p: Path) -> None:
            nonlocal excluded_count, skipped_count
            try:
                st = os.lstat(p)
            except OSError:
                return
            if stat.S_ISLNK(st.st_mode):
                excluded_count += 1
                return
            if stat.S_ISREG(st.st_mode):
                handle_file(p, p.name)
                return
            if not stat.S_ISDIR(st.st_mode):
                skipped_count += 1
                return
            if _is_excluded_dir(p.name) or _is_browser_profile_dir(p):
                excluded_count += 1
                return
            for dirpath, dirnames, filenames in os.walk(p, followlinks=False):
                current = Path(dirpath)
                kept_dirs: list[str] = []
                for d in sorted(dirnames):
                    full_d = current / d
                    try:
                        d_st = os.lstat(full_d)
                    except OSError:
                        skipped_count += 1
                        continue
                    if stat.S_ISLNK(d_st.st_mode) or _is_excluded_dir(d) or _is_browser_profile_dir(full_d):
                        excluded_count += 1
                    elif not stat.S_ISDIR(d_st.st_mode):
                        skipped_count += 1
                    else:
                        kept_dirs.append(d)
                dirnames[:] = kept_dirs
                for fname in sorted(filenames):
                    full_f = current / fname
                    rel = full_f.relative_to(p).as_posix()
                    handle_file(full_f, rel)

        collect_path(self.dir)
        for extra in self._extra_paths:
            collect_path(extra)

        if self._last_url is not None:
            _write_private(dest / "last_url.txt", (redact_text(self._last_url) + "\n").encode("utf-8"))
            retained.append("last_url.txt")
        if self._console:
            raw = (json.dumps(_redact_value(self._console), indent=2) + "\n").encode("utf-8")
            _write_private(dest / "console.json", raw)
            retained.append("console.json")
        if self._http_rejections:
            raw = (json.dumps(_redact_value(self._http_rejections), indent=2) + "\n").encode("utf-8")
            _write_private(dest / "http_rejections.json", raw)
            retained.append("http_rejections.json")
        if self._dom_html is not None:
            _write_private(dest / "dom.html", redact_secrets(self._dom_html.encode("utf-8")))
            retained.append("dom.html")
        if self._screenshot_bytes is not None:
            _write_private(dest / "screenshot.png", self._screenshot_bytes)
            retained.append("screenshot.png")

        summary_doc = {
            "name": self.name,
            "error_type": type(exc).__name__,
            "error": redact_text(str(exc)),
            "timestamp": datetime.now(timezone.utc).isoformat(),
            "retained_files": sorted(retained),
            "sqlite_summaries": sqlite_summaries,
            "excluded_count": excluded_count,
            "skipped_count": skipped_count,
            "truncated_count": truncated_count,
        }
        _write_private(dest / "summary.json", (json.dumps(summary_doc, indent=2) + "\n").encode("utf-8"))
        print(f"FAILURE_ARTIFACTS={dest}", flush=True)
        return dest


@contextmanager
def failure_artifacts(
    name: str,
    *,
    prefix: str = "gul-e2e-",
    failure_dir: str | None = None,
    run_id: str | None = None,
) -> Iterator[ArtifactSession]:
    """Provide a short 0700 temp directory with failure-only redacted retention."""
    raw_dir = tempfile.mkdtemp(prefix=prefix, dir="/tmp")
    os.chmod(raw_dir, 0o700)
    work_dir = Path(os.path.realpath(raw_dir))
    session = ArtifactSession(name, work_dir, failure_dir=failure_dir, run_id=run_id)
    try:
        yield session
    except BaseException as exc:
        try:
            session._retain(exc)
        except Exception:
            pass
        raise
    finally:
        shutil.rmtree(work_dir, ignore_errors=True)
