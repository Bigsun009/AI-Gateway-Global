"""Offline process-level storage lifecycle test for M3.14.9; requires a real built AI DevKit executable.
Runs exclusively in a disposable directory with tiny synthetic ZIP SDKs; no real user data.
Usage: python tools/cache_lifecycle_process_stand.py PATH_TO_DEVKIT
"""
import hashlib
import io
import json
import shutil
import subprocess
import sys
import tempfile
import zipfile
from pathlib import Path


def require(condition, description):
    if not condition:
        raise AssertionError(description)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def create_pack(root, version):
    base = root / 'SDK' / 'Go'
    store = root / 'Data' / 'Storage'
    base.mkdir(parents=True, exist_ok=True)
    store.mkdir(parents=True, exist_ok=True)
    payload = ('fixture only ' + version).encode()
    entry = 'go/bin/go.exe'
    file_list = f'{sha(payload)}  {entry}\n'.encode()
    manifest = dict(schema=1, id='go', version=version, kind='sdk',
                    platform='windows-amd64', entry=entry, files=1,
                    file_list_sha256=sha(file_list))
    files = {'manifest.json': json.dumps(manifest).encode(), 'files.sha256': file_list, entry: payload}
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, 'w', compression=zipfile.ZIP_DEFLATED) as z:
        for name, data in files.items():
            info = zipfile.ZipInfo(name)
            info.create_system = 3
            info.external_attr = (0o100600 << 16)
            info.compress_type = zipfile.ZIP_DEFLATED
            z.writestr(info, data)
    packed = buf.getvalue()
    digest = sha(packed)
    (store / (digest + '.zip')).write_bytes(packed)
    descriptor = dict(schema=1, manifest=manifest, object_sha256=digest,
                      archive_bytes=len(packed), expanded_bytes=sum(map(len, files.values())))
    (base / (version + '.pack.json')).write_text(json.dumps(descriptor), encoding='utf-8')
    (base / 'active.txt').write_text(version + '\n', encoding='utf-8')
    return digest


def main():
    if len(sys.argv) != 2:
        raise SystemExit(__doc__)
    source = Path(sys.argv[1]).resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix='DevKit lifecycle проверка ') as td:
        root = Path(td)
        exe = root / ('AI DevKit.exe' if sys.platform == 'win32' else 'AI DevKit')
        shutil.copy2(source, exe)
        cache = root / 'Data' / 'Cache'
        registry = root / 'Data' / 'Registry'
        first = create_pack(root, '1.0')
        second = create_pack(root, '2.0')
        def run(*args, fail=False):
            p = subprocess.run([str(exe), *args], cwd=root, capture_output=True,
                               text=True, encoding='utf-8', timeout=60)
            require((p.returncode != 0) == fail, f'{args}: {p.returncode} {p.stdout} {p.stderr}')
            return p.stdout.strip()
        require(run('version') == '0.5.1', 'expected new DevKit executable')
        status = json.loads(run('storage-status'))
        require(status['cache_limit_bytes'] == 8 << 30 and not cache.exists(), 'status passive/default')
        run('storage-limit-mib', '1')
        run('verify', 'go', '1.0')
        path = Path(run('sdk-path', 'go'))
        require(path.is_file() and path.parent.parent.parent == cache / second, 'path export')
        policy_path = registry / 'storage-policy.json'
        before_policy = policy_path.read_bytes()
        preview = json.loads(run('storage-clean'))
        require(preview['dry_run'] and preview['eligible'] == [first] and not preview['removed'], 'preview')
        require(policy_path.read_bytes() == before_policy, 'preview mutates policy')
        unknown = cache / 'untracked'; unknown.mkdir(); (unknown / 'user.txt').write_text('keep')
        (registry / 'build.lock').mkdir()
        run('storage-clean', '--clients-stopped', fail=True)
        require((cache / first).is_dir() and (registry / 'build.lock').is_dir(), 'persistent barrier')
        (registry / 'build.lock').rmdir()
        clean = json.loads(run('storage-clean', '--clients-stopped'))
        require(clean['removed'] == [first] and clean['after_known'], 'apply')
        require(not (cache / first).exists() and path.is_file() and (unknown / 'user.txt').is_file(), 'protected paths')
        require((root / 'Data' / 'Storage' / (first + '.zip')).is_file(), 'cold source preserved')
        status = json.loads(run('storage-status'))
        require(status['pinned_entries'] == 1 and status['cache_limit_bytes'] == 1 << 20, 'persistent pin and limit')
        run('verify', 'go', '1.0')
        require((cache / first).is_dir(), 'rematerialization')
        # Corrupt the durable policy; no deletion or path disclosure is allowed.
        policy_path.write_text('{}', encoding='utf-8')
        run('storage-clean', '--clients-stopped', fail=True)
        run('sdk-path', 'go', fail=True)
        require((cache / first).is_dir() and path.is_file(), 'fail closed')
        print('cache lifecycle process stand PASS')


if __name__ == '__main__':
    main()
