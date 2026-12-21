"""호스트 설치 묶음으로 오프라인 업데이트 피드를 만든다."""
import argparse
import base64
import datetime
import hashlib
import io
import json
from pathlib import Path
import re
import stat
import subprocess
import tarfile
import tempfile
import time
import zipfile

ARCHIVES = {
    "linux-arm64": "railpunch-linux-arm64.tar.gz",
    "linux-amd64": "railpunch-linux-amd64.tar.gz",
    "windows-amd64": "railpunch-windows-amd64.zip",
}
# RFC 8410 Ed25519 SubjectPublicKeyInfo. 뒤에 공개키 32바이트가 온다.
ED25519 = bytes.fromhex("302a300506032b6570032100")


def read_build(source, linux_only=False):
    serial = (source / "UPDATE_SERIAL").read_text("ascii").strip()
    if not re.fullmatch(r"[1-9][0-9]{0,18}", serial) or int(serial) >= 2**63:
        raise ValueError("UPDATE_SERIAL은 양의 int64여야 합니다.")
    date = (source / "BUILD_DATE").read_text("ascii").strip()
    if datetime.date.fromisoformat(date).isoformat() != date:
        raise ValueError("BUILD_DATE는 YYYY-MM-DD 형식이어야 합니다.")
    if date > datetime.datetime.now(datetime.timezone.utc).date().isoformat():
        raise ValueError("BUILD_DATE가 오늘(UTC)보다 늦습니다.")
    public = (source / "UPDATE_PUBLIC_KEY").read_bytes().strip()
    raw = base64.b64decode(public, validate=True)
    if len(raw) != 32 or base64.b64encode(raw) != public:
        raise ValueError("UPDATE_PUBLIC_KEY는 32바이트 공개키의 표준 Base64여야 합니다.")
    expected = {}
    for line in (source / "SHA256SUMS").read_text("ascii").splitlines():
        digest, _, name = line.partition("  ")
        if not re.fullmatch("[0-9a-f]{64}", digest) or name in expected:
            raise ValueError("SHA256SUMS 형식 또는 중복 항목을 확인하세요.")
        expected[name] = digest
    selected = {t: f for t, f in ARCHIVES.items() if not linux_only or t.startswith("linux-")}
    if set(expected) != set(selected.values()):
        raise ValueError("SHA256SUMS에는 선택한 플랫폼의 설치 파일만 있어야 합니다.")
    # 검사한 바이트를 그대로 사용해 빌드 도중 파일이 바뀌어도 섞이지 않게 한다.
    archives = {}
    for target, name in selected.items():
        data = (source / name).read_bytes()
        if hashlib.sha256(data).hexdigest() != expected[name]:
            raise ValueError(f"{name}의 SHA-256이 일치하지 않습니다.")
        archives[target] = data
    return int(serial), date, ED25519 + raw, archives


def files(target, data):
    if target.startswith("windows"):
        with zipfile.ZipFile(io.BytesIO(data)) as src:
            for entry in src.infolist():
                if entry.is_dir():
                    continue
                if stat.S_IFMT(entry.external_attr >> 16) not in (0, stat.S_IFREG):
                    raise ValueError("일반 파일이 아닌 ZIP 항목입니다.")
                if entry.orig_filename != entry.filename:
                    raise ValueError("ZIP 경로가 올바르지 않습니다.")
                with src.open(entry) as stream:
                    yield entry.filename, entry.file_size, stream
    else:
        with tarfile.open(fileobj=io.BytesIO(data), mode="r|gz") as src:
            for entry in src:
                if entry.isdir():
                    continue
                if not entry.isfile():
                    raise ValueError("일반 파일이 아닌 TAR 항목입니다.")
                with src.extractfile(entry) as stream:
                    yield entry.name.removeprefix("./"), entry.size, stream


def package(target, data, directory):
    exe = "railpunch.exe" if target.startswith("windows") else "railpunch"
    seen = set()
    total = 0
    output = directory / "update.zip"
    with zipfile.ZipFile(output, "x") as dst:
        for name, size, stream in files(target, data):
            if name != exe and not name.startswith("web/"):
                continue
            if (not re.fullmatch(r"[a-zA-Z0-9_@+./-]+", name)
                    or any(p in ("", ".", "..") or p.endswith(".") for p in name.split("/"))
                    or name.lower() in seen):
                raise ValueError("안전하지 않거나 중복된 파일 경로입니다.")
            seen.add(name.lower())
            total += size
            if size < 0 or total > 512 << 20 or len(seen) > 5000:
                raise ValueError("업데이트 파일 용량 또는 개수 한도를 초과했습니다.")
            info = zipfile.ZipInfo(name)
            info.create_system = 3
            info.external_attr = (stat.S_IFREG | (0o755 if name == exe else 0o644)) << 16
            dst.writestr(info, stream.read(), compress_type=zipfile.ZIP_DEFLATED)
        for name in (exe, "web/index.html", "web/connect.html", "web/connect.js"):
            if name not in dst.namelist() or not dst.getinfo(name).file_size:
                raise ValueError(f"필수 파일이 없거나 비어 있습니다. {name}")
    size = output.stat().st_size
    if size > 128 << 20:
        raise ValueError("업데이트 ZIP이 128 MiB를 초과했습니다.")
    digest = hashlib.sha256(output.read_bytes()).hexdigest()
    output.rename(directory / f"{digest}.zip")
    return digest, size


def openssl(*args, password=None):
    return subprocess.run(["openssl", *args, *(["-passin", "stdin"] if password is not None else [])],
                          check=True, input=password, stdin=subprocess.DEVNULL if password is None else None,
                          stdout=subprocess.PIPE, stderr=subprocess.DEVNULL).stdout


def sign(key, public, payload, tmp, password=None):
    message, sig, pub = tmp / "message", tmp / "sig", tmp / "public.der"
    message.write_bytes(payload)
    pub.write_bytes(public)
    openssl("pkeyutl", "-sign", "-rawin", "-inkey", key, "-in", message, "-out", sig, password=password)
    openssl("pkeyutl", "-verify", "-rawin", "-pubin", "-keyform", "DER",
            "-inkey", pub, "-in", message, "-sigfile", sig)
    return sig.read_bytes()


def generate(source, output, key, days=7, *, linux_only=False, password=None):
    if not 1 <= days <= 30:
        raise ValueError("유효 기간은 1~30일입니다.")
    if output.exists() or output.is_symlink():
        raise ValueError("기존 피드를 덮어쓸 수 없습니다. 새 경로를 지정하세요.")
    serial, date, public, archives = read_build(source, linux_only)
    if openssl("pkey", "-in", key, "-pubout", "-outform", "DER", password=password) != public:
        raise ValueError("빌드의 공개키와 서명 키가 일치하지 않습니다.")
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=output.parent) as scratch:
        tmp = Path(scratch)
        feed = tmp / "feed"
        packages = {}
        for target, data in archives.items():
            (feed / target).mkdir(parents=True)
            packages[target] = package(target, data, feed / target)
        expires = int(time.time()) + days * 86400
        for target, (digest, size) in packages.items():
            payload = json.dumps(dict(target=target, serial=serial, date=date, sha256=digest,
                                      size=size, expires=expires), separators=(",", ":")).encode()
            signature = sign(key, public, payload, tmp, password)
            envelope = {"payload": base64.b64encode(payload).decode("ascii"),
                        "signature": base64.b64encode(signature).decode("ascii")}
            (feed / target / "latest.json").write_text(json.dumps(envelope) + "\n", "utf-8")
        feed.rename(output)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", type=Path, default=Path("build/host-release"))
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--key", type=Path, required=True)
    parser.add_argument("--days", type=int, default=7)
    parser.add_argument("--linux-only", action="store_true")
    parser.add_argument("--passphrase-stdin", action="store_true", help="암호화한 키의 암호를 표준 입력 한 줄로 받습니다.")
    args = parser.parse_args()
    try:
        import sys
        password = sys.stdin.buffer.readline() if args.passphrase_stdin else None
        if args.passphrase_stdin and not password.strip():
            parser.error("암호 입력이 없습니다.")
        generate(args.source, args.output, args.key, args.days, linux_only=args.linux_only, password=password)
    except subprocess.CalledProcessError:
        parser.error("OpenSSL 실행에 실패했습니다. 버전과 키, 서명을 확인하세요.")
    except (OSError, ValueError, tarfile.TarError, zipfile.BadZipFile) as err:
        parser.error(str(err))
