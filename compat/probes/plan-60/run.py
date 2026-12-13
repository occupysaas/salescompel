import json, os, subprocess, sys, decimal, time
import importlib, slots
cases = importlib.import_module(sys.argv[1] if len(sys.argv) > 1 else 'cases')
ORG = 'salescompel-reference-admin-fresh'
IDS = json.load(open('ids.json'))
STATE = sys.argv[2] if len(sys.argv) > 2 else 'state.json'
st = json.load(open(STATE)) if os.path.exists(STATE) else {'done': {}, 'created': []}
def save(): json.dump(st, open(STATE, 'w'), indent=1, ensure_ascii=False)
INPUTS = ['Num__c','Cur__c','Pct__c','Text__c','Date__c','DateTime__c','Check__c','Pick__c','Account__c']
def query(fields):
    recs = [k for k in IDS if not k.startswith('A')]
    soql = ('SELECT Id, LastName, ' + ', '.join(INPUTS) + ', Account__r.Name, Account__r.Acct_Num__c'
            + ''.join(', ' + f for f in fields) + ' FROM Contact WHERE Id IN ('
            + ','.join("'%s'" % IDS[k] for k in recs) + ')')
    import urllib.parse
    out = subprocess.run(['sf', 'api', 'request', 'rest', '/services/data/v65.0/query?q=' + urllib.parse.quote(soql), '-o', ORG],
                         capture_output=True, text=True).stdout
    d = json.loads(out)  # keep raw text for numbers below
    if not isinstance(d, dict): raise SystemExit('query failed: ' + out[:500])
    raw = json.loads(out, parse_float=str, parse_int=str)
    byname = {r['LastName'].replace('SC Probe ', ''): r for r in raw['records']}
    return byname
def deploy():
    out = subprocess.run(['sf', 'project', 'deploy', 'start', '-o', ORG, '-d', 'force-app', '--wait', '30', '--json'],
                         capture_output=True, text=True).stdout
    r = json.loads(out).get('result', {})
    fs = r.get('details', {}).get('componentFailures', [])
    return r.get('status'), (fs if isinstance(fs, list) else [fs])
def tag(c): return c['group'] + ':' + c['id']
HELPERS = os.environ.get('HELPERS') == '1'   # 1: run only the cases that need the helper slots 12-15
pending = [i for i, c in enumerate(cases.C) if tag(c) not in st['done'] and bool(c.get('helpers')) == HELPERS]
BATCH = 12 if HELPERS else slots.NSLOT          # never overwrite the helper slots 12-15
while pending:
    batch = pending[:BATCH]
    assign = list(enumerate(batch))
    slots.write([(k, cases.C[i]) for k, i in assign])
    status, fails = deploy()
    print(time.strftime('%H:%M:%S'), 'batch', batch[0], '..', batch[-1], status, len(fails), flush=True)
    if status != 'Succeeded':
        bad = set()
        for f in fails:
            name = f.get('fullName', '')
            if name.startswith('Contact.F'):
                k = int(name[9:12]); i = batch[k]
                st['done'][tag(cases.C[i])] = {'status': 'problem', 'problem': f['problem'],
                    'line': f.get('lineNumber'), 'col': f.get('columnNumber'), 'captured': time.strftime('%Y-%m-%d')}
                bad.add(i); print('  problem', tag(cases.C[i]), '|', f['problem'][:160], flush=True)
            elif 'no CustomField named' in f.get('problem', ''):
                pass
            else:
                print('  other failure', name, f.get('problem')); save(); sys.exit(1)
        if not bad: print('unexplained failure', fails); save(); sys.exit(1)
        save(); pending = [i for i in pending if i not in bad]; continue
    res = query([slots.slot(k) for k, _ in assign])
    for k, i in assign:
        st['done'][tag(cases.C[i])] = {'status': 'ok', 'slot': slots.slot(k), 'captured': time.strftime('%Y-%m-%d'),
            'values': {rk: r.get(slots.slot(k)) for rk, r in res.items()}}
    st['inputs'] = {rk: {f: r.get(f) for f in INPUTS} | {'parent': r.get('Account__r')} for rk, r in res.items()}
    save(); pending = pending[len(batch):]
print('all done', len(st['done']))
