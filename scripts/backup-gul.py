#!/usr/bin/env python3
"""Back up private Gul/provider data; restore only Gul data to a new directory."""

import argparse
import errno
from datetime import datetime, timezone
import hashlib
import json
import os
from pathlib import Path
import shutil
import stat
import subprocess
import sys
import tempfile


SQLITE = "/usr/bin/sqlite3"
SCHEMA = "gul.backup/v1"


def directory(path):
    path = Path(path)
    if not path.is_absolute():
        raise ValueError("paths must be absolute")
    try:
        info = path.lstat()
    except FileNotFoundError:
        raise ValueError("a required directory is missing; check the explicit path arguments") from None
    if not stat.S_ISDIR(info.st_mode) or info.st_uid != os.getuid():
        raise ValueError("directory must be owned by the current user and not a symlink")
    if info.st_mode & 0o022:
        raise ValueError("directory must not be writable by another user")
    return path.resolve()


def private_directory(path):
    path = directory(path)
    if stat.S_IMODE(path.stat().st_mode) != 0o700:
        raise ValueError("backup and restore directories must have mode 0700")
    return path


def digest(path):
    with path.open("rb") as stream:
        value = hashlib.sha256()
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            value.update(chunk)
        return value.hexdigest()


def identity(info):
    return (info.st_dev, info.st_ino, info.st_size, info.st_mtime_ns,
            stat.S_IMODE(info.st_mode), info.st_uid)


def inventory(root):
    entries = {}
    def fail(error):
        raise error

    for parent, dirs, files in os.walk(root, followlinks=False, onerror=fail):
        for name in sorted(dirs + files):
            path = Path(parent) / name
            info = path.lstat()
            if info.st_uid != os.getuid():
                raise ValueError("source contains a foreign-owned entry")
            if not (stat.S_ISDIR(info.st_mode) or stat.S_ISREG(info.st_mode)
                    or stat.S_ISSOCK(info.st_mode)):
                raise ValueError("source contains a symlink or unsupported file type")
            entries[path.relative_to(root).as_posix()] = info
    return entries


def copy_file(source, target, before):
    descriptor = os.open(source, os.O_RDONLY | os.O_NOFOLLOW)
    with os.fdopen(descriptor, "rb") as stream:
        if identity(os.fstat(stream.fileno())) != identity(before):
            raise ValueError("source changed before copying")
        with target.open("xb") as output:
            shutil.copyfileobj(stream, output)
            output.flush()
            os.fsync(output.fileno())
        if identity(os.fstat(stream.fileno())) != identity(before):
            raise ValueError("source changed while copying")


def sqlite_backup(source, target):
    # SQLite may create WAL/SHM even with -readonly. Open only an owned copy.
    with tempfile.TemporaryDirectory(prefix="sqlite-", dir=target.parent) as scratch:
        local = Path(scratch) / "database.sqlite"
        for suffix in ("", "-wal", "-journal"):
            original = Path(str(source) + suffix)
            if original.exists():
                copy_file(original, Path(str(local) + suffix), original.lstat())
        sqlite_snapshot(local, target)


def sqlite_snapshot(source, target):
    if not os.access(SQLITE, os.X_OK):
        raise ValueError("native /usr/bin/sqlite3 is required")
    # Source lives in our private SQLite scratch directory. Dot commands never
    # receive a user-supplied filename: their quoting differs from JSON quoting.
    snapshot = source.parent / "snapshot.sqlite"
    environment = {"HOME": str(source.parent), "XDG_CONFIG_HOME": str(source.parent),
                   "TMPDIR": str(source.parent), "PATH": "/usr/bin:/bin"}
    result = subprocess.run([SQLITE, "-init", "/dev/null", str(source), ".backup snapshot.sqlite"],
                            cwd=source.parent, env=environment, capture_output=True)
    if result.returncode:
        raise ValueError("SQLite backup failed; source data was not opened by Gul")
    if not snapshot.is_file() or snapshot.is_symlink():
        raise ValueError("SQLite backup did not produce a regular snapshot")
    with snapshot.open("rb") as stream:
        if stream.read(16) != b"SQLite format 3\x00":
            raise ValueError("SQLite backup did not produce a database")
    check = subprocess.run([SQLITE, "-init", "/dev/null", str(snapshot), "PRAGMA journal_mode=DELETE; PRAGMA quick_check;"],
                           cwd=source.parent, env=environment, capture_output=True)
    if check.returncode or [line.strip() for line in check.stdout.splitlines()] != [b"delete", b"ok"]:
        raise ValueError("SQLite backup integrity check failed")
    copy_file(snapshot, target, snapshot.lstat())


def require_gul_database(source, entries):
    info = entries.get("gul.sqlite")
    if info is None or not stat.S_ISREG(info.st_mode):
        raise ValueError("required Gul database must be a regular file")
    descriptor = os.open(source / "gul.sqlite", os.O_RDONLY | os.O_NOFOLLOW)
    with os.fdopen(descriptor, "rb") as stream:
        if identity(os.fstat(stream.fileno())) != identity(info):
            raise ValueError("required Gul database changed before checking")
        if stream.read(16) != b"SQLite format 3\x00":
            raise ValueError("required Gul database has a damaged SQLite header")


def copy_tree(source, target, *, gul=False, create=True):
    before = inventory(source)
    if gul:
        require_gul_database(source, before)
    if create:
        target.mkdir(mode=0o700)
    omitted = []
    databases = set()
    for relative, info in before.items():
        if stat.S_ISREG(info.st_mode):
            descriptor = os.open(source / relative, os.O_RDONLY | os.O_NOFOLLOW)
            with os.fdopen(descriptor, "rb") as stream:
                if stream.read(16) == b"SQLite format 3\x00":
                    databases.add(relative)
    exclusions = {name + suffix for name in databases for suffix in ("-wal", "-shm", "-journal")}
    if gul:
        exclusions.update(("core.json", "core.lock"))
    for relative, info in sorted(before.items()):
        if relative in exclusions or stat.S_ISSOCK(info.st_mode):
            omitted.append(relative)
            continue
        output = target / relative
        if stat.S_ISDIR(info.st_mode):
            output.mkdir(mode=0o700)
        elif relative in databases:
            sqlite_backup(source / relative, output)
            os.chmod(output, 0o600)
        else:
            copy_file(source / relative, output, info)
    after = inventory(source)
    if before.keys() != after.keys():
        raise ValueError("source entries changed during backup; take the backup while idle")
    for relative, info in before.items():
        if relative in exclusions or stat.S_ISSOCK(info.st_mode):
            continue
        if stat.S_ISDIR(info.st_mode):
            if (info.st_dev, info.st_ino) != (after[relative].st_dev, after[relative].st_ino):
                raise ValueError("source identity changed during backup")
        elif identity(info) != identity(after[relative]):
            raise ValueError("source changed during backup; take the backup while idle")
    return omitted


def source_signature(root):
    # Require a stable idle window across all paired sources, not just each copy.
    info = root.lstat()
    result = {"": (info.st_dev, info.st_ino, stat.S_IMODE(info.st_mode), info.st_uid)}
    for relative, info in inventory(root).items():
        if stat.S_ISREG(info.st_mode):
            result[relative] = (identity(info), digest(root / relative))
        elif not stat.S_ISSOCK(info.st_mode):
            result[relative] = (info.st_dev, info.st_ino, stat.S_IMODE(info.st_mode), info.st_uid)
    return result


def file_manifest(root):
    result = []
    for relative, info in sorted(inventory(root).items()):
        if stat.S_ISREG(info.st_mode):
            result.append({"path": relative, "sha256": digest(root / relative),
                           "size": info.st_size, "mode": stat.S_IMODE(info.st_mode),
                           "owner": info.st_uid})
    return result


def write_json(path, value):
    with path.open("x", encoding="utf-8") as stream:
        json.dump(value, stream, ensure_ascii=False, indent=2)
        stream.write("\n")
        stream.flush()
        os.fsync(stream.fileno())


def carrier_manifest(root):
    return [dict(entry, controller_id=Path(entry["path"]).stem)
            for entry in file_manifest(root)] if root.is_dir() else []


def backup(args):
    if not os.access(SQLITE, os.X_OK):
        raise ValueError("native /usr/bin/sqlite3 is required")
    data = private_directory(args.data_directory)
    provider = directory(directory(args.provider_home) / ".dolgorae")
    roots = [directory(root) for root in args.workspace_root]
    sources = [data, provider] + [directory(root / ".dolgorae") for root in roots]
    if len(set(sources)) != len(sources):
        raise ValueError("backup sources must be distinct")
    parent = private_directory(args.destination)
    for source in sources:
        if parent == source or source in parent.parents or parent in source.parents:
            raise ValueError("backup destination must not overlap a source")
    signatures = [source_signature(source) for source in sources]
    carriers = provider / "controller-carriers/gul"
    carrier_entries = carrier_manifest(carriers)
    if any(entry["mode"] != 0o600 or entry["owner"] != os.getuid() for entry in carrier_entries):
        raise ValueError("carrier must be current-user-owned with mode 0600")
    # Reserve the package exclusively. Failure leaves no apparently valid package.
    name = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%S.%fZ")
    package = parent / name
    package.mkdir(mode=0o700)
    try:
        omitted = {"gul": copy_tree(data, package / "gul", gul=True),
                   "provider": copy_tree(provider, package / "provider")}
        (package / "workspaces").mkdir(mode=0o700)
        for index, source in enumerate(sources[2:]):
            key = "workspaces/" + str(index)
            omitted[key] = copy_tree(source, package / key)
        copied_carriers = package / "provider/controller-carriers/gul"
        if carrier_entries != carrier_manifest(copied_carriers):
            raise ValueError("carrier identity, permissions or contents changed during backup")
        for entry in carrier_entries:
            copied = package / "provider/controller-carriers/gul" / entry["path"]
            if entry["sha256"] != digest(copied):
                raise ValueError("carrier changed during backup")
        if signatures != [source_signature(source) for source in sources]:
            raise ValueError("paired sources changed during backup; take the backup while idle")
        write_json(package / "carriers.json", carrier_entries)
        manifest = {"schema": SCHEMA, "created_at": name,
                    "workspace_roots": [str(root) for root in roots],
                    "provider_restore": "disaster-recovery-only",
                    "omitted_ephemeral": omitted, "files": file_manifest(package)}
        write_json(package / "manifest.json", manifest)
        write_json(package / "manifest.sha256.json", {"sha256": digest(package / "manifest.json")})
        verify(package)
    except BaseException:
        shutil.rmtree(package)
        raise
    print(package)


def verify(path):
    root = private_directory(path)
    for name in ("manifest.json", "manifest.sha256.json"):
        info = (root / name).lstat()
        if not stat.S_ISREG(info.st_mode):
            raise ValueError("backup metadata must be a regular file")
        if info.st_uid != os.getuid():
            raise ValueError("backup metadata must belong to the current user")
        if stat.S_IMODE(info.st_mode) != 0o600:
            raise ValueError("backup metadata must have mode 0600")
    seal = json.loads((root / "manifest.sha256.json").read_text())
    if seal != {"sha256": digest(root / "manifest.json")}:
        raise ValueError("backup manifest checksum mismatch")
    manifest = json.loads((root / "manifest.json").read_text())
    if not isinstance(manifest, dict) or manifest.get("schema") != SCHEMA or manifest.get("provider_restore") != "disaster-recovery-only":
        raise ValueError("unsupported backup manifest")
    entries = inventory(root)
    for relative, info in entries.items():
        if stat.S_ISDIR(info.st_mode) and stat.S_IMODE(info.st_mode) != 0o700:
            raise ValueError("backup directories must have mode 0700")
        if stat.S_ISSOCK(info.st_mode):
            raise ValueError("backup must not contain sockets")
    actual = [entry for entry in file_manifest(root)
              if entry["path"] not in ("manifest.json", "manifest.sha256.json")]
    if manifest.get("files") != actual:
        raise ValueError("backup content, permissions or ownership mismatch")
    gul = private_directory(root / "gul")
    require_gul_database(gul, inventory(gul))
    carriers = json.loads((root / "carriers.json").read_text())
    copied_carriers = root / "provider/controller-carriers/gul"
    if carriers != carrier_manifest(copied_carriers):
        raise ValueError("carrier manifest mismatch")
    return root


def restore(args):
    package = verify(args.backup)
    source = package / "gul"
    destination = Path(args.destination)
    if not destination.is_absolute() or destination.name in ("", ".", ".."):
        raise ValueError("restore destination must name a new absolute directory")
    parent = private_directory(destination.parent)
    destination = parent / destination.name
    if package == destination or package in destination.parents or destination in package.parents:
        raise ValueError("restore destination must not overlap the backup")
    if destination.exists() or destination.is_symlink():
        raise ValueError("restore never replaces an existing directory")
    destination.mkdir(mode=0o700)
    try:
        copy_tree(source, destination, gul=True, create=False)
        verify(package)
    except BaseException:
        if destination.is_dir() and not destination.is_symlink():
            shutil.rmtree(destination)
        raise
    print(destination)


def main():
    if sys.version_info < (3, 10):
        raise ValueError("Python 3.10 or newer is required")
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    take = commands.add_parser("backup", help="take an approved paired backup")
    take.add_argument("--data-directory", required=True)
    take.add_argument("--provider-home", required=True)
    take.add_argument("--workspace-root", action="append", required=True)
    take.add_argument("--destination", required=True, help="existing mode-0700 backup parent")
    check = commands.add_parser("verify", help="verify a backup without opening live data")
    check.add_argument("--backup", required=True)
    recover = commands.add_parser("restore-data", help="restore only Gul data to a new scratch directory")
    recover.add_argument("--backup", required=True)
    recover.add_argument("--destination", required=True)
    args = parser.parse_args()
    if args.command == "backup":
        backup(args)
    elif args.command == "verify":
        verify(args.backup)
        print("Backup manifest, files and carriers verified.")
    else:
        restore(args)


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        # Source paths and SQLite/provider diagnostics stay out of terminal logs.
        message = "filesystem or SQLite operation failed"
        if isinstance(error, ValueError):
            message = str(error)
        elif isinstance(error, OSError) and error.errno in (errno.EACCES, errno.EPERM):
            message = "permission denied; check source and destination access"
        elif isinstance(error, OSError) and error.errno == errno.ENOSPC:
            message = "destination storage is full; use a backup parent with sufficient space"
        print("Gul backup failed: " + message, file=sys.stderr)
        sys.exit(1)
