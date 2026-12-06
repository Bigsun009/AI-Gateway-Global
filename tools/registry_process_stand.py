"""Developer-only offline registry process integration, synthetic inputs."""
import hashlib,json,os,pathlib,subprocess,sys,tempfile,zipfile,struct
exe=str(pathlib.Path(sys.argv[1]).resolve())
with tempfile.TemporaryDirectory() as tmp:
    root=pathlib.Path(tmp)/'Модели';root.mkdir()
    cfg=root/'gateway.cfg';cfg.write_text('{}',encoding='utf-8')
    state=root/'gateway-state';state.mkdir();(state/'admission.state').write_text('AI-Gateway checkpoint v1\nidle\n',encoding='ascii')
    gguf=root/'Модель.gguf'
    def string(s):
        b=s.encode();return struct.pack('<Q',len(b))+b
    meta={'general.name':'Fixture','general.architecture':'llama','general.type':'model'}
    gguf.write_bytes(b'GGUF'+struct.pack('<IQQ',3,0,len(meta))+b''.join(string(k)+struct.pack('<I',8)+string(v) for k,v in meta.items()))
    def call(op,*args,ok=True):
        r=subprocess.run([exe,op,str(cfg),*map(str,args)],capture_output=True,text=True,timeout=20)
        assert (r.returncode==0)==ok,(r.args,r.returncode,r.stdout,r.stderr)
        return json.loads(r.stdout) if r.stdout else None
    a=call('model-register',gguf);assert a['fingerprint']['sha256']==hashlib.sha256(gguf.read_bytes()).hexdigest()
    v=call('models');assert v['status']=='historical_not_revalidated' and v['catalog']['models'][0]['id']==a['id']
    v=call('model-verify',a['id']);assert v['status']=='content_match' and v['cached_inspection']['summary']['runtime_qualification']=='not_tested'
    st=gguf.stat();gguf.write_bytes(gguf.read_bytes().replace(b'Fixture',b'Changed'));os.utime(gguf,ns=(st.st_atime_ns,st.st_mtime_ns))
    v=call('model-verify',a['id'],ok=False);assert v['status']=='content_changed' and 'cached_inspection' not in v
    b=call('model-register',gguf);assert a['id']==b['id'] and a['fingerprint']!=b['fingerprint']
    path=root/'Пакет.omodel'
    def package(payload):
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
        with zipfile.ZipFile(path,'w',compression=zipfile.ZIP_STORED) as z:
            z.writestr('manifest.omf',manifest);z.writestr('payload/model.onnx',payload)
        return hashlib.sha256(path.read_bytes()).hexdigest()
    sha=package(b'synthetic payload');a=call('model-register',path,sha);assert a['summary']['trusted_provenance']=='verified'
    file=state/'models.v1.json';before=file.read_bytes();sha2=package(b'changed payload!!')
    assert sha!=sha2;call('model-register',path,ok=False);assert file.read_bytes()==before
    b=call('model-register',path,sha2);assert a['id']==b['id'] and b['expected_sha256']==sha2
    journal=json.loads((state/'recovery.v2.json').read_text())['payload'];assert all(r['route']=='model_inspect' and r['phase']=='settled' for r in journal['records']) and not journal['system_uncertain']
    # Corrupted catalog is not re-created or silently repaired.
    raw=bytearray(file.read_bytes());raw[20]^=1;file.write_bytes(raw);call('models',ok=False);assert file.read_bytes()==raw
    print('MODEL REGISTRY CLI / RESTART / CONTENT CHANGE / PIN / JOURNAL / CORRUPTION PASS')
