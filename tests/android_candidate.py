"""Local M2 checks. Use a separately recorded certificate fingerprint and prior build code."""
import argparse
import hashlib
import json
from pathlib import Path
import subprocess
import xml.etree.ElementTree as ET
import zipfile

from android_page_size import CONFIG, check

ANDROID = "{http://schemas.android.com/apk/res/android}"
PERMISSIONS = {"INTERNET", "ACCESS_NETWORK_STATE", "POST_NOTIFICATIONS", "REQUEST_INSTALL_PACKAGES",
               "RUN_USER_INITIATED_JOBS", "FOREGROUND_SERVICE_DATA_SYNC", "FOREGROUND_SERVICE"}


def require(ok, why):
    if not ok:
        raise SystemExit(why)


def inspect(apk, package, code, version, abis, certificate):
    signed = subprocess.check_output(["apksigner", "verify", "--verbose", "--print-certs", apk], text=True)
    signers = [line.split(": ")[-1] for line in signed.splitlines() if "certificate SHA-256 digest:" in line]
    require(signers == [certificate] and "Verified using v2 scheme (APK Signature Scheme v2): true" in signed,
            "unexpected signing certificate or missing v2 signature")
    root = ET.fromstring(subprocess.check_output(["apkanalyzer", "manifest", "print", apk]))
    require(root.get("package") == package and root.get(ANDROID + "versionName") == version and
            root.get(ANDROID + "versionCode") == str(code), "unexpected identity or version")
    sdk = root.find("uses-sdk")
    require(sdk.get(ANDROID + "minSdkVersion") == "29" and sdk.get(ANDROID + "targetSdkVersion") == "36", "SDK mismatch")
    perms = {e.get(ANDROID + "name") for e in root.findall("uses-permission")}
    expected = {"android.permission." + name for name in PERMISSIONS}
    expected.add(package + ".DYNAMIC_RECEIVER_NOT_EXPORTED_PERMISSION")
    require(perms == expected, "unexpected manifest permissions")
    components = {e.get(ANDROID + "name"): e for tag in ("service", "receiver")
                  for e in root.findall("application/" + tag)}
    for name in ("TransferJob", "TransferService", "TransferPause", "InstallResult"):
        require(components["dev.mygo." + name].get(ANDROID + "exported") == "false", name)
    require(components["dev.mygo.TransferJob"].get(ANDROID + "permission") ==
            "android.permission.BIND_JOB_SERVICE", "job binding")
    require(components["dev.mygo.TransferService"].get(ANDROID + "foregroundServiceType") in
            ("dataSync", "0x1"), "service type")
    with zipfile.ZipFile(apk) as z:
        found = {name.split("/")[1] for name in z.namelist() if name.startswith("lib/") and name.endswith(".so")}
        require(set(abis) == found, "unexpected ABI")


def verify_set(directory, version, slug, tag, previous=None):
    """Check the combined local directory after the desktop signature checks."""
    checks = (directory / "SHA256SUMS").read_bytes()
    files = {f.name for f in directory.iterdir() if f.name != "SHA256SUMS"}
    listed = {}
    for line in checks.decode().splitlines():
        digest, name = line.split("  ", 1)
        require(name in files and name not in listed, "invalid checksum entry")
        require(hashlib.sha256((directory / name).read_bytes()).hexdigest() == digest, "file changed")
        listed[name] = digest
    require(set(listed) == files and tag == "v" + version, "incomplete checksums or tag mismatch")
    require([name for name in files if name.endswith(".apk")] == [f"{slug}-{version}.apk"], "APK set")
    require({f"{slug}-{version}.dmg", f"{slug}-setup-{version}-amd64.exe",
             f"{slug}-{version}-windows-amd64.zip"}.issubset(files), "desktop installers")
    for target in ("windows-amd64", "darwin-universal"):
        require(f"{slug}-cli-{version}-{target}.zip" in files, "CLI archive")
        manifest = f"update-{target}.json"
        require(manifest in files, "missing desktop manifest")
        data = {key.lower(): value for key, value in json.loads((directory / manifest).read_bytes()).items()}
        archive = f"{slug}-{version}-{target}.tar.gz"
        require(data["version"] == version and archive in files and data["url"].endswith(f"/{tag}/{archive}")
                and data["size"] == (directory / archive).stat().st_size, "desktop update mismatch")
    if previous is not None:
        require(checks == previous, "published release changed")
    return checks


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("apk", type=Path)
    parser.add_argument("seed", type=Path)
    parser.add_argument("--config", type=Path, default=CONFIG)
    parser.add_argument("--certificate", required=True)
    parser.add_argument("--previous-code", required=True, type=int)
    parser.add_argument("--package", required=True)
    parser.add_argument("--bundle", type=Path)
    parser.add_argument("--published-sums", type=Path)
    args = parser.parse_args()
    config = json.loads(args.config.read_text())
    android = config["android"]
    require(android["identifier"] == args.package and android["versionCode"] > args.previous_code,
            "package mismatch or non-increasing build code")
    require(android.get("keystore") and android.get("keyAlias"), "missing candidate signing configuration")
    inspect(args.apk, args.package, android["versionCode"], config["version"], android["abis"], args.certificate)
    check(args.apk, args.seed.read_bytes())
    if args.bundle:
        require(args.apk.samefile(args.bundle / (config["slug"] + "-" + config["version"] + ".apk")),
                "verified APK must be in the bundle")
        verify_set(args.bundle, config["version"], config["slug"], "v" + config["version"],
                   args.published_sums.read_bytes() if args.published_sums else None)
    elif args.published_sums:
        parser.error("--published-sums requires --bundle")
    print(args.package, config["version"], android["versionCode"], args.certificate)
