# Usage: python3 tz_switch.py Asia/Tokyo   (run tz pass)   then   python3 tz_switch.py America/Los_Angeles
import json, subprocess, sys
ORG = 'salescompel-reference-admin-fresh'
def sf(*a): return subprocess.run(['sf', 'api', 'request', 'rest', *a, '-o', ORG], capture_output=True, text=True).stdout
uid = json.loads(sf('/services/oauth2/userinfo'))['user_id']
open('tz.json', 'w').write(json.dumps({'TimeZoneSidKey': sys.argv[1]}))
print(sf(f'/services/data/v65.0/sobjects/User/{uid}', '--method', 'PATCH', '--body', '@tz.json') or 'ok')
