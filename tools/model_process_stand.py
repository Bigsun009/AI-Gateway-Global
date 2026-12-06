"""Developer-only offline CLI integration test; uses synthetic model files."""
import hashlib,json,pathlib,subprocess,sys,tempfile,zipfile,struct
exe=str(pathlib.Path(sys.argv[1]).resolve())
with tempfile.TemporaryDirectory() as tmp:
    root=pathlib.Path(tmp)/'Модели';root.mkdir()
    cfg=root/'gateway.cfg';cfg.write_text('{}',encoding='utf-8')
    state=root/'gateway-state';state.mkdir();(state/'admission.state').write_text('AI-Gateway checkpoint v1\nidle\n',encoding='ascii')
    path=root/'Проверка.omodel';payload=b'synthetic payload'
    manifest=f'''omodel.version=1
container=zip64-store
package.id=fixture
family=Fixture
runtime=onnxruntime
primary.variant=main
payload.count=1
hash=sha256
compression=store
manifest.encoding=utf-8
manifest.newline=lf
payload.0.name=model.onnx
payload.0.role=model
payload.0.variant=main
payload.0.path=payload/model.onnx
payload.0.size={len(payload)}
payload.0.sha256={hashlib.sha256(payload).hexdigest()}
'''
    def package(compression=zipfile.ZIP_STORED):
        with zipfile.ZipFile(path,'w') as z:
            z.writestr('manifest.omf',manifest,compress_type=zipfile.ZIP_STORED)
            z.writestr('payload/model.onnx',payload,compress_type=compression)
        return hashlib.sha256(path.read_bytes()).hexdigest()
    def call(p,*args):
        return subprocess.run([exe,'model-inspect',str(cfg),str(p),*args],capture_output=True,text=True,timeout=15)
    sha=package();r=call(path,sha);assert r.returncode==0,r
    report=json.loads(r.stdout);assert report['kind']=='omodel' and report['package_integrity']=='intact' and report['trusted_provenance']=='verified' and report['runtime_qualification']=='not_tested',report
    assert hashlib.sha256(path.read_bytes()).hexdigest()==sha
    r=call(path,'0'*64);assert r.returncode!=0 and json.loads(r.stdout)['trusted_provenance']=='failed',r
    package(zipfile.ZIP_DEFLATED);r=call(path);assert r.returncode!=0 and json.loads(r.stdout)['package_integrity']=='modified' and not json.loads(r.stdout).get('payloads'),r
    # Standalone GGUF header fixture, not a real inference-ready model.
    gguf=root/'Модель.gguf'
    def string(s):
        b=s.encode();return struct.pack('<Q',len(b))+b
    meta={'general.name':'Fixture','general.architecture':'llama','general.type':'model'}
    gguf.write_bytes(b'GGUF'+struct.pack('<IQQ',3,0,len(meta))+b''.join(string(k)+struct.pack('<I',8)+string(v) for k,v in meta.items()))
    r=call(gguf);assert r.returncode==0,r;report=json.loads(r.stdout);assert report['kind']=='file' and report['architecture']=='llama' and report['runtime_qualification']=='not_tested',report
    journal=state/'recovery.v2.json';snap=json.loads(journal.read_text())['payload'];assert all(x['route']=='model_inspect' and x['phase']=='settled' for x in snap['records']),snap
    assert not snap['system_uncertain']
    before=journal.read_bytes();cfg.write_text('{"host_ram_floor_mib":1048576}')
    total=int(next(line.split()[1] for line in pathlib.Path('/proc/meminfo').read_text().splitlines() if line.startswith('MemTotal:')))
    if total < 1048576*1024:
        r=call(gguf);assert r.returncode!=0 and not r.stdout and journal.read_bytes()==before,r
    print('MODEL CLI / GGUF / PACKAGE / INTEGRITY / PROVENANCE / JOURNAL / RAM GUARD PASS')
