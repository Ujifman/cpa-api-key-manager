"""Собирает ZIP для Linux с Unix-правами, в том числе при запуске на Windows."""

import hashlib
import re
from pathlib import Path
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo


def main():
    root = Path(__file__).resolve().parent
    dist = root / "dist"
    source = (root / "plugin.go").read_text(encoding="utf-8")
    match = re.search(r'"Version":\s*"(\d+\.\d+\.\d+)"', source)
    if not match:
        raise SystemExit("Не найдена версия плагина в plugin.go")
    archive = dist / f"cpa-api-key-manager_{match[1]}_linux_amd64.zip"
    temporary = archive.with_suffix(".zip.tmp")
    files = [root / "README.md", root / "ABI-LICENSE", root / "install.sh", dist / "cpa-api-key-manager.so"]
    with ZipFile(temporary, "w") as package:
        for path in files:
            info = ZipInfo.from_file(path, path.name)
            info.create_system = 3  # Unix
            info.external_attr = (0o100755 if path.name == "install.sh" else 0o100644) << 16
            package.writestr(info, path.read_bytes(), compress_type=ZIP_DEFLATED)
    temporary.replace(archive)
    checksums = []
    for path in sorted([*dist.glob("key-guard_*.zip"), *dist.glob("cpa-api-key-manager_*.zip")]):
        checksums.append(f"{hashlib.sha256(path.read_bytes()).hexdigest()}  {path.name}\n")
    (dist / "checksums.txt").write_bytes("".join(checksums).encode("ascii"))
    print(archive.name)


if __name__ == "__main__":
    main()
