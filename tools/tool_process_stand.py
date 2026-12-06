"""M3.14.3: old MSYS2 public routes must reject before touching state."""
import pathlib, subprocess, sys,tempfile
exe=str(pathlib.Path(sys.argv[1]).resolve())
with tempfile.TemporaryDirectory() as t:
 p=pathlib.Path(t); cfg=p/'gateway.cfg';cfg.write_text('{}')
 for args in [('smoke-toolchain',str(cfg)),('seal-toolchain',str(p)),('verify-toolchain',str(p)),('inventory',str(cfg)),('--stack-holon',)]:
  r=subprocess.run([exe,*args],capture_output=True,timeout=10)
  assert r.returncode!=0,(args,r)
 assert not (p/'gateway-state').exists()
print('LEGACY MSYS2 PUBLIC ROUTES DISABLED / NO STATE MUTATION PASS')
