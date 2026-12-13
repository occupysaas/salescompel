# Phase 2.3: cycle detection with correct attribution. Output: p3_cycles.json
import json, common
N = lambda s: dict(source=s, type='Number', scale=0)
def run(name, defs, dry):
    common.clear()
    for f, c in defs.items(): common.field_file(f, common.formula_body(dict(c, label=f[:4])))
    common.permset(['F000__c', 'F001__c'])
    status, fs = common.deploy(dry=dry)
    out = {'dry_run': dry, 'defs': {f: c['source'] for f, c in defs.items()}, 'status': status, 'captured': common.today(),
           'failures': [{'field': f.get('fullName'), 'problem': f.get('problem'), 'line': f.get('lineNumber'), 'col': f.get('columnNumber')} for f in fs]}
    print(name, status, [(x['field'], x['problem'][:160]) for x in out['failures']], flush=True)
    return out
R = {}
R['setup'] = run('setup', {'F000__c': N('1'), 'F001__c': N('F000__c + 1')}, False)
R['dry-close-one'] = run('dry-close-one', {'F000__c': N('F001__c + 1')}, True)
R['dry-both'] = run('dry-both', {'F000__c': N('F001__c + 1'), 'F001__c': N('F000__c + 1')}, True)
R['dry-self'] = run('dry-self', {'F000__c': N('F000__c + 1')}, True)
R['real-both'] = run('real-both', {'F000__c': N('F001__c + 1'), 'F001__c': N('F000__c + 1')}, False)
R['real-close-one'] = run('real-close-one', {'F000__c': N('F001__c + 1')}, False)
R['real-self'] = run('real-self', {'F000__c': N('F000__c + 1')}, False)
json.dump(R, open('p3_cycles.json', 'w'), indent=1)
