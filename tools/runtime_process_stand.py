"""Offline process integration with synthetic model and gateway binary as inert fixture.
The fixture is deliberately NOT a qualified llama.cpp executable.
"""
import hashlib,json,os,pathlib,shutil,struct,subprocess,sys,tempfile
exe=pathlib.Path(sys.argv[1]).resolve()
with tempfile.TemporaryDirectory() as tmp:
    root=pathlib.Path(tmp)/'Модели';root.mkdir();cfg=root/'gateway.cfg';cfg.write_text('{}',encoding='utf-8')
    state=root/'gateway-state';state.mkdir();(state/'admission.state').write_text('AI-Gateway checkpoint v1\nidle\n',encoding='ascii')
    model=root/'Модель.gguf'
    def string(s):
        b=s.encode();return struct.pack('<Q',len(b))+b
    meta={'general.name':'Fixture','general.architecture':'llama','general.type':'model'}
    model.write_bytes(b'GGUF'+struct.pack('<IQQ',3,0,len(meta))+b''.join(string(k)+struct.pack('<I',8)+string(v) for k,v in meta.items()))
    binary=root/'Рантайм.exe';shutil.copyfile(exe,binary)
    def call(op,*args,ok=True):
        r=subprocess.run([str(exe),op,str(cfg),*map(str,args)],capture_output=True,text=True,timeout=20)
        assert (r.returncode==0)==ok,(r.args,r.returncode,r.stdout,r.stderr)
        return json.loads(r.stdout) if r.stdout else None
    m=call('model-register',model);family=m['summary']['runtime_candidate'];assert family=='llama.cpp'
    sha=hashlib.sha256(binary.read_bytes()).hexdigest()
    r=call('runtime-register',family,binary,sha);assert r['qualification']=='not_tested' and r['fingerprint']['sha256']==sha
    assert call('runtimes')['catalog']['runtimes'][0]['id']==r['id']
    assert call('runtime-verify',r['id'])['status']=='content_match'
    v=call('runtime-match',m['id'],r['id']);assert v['status']=='candidate_match_unqualified' and v['launch_allowed'] is False and v['memory_estimate']=='unknown'
    other=root/'Другой.exe';shutil.copyfile(exe,other);r2=call('runtime-register','audio.cpp',other)
    v=call('runtime-match',m['id'],r2['id'],ok=False);assert v['status']=='declared_family_mismatch' and not v['launch_allowed']
    st=binary.stat();raw=bytearray(binary.read_bytes());raw[-1]^=1;binary.write_bytes(raw);os.utime(binary,ns=(st.st_atime_ns,st.st_mtime_ns))
    assert call('runtime-verify',r['id'],ok=False)['status']=='content_changed'
    assert call('runtime-match',m['id'],r['id'],ok=False)['status']=='runtime_content_changed'
    catalog=state/'runtimes.v1.json';before=catalog.read_bytes();call('runtime-register',family,binary,ok=False);assert catalog.read_bytes()==before
    r3=call('runtime-register',family,binary,hashlib.sha256(raw).hexdigest());assert r3['id']==r['id']
    journal=json.loads((state/'recovery.v2.json').read_text())['payload'];assert all(x['route']=='model_inspect' and x['phase']=='settled' for x in journal['records']) and not journal['system_uncertain']
    print('RUNTIME INVENTORY / MATCH / PIN / RESTART / CHANGE / JOURNAL PASS; no execution qualification')
