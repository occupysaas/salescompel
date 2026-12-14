# Phase 2.4: literal-only precedence cases as real Account formula fields F000__c/F001__c, read over REST.
# Output: p4_precedence.json
import json, subprocess, urllib.parse, common
CASES = [('prec-pow-mul', '2^3*2'), ('prec-mul-pow-left', '2*2^3'), ('prec-pow-add', '2^1+1'), ('prec-add-pow', '1+2^2'),
         ('prec-div-pow', '8/2^2'), ('prec-pow-div', '2^2/2'), ('prec-neg-pow-mul', '-2^2*3'), ('prec-pow-neg-mul', '2^-1*4'),
         ('prec-sub-pow', '10-2^2'), ('prec-neg-mul', '-2*3^2')]
def rest(path, method='GET', body=None):
    cmd = ['sf', 'api', 'request', 'rest', path, '-o', common.ORG, '--method', method]
    if body is not None:
        open('body.json', 'w').write(json.dumps(body)); cmd += ['--body', '@body.json']
    return subprocess.run(cmd, capture_output=True, text=True).stdout
# A fresh fixture every run; only the ID returned by this creation is ever deleted.
created = json.loads(rest('/services/data/v65.0/sobjects/Account', 'POST', {'Name': 'SC Probe Prec'}))
if not isinstance(created, dict) or not created.get('success'):
    raise SystemExit('could not create the probe account: ' + json.dumps(created))
acct = created['id']
R = {}
try:
    for i in range(0, len(CASES), 2):
        pair = CASES[i:i + 2]
        common.clear()
        slots = []
        for k, (cid, src) in enumerate(pair):
            f = f'F00{k}__c'; slots.append((f, cid, src))
            common.field_file(f, common.formula_body(dict(source=src, type='Number', scale=4, label=f[:4])))
        common.permset(['F000__c', 'F001__c'])
        status, fs = common.deploy()
        if status != 'Succeeded':
            for f in fs: print('FAIL', f.get('fullName'), f.get('problem'))
            for f, cid, src in slots:
                R[cid] = {'source': src, 'failures': [x.get('problem') for x in fs if x.get('fullName') == 'Account.' + f]}
            continue
        q = urllib.parse.quote(f"SELECT F000__c, F001__c FROM Account WHERE Id = '{acct}'")
        rec = json.loads(rest('/services/data/v65.0/query?q=' + q), parse_float=str, parse_int=str)['records'][0]
        for f, cid, src in slots:
            R[cid] = {'source': src, 'scale': 4, 'value': rec[f], 'captured': common.today()}
            print(cid, src, '=>', rec[f], flush=True)
    json.dump(R, open('p4_precedence.json', 'w'), indent=1)
finally:
    d = subprocess.run(['sf', 'data', 'delete', 'record', '-s', 'Account', '-i', acct, '-o', common.ORG],
                       capture_output=True, text=True)
    if d.returncode != 0:
        raise SystemExit(f'could not delete probe account {acct}: {d.stdout}{d.stderr}')
    print('deleted probe account', acct)
