import slots, subprocess, json
Z = 'BlankAsZero'
H = [
 (12, dict(source='1', type='Number', scale=0, blanks=Z)),
 (13, dict(source='F012__c + 1', type='Number', scale=0, blanks=Z)),
 (14, dict(source='"' + 'a' * 1000 + '"', type='Text', scale=0, blanks=Z)),
 (15, dict(source='Account__r' + '.Parent' * 9 + '.Name', type='Text', scale=0, blanks=Z)),
]
slots.write(H)
o = subprocess.run(['sf', 'project', 'deploy', 'start', '-o', 'salescompel-reference-admin-fresh', '-d', 'force-app', '--wait', '30', '--json'], capture_output=True, text=True).stdout
r = json.loads(o)['result']; print(r['status'], r.get('details', {}).get('componentFailures'))
