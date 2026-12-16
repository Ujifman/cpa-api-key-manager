"""Package a Linux build and its license notices with Unix file modes."""

import hashlib
import os
import re
from pathlib import Path
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo


def main():
    root = Path(os.getenv("PACKAGE_DIR", "."))
    dist = Path(os.getenv("OUTPUT_DIR", "dist"))
    binary = root / "cpa-api-key-manager.so" if "PACKAGE_DIR" in os.environ else dist / "cpa-api-key-manager.so"
    version = os.getenv("RELEASE_VERSION", "0.0.0-dev")
    if version != "0.0.0-dev" and not re.fullmatch(r"(0|[1-9][0-9]*)[.](0|[1-9][0-9]*)[.](0|[1-9][0-9]*)", version):
        raise SystemExit("Expected X.Y.Z")
    with binary.open("rb") as stream:
        header = stream.read(20)
    arch = {62: "amd64", 183: "arm64"}.get(int.from_bytes(header[18:20], "little"))
    if header[:6] != b"\x7fELF\x02\x01" or not arch or arch != os.getenv("TARGETARCH", arch):
        raise SystemExit("Invalid ELF architecture")
    archive = dist / f"cpa-api-key-manager_{version}_linux_{arch}.zip"
    temporary = archive.with_suffix(".zip.tmp")
    files = [root / "README.md", root / "LICENSE", root / "ABI-LICENSE", root / "install.sh", binary]
    files.extend([root / "SECURITY.md", root / "CONTRIBUTING.md"])
    files.extend(sorted((root / "licenses").glob("*.txt")))
    with ZipFile(temporary, "w") as package:
        for path in files:
            info = ZipInfo.from_file(path, path.name if path == binary else path.relative_to(root).as_posix())
            info.create_system = 3  # Unix
            info.external_attr = (0o100755 if path.name == "install.sh" else 0o100644) << 16
            package.writestr(info, path.read_bytes(), compress_type=ZIP_DEFLATED)
    temporary.replace(archive)
    checksums = []
    for path in sorted(dist.glob("cpa-api-key-manager_*.zip")):
        checksums.append(f"{hashlib.sha256(path.read_bytes()).hexdigest()}  {path.name}\n")
    (dist / "checksums.txt").write_bytes("".join(checksums).encode("ascii"))
    print(archive.name)


if __name__ == "__main__":
    main()
