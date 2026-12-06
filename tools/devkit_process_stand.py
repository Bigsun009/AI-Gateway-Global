"""Test a real DevKit MCP process and Gateway inventory, no model required.
Pass Linux gateway path and a sibling data-only DevKit directory with a populated component tree.
"""
import json,pathlib,subprocess,sys,tempfile
exe=pathlib.Path(sys.argv[1]).resolve(); d=[str(exe),'devkit']
def call(args):return json.loads(subprocess.check_output([*d,*args],timeout=120))
r=call(['inventory']); assert set(c['id'] for c in r['components'])>={'go','fairy','gio','python','rust','mingw','node','typescript'}
gateway=json.loads(subprocess.check_output([str(exe),'devkit-inventory'],timeout=20));gateway.pop('stack_registry');assert gateway==r
for c in r['components']: assert call(['verify',c['id'],c['version']])['files']>0
for p in (None, 'approved'):
 with tempfile.TemporaryDirectory() as t:
  project=pathlib.Path(t)/'Проект';project.mkdir();(project/'go.mod').write_text('module example\ngo 1.27\n')
  args=['mcp'] if p is None else ['mcp-build',str(project)]
  cfg=call(['mcp-config']+([] if p is None else [str(project)]));assert cfg['mcpServers']['ai-devkit']['args']==['devkit',*args]
  requests=[dict(jsonrpc='2.0',id=1,method='initialize',params={'protocolVersion':'2025-06-18','clientInfo':{'name':'stand','version':'1'},'capabilities':{}}),dict(jsonrpc='2.0',method='notifications/initialized'),dict(jsonrpc='2.0',id=2,method='tools/list'),dict(jsonrpc='2.0',id=3,method='tools/call',params={'name':'devkit_inventory','arguments':{}}),dict(jsonrpc='2.0',id=4,method='tools/call',params={'name':'devkit_go_build','arguments':{}})]
  out=subprocess.run([*d,*args],input=''.join(json.dumps(x)+'\n' for x in requests),text=True,capture_output=True,timeout=30,check=True)
  resp=[json.loads(line) for line in out.stdout.splitlines()]; assert len(resp)==4 and resp[0]['result']['protocolVersion']=='2025-06-18'
  tools=[x['name'] for x in resp[1]['result']['tools']];assert ('devkit_go_build' in tools)==bool(p)
  assert json.loads(resp[2]['result']['content'][0]['text'])['report']['execution_enabled']==bool(p)
  assert ('error' in resp[3]) if p is None else resp[3]['result']['isError']
print('DEVKIT REAL MCP / GATEWAY INVENTORY / SDK INTEGRITY / CONFIG / OPT-IN / NON-WINDOWS REJECTION PASS')
# Additional read-only and opt-in website permissions, real subprocess.
stack=call(['stack']);assert len(stack['packs'])>=40 and any(x['id']=='typescript' and x['version']=='5.8.3' for x in stack['packs'])
assert any(x['id']=='frontend' and x['state']=='not_installed' for x in stack['packs'])
assert call(['plan','frontend-react'])['selected_profile']=='frontend-react'
with tempfile.TemporaryDirectory() as t:
 p=pathlib.Path(t)/'Сайт';p.mkdir();(p/'index.html').write_text('<h1>Привет</h1>',encoding='utf-8');(p/'style.css').write_text('body{}')
 assert call(['analyze',str(p)])['selected_profile']=='static-web'
 for mode in ('mcp-project','mcp-web','mcp-check'):
  requests=[dict(jsonrpc='2.0',id=1,method='initialize',params={'protocolVersion':'2025-06-18'}),dict(jsonrpc='2.0',method='notifications/initialized'),dict(jsonrpc='2.0',id=2,method='tools/list'),dict(jsonrpc='2.0',id=3,method='tools/call',params={'name':'devkit_analyze','arguments':{}}),dict(jsonrpc='2.0',id=4,method='tools/call',params={'name':'devkit_web_package','arguments':{}})]
  out=subprocess.run([*d,mode,str(p)],input=''.join(json.dumps(x)+'\n' for x in requests),text=True,capture_output=True,timeout=30,check=True)
  responses=[json.loads(line) for line in out.stdout.splitlines()];tools=[x['name'] for x in responses[1]['result']['tools']];assert 'devkit_stack' in tools and 'devkit_analyze' in tools and ('devkit_web_package' in tools)==(mode=='mcp-web') and ('devkit_ts_check' in tools)==(mode=='mcp-check')
  if mode=='mcp-web':
   import zipfile
   report=json.loads(responses[3]['result']['content'][0]['text'])['report'];assert report['files']==2 and report['sha256'];z=zipfile.ZipFile(report['artifact']);assert z.testzip() is None and set(z.namelist())=={'index.html','style.css'};z.close()
  else:assert 'error' in responses[3]
print('DEVKIT REAL CURATED STACK / PROJECT ANALYSIS / STATIC PACKAGE / MCP PERMISSIONS PASS')
