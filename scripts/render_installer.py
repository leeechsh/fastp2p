#!/usr/bin/env python3
"""Pin the verified release digests into a standalone Bash installer."""
import re
import sys
from pathlib import Path


def render(tag, checksums):
    match = re.fullmatch(r'fastp2p-client-v(\d+\.\d+\.\d+)-cslee\.[1-9]\d*', tag)
    if not match:
        raise ValueError("Expected a versioned cslee client tag")
    cases = {}
    for line in checksums.splitlines():
        digest, name = line.split()
        if not re.fullmatch(r'[a-f0-9]{64}', digest):
            raise ValueError("Invalid SHA-256")
        package = re.fullmatch(r'fastp2p-(macos-(?:arm64|x86_64)|linux-static-[a-z0-9_]+)\.tar\.gz', name)
        if package:
            target = package.group(1)
            if target in cases:
                raise ValueError("Duplicate package: " + name)
            cases[target] = f'    {target}) expected={digest} ;;'
    if not {'macos-arm64', 'macos-x86_64', 'linux-static-x86_64', 'linux-static-aarch64'} <= cases.keys():
        raise ValueError("Incomplete release")
    template = Path(__file__).with_name('install.sh.in').read_text(encoding='utf-8')
    return (template.replace('@TAG@', tag).replace('@VERSION@', match.group(1))
            .replace('@CHECKSUMS@', '\n'.join(sorted(cases.values()))))


if __name__ == '__main__':
    tag, manifest, destination = sys.argv[1:]
    Path(destination).write_text(render(tag, Path(manifest).read_text()), encoding='utf-8')
