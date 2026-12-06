"""Offline SDK packer. Inputs: previous DevKit ZIP, supplied SDK directory, empty output directory.
Never runs installers. Original SDK filenames are preserved. No downloads.
"""
import hashlib, json, os, shutil, stat, sys, tarfile, zipfile
from pathlib import Path, PurePosixPath
if len(sys.argv) not in (4,5) or (len(sys.argv)==5 and sys.argv[4]!="--rust-only"): raise SystemExit(__doc__+" [--rust-only]")
rust_only=len(sys.argv)==5
old, inputs, out = map(Path, sys.argv[1:4]); out.mkdir(parents=True, exist_ok=True)
if any(out.iterdir()): raise SystemExit('output must be empty')
LOC={'go':'SDK/Go','fairy':'Libraries/Go/Fairy','gio':'Libraries/Go/Gio','python':'SDK/Python','rust':'SDK/Rust','mingw':'SDK/MinGW','node':'SDK/Node.js'}
def sha(p):
 with p.open('rb') as f: return hashlib.file_digest(f,'sha256').hexdigest()
def safe(name):
 parts=name.split('/')
 if any(not x or x in ('.','..') or x.endswith((' ','.')) or any(c in x for c in '\\:\x00<>|?*"') or x.split('.')[0].upper() in {'CON','PRN','AUX','NUL',*(f'COM{i}' for i in range(1,10)),*(f'LPT{i}' for i in range(1,10))} for x in parts): raise ValueError('unsafe path '+name)
 return Path(*parts)
def put(dst, stream):
 dst.parent.mkdir(parents=True,exist_ok=True)
 if dst.exists(): raise ValueError('duplicate file '+str(dst))
 with dst.open('xb') as f: shutil.copyfileobj(stream,f,1<<20)
def unzip(src, dst, prefix=''):
 seen=set()
 with zipfile.ZipFile(src) as z:
  for i in z.infolist():
   if i.is_dir(): continue
   if not i.filename.startswith(prefix): raise ValueError('unexpected ZIP root')
   name=i.filename[len(prefix):]; rel=safe(name); key=name.casefold()
   if key in seen or stat.S_ISLNK(i.external_attr>>16): raise ValueError('duplicate or link '+name)
   seen.add(key)
   with z.open(i) as f: put(dst/rel,f)
def seal(id,ver,kind,entry,source,notes):
 p=out/LOC[id]/ver
 (p/'Origin.json').write_text(json.dumps({'archive':source.name,'sha256':sha(source),'qualification':notes},ensure_ascii=False,indent=2)+'\n',encoding='utf-8')
 names=set(); lines=[]
 for f in sorted(p.rglob('*')):
  if f.is_symlink(): raise ValueError('link '+str(f))
  if f.is_file():
   n=f.relative_to(p).as_posix(); safe(n)
   if n.casefold() in names: raise ValueError('case collision '+n)
   names.add(n.casefold());lines.append(sha(f)+'  '+n+'\n')
 if len(lines)>50000 or not (p/entry).is_file(): raise ValueError('file limit or missing entry')
 data=''.join(lines).encode();(p/'files.sha256').write_bytes(data)
 (p/'manifest.json').write_text(json.dumps(dict(schema=1,id=id,version=ver,kind=kind,platform='windows-amd64',entry=entry,files=len(lines),file_list_sha256=hashlib.sha256(data).hexdigest()),indent=2)+'\n')
 (p.parent/'active.txt').write_text(ver+'\n');print(id,ver,len(lines),flush=True)
if not rust_only:
 with zipfile.ZipFile(old) as z:
  for i in z.infolist():
   if i.is_dir(): continue
   n=i.filename.split('/')
   if n[0]=='components' and n[1] in ('go','fairy','gio'):
    dst=out/LOC[n[1]]/safe('/'.join(n[2:]))
   elif n[0]=='examples': dst=out/'Templates'/safe('/'.join(['Go Web' if n[1]=='Go-Web' else n[1],*n[2:]]))
   else: continue
   if stat.S_ISLNK(i.external_attr>>16): raise ValueError('link')
   with z.open(i) as f: put(dst,f)
 # Preserve official embedded Python; wheel is supplied for future isolated project installs.
 s=inputs/'python-3.15.2-embed-amd64.zip'; p=out/LOC['python']/'3.15.2';unzip(s,p/'Runtime')
 source=inputs/'Python-3.15.2.tar.xz'
 with tarfile.open(source,'r|xz') as t:
  for m in t:
   if m.isfile() and '/Lib/ensurepip/_bundled/' in m.name and m.name.endswith('.whl'):
    with t.extractfile(m) as f: put(p/'Wheelhouse'/safe(PurePosixPath(m.name).name),f)
 (p/'Wheelhouse'/'Origin.json').write_text(json.dumps({'archive':source.name,'sha256':sha(source)},indent=2)+'\n')
 seal('python','3.15.2','embedded-runtime','Runtime/python.exe',s,'Embedded runtime and offline pip wheel; full headers/import libraries and pip installation not qualified')
 s=inputs/'node-v26.13.1-win-x64.zip';unzip(s,out/LOC['node']/'26.13.1','node-v26.13.1-win-x64/');seal('node','26.13.1','sdk','node.exe',s,'Native execution not qualified')
 s=inputs/'llvm-mingw-20261202-ucrt-x86_64.zip';unzip(s,out/LOC['mingw']/'20261202','llvm-mingw-20261202-ucrt-x86_64/');seal('mingw','20261202','llvm-ucrt','bin/x86_64-w64-mingw32-clang.exe',s,'LLVM-MinGW UCRT; native execution and ABI integration not qualified')
# Install the actual Rust payloads into a relocatable common sysroot without rustup.
s=inputs/'rust-1.100.1-x86_64-pc-windows-gnu.tar';p=out/LOC['rust']/'1.100.1'; selected={'rustc','cargo','rust-std-x86_64-pc-windows-gnu','rust-mingw','rustfmt-preview','clippy-preview'}; found=set(); keys=set()
with tarfile.open(s,'r|xz') as t:
 for m in t:
  parts=m.name.split('/')
  if len(parts)<3 or parts[1] not in selected: continue
  if parts[0]!='rust-1.100.1-x86_64-pc-windows-gnu': raise ValueError('unexpected Rust root')
  if m.isdir(): continue
  if not m.isfile(): raise ValueError('unsupported Rust entry '+m.name)
  found.add(parts[1]); rel='/'.join(parts[2:]); safe(rel)
  if rel=='manifest.in': dst=p/'Licenses'/parts[1]/'manifest.in'
  elif rel.startswith(('bin/','lib/','libexec/','etc/','share/')): dst=p/safe(rel)
  else: dst=p/'Licenses'/parts[1]/safe(rel)
  key=dst.relative_to(p).as_posix().casefold()
  if key in keys:
   # identical shared files are allowed; differing payloads never silently overwrite.
   with t.extractfile(m) as f:
    if hashlib.file_digest(f,'sha256').hexdigest()!=sha(dst):raise ValueError('Rust collision '+str(dst))
  else:
   keys.add(key)
   with t.extractfile(m) as f: put(dst,f)
if found!=selected or not (p/'bin/cargo.exe').is_file(): raise ValueError('missing Rust components')
seal('rust','1.100.1','gnu-sdk','bin/rustc.exe',s,'GNU target with original rust-mingw self-contained linker; selected compiler, Cargo, std, rustfmt, clippy; native execution not qualified')
