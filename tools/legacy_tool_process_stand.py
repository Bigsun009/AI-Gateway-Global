"""Developer-only Linux process test; native Windows tool execution is separate."""
import json, pathlib, subprocess, sys, tempfile

exe = str(pathlib.Path(sys.argv[1]).resolve())
with tempfile.TemporaryDirectory() as tmp:
    root = pathlib.Path(tmp) / 'Проект инструментов'
    root.mkdir()
    cfg = root / 'gateway.cfg'
    limits = dict(cpu_percent=12, memory_mib=512, processes=3)
    cfg.write_text(json.dumps({'tool_limits': limits}), encoding='utf-8')
    state = root / 'gateway-state'
    state.mkdir()
    (state / 'admission.state').write_text('AI-Gateway checkpoint v1\nidle\n', encoding='ascii')
    run = subprocess.run([exe, 'smoke-toolchain', str(cfg)], capture_output=True, text=True, timeout=30)
    assert run.returncode != 0, run
    report = json.loads(run.stdout)
    assert not report['passed'] and 'requires Windows' in report['issue'], report
    assert report['requested_limits'] == limits, report
    journal = state / 'recovery.v2.json'
    snapshot = json.loads(journal.read_text())['payload']
    record = snapshot['records'][-1]
    assert record['route'] == 'toolchain_smoke' and record['binding'] == 'local_operator' and record['phase'] == 'settled', snapshot
    assert not snapshot['system_uncertain'] and record['end'] > record['begin']
    before = journal.read_bytes()
    cfg.write_text(json.dumps({'tool_limits': dict(cpu_percent=0, memory_mib=512, processes=3)}))
    invalid = subprocess.run([exe, 'smoke-toolchain', str(cfg)], capture_output=True, text=True, timeout=30)
    assert invalid.returncode != 0 and 'tool_limits' in invalid.stderr, invalid
    assert journal.read_bytes() == before
    # The host observation guard is enforced by the offline tool Core too.
    meminfo=pathlib.Path('/proc/meminfo').read_text()
    total_kib=int(next(line.split()[1] for line in meminfo.splitlines() if line.startswith('MemTotal:')))
    if total_kib < 1048576 * 1024:
        cfg.write_text(json.dumps({'tool_limits':limits,'host_ram_floor_mib':1048576}))
        run=subprocess.run([exe,'smoke-toolchain',str(cfg)],capture_output=True,text=True,timeout=30)
        assert run.returncode != 0 and 'RAM' in json.loads(run.stdout)['issue'],run
        assert journal.read_bytes()==before
        print('OFFLINE TOOL HOST RAM GUARD / NO NEW INTENT PASS')
    else:
        print('OFFLINE TOOL HOST RAM GUARD SKIP: host exceeds maximum test floor')
    # The next operation must be rejected if the old task is not confirmed idle.
    # Generate a dirty state through a separate fresh directory, not by tampering with journal hashes.
    dirty = pathlib.Path(tmp) / 'dirty'
    dirty.mkdir()
    bad = dirty / 'gateway.cfg'
    bad.write_text('{}')
    run = subprocess.run([exe, 'smoke-toolchain', str(bad)], capture_output=True, text=True, timeout=30)
    assert run.returncode != 0 and 'Допуск не подтверждён' in json.loads(run.stdout)['issue']
    assert json.loads((dirty / 'gateway-state' / 'recovery.v2.json').read_text())['payload']['records'] == []
print('TOOL HOLON / DURABLE INTENT / DEFINITE REJECTION / DIRTY GATE PASS')
