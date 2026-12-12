#!/usr/bin/env python3
"""Measure release builds in a scratch copy. Never clears the user's Go cache."""
import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import time

UI = Path(__file__).resolve().parents[1]
TARGETS = {
    'macos-arm64': ('darwin', 'arm64', []),
    'windows-amd64': ('windows', 'amd64', []),
    'linux-amd64': ('linux', 'amd64', []),
}

def size(path):
    return int(subprocess.check_output(['du', '-sk', path]).split()[0]) * 1024

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('out', type=Path, help='new benchmark directory')
    parser.add_argument('targets', nargs='*', default=list(TARGETS))
    args = parser.parse_args()
    out = args.out.resolve()
    out.mkdir(parents=True, exist_ok=False)
    for target in args.targets:
        goos, arch, flags = TARGETS[target]
        cache, src = out / (target+'-cache'), out / (target+'-source')
        shutil.copytree(UI, src, ignore=shutil.ignore_patterns('dist', '.nsgo'))
        cache.mkdir()
        exe = out / ('fastp2p-ui-'+target+('.exe' if goos=='windows' else ''))
        env = dict(os.environ, GOCACHE=str(cache), GOOS=goos, GOARCH=arch, CGO_ENABLED='0')
        cmd = ['go','build','-mod=readonly','-buildvcs=false','-trimpath']
        tags='nsgo_release,nsgotui' if goos=='linux' else 'nsgo_release'
        nsgo='github.com/nsgo-dev/nsgo/core'
        ld=f'-s -w -X {nsgo}.appName=FastP2P -X {nsgo}.appID=top.fastpeer.control -X {nsgo}.appRelease=1'
        if goos=='windows':ld+=' -H=windowsgui'
        cmd+=['-tags='+tags,'-ldflags='+ld]
        cmd+=flags+['-o',str(exe),'.']
        def build():
            start=time.monotonic()
            subprocess.run(cmd, cwd=src, env=env, check=True)
            return round(time.monotonic()-start,3)
        cold=build()
        cold_bytes=size(cache)
        hot=build()
        app=src/'main.go'
        original=app.read_text()
        app.write_text(original.replace('本机可见的对端','本机可见的节点'))
        assert app.read_text()!=original
        edit=build()
        edited_bytes=size(cache)
        app.write_text(original)
        build()
        row=dict(target=target,cold_seconds=cold,no_change_seconds=hot,edit_seconds=edit,
                 cold_cache_bytes=cold_bytes,edited_cache_bytes=edited_bytes,binary_bytes=exe.stat().st_size)
        (out/(target+'.json')).write_text(json.dumps(row,indent=2)+'\n')
        print(json.dumps(row),flush=True)
if __name__=='__main__':
    main()
