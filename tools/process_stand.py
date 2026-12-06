import json, tempfile, pathlib, os, threading, http.server, urllib.request, urllib.error, subprocess, time, socket, signal, sys, struct
# Developer-only host-process test. Use a Linux build of the gateway.
if len(sys.argv)!=2: raise SystemExit("Usage: python tools/process_stand.py /absolute/path/to/linux-gateway")
exe=str(pathlib.Path(sys.argv[1]).resolve())
if not pathlib.Path(exe).is_file(): raise SystemExit("Gateway binary not found")
source=pathlib.Path(__file__).resolve().parents[1]
KEYS={'GATEWAY_UI_KEY':'ui-123456789012345678901234567890','GATEWAY_INFER_KEY':'infer-123456789012345678901234567890','UNSLOTH_API_KEY':'u-test-only','HERMES_API_KEY':'h-test-only'}
def get(url,key,body=None,headers=None):
 request_headers={'Authorization':'Bearer '+key,'Content-Type':'application/json'}
 request_headers.update(headers or {})
 req=urllib.request.Request(url,data=None if body is None else json.dumps(body).encode(),headers=request_headers)
 with urllib.request.urlopen(req,timeout=10) as r: return json.load(r)
strict_ticket = None
active = threading.Event()
allow_finish = threading.Event()
queue_entered = threading.Event()
queue_finish = threading.Event()
class Mock(http.server.BaseHTTPRequestHandler):
 def log_message(self,*a): pass
 def reply(self,obj):
  b=json.dumps(obj).encode();self.send_response(200);self.send_header('Content-Type','application/json');self.send_header('Content-Length',str(len(b)));self.end_headers();self.wfile.write(b)
 def allowed(self):
  return self.headers.get('Authorization')=='Bearer '+self.server.key
 def do_GET(self):
  if not self.allowed():self.send_error(401);return
  if self.server.model=='agent' and self.path=='/v1/capabilities':
   self.reply({'object':'hermes.api_server.capabilities','platform':'hermes-agent','features':{'run_status':True,'run_stop':True}});return
  if self.server.model=='agent' and self.path=='/v1/runs/run_stand':
   self.reply({'object':'hermes.run','run_id':'run_stand','status':'stopping','output':'not exposed'});return
  if self.path!='/v1/models':self.send_error(404);return
  self.reply({'data':[{'id':self.server.model}]})
 def do_POST(self):
  if not self.allowed():self.send_error(401);return
  if self.path!='/v1/chat/completions':self.send_error(404);return
  b=json.loads(self.rfile.read(int(self.headers['Content-Length'])))
  if b['model']!=self.server.model:self.send_error(400);return
  if b['messages'][-1]['content']=='stand-queue':
   queue_entered.set();assert queue_finish.wait(5)
  if b['messages'][-1]['content']=='stand-hold':
   active.set();allow_finish.wait(10);return
  if b['messages'][-1]['content']=='stand-break':self.reply({'error':{'message':'test fault'}});return
  if self.server.model=='agent':
   if b['messages'][-1]['content']=='stand-strict':
    assert not self.headers.get('X-Gateway-Agent-Ticket')
    callback=f'http://127.0.0.1:{port}/callback/v1/chat/completions'
    proof={'X-Gateway-Callback-Token':strict_ticket['callback_token'],'X-Gateway-Callback-Sequence':'1'}
    payload={'model':'llm','messages':b['messages']}
    x=get(callback,KEYS['GATEWAY_INFER_KEY'],payload,proof)
    try:get(callback,KEYS['GATEWAY_INFER_KEY'],payload,proof)
    except urllib.error.HTTPError as e:assert e.code==403;e.close()
    else:raise AssertionError('callback replay accepted')
    self.reply({'model':'agent','choices':[{'message':{'content':'agent:'+x['choices'][0]['message']['content']},'finish_reason':'stop'}]});return
   x=get(f'http://127.0.0.1:{port}/inference/v1/chat/completions',KEYS['GATEWAY_INFER_KEY'],{'model':'llm','messages':b['messages']})
   self.reply({'model':'agent','choices':[{'message':{'content':'agent:'+x['choices'][0]['message']['content']},'finish_reason':'stop'}]})
  else:self.reply({'model':'llm','choices':[{'message':{'content':'stand-ok'},'finish_reason':'stop'}]})
servers=[]
for model,key in [('llm',KEYS['UNSLOTH_API_KEY']),('agent',KEYS['HERMES_API_KEY'])]:
 s=http.server.ThreadingHTTPServer(('127.0.0.1',0),Mock);s.key=key;s.model=model;threading.Thread(target=s.serve_forever,daemon=True).start();servers.append(s)
with socket.socket() as sock:sock.bind(('127.0.0.1',0));port=sock.getsockname()[1]
with tempfile.TemporaryDirectory() as tmp:
 parent=pathlib.Path(tmp);root=parent/'app';root.mkdir();bundle=root/'toolchains/msys2'
 # An empty data-only DevKit catalogue, queried directly by Gateway.
 import shutil
 devkit=parent/'DevKit';devkit.mkdir();(devkit/'SDK').mkdir()
 # Run Gateway one directory below the parent that contains the DevKit fixture.
 original_exe=exe;local_exe=root/'AI Gateway';shutil.copy2(exe,local_exe);exe=str(local_exe)
 cfg=json.loads((source/'gateway.example.cfg').read_text());cfg.update(listen=f'127.0.0.1:{port}',msys2_root="",inference_models=['llm'],timeout_seconds=10)
 for name,s in zip(['unsloth','hermes'],servers):cfg[name].update(base_url=f'http://127.0.0.1:{s.server_port}/v1',model=s.model)
 f=root/'gateway.cfg';f.write_text(json.dumps(cfg));env=dict(os.environ,**KEYS)
 template=json.loads(f.read_text());template['unsloth']['model']='REPLACE_WITH_EXACT_UNSLOTH_MODEL_ID';template['inference_models']=['REPLACE_WITH_EXACT_UNSLOTH_MODEL_ID'];template['hermes']['model']='REPLACE_WITH_EXACT_HERMES_MODEL_ID'
 template_path=root/'template.cfg';template_path.write_text(json.dumps(template));new_path=root/'prepared.cfg'
 subprocess.run([exe,'prepare',str(template_path),str(new_path)],env=env,check=True)
 prepared=json.loads(new_path.read_text());assert prepared['unsloth']['model']=='llm' and prepared['hermes']['model']=='agent' and prepared['inference_models']==['llm']
 original=new_path.read_bytes();assert subprocess.run([exe,'prepare',str(template_path),str(new_path)],env=env,capture_output=True).returncode!=0 and new_path.read_bytes()==original
 print('PREPARE CONFIG / NO OVERWRITE PASS',flush=True)
 report=json.loads(subprocess.check_output([exe,'doctor',str(f)],env=env));assert report['api']['catalogs_ready'] and report['api']['hermes_capabilities']['features']['run_status'] and report['devkit']['contract']==1 and report['devkit']['components']==[]
 assert json.loads(subprocess.check_output([exe,'inspect-run',str(f),'run_stand'],env=env))=={'run_id':'run_stand','status':'stopping','terminal':False}
 print('DOCTOR / CAPABILITY / DEVKIT AGP PASS',flush=True)
 project=parent/'Проект стенда'
 projects=json.loads(subprocess.check_output([exe,'project-create',str(f),'Проект стенда',str(project)],env=env));assert projects['projects'][0]['root']==str(project) and (project/'input').is_dir()
 project_id=projects['active'];assert project_id==projects['projects'][0]['id']
 p=subprocess.Popen([exe,'serve',str(f)],env=env)
 try:
  url=f'http://127.0.0.1:{port}/v1';
  for i in range(40):
   try: models=get(url+'/models',KEYS['GATEWAY_UI_KEY']);break
   except OSError:time.sleep(.1)
  else:raise RuntimeError('not ready')
  print('MODELS:',[x['id'] for x in models['data']]);
  m=get(url+'/gateway/projects',KEYS['GATEWAY_UI_KEY']);assert m['active']==project_id and m['projects']==[{'id':project_id,'name':'Проект стенда'}]
  assert subprocess.run([exe,'projects',str(f)],env=env,capture_output=True).returncode!=0
  print('WORKSPACE CATALOG / OWNER LOCK PASS')
  assert get(url+'/gateway/inspect',KEYS['GATEWAY_UI_KEY'])['catalogs_ready']
  assert get(url+'/gateway/runs/run_stand',KEYS['GATEWAY_UI_KEY'])['terminal'] is False
  for path in ['/gateway/inspect','/gateway/runs/run_stand','/gateway/projects']:
   try:get(url+path,KEYS['GATEWAY_INFER_KEY'])
   except urllib.error.HTTPError as e:assert e.code==401;e.close()
   else:raise AssertionError('inspection allowed with inference key')
  assert get(url+'/gateway/status',KEYS['GATEWAY_UI_KEY'])['uncertain'] is True
  print('READ-ONLY INSPECTION API PASS')
  assert get(url+'/gateway/status',KEYS['GATEWAY_UI_KEY'])['uncertain'] is True
  assert get(url+'/gateway/recover',KEYS['GATEWAY_UI_KEY'],{'confirmed_external_idle':True})['uncertain'] is False
  print('FIRST START CONFIRMATION PASS')
  # M3.8: shadow classification is observable, never an execution grant.
  assert not get(url+'/gateway/analysis',KEYS['GATEWAY_UI_KEY'])['available']
  for key in [KEYS['GATEWAY_INFER_KEY'], 'invalid']:
   try:get(url+'/gateway/analysis',key)
   except urllib.error.HTTPError as e:assert e.code==401;e.close()
   else:raise AssertionError('analysis unauthorized access')
  r=get(url+'/chat/completions',KEYS['GATEWAY_UI_KEY'],{'model':'AI Gateway','messages':[{'role':'user','content':'Собери программу на Go'}]})
  assert r['choices'][0]['message']['content']=='stand-ok'
  analysis=get(url+'/gateway/analysis',KEYS['GATEWAY_UI_KEY'])
  assert analysis['available'] and analysis['mode']=='shadow' and analysis['route']=='chat' and analysis['intent']=='build',analysis
  assert 'Собери' not in json.dumps(analysis,ensure_ascii=False)
  assert not get(url+'/gateway/status',KEYS['GATEWAY_UI_KEY'])['uncertain']
  r=get(url+'/chat/completions',KEYS['GATEWAY_UI_KEY'],{'model':'AI Gateway','messages':[{'role':'user','content':'Разработай приложение Go Pebble + Roaring64'}]})
  assert r['choices'][0]['message']['content']=='stand-ok'
  analysis=get(url+'/gateway/analysis',KEYS['GATEWAY_UI_KEY'])
  assert analysis['engineering_profiles']==['go-indexed'] and analysis['mode']=='shadow' and analysis['rule_version']==3
  assert 'Разработай' not in json.dumps(analysis,ensure_ascii=False)
  print('SHADOW CLASSIFICATION / ENGINEERING PROFILE / AUTH / ORIGINAL ROUTE PASS',flush=True)
  # M3.13.1: live CPU/RAM counters and bounded opt-in direct model admission.
  gpu=get(url+'/gateway/gpu',KEYS['GATEWAY_UI_KEY'])
  assert gpu['state']=='unsupported' and gpu['devices']==[] and gpu['policy']=='observation_only_not_a_resource_limit'
  try:get(url+'/gateway/gpu',KEYS['GATEWAY_INFER_KEY'])
  except urllib.error.HTTPError as e:assert e.code==401
  else:raise AssertionError('gpu unauthorized access')
  first_sample=get(url+'/gateway/telemetry',KEYS['GATEWAY_UI_KEY'])
  assert first_sample['source']=='linux' and first_sample['host_ram']['total_bytes']>0 and first_sample['process_resident_bytes']>0 and first_sample['gpu']=='not_observed'
  try:get(url+'/gateway/telemetry',KEYS['GATEWAY_INFER_KEY'])
  except urllib.error.HTTPError as e:assert e.code==401;e.close()
  else:raise AssertionError('telemetry unauthorized access')
  time.sleep(1.05)
  second_sample=get(url+'/gateway/telemetry',KEYS['GATEWAY_UI_KEY'])
  assert 0<=second_sample['cpu']['host_busy_percent']<=100
  outcome={}
  def queued_request(name,content,headers=None):
   try:outcome[name]=get(url+'/chat/completions',KEYS['GATEWAY_UI_KEY'],{'model':'AI Gateway','messages':[{'role':'user','content':content}]},headers)
   except Exception as e:outcome[name]=e
  a=threading.Thread(target=queued_request,args=('first','stand-queue'));b=threading.Thread(target=queued_request,args=('second','test',{'X-Gateway-Queue':'1'}));a.start()
  try:
   assert queue_entered.wait(3);b.start()
   for _ in range(100):
    snap=get(url+'/gateway/resources',KEYS['GATEWAY_UI_KEY'])
    if snap['queue']['admission_attempt']:break
    time.sleep(.01)
   else:raise AssertionError('queue not visible')
   assert len(snap['leases'])==1 and snap['leases'][0]['phase']=='dispatched' and 'second' not in outcome
  finally:
   queue_finish.set();a.join(5)
   if b.ident is not None:b.join(5)
  assert not a.is_alive() and not b.is_alive() and len(outcome)==2,outcome
  assert all(x['choices'][0]['message']['content']=='stand-ok' for x in outcome.values()),outcome
  snap=get(url+'/gateway/resources',KEYS['GATEWAY_UI_KEY']);assert not snap['leases'] and not snap['queue']['admission_attempt'] and not snap['global_recovery_required']
  print('LIVE CPU/RAM TELEMETRY / QUEUED HTTP ADMISSION PASS',flush=True)

  capabilities=get(url+'/gateway/capabilities',KEYS['GATEWAY_UI_KEY']);assert any(x['path']=='/v1/responses' and x['provider_qualification']=='unverified' for x in capabilities['routes'])
  response=get(url+'/responses',KEYS['GATEWAY_UI_KEY'],{'model':'AI Gateway','input':'Собери программу на Go','store':False});assert response['status']=='completed' and response['output'][0]['content'][0]['text']=='stand-ok'
  assert not get(url+'/gateway/status',KEYS['GATEWAY_UI_KEY'])['uncertain']
  print('RESPONSES API / CAPABILITY SNAPSHOT PASS',flush=True)
  for model,want in [('AI Gateway','stand-ok'),('gateway-hermes','agent:stand-ok')]:
   r=get(url+'/chat/completions',KEYS['GATEWAY_UI_KEY'],{'model':model,'messages':[{'role':'user','content':'Проверка'}]});assert r['choices'][0]['message']['content']==want,r; print(model,'PASS')
   # Real HTTP process: ambiguous response, quarantine, explicit recovery.
  def expect_error(path,body,code):
   try:get(url+path,KEYS['GATEWAY_UI_KEY'],body)
   except urllib.error.HTTPError as e:
    assert e.code==code,(e.code,code);e.close()
   else:raise AssertionError('expected HTTP error')
  expect_error('/chat/completions',{'model':'AI Gateway','messages':[{'role':'user','content':'stand-break'}]},502)
  assert get(url+'/gateway/status',KEYS['GATEWAY_UI_KEY'])['uncertain'] is True
  lease=get(url+'/gateway/resources',KEYS['GATEWAY_UI_KEY']);assert lease['global_recovery_required'] and len(lease['leases'])==1 and lease['leases'][0]['phase']=='quarantined'
  expect_error('/chat/completions',{'model':'AI Gateway','messages':[{'role':'user','content':'test'}]},409)
  expect_error('/gateway/recover',{'confirmed_external_idle':False},400)
  assert get(url+'/gateway/recover',KEYS['GATEWAY_UI_KEY'],{'confirmed_external_idle':True})['uncertain'] is False
  assert get(url+'/chat/completions',KEYS['GATEWAY_UI_KEY'],{'model':'AI Gateway','messages':[{'role':'user','content':'test'}]})['choices'][0]['message']['content']=='stand-ok'
  assert get(url+'/gateway/resources',KEYS['GATEWAY_UI_KEY'])['leases']==[]
  print('QUARANTINE / RESOURCE HOLD / RECOVERY PASS')
  # Explicit session credentials are delivered out of band to this mock agent.
  req=urllib.request.Request(url+'/gateway/agent-ticket',data=b'',headers={'Authorization':'Bearer '+KEYS['GATEWAY_UI_KEY']})
  with urllib.request.urlopen(req,timeout=10) as r:assert r.status==201;strict_ticket=json.load(r)
  assert strict_ticket['project_id']==project_id
  result=get(url+'/chat/completions',KEYS['GATEWAY_UI_KEY'],{'model':'gateway-hermes','messages':[{'role':'user','content':'stand-strict'}]},{'X-Gateway-Agent-Ticket':strict_ticket['start_token']})
  assert result['choices'][0]['message']['content']=='agent:stand-ok'
  tasks=get(url+'/gateway/tasks',KEYS['GATEWAY_UI_KEY']);parent,child=tasks['journal']['records'][-2:]
  assert parent['binding']=='ticket_bound_agent' and child['binding']=='ticket_bound_callback' and child['parent_id']==parent['id'] and child['session_id']==parent['session_id']==strict_ticket['session_id']
  assert child['phase']==parent['phase']=='settled' and parent['project_id']==child['project_id']==project_id
  assert strict_ticket['start_token'] not in json.dumps(tasks) and strict_ticket['callback_token'] not in json.dumps(tasks)
  print('TICKET-BOUND CALLBACK / REPLAY / DURABLE PARENT PASS',flush=True)
  # Simulate ambiguous completion, then abruptly terminate and restart.
  expect_error('/chat/completions',{'model':'AI Gateway','messages':[{'role':'user','content':'stand-break'}]},502)
  p.kill();p.wait(timeout=10)
  p=subprocess.Popen([exe,'serve',str(f)],env=env)
  for i in range(40):
   try: state=get(url+'/gateway/status',KEYS['GATEWAY_UI_KEY']);break
   except OSError:time.sleep(.1)
  else:raise RuntimeError('restart not ready')
  assert state['uncertain'] is True
  expect_error('/chat/completions',{'model':'AI Gateway','messages':[{'role':'user','content':'test'}]},409)
  assert get(url+'/gateway/recover',KEYS['GATEWAY_UI_KEY'],{'confirmed_external_idle':True})['uncertain'] is False
  assert get(url+'/gateway/projects',KEYS['GATEWAY_UI_KEY'])['active']==project_id
  print('RESTART QUARANTINE / WORKSPACE PERSISTENCE PASS')
  # Kill before upstream completes; ensure the dirty checkpoint predates dispatch.
  def pending():
   try:get(url+'/chat/completions',KEYS['GATEWAY_UI_KEY'],{'model':'AI Gateway','messages':[{'role':'user','content':'stand-hold'}]})
   except OSError:return
   raise AssertionError('unexpected completion')
  worker=threading.Thread(target=pending);worker.start()
  try:
   assert active.wait(5),'upstream not reached'
   assert (root/'gateway-state/admission.state').read_text()=='AI-Gateway checkpoint v2\nrecovery.v2.json\n'
   journal=json.loads((root/'gateway-state/recovery.v2.json').read_text())['payload']; assert any(x['phase']=='intent' for x in journal['records'])
   tasks=get(url+'/gateway/tasks',KEYS['GATEWAY_UI_KEY']);assert tasks['journal']==journal and tasks['active'][0]['id']==journal['records'][-1]['id']
   leases=get(url+'/gateway/resources',KEYS['GATEWAY_UI_KEY']);assert len(leases['leases'])==1 and leases['leases'][0]['task_id']==tasks['active'][0]['id'] and leases['leases'][0]['phase']=='dispatched'
   p.kill();p.wait(timeout=10)
   p=subprocess.Popen([exe,'serve',str(f)],env=env)
   for i in range(40):
    try:state=get(url+'/gateway/status',KEYS['GATEWAY_UI_KEY']);break
    except OSError:time.sleep(.1)
   else:raise RuntimeError('restart not ready')
   assert state['uncertain'] is True
   expect_error('/chat/completions',{'model':'AI Gateway','messages':[{'role':'user','content':'test'}]},409)
   assert get(url+'/gateway/tasks',KEYS['GATEWAY_UI_KEY'])['journal']['records'][-1]['phase']=='intent'
   assert get(url+'/gateway/resources',KEYS['GATEWAY_UI_KEY'])['global_recovery_required']
   print('ACTIVE REQUEST CRASH / RESOURCE DIAGNOSTICS PASS')
  finally:
   allow_finish.set();worker.join(timeout=10)
   assert not worker.is_alive()

 finally:
  p.send_signal(signal.SIGINT);assert p.wait(timeout=10)==0
exe=original_exe
# v2 uses the same durable state and aliases; migration never overwrites v1.
with tempfile.TemporaryDirectory() as tmp:
 root=pathlib.Path(tmp);v1=root/'gateway.cfg';v2=root/'gateway.v2.cfg'
 cfg=json.loads((source/'gateway.example.cfg').read_text());cfg.update(listen=f'127.0.0.1:{port}',inference_models=['llm'],timeout_seconds=10)
 for name,s in zip(['unsloth','hermes'],servers):cfg[name].update(base_url=f'http://127.0.0.1:{s.server_port}/v1',model=s.model)
 v1.write_text(json.dumps(cfg));before=v1.read_bytes();env=dict(os.environ,**KEYS)
 subprocess.run([exe,'migrate-config',str(v1),str(v2)],env=env,check=True)
 assert v1.read_bytes()==before
 both=json.loads(v2.read_text());assert both['version']==2
 assert subprocess.run([exe,'migrate-config',str(v1),str(v2)],env=env,capture_output=True).returncode!=0
 both['hermes']['base_url']='';both['host_ram_floor_mib']=1;v2.write_text(json.dumps(both));env.pop('HERMES_API_KEY')
 p=subprocess.Popen([exe,'serve',str(v2)],env=env)
 try:
  url=f'http://127.0.0.1:{port}/v1'
  for i in range(40):
   try: models=get(url+'/models',KEYS['GATEWAY_UI_KEY']);break
   except OSError:time.sleep(.1)
  else:raise RuntimeError('v2 not ready')
  assert [x['id'] for x in models['data']]==['AI Gateway']
  assert not get(url+'/gateway/recover',KEYS['GATEWAY_UI_KEY'],{'confirmed_external_idle':True})['uncertain']
  r=get(url+'/responses',KEYS['GATEWAY_UI_KEY'],{'model':'AI Gateway','input':'test','store':False});assert r['status']=='completed'
  guard=get(url+'/gateway/resources',KEYS['GATEWAY_UI_KEY'])['host_ram_guard'];assert guard['state']=='allowed' and guard['floor_mib']==1 and guard['observed']
  report=get(url+'/gateway/inspect',KEYS['GATEWAY_UI_KEY']);assert report['catalogs_ready'] and report['hermes']['issue']=='disabled'
  cap=get(url+'/gateway/capabilities',KEYS['GATEWAY_UI_KEY']);assert cap['providers'][0]['catalog_state']=='catalog_verified' and not cap['providers'][1]['enabled']
  try:get(url+'/chat/completions',KEYS['GATEWAY_UI_KEY'],{'model':'gateway-hermes','messages':[{'role':'user','content':'test'}]})
  except urllib.error.HTTPError as e:assert e.code==404;e.close()
  else:raise AssertionError('disabled agent route dispatched')
  assert not get(url+'/gateway/status',KEYS['GATEWAY_UI_KEY'])['uncertain']
  print('V2 MIGRATION / MODEL-ONLY PROCESS / DISABLED CREDENTIAL PASS',flush=True)
 finally:
  p.send_signal(signal.SIGINT);assert p.wait(timeout=10)==0
 # M3.13.5: actual process denies a deliberately impossible host RAM floor.
 both['host_ram_floor_mib']=1048576
 v2.write_text(json.dumps(both));p=subprocess.Popen([exe,'serve',str(v2)],env=env)
 try:
  for i in range(40):
   try: get(url+'/models',KEYS['GATEWAY_UI_KEY']);break
   except OSError:time.sleep(.1)
  else:raise RuntimeError('RAM guard process not ready')
  actual=get(url+'/gateway/telemetry',KEYS['GATEWAY_UI_KEY'])['host_ram']
  if actual['total_bytes'] < 1048576*1048576:
   assert not get(url+'/gateway/status',KEYS['GATEWAY_UI_KEY'])['uncertain']
   before=(v2.parent/'gateway-state/recovery.v2.json').read_bytes()
   for endpoint,payload in [('/chat/completions',{'model':'AI Gateway','messages':[{'role':'user','content':'test'}]}),('/responses',{'model':'AI Gateway','input':'test','store':False})]:
    try:get(url+endpoint,KEYS['GATEWAY_UI_KEY'],payload)
    except urllib.error.HTTPError as e:assert e.code==503 and 'RAM' in e.read().decode();e.close()
    else:raise AssertionError('RAM guard bypass')
   snap=get(url+'/gateway/resources',KEYS['GATEWAY_UI_KEY']);assert not snap['leases'] and not snap['global_recovery_required'] and snap['host_ram_guard']['state']=='insufficient' and snap['host_ram_guard']['observed']
   assert (v2.parent/'gateway-state/recovery.v2.json').read_bytes()==before
   print('HOST RAM GUARD / NO INTENT / HTTP 503 PASS',flush=True)
  else:print('HOST RAM GUARD PROCESS DENIAL SKIP: host exceeds maximum test floor',flush=True)
 finally:p.send_signal(signal.SIGINT);assert p.wait(timeout=10)==0
for s in servers:s.shutdown();s.server_close()
print('PROCESS INTEGRATION PASS')
