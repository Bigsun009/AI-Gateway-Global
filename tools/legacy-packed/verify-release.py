"""Verify packed SDKs using the real DevKit Linux binary. Never modify the distribution.
Usage: python verify-release.py WORK_DIR [--all]
"""
import json, pathlib, shutil, subprocess, sys, os, time
W=pathlib.Path(sys.argv[1]);R=W/'compressed'/'DevKit';T=W/'linux'/'DevKit';T.mkdir(exist_ok=True,parents=True)
records=json.loads((W/'compressed-records.json').read_text());d=T/'AI DevKit';gw=T.parent/'AI Gateway'
for x in records:
 if x['entry'] is None:continue
 loc=x['logical_path'];p=T/loc;p.mkdir(parents=True,exist_ok=True)
 for file in (x['version']+'.pack.json','active.txt'):shutil.copy2(R/loc/file,p/file)
 dst=T/x['object_path'];dst.parent.mkdir(parents=True,exist_ok=True)
 if not dst.exists():os.link(R/x['object_path'],dst)
print('Inventory',flush=True)
r=json.loads(subprocess.check_output([d,'inventory'],timeout=30));assert {x['id'] for x in r['components']}=={x['id'] for x in records if x['entry'] is not None};print('INVENTORY_PASS',len(r['components']),flush=True)
r2=json.loads(subprocess.check_output([gw,'devkit-inventory'],timeout=30));assert r==r2;print('AGP_PLUGIN_PASS',flush=True)
for x in records:
 if not x['entry']:continue
 a=time.monotonic();q=subprocess.run([d,'verify',x['id'],x['version']],capture_output=True,timeout=600)
 if q.returncode:print('VERIFY_FAIL',x['id'],q.stderr.decode(errors='replace'),flush=True);continue
 y=json.loads(q.stdout);assert y['files']==x['files'] and y['file_list_sha256']==x['file_list_sha256'];print('VERIFY_PASS',x['id'],x['files'],round(time.monotonic()-a,2),flush=True)
print('VERIFY_END',flush=True)
