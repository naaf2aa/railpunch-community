import base64
import hashlib
import io
import json
from pathlib import Path
import stat
import subprocess
import tarfile
import tempfile
import time
import unittest
import zipfile

import feed


class FeedTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.out = self.root / "out"
        self.key = self.root / "test.pem"
        self.pub = self.root / "public.pem"
        self.src = self.root / "src"
        self.src.mkdir()
        # 키는 OpenSSL이 임시 폴더에만 만든다. Python은 공개키만 읽는다.
        feed.openssl("genpkey", "-algorithm", "ED25519", "-out", self.key)
        feed.openssl("pkey", "-in", self.key, "-pubout", "-out", self.pub)
        raw = feed.openssl("pkey", "-pubin", "-in", self.pub, "-outform", "DER")[-32:]
        (self.src / "UPDATE_PUBLIC_KEY").write_bytes(base64.b64encode(raw) + b"\n")
        (self.src / "UPDATE_SERIAL").write_text("9223372036854775807\n")
        (self.src / "BUILD_DATE").write_text("2025-01-01\n")
        self.web = ["web/index.html", "web/connect.html", "web/connect.js", "web/assets/a@2x.png"]
        self.archives()

    def archives(self, extra=None):
        sums = []
        for target, name in feed.ARCHIVES.items():
            path = self.src / name
            names = self.web + ["install.sh", "manifest.txt", "README.md"]
            if extra:
                names.append(extra)
            if name.endswith(".zip"):
                with zipfile.ZipFile(path, "w") as dst:
                    dst.writestr("web/", b"")
                    for entry in names + ["railpunch.exe"]:
                        dst.writestr(entry, entry.encode())
            else:
                with tarfile.open(path, "w:gz") as dst:
                    for entry in names + ["railpunch"]:
                        item = tarfile.TarInfo("./" + entry)
                        item.size = len(entry)
                        dst.addfile(item, io.BytesIO(entry.encode()))
            sums.append(hashlib.sha256(path.read_bytes()).hexdigest() + "  " + name)
        (self.src / "SHA256SUMS").write_text("\n".join(sums) + "\n")

    def test_signed_feed(self):
        start = int(time.time())
        feed.generate(self.src, self.out, self.key, 30)
        self.assertEqual({p.name for p in self.out.iterdir()}, set(feed.ARCHIVES))
        for target in feed.ARCHIVES:
            folder = self.out / target
            obj = json.loads((folder / "latest.json").read_text())
            payload, sig = (base64.b64decode(obj[k], validate=True) for k in ("payload", "signature"))
            self.assertEqual(len(sig), 64)
            message = self.root / "msg"
            signature = self.root / "signature"
            signature.write_bytes(sig)
            for body, valid in [(payload, True), (payload+b" ", False)]:
                message.write_bytes(body)
                result = subprocess.run(["openssl", "pkeyutl", "-verify", "-rawin", "-pubin",
                                         "-inkey", self.pub, "-in", message, "-sigfile", signature],
                                        capture_output=True)
                self.assertEqual(result.returncode == 0, valid)
            meta = json.loads(payload)
            archive, = folder.glob("*.zip")
            digest = hashlib.sha256(archive.read_bytes()).hexdigest()
            self.assertEqual(archive.name, digest + ".zip")
            self.assertTrue(start <= meta["expires"] - 30*86400 <= int(time.time()))
            self.assertEqual(meta, dict(target=target, date="2025-01-01", serial=2**63-1,
                                        sha256=digest, size=archive.stat().st_size, expires=meta["expires"]))
            exe = "railpunch.exe" if target.startswith("windows") else "railpunch"
            with zipfile.ZipFile(archive) as z:
                self.assertCountEqual(z.namelist(), self.web + [exe])
                for item in z.infolist():
                    self.assertTrue(stat.S_ISREG(item.external_attr >> 16))
                    self.assertEqual(z.read(item), item.filename.encode())
        with self.assertRaises(ValueError):
            feed.generate(self.src, self.out, self.key)

    def reject(self, days=7):
        with self.assertRaises(ValueError):
            feed.generate(self.src, self.out, self.key, days)
        self.assertFalse(self.out.exists())

    def test_linux_only(self):
        with self.assertRaises(ValueError):
            feed.generate(self.src, self.out, self.key, linux_only=True)
        sums = self.src / "SHA256SUMS"
        sums.write_text("".join(line for line in sums.read_text().splitlines(True) if "windows" not in line))
        self.reject()
        encrypted = self.src.parent / "protected.pem"
        subprocess.run(["openssl", "pkey", "-in", self.key, "-aes256", "-passout", "stdin", "-out", encrypted],
                       input=b"test-only\n", check=True)
        with self.assertRaises(subprocess.CalledProcessError):
            feed.generate(self.src, self.out, encrypted, linux_only=True, password=b"wrong\n")
        self.assertFalse(self.out.exists())
        feed.generate(self.src, self.out, encrypted, linux_only=True, password=b"test-only\n")
        self.assertEqual({p.name for p in self.out.iterdir()}, {"linux-amd64", "linux-arm64"})

    def test_invalid_inputs(self):
        for days in [0, 31]:
            self.reject(days)
        for field, bad in [("UPDATE_SERIAL", "0"), ("UPDATE_SERIAL", str(2**63)),
                           ("BUILD_DATE", "2026-02-29"), ("BUILD_DATE", "9999-12-31"),
                            ("UPDATE_PUBLIC_KEY", "A"*43+"=")]:
            path = self.src / field
            saved = path.read_bytes()
            path.write_text(bad)
            self.reject()
            path.write_bytes(saved)
        (self.src / feed.ARCHIVES["windows-amd64"]).write_bytes(b"tampered")
        self.reject()

    def test_unsafe_archives(self):
        for entry in ["web/../escape", "web/a:b", "web/INDEX.html"]:
            self.archives(entry)
            self.reject()
        self.web.remove("web/index.html")
        self.archives()
        self.reject()
