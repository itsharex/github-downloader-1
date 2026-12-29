"""Run with an unlocked, Wi-Fi connected emulator: python3 tests/android_job_stop.py emulator-5554"""

import json
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import time

ROOT = Path(__file__).resolve().parents[1]
JOB = "1771"
# Only the disposable test package schedules a synthetic subscription. The
# system invokes the production onStartJob and onStopJob with real parameters.
SCHEDULE = """
                Handler(Looper.getMainLooper()).postDelayed({
                    val ticket = JSONObject().put("Automatic", true).put("Job", %s)
                        .put("ID", "test").put("Name", "test.apk").put("Generation", 1)
                        .put("Channel", "Test").put("Preparing", "Waiting").put("PauseLabel", "Pause")
                    check(schedule(ticket))
                }, 1500)
""" % JOB


def build(stage):
    for name in ("cmd", "internal", "locales", "assets", "resources", "scripts"):
        shutil.copytree(ROOT / name, stage / name)
    for name in ("go.mod", "go.sum"):
        shutil.copy(ROOT / name, stage)
    config = json.loads((ROOT / "mygo.json").read_text())
    package = config["android"]["identifier"] + ".jobtest"
    config["android"]["identifier"] = package
    (stage / "mygo.json").write_text(json.dumps(config))
    source = stage / "cmd/desktop/android/Transfers.kt"
    code = source.read_text()
    marker = "stoppedBeforeReady.clear()"
    if code.count(marker) != 1:
        raise RuntimeError("Cannot locate transfer startup")
    source.write_text(code.replace(marker, marker + SCHEDULE))
    subprocess.run(["sh", "scripts/build-android.sh"], cwd=stage, check=True)
    apk, = (stage / "build/android").glob("*.apk")
    return package, apk


def check(serial, package, apk):
    def adb(*args):
        return subprocess.check_output(["adb", "-s", serial, *args], text=True, timeout=60).strip()

    if f"package:{package}" in adb("shell", "pm", "list", "packages", package).splitlines():
        raise RuntimeError("The emulator already has this test package")
    if "Success" not in adb("install", "--no-incremental", apk):
        raise RuntimeError("Test package installation failed")
    try:
        adb("shell", "am", "start", "-W", "-n", package + "/dev.mygo.MyGoActivity")
        for _ in range(60):
            time.sleep(0.5)
            pid = adb("shell", "pidof", package)
            log = adb("logcat", "-d", "--pid", pid, "-s", "GitTrove:I")
            if f"notification job={JOB} " in log:
                break
        else:
            raise RuntimeError("Automatic job did not start")
        print(adb("shell", "cmd", "jobscheduler", "timeout", package, JOB))
        for _ in range(20):
            time.sleep(0.25)
            log = adb("logcat", "-d", "--pid", pid, "-s", "GitTrove:I", "AndroidRuntime:E")
            if f"end job={JOB} system=true" in log and adb("shell", "pidof", package) == pid:
                print(log)
                return
        raise RuntimeError(log)
    finally:
        adb("uninstall", package)


if __name__ == "__main__":
    if len(sys.argv) != 2 or not sys.argv[1].startswith("emulator-"):
        raise SystemExit(__doc__)
    with tempfile.TemporaryDirectory(prefix="gittrove-job-") as tmp:
        check(sys.argv[1], *build(Path(tmp)))
