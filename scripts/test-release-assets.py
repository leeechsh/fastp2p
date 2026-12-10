"""Check the exact GitHub assets consumed by the client without publishing."""
import hashlib
import io
import os
from pathlib import Path
import runpy
import subprocess
import sys
import tarfile
import tempfile
import unittest

PUBLISH = Path(__file__).with_name('publish-release.py')
PACKAGE = runpy.run_path(str(PUBLISH))
TAG = 'fastp2p-client-v2.0.204-cslee.10'


class ReleaseAssets(unittest.TestCase):
    def test_standalone_assets(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            src, dst = root/'ci', root/'release'
            src.mkdir()
            expected = {}
            for name in PACKAGE['KINDS']['client'][2]:
                if name.endswith('.apk'):
                    continue
                if not name.startswith(('fastp2p-macos-', 'fastp2p-linux-static-')):
                    (src/name).write_bytes(TAG.encode()+b'\0')
                    continue
                target = name.removesuffix('.tar.gz')
                folder = target.removeprefix('fastp2p-') if 'macos' in target else target
                data = target.encode() + TAG.encode() + b'\0'
                expected[target] = data
                with tarfile.open(src/name, 'w:gz') as archive:
                    member = tarfile.TarInfo(folder + '/bin/fastp2p')
                    member.size = len(data)
                    archive.addfile(member, io.BytesIO(data))
            args = [sys.executable, str(PUBLISH), '--kind', 'client', '--input', str(src),
                    '--output', str(dst), '--prepare-only', '--without-android', '--tag', TAG]
            subprocess.run(args, check=True, env={k:v for k,v in os.environ.items() if k!='GITHUB_TOKEN'})
            manifest = (dst/'SHA256SUMS.txt').read_text()
            self.assertEqual(len(expected), 7)
            for name, data in expected.items():
                self.assertEqual((dst/name).read_bytes(), data)
                self.assertIn(hashlib.sha256(data).hexdigest()+'  '+name+'\n', manifest)
            (src/'fastp2p-windows-x86_64.exe').write_bytes(b'wrong build')
            bad = subprocess.run(args, capture_output=True)
            self.assertNotEqual(bad.returncode, 0)
            self.assertIn(b'Release tag missing', bad.stderr)

    def test_reject_symlink(self):
        with tempfile.TemporaryDirectory() as tmp:
            archive = Path(tmp)/'fastp2p-macos-arm64.tar.gz'
            with tarfile.open(archive,'w:gz') as package:
                member = tarfile.TarInfo('macos-arm64/bin/fastp2p')
                member.type = tarfile.SYMTYPE
                member.linkname = '../invalid'
                package.addfile(member)
            with self.assertRaises(RuntimeError):
                PACKAGE['update_binary'](archive, Path(tmp))


if __name__ == '__main__':
    unittest.main()
