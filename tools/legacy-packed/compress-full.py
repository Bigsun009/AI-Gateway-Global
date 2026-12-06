"""Convert verified ZIP Store packages to bounded Zstandard ZIP objects.
Build-time libzstd 1.5.x required; no runtime dependency in DevKit.
Usage: python compress-full.py WORK_DIR
Input: WORK_DIR/records.json and release/AI DevKit from pack-full.py.
Output: WORK_DIR/compressed/DevKit; no mutation of original package tree.
"""
import ctypes as C, ctypes.util, concurrent.futures, hashlib, json, shutil, sys, zipfile
from pathlib import Path
W=Path(sys.argv[1]); S=W/'release'/'AI DevKit'; R=W/'compressed'/'DevKit';R.mkdir(parents=True,exist_ok=True)
lib=C.CDLL(ctypes.util.find_library('zstd') or 'libzstd.so.1')
class In(C.Structure):_fields_=[('src',C.c_void_p),('size',C.c_size_t),('pos',C.c_size_t)]
class Out(C.Structure):_fields_=[('dst',C.c_void_p),('size',C.c_size_t),('pos',C.c_size_t)]
for n,ret,args in [('ZSTD_createCCtx',C.c_void_p,[]),('ZSTD_freeCCtx',C.c_size_t,[C.c_void_p]),('ZSTD_CCtx_setParameter',C.c_size_t,[C.c_void_p,C.c_int,C.c_int]),('ZSTD_compressStream2',C.c_size_t,[C.c_void_p,C.POINTER(Out),C.POINTER(In),C.c_int]),('ZSTD_isError',C.c_uint,[C.c_size_t]),('ZSTD_getErrorName',C.c_char_p,[C.c_size_t]),('ZSTD_versionString',C.c_char_p,[])]:
 f=getattr(lib,n);f.restype=ret;f.argtypes=args

def check(n):
 if lib.ZSTD_isError(n):raise RuntimeError(lib.ZSTD_getErrorName(n).decode())
 return n
class Zstd:
 def __init__(self,level):
  self.ctx=lib.ZSTD_createCCtx()
  if not self.ctx:raise MemoryError('zstd context')
  try:
   for p,v in [(100,level),(101,23),(200,0),(201,1),(400,0)]:check(lib.ZSTD_CCtx_setParameter(self.ctx,p,v))
  except BaseException:self.close();raise
 def close(self):
  if self.ctx:lib.ZSTD_freeCCtx(self.ctx);self.ctx=None
 def __del__(self):self.close()
 def run(self,data,end):
  a=C.create_string_buffer(data);i=In(C.cast(a,C.c_void_p),len(data),0);chunks=[]
  while True:
   b=C.create_string_buffer(131072);o=Out(C.cast(b,C.c_void_p),len(b),0)
   left=check(lib.ZSTD_compressStream2(self.ctx,C.byref(o),C.byref(i),2 if end else 0))
   if o.pos:chunks.append(b.raw[:o.pos])
   if i.pos==i.size and (not end or left==0):break
  return b''.join(chunks)
 def compress(self,data):return self.run(data,False)
 def flush(self):
  try:return self.run(b'',True)
  finally:self.close()
old_check=zipfile._check_compression;old_get=zipfile._get_compressor
zipfile._check_compression=lambda m:None if m==93 else old_check(m)
zipfile._get_compressor=lambda m,l=None:Zstd(l or 3) if m==93 else old_get(m,l)

def sha(p):
 with p.open('rb') as f:return hashlib.file_digest(f,'sha256').hexdigest()
HOT={'go','fairy','gio','node','typescript','python','ninja','cmake','mingw'}
def run(x):
 x=dict(x);id=x['id'];src=S/x['object_path'];old_size=x['container_bytes'];assert sha(src)==x['object_sha256']
 if not x['entry']:
  dst=R/x['object_path'];dst.parent.mkdir(parents=True,exist_ok=True);shutil.copyfile(src,dst);x.update(compression='original',temperature='incoming');return x
 level=3 if id in HOT else 19
 store=R/'Data'/'Storage';store.mkdir(parents=True,exist_ok=True);tmp=store/(id+'.tmp')
 with zipfile.ZipFile(src) as z, zipfile.ZipFile(tmp,'x',allowZip64=False) as out:
  for i in z.infolist():
   assert not i.is_dir() and i.compress_type==zipfile.ZIP_STORED
   q=zipfile.ZipInfo(i.filename,(2026,12,4,0,0,0));q.external_attr=i.external_attr;q.file_size=i.file_size
   q.compress_type=zipfile.ZIP_STORED if i.file_size<96 or Path(i.filename).suffix.lower() in ('.nupkg','.whl','.gz','.xz','.zip','.png','.jpg','.jpeg','.7z') else 93
   if q.compress_type==93:q._compresslevel=level;q.extract_version=63;q.create_version=63
   with z.open(i) as a,out.open(q,'w') as b:shutil.copyfileobj(a,b,1<<20)
 h=sha(tmp);size=tmp.stat().st_size;dst=store/(h+'.zip');tmp.rename(dst)
 loc=R/x['logical_path'];loc.mkdir(parents=True,exist_ok=True)
 d=json.loads((S/x['logical_path']/(x['version']+'.pack.json')).read_text());d.update(schema=2,object_sha256=h,archive_bytes=size)
 (loc/(x['version']+'.pack.json')).write_text(json.dumps(d,indent=2)+'\n');(loc/'active.txt').write_text(x['version']+'\n')
 x.update(object_path='Data/Storage/'+h+'.zip',object_sha256=h,container_bytes=size,uncompressed_container_bytes=old_size,temperature='hot' if id in HOT else 'cold',compression='ZIP Zstandard '+str(level)+' + Store')
 print('COMPRESSED',id,old_size,size,round(100*size/old_size,2),flush=True);return x
if __name__=='__main__':
 print('libzstd',lib.ZSTD_versionString().decode(),flush=True)
 records=json.loads((W/'records.json').read_text());done=[]
 with concurrent.futures.ProcessPoolExecutor(max_workers=3) as pool:
  jobs={pool.submit(run,x):x['id'] for x in sorted(records,key=lambda x:x['container_bytes'],reverse=True)}
  for j in concurrent.futures.as_completed(jobs):
   done.append(j.result());(W/'compressed-records.json').write_text(json.dumps(sorted(done,key=lambda x:x['id']),ensure_ascii=False,indent=2)+'\n')
 shutil.copytree(S/'Templates',R/'Templates',dirs_exist_ok=True)
 print('DONE',len(done),flush=True)
