#!/usr/bin/env python3
"""Package allowlisted CI artifacts and publish a complete GitHub Release.

Use a draft until every asset uploads. No third-party publishing action or PAT is
needed in Actions: the release job receives contents:write for GITHUB_TOKEN.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tarfile
import urllib.error
import urllib.parse
import urllib.request
import zipfile

def digest(path):
    with path.open('rb') as stream:
        sha = hashlib.sha256()
        for chunk in iter(lambda: stream.read(1 << 20), b''):
            sha.update(chunk)
        return sha.hexdigest()

CLIENT_MUSL_ARCHES = ('x86_64', 'aarch64', 'armv7', 'riscv64', 'mips64el')
CLIENT_SOURCE_PATHS = (
    'common', 'src', 'include', 'cmake', 'platform', 'deps.lock.json', 'CMakeLists.txt',
    'scripts/install.sh.in', 'scripts/render_installer.py',
    'android/app/src/main', 'android/app/src/androidTest', 'android/jni', 'android/app/build.gradle',
    'android/build.gradle', 'android/settings.gradle', 'android/gradle.properties', 'android/gradle',
)

KINDS = {
    'client': ('fastp2p-client', 'CMakeLists.txt', [
        'fastp2p-sdk-linux-x86_64.tar.gz', 'fastp2p-windows-x86_64.exe',
        'fastp2p-macos-arm64.tar.gz', 'fastp2p-macos-x86_64.tar.gz',
        'fastp2p-android.apk',
        *(f'fastp2p-linux-static-{arch}.tar.gz' for arch in CLIENT_MUSL_ARCHES)])
}

def update_binary(archive, output):
    # Never unpack archive paths on the runner or on a privileged client.
    name = archive.name.removesuffix('.tar.gz')
    root = name.removeprefix('fastp2p-') if name.startswith('fastp2p-macos-') else name
    with tarfile.open(archive, 'r:gz') as package:
        matches = [m for m in package if m.name == root + '/bin/fastp2p']
        if len(matches) != 1 or not matches[0].isfile() or not 0 < matches[0].size <= 128 << 20:
            raise RuntimeError('Missing or invalid update binary in ' + archive.name)
        binary = output / name
        with package.extractfile(matches[0]) as src, binary.open('wb') as dst:
            shutil.copyfileobj(src, dst)
    return binary


def prepare(kind, incoming, output, without_android=False):
    output.mkdir(parents=True, exist_ok=True)
    result = []
    for name in KINDS[kind][2]:
        if without_android and name == 'fastp2p-android.apk':
            continue
        matches = [p for p in incoming.rglob(name) if p.is_file()]
        if len(matches) != 1 or matches[0].is_symlink() or matches[0].stat().st_size == 0:
            raise RuntimeError('Expected exactly one nonempty CI artifact: ' + name)
        target = output/name
        shutil.copyfile(matches[0], target)
        result.append(target)
        if name.startswith(('fastp2p-macos-', 'fastp2p-linux-static-')):
            result.append(update_binary(target, output))
    checksum = output/'SHA256SUMS.txt'
    with checksum.open('w', encoding='utf-8', newline='\n') as stream:
        for path in sorted(result):
            stream.write(digest(path) + '  ' + path.name + '\n')
    return result + [checksum]

class GitHub:
    def __init__(self, repository, token):
        self.repository, self.token = repository, token
    def request(self, path, data=None, method='GET', content_type='application/json'):
        url = path if path.startswith('https://uploads.github.com/') else 'https://api.github.com/repos/' + self.repository + path
        if not (url.startswith('https://api.github.com/repos/' + self.repository + '/') or
                url.startswith('https://uploads.github.com/repos/' + self.repository + '/')):
            raise RuntimeError('Unexpected GitHub API endpoint')
        if data is not None and not isinstance(data, bytes): data = json.dumps(data).encode()
        request = urllib.request.Request(url, data=data, method=method, headers={
            'Authorization': 'Bearer ' + self.token, 'Accept': 'application/vnd.github+json',
            'Content-Type': content_type, 'User-Agent': 'FastP2P-release-builder'})
        class NoRedirect(urllib.request.HTTPRedirectHandler):
            def redirect_request(self, *args, **kwargs): return None
        try:
            with urllib.request.build_opener(NoRedirect).open(request, timeout=180) as response:
                content = response.read()
                return json.loads(content) if content else None
        except urllib.error.HTTPError as error:
            # GitHub explains permission and rate-limit refusals in the body; without
            # it a 403 in CI is indistinguishable from a dozen other causes.
            try:
                detail = error.read().decode('utf-8', 'replace')[:500]
            except Exception:
                detail = '(no body)'
            raise urllib.error.HTTPError(
                error.url, error.code,
                '%s %s -> %s: %s' % (method, path, error.reason, detail),
                error.headers, None) from None

def publish(kind, files, repository, sha, ref, ref_type, run_id, token, explicit_tag=None):
    if not re.fullmatch(r'[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+', repository) or not re.fullmatch(r'[0-9a-f]{40}',sha) or not run_id.isdigit():
        raise RuntimeError('Invalid release provenance')
    prefix, cmake, _ = KINDS[kind]
    source = subprocess.check_output(['git', 'show', sha + ':' + cmake], text=True)
    version = re.search(r'project\([^\n]+\bVERSION\s+(\d+\.\d+\.\d+)', source).group(1)
    stable = ref_type == 'tag' or explicit_tag is not None
    tag = explicit_tag or (ref if stable else prefix + '-dev-' + run_id + '-' + sha[:7])
    if stable and not re.fullmatch(re.escape(prefix + '-v' + version) + r'-cslee\.[1-9][0-9]*', tag):
        raise RuntimeError('Release tag must match the compiled project version')
    if not re.fullmatch(r'[a-z0-9][a-zA-Z0-9._-]{0,100}', tag):
        raise RuntimeError('Invalid release tag')
    if not stable and ref != 'main':
        raise RuntimeError('Development releases are restricted to main')
    api = GitHub(repository, token)
    if stable:
        tag_sha = subprocess.check_output(['git', 'rev-parse', tag + '^{commit}'], text=True).strip()
        if subprocess.run(['git','diff','--quiet',sha,tag_sha,'--',*CLIENT_SOURCE_PATHS]).returncode:
            raise RuntimeError('Tag runtime source differs from the tested build')
    arches = '、'.join(CLIENT_MUSL_ARCHES)
    notes = f'提供 Linux {arches} 静态包、Linux C SDK、Windows EXE 和 macOS 双架构包。'
    notes += '无扩展名的 macOS 和 Linux 文件供客户端自更新使用，手动安装请使用安装脚本或压缩包。'
    if any(file.name == 'fastp2p-android.apk' for file in files):
        notes += '本次发布包含正式签名的 Android APK。'
    else:
        notes += 'Android 调试 APK 可从对应的 Actions 运行下载。'

    body = notes + '\n\n构建提交：`' + sha + '`\n\n[GitHub 构建与测试](https://github.com/' + repository + '/actions/runs/' + run_id + ')\n\n下载后使用 `SHA256SUMS.txt` 校验。专用客户端包含网关地址和公开 CA；账号、接入 Token 和私钥不在发行包中。'
    if stable:
        body += '\n\nmacOS / Linux 安装（交互输入 Token）\n\n```bash\ncurl -fsSL https://github.com/' + repository + '/releases/download/' + tag + '/install.sh | bash\n```'
    metadata = {'tag_name': tag, 'target_commitish': sha,
                'name': 'fastp2p Client ' + version + ('' if stable else ' · development ' + run_id),
                'body': body, 'draft': True, 'prerelease': not stable}
    try:
        release = api.request('/releases/tags/' + urllib.parse.quote(tag, safe=''))
    except urllib.error.HTTPError as error:
        if error.code != 404: raise
        try:
            release = api.request('/releases', metadata, method='POST')
        except urllib.error.HTTPError as error:
            # The workflow token is refused here for some tag refs even though it
            # carries contents:write, while the same token through gh is accepted.
            # Fall back to the CLI so a release does not depend on which one wins.
            if error.code != 403: raise
            print('Create via API refused, retrying through gh:', error)
            created = subprocess.run(
                ['gh', 'release', 'create', tag, '--draft', '--title', metadata['name'],
                 '--target', metadata['target_commitish'], '--notes-file', '-'],
                input=metadata['body'], text=True, env=dict(os.environ, GH_TOKEN=token))
            if created.returncode: raise
            release = api.request('/releases/tags/' + urllib.parse.quote(tag, safe=''))
    existing = {a['name']: a for a in release['assets']}
    if not release['draft']:
        # Published assets are immutable to this script. A rerun may only verify.
        if set(existing) != {p.name for p in files}: raise RuntimeError('Published release asset set differs; refusing replacement')
        if any(a.get('state') != 'uploaded' or not a.get('size') for a in existing.values()):
            raise RuntimeError('Published release has incomplete assets')
        print('Release already complete:', release['html_url']); return
    upload = release['upload_url'].split('{', 1)[0]
    for file in files:
        if file.name in existing:
            asset = existing[file.name]
            file_digest = 'sha256:' + digest(file)
            if asset.get('digest') == file_digest: continue
            api.request('/releases/assets/' + str(asset['id']), method='DELETE')
        try:
            uploaded = api.request(upload + '?name=' + urllib.parse.quote(file.name, safe=''), file.read_bytes(),
                        method='POST', content_type='application/octet-stream')
        except urllib.error.HTTPError as error:
            if error.code != 403: raise
            print('Upload via API refused, retrying through gh:', file.name)
            sent = subprocess.run(['gh', 'release', 'upload', tag, str(file), '--clobber'],
                                  env=dict(os.environ, GH_TOKEN=token))
            if sent.returncode: raise
            uploaded = next((a for a in api.request('/releases/' + str(release['id']))['assets']
                             if a['name'] == file.name), None)
            if not uploaded: raise RuntimeError('gh did not upload ' + file.name)
        if uploaded.get('size') != file.stat().st_size or uploaded.get('digest') != 'sha256:' + digest(file):
            raise RuntimeError('GitHub asset checksum verification failed: ' + file.name)
        print('Uploaded:', file.name)
    # GitHub has one "Latest" badge per repository and it belongs to the newest
    # client. The gateway is a server component: publishing it must never take the
    # badge away from the client release that users download.
    newest = kind == 'client'
    release = api.request('/releases/' + str(release['id']),
                          {'draft': False, 'prerelease': not stable,
                           'make_latest': 'true' if stable and newest else 'false'},
                          method='PATCH')
    print('Published:', release['html_url'])
    if not stable:
        prune_development_releases(api, prefix + '-dev-', keep=2)

def prune_development_releases(api, prefix, keep):
    """Drop older development builds so CI output does not accumulate."""
    try:
        releases = api.request('/releases?per_page=100')
    except urllib.error.HTTPError as error:
        print('Skipped development cleanup:', error.code)
        return
    matching = [r for r in releases if r['tag_name'].startswith(prefix)]
    for release in sorted(matching, key=lambda r: r['created_at'], reverse=True)[keep:]:
        try:
            api.request('/releases/' + str(release['id']), method='DELETE')
            print('Removed old development release:', release['tag_name'])
        except urllib.error.HTTPError as error:
            print('Could not remove', release['tag_name'], error.code)

def main():
    p = argparse.ArgumentParser()
    p.add_argument('--kind', choices=KINDS, required=True)
    p.add_argument('--input', type=Path, required=True)
    p.add_argument('--output', type=Path, required=True)
    p.add_argument('--prepare-only', action='store_true')
    p.add_argument('--tag')
    p.add_argument('--without-android', action='store_true',
                   help='Publish desktop clients only when the Android build is debug')
    args = p.parse_args()
    files = prepare(args.kind, args.input, args.output, args.without_android)
    tag = args.tag or (os.environ.get('GITHUB_REF_NAME') if os.environ.get('GITHUB_REF_TYPE') == 'tag' else None)
    if tag:
        from render_installer import render
        for asset in files:
            if asset.suffix in ('', '.exe') and (tag.encode('ascii') + bytes([0])) not in asset.read_bytes():
                raise RuntimeError('Release tag missing in ' + asset.name)
        manifest = files[-1]
        installer = args.output / 'install.sh'
        installer.write_text(render(tag, manifest.read_text()), encoding='utf-8')
        subprocess.run(['bash', '-n', str(installer)], check=True)
        with manifest.open('a', encoding='utf-8') as stream:
            stream.write(digest(installer) + '  install.sh\n')
        files.insert(-1, installer)
    if not args.prepare_only:
        publish(args.kind, files, os.environ['GITHUB_REPOSITORY'], os.environ['GITHUB_SHA'],
                os.environ['GITHUB_REF_NAME'], os.environ['GITHUB_REF_TYPE'], os.environ['GITHUB_RUN_ID'],
                os.environ['GITHUB_TOKEN'], args.tag)
if __name__ == '__main__': main()
