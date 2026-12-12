#!/usr/bin/env python3
"""Pin the verified release digests into the macOS/Linux and Windows installers."""
import json
import re
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPOSITORY = 'leeechsh/fastpeer'
UI_VERSION = (HERE.parent / "ui" / "VERSION").read_text().strip()
if not re.fullmatch(r"\d+\.\d+\.\d+", UI_VERSION):
    raise ValueError("Invalid FastPeer version")
PACKAGE = re.compile(re.escape(f"fastpeer-{UI_VERSION}-") + r'((?:macos-(?:arm64|x86_64))|(?:linux-(?:x86_64|aarch64))|windows-x86_64)'
                     r'\.(?:zip|tar\.gz)')
REQUIRED = {'macos-arm64', 'macos-x86_64', 'linux-x86_64', 'linux-aarch64', 'windows-x86_64'}


def default_server():
    gateway = json.loads((HERE.parent / 'common' / 'bootstrap.json').read_text(encoding='utf-8'))
    host, port = gateway['host'], int(gateway['port'])
    if not re.fullmatch(r'[A-Za-z0-9.-]+', host) or not 0 < port < 65536:
        raise ValueError('Unexpected built-in gateway')
    return f'{host}:{port}'


def render(tag, checksums):
    """Return (install.sh, install.ps1) for a release with these SHA256SUMS."""
    # FastPeer tags name the interface version; the old ones name the core.
    if tag != f'fastpeer-v{UI_VERSION}' and not re.fullmatch(r'fastp2p-client-v\d+\.\d+\.\d+-cslee\.[1-9]\d*', tag):
        raise ValueError(f'Expected fastpeer-v{UI_VERSION} or a versioned cslee client tag')
    digests = {}
    for line in checksums.splitlines():
        digest, name = line.split()
        if not re.fullmatch(r'[a-f0-9]{64}', digest):
            raise ValueError('Invalid SHA-256')
        package = PACKAGE.fullmatch(name)
        if package:
            target = package.group(1)
            if target in digests:
                raise ValueError('Duplicate package: ' + name)
            digests[target] = digest
    if not REQUIRED <= digests.keys():
        raise ValueError('Incomplete release')
    base = f'https://github.com/{REPOSITORY}/releases/download/{tag}'
    cases = '\n'.join(f'    {t}) expected={d} ;;' for t, d in sorted(digests.items()) if not t.startswith('windows'))
    shell = (HERE / 'install.sh.in').read_text(encoding='utf-8')
    shell = (shell.replace('@UIVERSION@', UI_VERSION).replace('@TAG@', tag).replace('@BASE@', base).replace('@SERVER@', default_server())
             .replace('@CHECKSUMS@', cases))
    powershell = (HERE / 'install.ps1.in').read_text(encoding='utf-8')
    powershell = (powershell.replace('@UIVERSION@', UI_VERSION).replace('@TAG@', tag).replace('@BASE@', base)
                  .replace('@SHA256@', digests['windows-x86_64']))
    for text in (shell, powershell):
        if re.search(r'@[A-Z0-9]+@', text):
            raise ValueError('Unrendered placeholder')
    powershell.encode('ascii')
    return shell, powershell


if __name__ == '__main__':
    tag, manifest, destination = sys.argv[1:]
    shell, powershell = render(tag, Path(manifest).read_text())
    Path(destination, 'install.sh').write_text(shell, encoding='utf-8')
    Path(destination, 'install.ps1').write_text(powershell, encoding='ascii')
