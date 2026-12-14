# Phase 2.2: every invalid formula from problems.py and problems2.py, one case per dry-run deploy,
# as a new formula field Account.P000__c (nothing is saved). Output: p2_problems.json
import json, os, sys
sys.path.insert(0, '..')
import common, problems, problems2
OUT = 'p2_problems.json'
res = json.load(open(OUT)) if os.path.exists(OUT) else {}
for p in problems.P + problems2.P:
    if p['id'] in res: continue
    common.clear()
    common.field_file('P000__c', common.formula_body(dict(p, label='P000')))
    status, fs = common.deploy(dry=True)
    mine = [f for f in fs if f.get('fullName') == 'Account.P000__c']
    other = [f for f in fs if f.get('fullName') != 'Account.P000__c']
    res[p['id']] = {'status': status, 'captured': common.today(),
                    'failures': [{'problem': f['problem'], 'line': f.get('lineNumber'), 'col': f.get('columnNumber')} for f in mine],
                    'other': [f.get('fullName', '') + ': ' + f.get('problem', '') for f in other]}
    if status != 'Succeeded' and not mine: res[p['id']]['unattributed'] = True
    json.dump(res, open(OUT, 'w'), indent=1, ensure_ascii=False)
    print(p['id'], status, [f['problem'].split(' <a')[0][:90] for f in mine], other and 'OTHER', flush=True)
