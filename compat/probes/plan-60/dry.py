import json, subprocess, sys, importlib, time
import slots
mod = importlib.import_module(sys.argv[1]); out = sys.argv[2]
res = json.load(open(out)) if __import__('os').path.exists(out) else {}
todo = [p for p in mod.P if p['id'] not in res]
BS = int(__import__('os').environ.get('BATCH', slots.NSLOT))
for b in range(0, len(todo), BS):
    batch = todo[b:b + BS]
    placed = [(p.get('slot', k), p) for k, p in enumerate(batch)]
    assert len({k for k, _ in placed}) == len(placed), 'two cases in one slot'
    slots.write(placed)
    o = subprocess.run(['sf', 'project', 'deploy', 'start', '-o', 'salescompel-reference-admin-fresh', '-d', 'force-app', '--dry-run', '--wait', '30', '--json'], capture_output=True, text=True).stdout
    r = json.loads(o).get('result', {})
    fs = r.get('details', {}).get('componentFailures', []); fs = fs if isinstance(fs, list) else [fs]
    byslot, other = {}, []
    for f in fs:
        n = f.get('fullName', '')
        if n.startswith('Contact.F'): byslot.setdefault(int(n[9:12]), []).append(f)
        else: other.append(n + ': ' + f.get('problem', ''))
    for k, p in placed:   # results are looked up by the slot the case was deployed to
        got = byslot.get(k, [])
        res[p['id']] = {'failures': [{'problem': f['problem'], 'line': f.get('lineNumber'), 'col': f.get('columnNumber')} for f in got],
                        'status': r.get('status'), 'other': other, 'captured': time.strftime('%Y-%m-%d'),
                        'unattributed': r.get('status') != 'Succeeded' and not got}
    json.dump(res, open(out, 'w'), indent=1, ensure_ascii=False)
for p in mod.P:
    print(p['id'], '|', [(f['problem'].split(' <a href')[0][:200], f['line'], f['col']) for f in res[p['id']]['failures']])
