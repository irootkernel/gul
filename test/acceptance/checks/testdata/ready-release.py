"""Publish a Gaori check's process identity, then wait for release."""

import json
import os
from pathlib import Path
import sys
import time


def main(root):
    deadline = time.monotonic() + 30
    pid, pgid = os.getpid(), os.getpgrp()
    if pid != pgid or not root.is_dir():
        return 1

    pending = root / "ready.tmp"
    try:
        pending.write_text(json.dumps({"pid": pid, "pgid": pgid}), encoding="ascii")
        pending.replace(root / "ready")
    except FileNotFoundError:
        return 1

    while root.is_dir() and time.monotonic() < deadline:
        if (root / "release").is_file():
            return 0
        time.sleep(0.02)
    return 1


if __name__ == "__main__":
    sys.exit(main(Path(sys.argv[1])))
