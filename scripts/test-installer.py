"""Run the released Bash entry point without network access, real keys or services."""
import hashlib
import io
import os
from pathlib import Path
import secrets
import subprocess
import tarfile
import tempfile
import unittest

from render_installer import render

TAG = 'fastp2p-client-v2.0.203-cslee.2'
TARGETS = ['macos-arm64', 'macos-x86_64', 'linux-static-x86_64',
           'linux-static-aarch64', 'linux-static-riscv64', 'linux-static-mips64el',
           'linux-static-armv7']
STUB = b"""#!/bin/sh
set -eu
case "$1" in
  --version) echo 'fastp2p 2.0.203 ABI 1' ;;
  --installer-abi) echo 2 ;;
  --check-sdwan) exit 0 ;;
  install)
    [ "$#" -eq 2 ] && [ "$2" = --service ] || exit 4
    [ "$FASTP2P_INSTALL_TOKEN" = "$TEST_KEY" ] || exit 5
    touch "$FIXTURE/installed" ;;
  *) exit 3 ;;
esac
"""


class Installer(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.key = str(10**15 + secrets.randbelow(9 * 10**15))
        self.manifest = ''
        for target in TARGETS:
            archive = self.root / f'fastp2p-{target}.tar.gz'
            name = target if target.startswith('macos') else 'fastp2p-' + target
            with tarfile.open(archive, 'w:gz') as tar:
                entry = tarfile.TarInfo(f'{name}/bin/fastp2p')
                entry.size = len(STUB)
                tar.addfile(entry, io.BytesIO(STUB))
            digest = hashlib.sha256(archive.read_bytes()).hexdigest()
            self.manifest += f'{digest}  {archive.name}\n'
        self.script = render(TAG, self.manifest)
        self.stub('uname', 'if [ "$1" = -s ]; then echo "$OS"; else echo "$CPU"; fi')
        self.stub('sysctl', 'echo "$APPLE_ARM"')
        self.stub('sudo', '[ "$1" = -v ] || exec "$@"')
        self.stub('curl', '''
while [ "$1" != -o ]; do shift; done
[ "$3" = "https://github.com/leeechsh/fastp2p/releases/download/$TAG/fastp2p-$TARGET.tar.gz" ]
cp "$FIXTURE/fastp2p-$TARGET.tar.gz" "$2"
''')

    def stub(self, name, script):
        path = self.root / name
        path.write_text('#!/bin/sh\nset -eu\n' + script + '\n')
        path.chmod(0o700)

    def invoke(self, *args, target='macos-arm64', cpu='arm64', apple='0'):
        env = dict(os.environ, FIXTURE=str(self.root), TEST_KEY=self.key, TARGET=target,
                   OS='Darwin' if target.startswith('macos') else 'Linux', CPU=cpu,
                   TAG=TAG, APPLE_ARM=apple, PATH=str(self.root) + os.pathsep + os.environ['PATH'])
        p = subprocess.run(['/bin/bash', '-s', '--', *args], env=env, input=self.script,
                           text=True, capture_output=True, timeout=10)
        self.assertNotIn(self.key, p.stdout + p.stderr)
        return p

    def test_archives(self):
        for target in TARGETS:
            cpu = target.split('-')[-1]
            if cpu == 'armv7':
                cpu = 'armv7l'
            p = self.invoke('--dry-run', target=target, cpu=cpu)
            self.assertEqual(p.returncode, 0, p.stderr)
        self.assertEqual(self.invoke('--dry-run', cpu='x86_64', apple='1').returncode, 0)
        self.assertFalse((self.root / 'installed').exists())

    def test_install(self):
        p = self.invoke('--token', self.key)
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertTrue((self.root / 'installed').exists())

    def test_rejections(self):
        for args in [('--token',), ('--token', 'invalid'), ('--bad-option',)]:
            self.assertNotEqual(self.invoke(*args).returncode, 0)
        self.assertNotEqual(self.invoke('--dry-run', cpu='unknown').returncode, 0)
        (self.root / 'fastp2p-macos-arm64.tar.gz').write_bytes(b'corrupt')
        p = self.invoke('--token', self.key)
        self.assertNotEqual(p.returncode, 0)
        self.assertIn('SHA-256 mismatch', p.stderr)
        self.assertFalse((self.root / 'installed').exists())
        for tag, manifest in [(TAG, ''), (TAG, self.manifest * 2), ('bad', self.manifest)]:
            with self.assertRaises(ValueError):
                render(tag, manifest)


if __name__ == '__main__':
    unittest.main()
