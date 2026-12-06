"""Produce DevKit cold-storage component ZIPs from supplied original files.
No downloads, installations or mutations to existing DevKit trees.
Usage: python tools/storage-package.py INPUT_DIRECTORY EMPTY_OUTPUT_DIRECTORY [dotnet|flask|powershell] [--temperature hot|cold]
Default hot retains ZIP/Deflate level 3. Cold uses level 9 without a format change.
"""
import argparse, hashlib, io, json, os, shutil, stat, sys, tarfile, tempfile, zipfile
from pathlib import Path
parser=argparse.ArgumentParser(description=__doc__)
parser.add_argument('inputs',type=Path);parser.add_argument('out',type=Path)
parser.add_argument('selected',nargs='?',choices=('all','dotnet','flask','powershell'),default='all')
parser.add_argument('--temperature',choices=('hot','cold'),default='hot')
args=parser.parse_args();inputs,out,selected=args.inputs,args.out,args.selected
level=3 if args.temperature=='hot' else 9
out.mkdir(parents=True,exist_ok=True)
if any(out.iterdir()):raise SystemExit('output must be empty')
def sha(p):
 with p.open('rb') as f:return hashlib.file_digest(f,'sha256').hexdigest()
def safe(n):
 if not n or len(n)>4096:raise ValueError(n)
 for p in n.split('/'):
  if not p or p in ('.','..') or p.endswith((' ','.')) or any(ord(c)<32 or c in '\\:<>"|?*' for c in p) or p.split('.')[0].upper() in {'CON','PRN','AUX','NUL','CONIN$','CONOUT$',*(f'COM{i}' for i in '0123456789¹²³'),*(f'LPT{i}' for i in '0123456789¹²³')}:raise ValueError('unsafe path '+n)
 return Path(*n.split('/'))
def put(p,f):
 p.parent.mkdir(parents=True,exist_ok=True)
 with p.open('xb') as g:shutil.copyfileobj(f,g,1<<20)
def unzip(z,p,prefix='',filter=lambda n:True):
 seen=set()
 for i in z.infolist():
  if i.is_dir():continue
  if not i.filename.startswith(prefix):raise ValueError('unexpected root')
  n=i.filename[len(prefix):];rel=safe(n)
  if not filter(n):continue
  key=n.casefold()
  if key in seen or stat.S_ISLNK(i.external_attr>>16):raise ValueError('duplicate or link '+n)
  seen.add(key)
  with z.open(i) as f:put(p/rel,f)
def origin(p,sources,notes):
 (p/'Origin.json').write_text(json.dumps({'sources':[{'file':s.name,'sha256':sha(s)} for s in sources],'qualification':notes},ensure_ascii=False,indent=2)+'\n',encoding='utf-8')
def seal(p,id,ver,kind,entry):
 names=set();lines=[]
 for f in sorted(p.rglob('*')):
  if f.is_symlink():raise ValueError('link')
  if not f.is_file():continue
  n=f.relative_to(p).as_posix();safe(n)
  if n.casefold() in names:raise ValueError('case collision '+n)
  names.add(n.casefold());lines.append(sha(f)+'  '+n+'\n')
 if len(lines)>50000 or not (p/entry).is_file():raise ValueError('file limit or missing entry')
 b=''.join(lines).encode();(p/'files.sha256').write_bytes(b)
 m=dict(schema=1,id=id,version=ver,kind=kind,platform='windows-amd64',entry=entry,files=len(lines),file_list_sha256=hashlib.sha256(b).hexdigest());(p/'manifest.json').write_text(json.dumps(m,indent=2)+'\n');return m
# Preserve ordinary ZIP, not ZIP64 central directories; exact file count, paths and SHA-256.
def package(p,loc,name,m):
 with tempfile.TemporaryDirectory(dir=out) as temp:
  obj=Path(temp)/'object.zip';expanded=0
  with zipfile.ZipFile(obj,'w',compression=zipfile.ZIP_DEFLATED,compresslevel=level,allowZip64=False) as z:
   for f in sorted(p.rglob('*')):
    if f.is_file():
     n=f.relative_to(p).as_posix();safe(n);expanded+=f.stat().st_size
     zi=zipfile.ZipInfo(n,(2026,12,3,0,0,0));zi.external_attr=0o100644<<16;zi.compress_type=zipfile.ZIP_STORED if f.suffix.lower() in ('.nupkg','.whl','.gz','.zip') else zipfile.ZIP_DEFLATED;zi._compresslevel=level
     with z.open(zi,'w') as dst,f.open('rb') as src:shutil.copyfileobj(src,dst,1<<20)
  h=sha(obj);size=obj.stat().st_size
  if not 0<size<=2<<30 or not 0<expanded<=2<<30:raise ValueError('object size limit')
  desc={'schema':1,'manifest':m,'object_sha256':h,'archive_bytes':size,'expanded_bytes':expanded}
  dst=out/name
  with zipfile.ZipFile(dst,'x',allowZip64=False) as z:
   z.write(obj,'Data/Storage/'+h+'.zip',compress_type=zipfile.ZIP_STORED)
   z.writestr(loc+'/'+m['version']+'.pack.json',json.dumps(desc,indent=2)+'\n')
   z.writestr(loc+'/active.txt',m['version']+'\n')
  with zipfile.ZipFile(dst) as z:assert z.testzip() is None
  print(name,m['files'],size,expanded,h,flush=True)
if selected in ('all','dotnet'):
 with tempfile.TemporaryDirectory(dir=out) as t:
  p=Path(t);s=inputs/'dotnet-sdk-10.0.404-win-x64.zip'
  with zipfile.ZipFile(s) as z:unzip(z,p)
  pkgs=[inputs/(n+'.10.0.15.nupkg') for n in ('microsoft.netcore.app.runtime.win-x64','microsoft.windowsdesktop.app.runtime.win-x64','microsoft.aspnetcore.app.runtime.win-x64','microsoft.net.illink.tasks')]
  for q in pkgs:
   with zipfile.ZipFile(q) as z:assert z.testzip() is None
   (p/'NuGet').mkdir(exist_ok=True);shutil.copyfile(q,p/'NuGet'/q.name)
  (p/'NuGet.Config').write_text('<?xml version="1.0" encoding="utf-8"?>\n<configuration><packageSources><clear/><add key="DevKit" value="NuGet"/></packageSources></configuration>\n',encoding='utf-8')
  origin(p,[s,*pkgs],'Original SDK with local runtime packs; offline Windows build/publish not yet qualified. Never write into cached SDK.')
  m=seal(p,'dotnet','10.0.404','sdk','dotnet.exe');package(p,'SDK/.NET','DotNET-10.0.404-Windows-x64.zip',m)
if selected in ('all','flask'):
 with tempfile.TemporaryDirectory(dir=out) as t:
  p=Path(t);s=inputs/'Flask (Python).zip';ms=inputs/'markupsafe-3.0.4.tar.gz';site=p/'Site';site.mkdir();wh=p/'Wheelhouse';wh.mkdir()
  with zipfile.ZipFile(s) as z:
   for i in z.infolist():
    if i.is_dir():continue
    n=Path(i.filename).name
    if n.startswith('markupsafe-'):continue # free-threaded wheel incompatible; source supplied separately
    if n=='flask-3.1.3.tar.gz':continue # original source is preserved in the developer reserve
    if not n.endswith('none-any.whl'):raise ValueError('not universal wheel '+n)
    b=z.read(i);(wh/n).write_bytes(b)
    with zipfile.ZipFile(io.BytesIO(b)) as wheel:unzip(wheel,site)
  with tarfile.open(ms,'r:gz') as z:
   for m in z:
    prefix='markupsafe-3.0.4/src/'
    if m.isfile() and m.name.startswith(prefix+'markupsafe/') and (m.name.endswith(('.py','.pyi','py.typed'))):
     with z.extractfile(m) as f:put(site/safe(m.name[len(prefix):]),f)
    if m.isfile() and m.name.startswith(prefix+'MarkupSafe.egg-info/'):
     with z.extractfile(m) as f:put(site/safe(m.name[len(prefix):]),f)
    if m.isfile() and m.name=='markupsafe-3.0.4/LICENSE.txt':
     with z.extractfile(m) as f:put(p/'Licenses'/'MarkupSafe.txt',f)
  shutil.copyfile(ms,wh/ms.name)
  # MarkupSafe uses native Python fallback; original egg-info; no synthetic wheel.
  assert (site/'markupsafe/_native.py').is_file()
  origin(p,[s,ms],'Universal wheels unpacked for explicit sys.path use; MarkupSafe original Python fallback, source preserved. Not a complete pip wheelhouse. Windows CPython 3.15 and WSGI server native test pending.')
  m=seal(p,'flask','3.1.3','python-library','Site/flask/__init__.py');package(p,'Libraries/Python/Flask','Flask-3.1.3-Windows-x64.zip',m)
if selected in ('all','powershell'):
 with tempfile.TemporaryDirectory(dir=out) as t:
  p=Path(t);s=inputs/'PowerShell-7.7.0-Windows-x64.zip'
  with zipfile.ZipFile(s) as z:
   for i in z.infolist():
    if i.is_dir() or not i.filename.startswith('Tools/PowerShell/7.7.0/'):continue
    n=i.filename[len('Tools/PowerShell/7.7.0/'):];rel=safe(n)
    if stat.S_ISLNK(i.external_attr>>16):raise ValueError('link')
    with z.open(i) as f:put(p/rel,f)
  m=json.loads((p/'manifest.json').read_text());package(p,'Tools/PowerShell','PowerShell-7.7.0-Storage-Windows-x64.zip',m)
