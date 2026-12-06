import concurrent.futures, hashlib, json, os, shutil, stat, sys, tarfile, tempfile, zipfile
from pathlib import Path
D=Path(os.environ['DEVKIT_INPUTS']).resolve(); W=Path(os.environ['DEVKIT_WORK']).resolve(); R=W/'release'/'AI DevKit'
BASE=D/'AI-Gateway-M3.14.10-Build.zip'; EXT=D/'AI-DevKit-0.5.1-Extensions-Python-CMake-Ninja.zip'; FLASK=D/'AI-DevKit-Flask-3.1.3-Cold.zip'
# Existing validated path, ZIP extraction, origin, sealing routines.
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


def pack(p,loc,m,notes,removed):
 obj=W/(m['id']+'.tmp.zip');expanded=0
 with zipfile.ZipFile(obj,'x',compression=zipfile.ZIP_STORED,allowZip64=False) as z:
  for f in sorted(p.rglob('*')):
   if not f.is_file():continue
   n=f.relative_to(p).as_posix();safe(n);expanded+=f.stat().st_size
   zi=zipfile.ZipInfo(n,(2026,12,4,0,0,0));zi.external_attr=0o100644<<16
   with z.open(zi,'w') as dst,f.open('rb') as src:shutil.copyfileobj(src,dst,1<<20)
 h=sha(obj);size=obj.stat().st_size
 if not 0<size<=2<<30 or not 0<expanded<=2<<30:raise ValueError('object size limit')
 with zipfile.ZipFile(obj) as z:assert z.testzip() is None
 store=R/'Data'/'Storage';store.mkdir(parents=True,exist_ok=True);target=store/(h+'.zip')
 if target.exists():assert sha(target)==h;obj.unlink()
 else:obj.rename(target)
 desc={'schema':1,'manifest':m,'object_sha256':h,'archive_bytes':size,'expanded_bytes':expanded}
 base=R/loc;base.mkdir(parents=True,exist_ok=True)
 (base/(m['version']+'.pack.json')).write_text(json.dumps(desc,indent=2)+'\n');(base/'active.txt').write_text(m['version']+'\n')
 print('PACK',m['id'],m['files'],size,flush=True)
 return dict(id=m['id'],version=m['version'],platform='windows-amd64',kind=m['kind'],status='packed-unverified-native',logical_path=loc,entry=m['entry'],object_path='Data/Storage/'+h+'.zip',object_sha256=h,container_bytes=size,expanded_bytes=expanded,files=m['files'],file_list_sha256=m['file_list_sha256'],notes=notes,omitted_count=len(removed),omitted_bytes=sum(x[1] for x in removed))

EXIST=[('go','SDK/Go','1.27.4',BASE,'AI DevKit/'),('fairy','Libraries/Go/Fairy','0.1.35',BASE,'AI DevKit/'),('gio','Libraries/Go/Gio','0.10.3',BASE,'AI DevKit/'),('node','SDK/Node.js','26.13.1',BASE,'AI DevKit/'),('typescript','Tools/TypeScript','5.8.3',BASE,'AI DevKit/'),('python','SDK/Python','3.15.2',EXT,''),('cmake','Tools/CMake','4.5.0',EXT,''),('ninja','Tools/Ninja','1.13.2',EXT,'')]
def extract_prefix(z,p,prefix):
 seen=set()
 for i in z.infolist():
  if i.is_dir() or not i.filename.startswith(prefix):continue
  n=i.filename[len(prefix):];rel=safe(n);key=n.casefold()
  if key in seen or stat.S_ISLNK(i.external_attr>>16):raise ValueError('duplicate or link '+n)
  seen.add(key)
  with z.open(i) as f:put(p/rel,f)

def existing_task(args):
 id,loc,ver,arc,prefix=args
 with tempfile.TemporaryDirectory(dir=W,prefix=id+'-') as tmp:
  p=Path(tmp)
  with zipfile.ZipFile(arc) as z:extract_prefix(z,p,prefix+loc+'/'+ver+'/')
  m=json.loads((p/'manifest.json').read_text()); digest=(p/'files.sha256').read_bytes();assert hashlib.sha256(digest).hexdigest()==m['file_list_sha256']
  for line in digest.decode().splitlines():
   h,n=line.split('  ',1);assert sha(p/safe(n))==h,n
  removed=[];note='Existing Windows component, verified original manifest.'
  if id=='go':
   for name in ['go/test','go/doc']:
    q=p/name
    if q.is_dir():
     removed.extend((str(f.relative_to(p)),f.stat().st_size) for f in q.rglob('*') if f.is_file());shutil.rmtree(q)
   (p/'manifest.json').unlink();(p/'files.sha256').unlink();m=seal(p,id,ver,m['kind'],m['entry']);note+=' Removed Go upstream compiler regression suite and release HTML docs; all compiler and standard library sources kept.'
  return pack(p,loc,m,note,removed)

def new_task(id):
 with tempfile.TemporaryDirectory(dir=W,prefix=id+'-') as tmp:
  p=Path(tmp);removed=[]
  if id=='rust':
   s=D/'rust-1.100.1-x86_64-pc-windows-gnu(1).tar';loc='SDK/Rust';ver='1.100.1';kind='gnu-sdk';entry='bin/rustc.exe';selected={'rustc','cargo','rust-std-x86_64-pc-windows-gnu','rust-mingw','rustfmt-preview','clippy-preview'};found=set();keys=set()
   with tarfile.open(s,'r|*') as t:
    for a in t:
     parts=a.name.split('/')
     if len(parts)<3 or a.isdir():continue
     if parts[1] not in selected:removed.append((a.name,a.size));continue
     if not a.isfile() or parts[0]!='rust-1.100.1-x86_64-pc-windows-gnu':raise ValueError('unsupported Rust entry '+a.name)
     found.add(parts[1]);rel='/'.join(parts[2:]);safe(rel)
     dst=p/safe(rel) if rel.startswith(('bin/','lib/','libexec/','etc/','share/')) else p/'Licenses'/parts[1]/safe(rel)
     key=dst.relative_to(p).as_posix().casefold()
     with t.extractfile(a) as f:
      if key in keys:
       if hashlib.file_digest(f,'sha256').hexdigest()!=sha(dst):raise ValueError('Rust collision '+str(dst))
       removed.append((a.name,a.size))
      else:keys.add(key);put(dst,f)
   if found!=selected or not (p/'bin/cargo.exe').is_file():raise ValueError('missing Rust components '+str(found))
   note='Rust compiler, Cargo, std x64 GNU, rust-mingw, rustfmt, Clippy; rust-docs and optional components omitted.';origin(p,[s],note)
  elif id=='mingw':
   s=D/'llvm-mingw-20261202-ucrt-x86_64(1).zip';loc='SDK/MinGW';ver='20261202';kind='llvm-ucrt';entry='bin/x86_64-w64-mingw32-clang.exe'
   with zipfile.ZipFile(s) as z:unzip(z,p,'llvm-mingw-20261202-ucrt-x86_64/')
   note='LLVM/Clang/LLD, UCRT, Windows targets and required compiler aliases.';origin(p,[s],note)
  elif id=='dotnet':
   s=D/'.NET.ZIP';loc='SDK/.NET';ver='10.0.404';kind='sdk';entry='dotnet.exe'
   with zipfile.ZipFile(s) as z:
    nested=W/'dotnet-input.zip'
    with z.open('.NET/dotnet-sdk-10.0.404-win-x64.zip') as f:put(nested,f)
    with zipfile.ZipFile(nested) as q:unzip(q,p)
    nested.unlink()
    for i in z.infolist():
     if i.filename.endswith('.nupkg'):
      with z.open(i) as f:put(p/'NuGet'/Path(i.filename).name,f)
   (p/'NuGet.Config').write_text('<?xml version="1.0" encoding="utf-8"?>\n<configuration><packageSources><clear/><add key="DevKit" value="NuGet"/></packageSources></configuration>\n',encoding='utf-8')
   note='Windows SDK x64, ASP.NET Core, WPF, WinForms, local NuGet four packs.';origin(p,[s],note)
  elif id=='powershell':
   s=D/'PowerShell-7.7.0-win-x64(1).zip';loc='Tools/PowerShell';ver='7.7.0';kind='tool';entry='pwsh.exe'
   with zipfile.ZipFile(s) as z:unzip(z,p)
   note='Original portable PowerShell Windows x64.';origin(p,[s],note)
  elif id=='graphviz':
   s=D/'windows_10_cmake_Release_Graphviz-16.1.2-win64.zip';loc='Tools/Graphviz';ver='16.1.2';kind='tool';entry='bin/dot.exe'
   with zipfile.ZipFile(s) as z:unzip(z,p,'Graphviz-16.1.2-win64/')
   note='Original Windows x64 ZIP, plugins and libraries.';origin(p,[s],note)
  elif id=='flask':
   loc='Libraries/Python/Flask';ver='3.1.3';kind='python-library';entry='Site/flask/__init__.py'
   with zipfile.ZipFile(FLASK) as z:
    d=json.loads(z.read(loc+'/'+ver+'.pack.json'))
    with z.open('Data/Storage/'+d['object_sha256']+'.zip') as src:put(W/'flask-input.zip',src)
   assert sha(W/'flask-input.zip')==d['object_sha256']
   with zipfile.ZipFile(W/'flask-input.zip') as z:unzip(z,p)
   (W/'flask-input.zip').unlink();(p/'manifest.json').unlink();(p/'files.sha256').unlink()
   note='Flask and dependencies; MarkupSafe Python fallback. Wheelhouse not complete; native unqualified.'
  else:raise ValueError(id)
  m=seal(p,id,ver,kind,entry);return pack(p,loc,m,note,removed)

if __name__=='__main__':
 R.mkdir(parents=True,exist_ok=False)
 records=[]
 with concurrent.futures.ProcessPoolExecutor(max_workers=4) as pool:
  jobs={pool.submit(existing_task,i):i[0] for i in EXIST};jobs.update({pool.submit(new_task,i):i for i in ('rust','mingw','dotnet','powershell','graphviz','flask')})
  for j in concurrent.futures.as_completed(jobs):
   try:records.append(j.result())
   except Exception as e:print('FAILED',jobs[j],repr(e),flush=True)
   (W/'records.json').write_text(json.dumps(records,ensure_ascii=False,indent=2)+'\n',encoding='utf-8')
 s=D/'PortableGit-2.56.1-64-bit.7z.exe';git=R/'Data'/'Incoming'/s.name;git.parent.mkdir(parents=True,exist_ok=True);shutil.copyfile(s,git)
 records.append(dict(id='git',version='2.56.1',platform='windows-amd64',kind='portable-distribution',status='incoming-not-activated',logical_path='Tools/Git',entry=None,object_path=str(git.relative_to(R).as_posix()),object_sha256=sha(git),container_bytes=git.stat().st_size,expanded_bytes=None,files=None,file_list_sha256=None,notes='Original PortableGit SFX; unsupported LZMA options in libarchive. Not activated. Extract with 7-Zip and seal on Windows.',omitted_count=0,omitted_bytes=0))
 with zipfile.ZipFile(BASE) as z:extract_prefix(z,R/'Templates','AI DevKit/Templates/')
 records.sort(key=lambda i:i['id']);(W/'records.json').write_text(json.dumps(records,ensure_ascii=False,indent=2)+'\n',encoding='utf-8');print('PACKAGES_DONE',len(records),flush=True)
