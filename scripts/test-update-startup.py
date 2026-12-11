"""Exercise offline profile probes and supervisor recovery using disposable files."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

client = Path(sys.argv[1]).resolve()
preset = json.loads(Path(sys.argv[2]).read_text())
tag = subprocess.check_output([client, '--release-tag']).strip()


def probe_profile(profile, valid):
    path = Path('local profile.json')
    data = json.dumps(profile).encode()
    path.write_bytes(data)
    result = subprocess.run([client, '--check-update-profile', path], capture_output=True, timeout=5)
    assert (result.returncode == 0) == valid, (profile['network']['Node'], result.returncode)
    assert result.stdout.strip() == (tag if valid else b''), result.stdout
    assert path.read_bytes() == data


def check_profile(host, port, digest, valid):
    probe_profile(dict(network=dict(ServerHost=host, ServerPort=port, Node='probeLab', Token=1),
                       CACertBuiltin=digest), valid)


def check_sdwan_profile():
    # The installed updater compares the complete stdout to the release tag.
    # Destroying a validation client must not run the platform DNS cleanup.
    sdwan = dict(Subnet='10.8.0.0/24', Address='10.8.0.1',
                 Peers=[dict(Node='remoteLab', Address='10.8.0.2')])
    profile = dict(network=dict(Node='probeLab', Token=1), sdwan=sdwan)
    probe_profile(profile, True)
    sdwan['Address'] = '10.9.0.1'
    probe_profile(profile, False)


def supervisor_recovery():
    # Simulate a new PID after the first process died before confirming login.
    exe, old, marker = map(Path, ('client', 'client.old', 'client.pending'))
    shutil.copy2(client, exe)
    old.write_text('#!/bin/sh\nexit 73\n')
    old.chmod(0o700)
    proc = subprocess.Popen([client, '--release-tag'], stdout=subprocess.DEVNULL)
    assert proc.wait() == 0
    a, b = exe.stat(), old.stat()
    record = f'v1 {proc.pid} {a.st_dev} {a.st_ino} {b.st_dev} {b.st_ino}\n'
    marker.write_text(record)
    marker.chmod(0o600)
    assert subprocess.check_output(['./client', '--release-tag']).strip() == tag
    assert marker.exists() and old.exists()
    # Never execute an unrelated backup substituted after the swap.
    old.rename('saved')
    old.write_text('#!/bin/sh\nexit 72\n')
    old.chmod(0o700)
    command = ['./client', 'run', '--config', 'missing-profile']
    result = subprocess.run(command, capture_output=True, timeout=5)
    assert result.returncode in (1, 2) and marker.exists()
    Path('saved').replace(old)
    result = subprocess.run(command, capture_output=True, timeout=5)
    assert result.returncode == 73 and not marker.exists() and not old.exists()


with tempfile.TemporaryDirectory() as directory:
    os.chdir(directory)
    if sys.platform in ('darwin', 'linux'):
        check_sdwan_profile()
    if preset['ca']:
        digest = hashlib.sha256(preset['ca'].encode()).hexdigest()
        host, port = preset['host'], preset['port']
        check_profile(host, port, digest, True)
        legacy = preset.get('legacy_host', host)
        check_profile(legacy, port, digest, True)
        check_profile(legacy, port % 65535 + 1, digest, False)
        check_profile(legacy + '.invalid', port, digest, False)
        check_profile(legacy, port, '0' * 64, False)
        assert list(Path.cwd().iterdir()) == [Path.cwd() / 'local profile.json']
    supervisor_recovery()
