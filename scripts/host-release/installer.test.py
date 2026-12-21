"""NSIS 설치본과 자동 업데이트 원본 ZIP의 파일을 대조한다."""
import hashlib
from pathlib import Path
import subprocess
import sys
import tempfile
import zipfile


def verify(out):
    installer = out / 'install.exe'
    expected = (out / 'install.exe.sha256').read_text('ascii')
    if expected != hashlib.sha256(installer.read_bytes()).hexdigest() + '  install.exe\n':
        raise ValueError('install.exe 해시 불일치')
    with tempfile.TemporaryDirectory() as tmp, zipfile.ZipFile(out / 'railpunch-windows-amd64.zip') as archive:
        subprocess.run(['7zz', 'x', '-y', '-o' + tmp, str(installer)], check=True, stdout=subprocess.DEVNULL)
        root = Path(tmp) / '$PLUGINSDIR'
        actual = {f.relative_to(root).as_posix() for f in root.rglob('*') if f.is_file()}
        names = [f.filename for f in archive.infolist() if not f.is_dir()]
        if not {'install.cmd', 'railpunch.exe', 'manifest.txt'} <= actual or sorted(names) != sorted(actual):
            raise ValueError('설치 파일 목록 불일치')
        for name in names:
            if (root / name).read_bytes() != archive.read(name):
                raise ValueError('설치 내용 불일치 ' + name)
        print('install.exe OK', len(names))


if __name__ == '__main__':
    verify(Path(sys.argv[1] if len(sys.argv) > 1 else 'build/host-release'))
