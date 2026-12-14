import json, subprocess, records
ORG = 'salescompel-reference-admin-fresh'
def rest(method, path, body=None):
    cmd = ['sf', 'api', 'request', 'rest', path, '-o', ORG, '--method', method]
    if body is not None:
        open('body.json', 'w').write(json.dumps(body)); cmd += ['--body', '@body.json']
    out = subprocess.run(cmd, capture_output=True, text=True)
    return out.stdout
ids = {}
for k, a in records.ACCOUNTS.items():
    r = json.loads(rest('POST', '/services/data/v65.0/sobjects/Account', a)); ids[k] = r['id']
for k, rec in records.RECORDS.items():
    body = {kk: v for kk, v in rec.items() if kk != 'acct'}
    body['LastName'] = 'SC Probe ' + k
    body['Account__c'] = ids[rec['acct']] if rec['acct'] else None
    r = rest('POST', '/services/data/v65.0/sobjects/Contact', body)
    print(k, r[:200]); ids[k] = json.loads(r)['id']
json.dump(ids, open('ids.json', 'w'), indent=1)
