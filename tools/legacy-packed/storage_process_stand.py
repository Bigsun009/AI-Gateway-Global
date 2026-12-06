"""Exercise real DevKit process and supplied packed SDKs; no native Windows claims."""
import hashlib,json,os,shutil,subprocess,sys,tempfile,zipfile
from pathlib import Path
if len(sys.argv)!=5:raise SystemExit('usage: storage_process_stand.py DEVKIT DOTNET_ZIP FLASK_ZIP POWERSHELL_ZIP')
exe=Path(sys.argv[1]).resolve();packs=[Path(p).resolve() for p in sys.argv[2:]]
with tempfile.TemporaryDirectory(prefix='DevKit storage Unicode проверка ') as td:
 root=Path(td);bin=root/'AI DevKit';shutil.copy2(exe,bin)
 for p in packs:
  with zipfile.ZipFile(p) as z:
   assert z.testzip() is None
   for i in z.infolist():
    n=Path(i.filename);assert not n.is_absolute() and '..' not in n.parts and not (root/n).exists()
    z.extract(i,root)
 def run(*args):return subprocess.check_output([str(bin),*args],text=True,timeout=300).strip()
 inventory=json.loads(run('inventory'));assert {c['id'] for c in inventory['components']}=={'dotnet','flask','powershell'}
 assert not (root/'Data/Cache').exists();s=json.loads(run('storage-status'));assert s['cache_bytes']==0 and len(s['packed_components'])==3 and not any(x['cached_unverified'] for x in s['packed_components'])
 for id,ver,entry in [('dotnet','10.0.404','dotnet.exe'),('flask','3.1.3','__init__.py'),('powershell','7.7.0','pwsh.exe')]:
  p=Path(run('sdk-path',id));assert p.name==entry and p.is_relative_to(root/'Data/Cache') and p.is_file()
  m=json.loads(run('verify',id,ver));assert m['id']==id and m['version']==ver
  if id=='dotnet':
   assert len(list((p.parent/'NuGet').glob('*.nupkg')))==4 and (p.parent/'NuGet.Config').is_file()
   assert (p.parent/'sdk/10.0.404').is_dir()
  if id=='flask':
   # Host interpreter, isolated from host-installed packages. Test actual supplied Python source/wheels.
   test='''import sys, importlib.metadata as md
sys.path.insert(0,sys.argv[1])
from flask import Flask,render_template_string
from markupsafe import escape
from waitress import create_server
assert md.version('MarkupSafe')=='3.0.4'
assert md.version('Flask')=='3.1.3'
assert str(escape('<a>'))=='&lt;a&gt;'
a=Flask(__name__)
@a.get('/')
def index():return render_template_string('{{name}}',name='<test>')
assert a.test_client().get('/').data==b'&lt;test&gt;'
s=create_server(a,host='127.0.0.1',port=0,threads=1);s.close();s.task_dispatcher.shutdown()
print('Flask isolated import, escaping, route, Waitress bind PASS',sys.version)
'''
   subprocess.run([sys.executable,'-I','-S','-B','-c',test,str(p.parent.parent)],check=True,timeout=20)
  assert Path(run('sdk-path',id))==p
  print(id,ver,m['files'],'cold/warm/verify PASS',flush=True)
 s=json.loads(run('storage-status'));assert all(x['cached_unverified'] for x in s['packed_components'])
 assert s['cache_bytes']==sum(x['expanded_bytes'] for x in s['packed_components']);print('cache bytes',s['cache_bytes'],'PASS',flush=True)
 # Actual MCP inventory has not changed its authorization semantics.
 inp='\n'.join([json.dumps({'jsonrpc':'2.0','id':1,'method':'initialize','params':{'protocolVersion':'2025-06-18'}}),json.dumps({'jsonrpc':'2.0','method':'notifications/initialized'}),json.dumps({'jsonrpc':'2.0','id':2,'method':'tools/call','params':{'name':'devkit_inventory','arguments':{}}})])+'\n'
 out=subprocess.check_output([str(bin),'mcp'],input=inp,text=True,timeout=20)
 assert all(x in out for x in ('dotnet','flask','powershell'));print('MCP inventory PASS',flush=True)
