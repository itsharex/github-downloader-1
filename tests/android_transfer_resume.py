"""Run on an isolated emulator with the app open, Wi-Fi and mobile data on.

python3 tests/android_transfer_resume.py emulator-5554

Start or resume one large official GitHub asset when prompted. Leave Wi-Fi-only
off. The test disconnects Wi-Fi, requires automatic continuation on cellular,
and restores Wi-Fi. No package installation, job forcing or task taps.
"""

import json
from pathlib import Path
import re
import subprocess
import sys
import time


def check(serial):
    def adb(*args):
        return subprocess.check_output(["adb", "-s", serial, *args], text=True, timeout=15).strip()

    for setting in ("wifi_on", "mobile_data"):
        if adb("shell", "settings", "get", "global", setting) != "1":
            raise RuntimeError(__doc__)
    root = Path(__file__).resolve().parents[1]
    package = json.loads((root / "mygo.json").read_text())["android"]["identifier"]
    pid = adb("shell", "pidof", package)
    start = adb("shell", "date", "'+%m-%d %H:%M:%S.%3N'")

    def wait(pattern, timeout=90):
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            log = adb("logcat", "-d", "-T", start, "--pid", pid, "-s", "GitTrove:I", "mygo:E")
            match = re.search(pattern, log, re.DOTALL)
            if match:
                return match.groups()
            time.sleep(0.4)
        raise RuntimeError(f"Timeout waiting for {pattern}")

    print("Start or resume one large GitHub download now.", flush=True)
    job, initial, task = wait(
        r"path job=(\d+) [^\n]*assigned=Link\([^\n]*wifi=true.*?"
        r"authorized job=\1 [^\n]*offset=(\d+).*?"
        r"route task=(\w+) host=release-assets\.githubusercontent\.com status=20[06] ")
    time.sleep(1)
    try:
        adb("shell", "svc", "wifi", "disable")
        (offset,) = wait(rf"job={job} task={task} state=Paused bytes=(\d+) ")
        if int(offset) <= int(initial):
            raise RuntimeError(f"No progress on Wi-Fi at offset {offset}")
        # The new path and the final checkpoint can arrive in either order.
        # Require both before the same job resumes on the cellular epoch.
        epoch, cell = wait(
            rf"path job={job} epoch=(\d+) [^\n]*assigned=Link\(network=(\d+),[^\n]*cellular=true")
        size, digest = wait(
            rf"job={job} task={task} state=Paused bytes={offset} .*?"
            rf"authorized job={job} [^\n]*epoch={epoch} offset={offset}\b.*?"
            rf"route task={task} host=release-assets\.githubusercontent\.com status=206 .*?"
            rf"job={job} task={task} state=Completed bytes=(\d+) sha256=([a-f0-9]{{64}})", 180)
        if int(size) <= int(offset):
            raise RuntimeError("No progress on cellular")
        print(f"job={job} cellular={cell} task={task} offsets={initial}->{offset}->{size} sha256={digest}")
    finally:
        adb("shell", "svc", "wifi", "enable")


if __name__ == "__main__":
    if len(sys.argv) != 2 or not re.fullmatch(r"emulator-\d+", sys.argv[1]):
        raise SystemExit(__doc__)
    check(sys.argv[1])
