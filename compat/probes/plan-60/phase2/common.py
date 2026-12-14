# Phase 2 (fix round 1): Account hosts the inputs, because Contact has no free custom-field slots.
import json, os, subprocess, glob, time
from xml.sax.saxutils import escape
ORG = 'salescompel-reference-admin-fresh'
ROOT = 'force-app/main/default'
H = '<?xml version="1.0" encoding="UTF-8"?>\n'
INPUTS = {
    'Num__c': '<label>Num</label><type>Number</type><precision>18</precision><scale>4</scale>',
    'Text__c': '<label>Text</label><type>Text</type><length>255</length>',
    'Check__c': '<label>Check</label><type>Checkbox</type><defaultValue>false</defaultValue>',
    'Pick__c': '<label>Pick</label><type>Picklist</type><valueSet><restricted>true</restricted><valueSetDefinition><sorted>false</sorted>'
               + ''.join(f'<value><fullName>{v}</fullName><default>false</default><label>{v}</label></value>' for v in 'ABC')
               + '</valueSetDefinition></valueSet>',
    'Account__c': '<label>Account</label><type>Lookup</type><referenceTo>Account</referenceTo><relationshipName>SC_Probe_Children</relationshipName>'
                  '<relationshipLabel>SC Probe Children</relationshipLabel><deleteConstraint>SetNull</deleteConstraint>',
}
def _w(p, s):
    os.makedirs(os.path.dirname(p), exist_ok=True); open(p, 'w').write(s)
def field_file(name, body):
    _w(f'{ROOT}/objects/Account/fields/{name}.field-meta.xml',
       H + f'<CustomField xmlns="http://soap.sforce.com/2006/04/metadata">\n<fullName>{name}</fullName>\n{body}\n</CustomField>\n')
def formula_body(c):
    t = c['type']
    num = f'<precision>18</precision><scale>{c.get("scale", 0)}</scale>' if t in ('Number', 'Currency', 'Percent') else ''
    return (f'<label>{c.get("label", "F")}</label><formula>{escape(c["source"])}</formula>'
            f'<formulaTreatBlanksAs>{c.get("blanks", "BlankAsZero")}</formulaTreatBlanksAs><type>{t}</type>{num}')
def clear():
    for p in glob.glob(f'{ROOT}/objects/Account/fields/*.xml') + glob.glob(f'{ROOT}/permissionsets/*.xml'): os.remove(p)
def permset(fields):
    fp = ''.join(f'<fieldPermissions><editable>false</editable><field>Account.{f}</field><readable>true</readable></fieldPermissions>' for f in fields)
    _w(f'{ROOT}/permissionsets/SC_Formula_Probe_Access.permissionset-meta.xml',
       H + f'<PermissionSet xmlns="http://soap.sforce.com/2006/04/metadata"><label>SC Formula Probe Access</label>{fp}</PermissionSet>\n')
def deploy(dry=False):
    cmd = ['sf', 'project', 'deploy', 'start', '-o', ORG, '-d', 'force-app', '--wait', '30', '--json'] + (['--dry-run'] if dry else [])
    r = json.loads(subprocess.run(cmd, capture_output=True, text=True).stdout).get('result', {})
    fs = r.get('details', {}).get('componentFailures', [])
    return r.get('status'), (fs if isinstance(fs, list) else [fs])
def today(): return time.strftime('%Y-%m-%d')
