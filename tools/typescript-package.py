"""Seal an original cached TypeScript npm tarball, without network or scripts.
Usage: python tools/typescript-package.py TARBALL OUTPUT_ROOT
"""
import base64, hashlib, json, shutil, sys, tarfile
from pathlib import Path
if len(sys.argv)!=3: raise SystemExit(__doc__)
source,root=map(Path,sys.argv[1:]); raw=source.read_bytes()
# Pin the exact cached tarball; this is cache integrity, not a publisher signature.
want='p1diW6TqL9L07nNxvRMM7hMMw4c5XOo/1ibL4aAIGmSAt9slTE1Xgw5KWuof2uTOvCg9BY7ZRi+GaF+7sfgPeQ=='
if base64.b64encode(hashlib.sha512(raw).digest()).decode()!=want: raise SystemExit('unexpected TypeScript tarball')
p=root/'Tools'/'TypeScript'/'5.8.3';p.mkdir(parents=True,exist_ok=False)
seen=set()
with tarfile.open(source,'r:gz') as t:
 for m in t:
  if m.isdir():continue
  parts=m.name.split('/'); names=parts[1:]
  if parts[0]!='package' or not names or not m.isfile() or any(not n or n in ('.','..') or n.endswith((' ','.')) or any(c in n for c in '\\:\x00<>|?*"') for n in names): raise ValueError(m.name)
  key='/'.join(names).casefold()
  if key in seen: raise ValueError('duplicate file')
  seen.add(key); dst=p.joinpath(*names);dst.parent.mkdir(parents=True,exist_ok=True)
  with t.extractfile(m) as f,dst.open('xb') as o:shutil.copyfileobj(f,o)
meta=json.loads((p/'package.json').read_text());assert meta['name']=='typescript' and meta['version']=='5.8.3' and not meta.get('dependencies')
(p/'Origin.json').write_text(json.dumps({'archive':source.name,'sha256':hashlib.sha256(raw).hexdigest(),'npm_integrity':'sha512-'+want,'qualification':'cached npm archive; no current publisher verification; pure JavaScript compiler; Windows invocation not qualified'},indent=2)+'\n')
lines=[]
for f in sorted(p.rglob('*')):
 if f.is_file():lines.append(hashlib.sha256(f.read_bytes()).hexdigest()+'  '+f.relative_to(p).as_posix()+'\n')
b=''.join(lines).encode();(p/'files.sha256').write_bytes(b);(p/'manifest.json').write_text(json.dumps(dict(schema=1,id='typescript',version='5.8.3',kind='compiler',platform='windows-amd64',entry='lib/tsc.js',files=len(lines),file_list_sha256=hashlib.sha256(b).hexdigest()),indent=2)+'\n');(p.parent/'active.txt').write_text('5.8.3\n');print('TypeScript files:',len(lines))
