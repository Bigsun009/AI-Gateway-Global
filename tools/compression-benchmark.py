#!/usr/bin/env python3
"""Read-only benchmark of supplied DevKit distribution ZIPs (requires Python 3 and zstd CLI).
Usage: python tools/compression-benchmark.py report.json distribution.zip [extension.zip ...]
Samples complete files <=2 MiB, deterministic size-budget selection per package.
The tar and ZIP encodings differ; compare archive representations, not just codecs.
"""
import collections, hashlib, io, json, os, pathlib, shutil, subprocess, sys, tarfile, tempfile, time, zipfile

def main():
    if len(sys.argv)<3: raise SystemExit(__doc__)
    exe=shutil.which('zstd')
    if not exe: raise SystemExit('zstd unavailable')
    report={'zstd':subprocess.check_output([exe,'--version'],text=True).strip(),'sample_budget_per_package':2<<20,'packages':[],'measurements':[]}
    digests={}; occurrences=total=0
    sample=[]
    for arg in sys.argv[2:]:
        with zipfile.ZipFile(arg) as z:
            roots=[n[:-len('/manifest.json')] for n in z.namelist() if n.endswith('/manifest.json') and n.count('/')<=4 and json.loads(z.read(n)).get('schema')==1 and 'file_list_sha256' in json.loads(z.read(n))]
            for root in sorted(roots):
                manifest=json.loads(z.read(root+'/manifest.json')); group=[]; used=0; raw=0; nfiles=0
                rows=z.read(root+'/files.sha256');assert hashlib.sha256(rows).hexdigest()==manifest['file_list_sha256']
                for line in rows.decode().splitlines():
                    h,rel=line.split('  ',1);name=root+'/'+rel;info=z.getinfo(name)
                    with z.open(info) as f: actual=hashlib.file_digest(f,'sha256').hexdigest()
                    if h!=actual: raise ValueError('digest mismatch '+name)
                    nfiles+=1;raw+=info.file_size;occurrences+=1;total+=info.file_size
                    if h not in digests:digests[h]=info.file_size
                    if digests[h]!=info.file_size:raise ValueError('digest size mismatch')
                    if 0<info.file_size<=2<<20:group.append((hashlib.sha256(rel.encode()).digest(),name,info.file_size))
                assert nfiles==manifest['files']
                # Largest eligible file first (binary/code), then hashed path order for reproducibility.
                group.sort(); largest=max(group,key=lambda x:(x[2],x[0])) if group else None
                if largest: group.remove(largest);group.insert(0,largest)
                for _,name,n in group:
                    if used+n>2<<20:continue
                    b=z.read(name);sample.append((name,b));used+=n
                    if used>= (2<<20)-512:break
                report['packages'].append({'id':manifest['id'],'version':manifest['version'],'files':nfiles,'logical_bytes':raw,'sample_bytes':used})
    report['dedup']={'files':occurrences,'unique_files':len(digests),'logical_bytes':total,'unique_bytes':sum(digests.values()),'saved_bytes':total-sum(digests.values())}
    report['sample_files']=len(sample);report['sample_bytes']=sum(len(b) for _,b in sample)
    with tempfile.TemporaryDirectory() as td:
        p=pathlib.Path(td); src=p/'sample.tar'
        with tarfile.open(src,'w') as t:
            for n,b in sample:
                i=tarfile.TarInfo(n);i.size=len(b);i.mode=0o644;t.addfile(i,io.BytesIO(b))
        report['tar_bytes']=src.stat().st_size
        for level in (3,9):
            dst=p/f'zip{level}.zip';t=time.perf_counter()
            with zipfile.ZipFile(dst,'w',compression=zipfile.ZIP_DEFLATED,compresslevel=level) as z:
                for n,b in sample:z.writestr(n,b,compress_type=zipfile.ZIP_STORED if pathlib.Path(n).suffix.lower() in ('.nupkg','.whl','.gz','.zip') else zipfile.ZIP_DEFLATED,compresslevel=level)
            elapsed=time.perf_counter()-t;t=time.perf_counter()
            with zipfile.ZipFile(dst) as z:
                for n,b in sample:
                    if z.read(n)!=b:raise ValueError('ZIP roundtrip')
            report['measurements'].append({'format':'zip_deflate','level':level,'bytes':dst.stat().st_size,'compress_seconds':elapsed,'decode_verify_seconds':time.perf_counter()-t})
        with src.open('rb') as f: expected=hashlib.file_digest(f,'sha256').hexdigest()
        for level in (3,9,19,22):
            dst=p/f'z{level}.zst';args=[exe,'-q','-T1',f'-{level}','--zstd=wlog=23','-f',str(src),'-o',str(dst)]
            if level>19:args.insert(1,'--ultra')
            t=time.perf_counter();subprocess.run(args,check=True,timeout=90);elapsed=time.perf_counter()-t
            out=p/'decoded.tar';t=time.perf_counter();subprocess.run([exe,'-q','-d','-f','--memory=32MB',str(dst),'-o',str(out)],check=True,timeout=30)
            with out.open('rb') as f:assert hashlib.file_digest(f,'sha256').hexdigest()==expected
            report['measurements'].append({'format':'tar_zstd','level':level,'window_log':23,'bytes':dst.stat().st_size,'compress_seconds':elapsed,'decode_verify_seconds':time.perf_counter()-t})
            print('level',level,report['measurements'][-1],flush=True)
    pathlib.Path(sys.argv[1]).write_text(json.dumps(report,indent=2)+'\n',encoding='utf-8')
if __name__=='__main__':main()
