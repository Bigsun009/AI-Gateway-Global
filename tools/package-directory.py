#!/usr/bin/env python3
"""Package a qualified, clean DevKit directory as a standard maximum-level ZIP.
Usage: python tools/package-directory.py /path/to/DevKit /path/to/AI-DevKit-0.6.0-Full.zip
The original component directories and source distribution remain unchanged.
"""
import argparse, hashlib, json, pathlib, zipfile
p=argparse.ArgumentParser(description=__doc__);p.add_argument('root',type=pathlib.Path);p.add_argument('out',type=pathlib.Path);a=p.parse_args();root=a.root.resolve();assert root.name=='DevKit' and a.out.resolve().is_relative_to(root)==False
m=json.loads((root/'DevKit.json').read_text(encoding='utf-8'));assert m['devkit_version']=='0.6.0' and m['installed_representation']=='version_directory'
def sha(f):
 with f.open('rb') as s:return hashlib.file_digest(s,'sha256').hexdigest()
assert sha(root/'AI DevKit.exe')==m['executable_sha256']
for x in m['packages']:
 q=root/x['path'];assert q.resolve().is_relative_to(root)
 if x.get('representation')=='directory':
  b=(q/'files.sha256').read_bytes();assert hashlib.sha256(b).hexdigest()==x['file_list_sha256'];expected={n:h for h,n in (s.split('  ',1) for s in b.decode().splitlines())};assert len(expected)==x['files']
  actual={f.relative_to(q).as_posix() for f in q.rglob('*') if f.is_file()};assert actual==set(expected)|{'manifest.json','files.sha256'}
  for n,h in expected.items():assert (q/n).resolve().is_relative_to(q) and sha(q/n)==h
 else:assert sha(q)==x['sha256']
with zipfile.ZipFile(a.out,'x',zipfile.ZIP_DEFLATED,compresslevel=9,allowZip64=True) as z:
 for f in sorted(root.rglob('*')):
  n=f.relative_to(root).as_posix();assert not f.is_symlink() and f.resolve().is_relative_to(root)
  if n.startswith(('Data/Registry/','Data/Temp/','Data/Cache/','Data/Index/','Data/Storage/')) or n.endswith('.pack.json'):raise ValueError('not a clean directory-based distribution: '+n)
  if f.is_file():z.write(f,'DevKit/'+n)
with zipfile.ZipFile(a.out) as z:assert z.testzip() is None
print(a.out,a.out.stat().st_size,sha(a.out))
