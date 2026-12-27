"""A61: verify the complete multi-ABI APK produced by mygo build -platform android."""

import json
import subprocess
import sys
import tempfile
import zipfile
from pathlib import Path

PAGE_SIZE = 16 * 1024
CONFIG = Path(__file__).resolve().parents[1] / "mygo.json"


def check(apk, seed=None):
    abis = json.loads(CONFIG.read_text())["android"]["abis"]
    required = {f"lib/{abi}/libmygoapp.so" for abi in abis}
    with zipfile.ZipFile(apk) as archive, tempfile.TemporaryDirectory() as tmp:
        missing = required.difference(archive.namelist())
        if not required or missing:
            raise SystemExit(f"missing native libraries: {sorted(missing)}")
        library = Path(tmp) / "native.so"
        for entry in archive.infolist():
            name = entry.filename
            if not name.startswith("lib/") or not name.endswith(".so"):
                continue
            library.write_bytes(archive.read(entry))
            if seed and name in required and seed not in library.read_bytes():
                raise SystemExit(f"{name}: bundled market does not match validated snapshot")
            headers = subprocess.check_output(
                ["llvm-readelf", "-Whl", library], text=True
            )
            loads = [line.split() for line in headers.splitlines()
                     if line.lstrip().startswith("LOAD ")]
            if "ELF64" not in headers or not loads:
                raise SystemExit(f"{name}: missing ELF64 LOAD segments")
            for row in loads:
                print(name, *row)
                offset, address, align = (int(row[i], 0) for i in (1, 2, -1))
                if align < PAGE_SIZE or (address - offset) % PAGE_SIZE:
                    raise SystemExit(f"{name}: LOAD not aligned to 16 KB")
    # Checks the data offsets of uncompressed .so files, not just ELF headers.
    subprocess.run(["zipalign", "-c", "-P", "16", "4", apk], check=True)
    print("APK alignment OK")


if __name__ == "__main__":
    check(sys.argv[1], Path(sys.argv[2]).read_bytes() if len(sys.argv) > 2 else None)
