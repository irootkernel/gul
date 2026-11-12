"""Serial local headed-browser functional facade; opt-in campaigns stay separate."""
import argparse
import json
import os
import pathlib
import subprocess
import sys

ROOT = pathlib.Path(__file__).resolve().parents[1]


def run_campaigns(campaigns, runner=subprocess.run, environment=None):
    env = dict(os.environ if environment is None else environment)
    for name in ("GUL_RUN_INSTALLED_PWA_TEST", "GUL_RUN_NATIVE_WAILS_TEST", "GUL_RUN_V2_CAMPAIGN",
                 "GUL_E2_DOLGORAE_EXECUTABLE", "GUL_E2_DOLGORAE_ARCHIVE", "GUL_E2_DOLGORAE_SOURCE"):
        env.pop(name, None)
    for campaign in campaigns:
        print("START " + campaign["script"], flush=True)
        runner([sys.executable, "-B", str(ROOT / campaign["script"])],
               cwd=ROOT, env=env, check=True)
        registered = ",".join(case["id"] for case in campaign["cases"])
        print("COMPLETED " + campaign["script"] + " (registered: " + registered + ")", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--list", action="store_true", help="show checked dispatch without executing a browser")
    args = parser.parse_args()
    checked = subprocess.run(["node", str(ROOT / "scripts/check-scenarios.mjs"), "--json"],
                             cwd=ROOT, capture_output=True, text=True, check=True)
    campaigns = json.loads(checked.stdout)
    if args.list:
        print(json.dumps(campaigns))
    else:
        run_campaigns(campaigns)


if __name__ == "__main__":
    main()
