"""Run on an isolated ARM64 emulator with adb root and swipe lock enabled.

python3 tests/android_lifecycle.py emulator-5554 screen
  Leave a package picker on the market tab and switch to Downloads. Use a
  stable page (e.g. paused transfer). Checks the actual surface across sleep.
python3 tests/android_lifecycle.py emulator-5554 recovery
  API 34+, auto checks enabled, one newly tracked app with no check yet.
  Start one large GitHub download. The test locks the emulator and kills
  only the test app process. Leave the emulator locked until the test exits.
"""

import json
from pathlib import Path
import re
import struct
import subprocess
import sys
import time

ROOT = Path(__file__).resolve().parents[1]
PACKAGE = json.loads((ROOT / "mygo.json").read_text())["android"]["identifier"]


def check(serial, mode):
    def adb(*args):
        return subprocess.check_output(["adb", "-s", serial, *args], timeout=20)

    def shell(cmd):
        return adb("shell", cmd).decode().strip()

    def page():
        if PACKAGE not in shell("dumpsys window | grep mCurrentFocus"):
            raise RuntimeError("The download window is not focused")
        # Sample coarse tiles so status bar, text antialiasing and clocks
        # cannot dominate the comparison. TalkBack alone misses stale surfaces.
        raw = adb("exec-out", "screencap")
        w, h, fmt = struct.unpack_from("<III", raw)
        if fmt != 1 or len(raw) < w * h * 4:
            raise RuntimeError("Expected RGBA_8888")
        pixels = raw[-w * h * 4:]
        sample = []
        for row in range(h // 12, h * 5 // 6, h // 64):
            for x in range(0, w - w // 8 + 1, w // 8):
                start = 4 * (row * w + x)
                tile = pixels[start:start + 4 * (w // 8):32]
                sample.append(sum(tile) / len(tile))
        return sample

    def query(sql):
        return shell(f"sqlite3 -readonly /data/user/0/{PACKAGE}/no_backup/transfer.db '{sql}'")

    pid = shell(f"pidof {PACKAGE}")
    if not pid.isdecimal() or int(pid) <= 1:
        raise RuntimeError("Expected one app process")
    if mode == "screen":
        before = page()
    else:
        if int(shell("getprop ro.build.version.sdk")) < 34:
            raise RuntimeError("Recovery requires UIDT")
        if not int(query("SELECT count(*) FROM library_entries")) or query("SELECT entry_id FROM mobile_checks"):
            raise RuntimeError("Need a fresh tracked app awaiting its first check")
        tasks = [json.loads(line) for line in query("SELECT payload FROM tasks").splitlines()]
        task, = [t for t in tasks if t["State"] == "Downloading" and t["Committed"] > 0]
    shell("input keyevent HOME; sleep 1; input keyevent SLEEP; sleep 2")
    if "showing=true" not in shell("dumpsys window policy"):
        raise RuntimeError("No keyguard")
    if mode == "screen":
        shell(f"input keyevent WAKEUP; sleep 0.5; wm dismiss-keyguard; am start -W -n {PACKAGE}/dev.mygo.MyGoActivity")
        time.sleep(1)
        after = page()
        delta = sum(abs(a-b) for a, b in zip(before, after, strict=True)) / len(before)
        if shell(f"pidof {PACKAGE}") != pid or delta > 5:
            raise RuntimeError(f"Page changed on resume, mean difference {delta:.2f}")
        print(f"Same process and visible page, mean difference {delta:.2f}")
        return

    if query("SELECT entry_id FROM mobile_checks"):
        raise RuntimeError("A foreground check ran before process loss")
    shell(f'test "$(pidof {PACKAGE})" = {pid} && kill -9 {pid}')
    deadline = time.monotonic() + 180
    while time.monotonic() < deadline:
        time.sleep(1)
        new = shell(f"pidof {PACKAGE} || true")
        if not new or new == pid:
            continue
        log = adb("logcat", "-d", "--pid", new, "-s", "GitTrove:I", "mygo:E").decode()
        if query("SELECT entry_id FROM mobile_checks"):
            raise RuntimeError("Headless restart triggered a library check")
        if f'task={task["ID"]} state=Completed ' in log:
            if ("showing=true" not in shell("dumpsys window policy") or
                    "ready activity=false" not in log or
                    not re.search(rf'authorized job={task["GrantJob"]} .*offset=[1-9]\d*', log) or
                    f'task={task["ID"]} host=release-assets.githubusercontent.com status=206' not in log):
                raise RuntimeError("Missing headless Range recovery")
            print(f"Recovered {task['ID']} in PID {new} with no library check")
            return
    raise RuntimeError("Download did not complete after process loss")


if __name__ == "__main__":
    if len(sys.argv) != 3 or not re.fullmatch(r"emulator-\d+", sys.argv[1]) or sys.argv[2] not in {"screen", "recovery"}:
        raise SystemExit(__doc__)
    check(*sys.argv[1:])
