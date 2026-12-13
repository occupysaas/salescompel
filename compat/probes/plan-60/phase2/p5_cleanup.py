# Phase 2.5: remove the permission set assignment, then destroy phase-2 metadata.
import json, os, subprocess, common
q = json.loads(subprocess.run(['sf', 'data', 'query', '-o', common.ORG, '--json', '-q',
    "SELECT Id FROM PermissionSetAssignment WHERE PermissionSet.Name = 'SC_Formula_Probe_Access'"], capture_output=True, text=True).stdout)
for r in q['result']['records']:
    print(subprocess.run(['sf', 'data', 'delete', 'record', '-s', 'PermissionSetAssignment', '-i', r['Id'], '-o', common.ORG], capture_output=True, text=True).returncode)
names = ['Account.' + f for f in list(common.INPUTS) + ['F000__c', 'F001__c']]
os.makedirs('destroy', exist_ok=True)
open('destroy/package.xml', 'w').write(common.H + '<Package xmlns="http://soap.sforce.com/2006/04/metadata"><version>65.0</version></Package>\n')
m = ''.join(f'<members>{n}</members>' for n in names)
open('destroy/destructiveChanges.xml', 'w').write(common.H + f'<Package xmlns="http://soap.sforce.com/2006/04/metadata"><types>{m}<name>CustomField</name></types>'
    '<types><members>SC_Formula_Probe_Access</members><name>PermissionSet</name></types><version>65.0</version></Package>\n')
r = json.loads(subprocess.run(['sf', 'project', 'deploy', 'start', '-o', common.ORG, '--metadata-dir', 'destroy', '--wait', '30', '--json'],
                              capture_output=True, text=True).stdout)['result']
print(r['status'], r.get('numberComponentsDeployed'), r.get('details', {}).get('componentFailures'))
