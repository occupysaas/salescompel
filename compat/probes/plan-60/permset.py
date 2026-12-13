import os
H='<?xml version="1.0" encoding="UTF-8"?>\n'
INPUTS=[('Contact',f) for f in ['Num__c','Cur__c','Pct__c','Text__c','Date__c','DateTime__c','Check__c','Pick__c','Account__c']]+[('Account','Acct_Num__c')]
def write(formula_fields=()):
    fp=''.join(f'<fieldPermissions><editable>true</editable><field>{o}.{f}</field><readable>true</readable></fieldPermissions>\n' for o,f in INPUTS)
    fp+=''.join(f'<fieldPermissions><editable>false</editable><field>Contact.{f}</field><readable>true</readable></fieldPermissions>\n' for f in formula_fields)
    p='force-app/main/default/permissionsets/SC_Formula_Probe_Access.permissionset-meta.xml'
    os.makedirs(os.path.dirname(p),exist_ok=True)
    open(p,'w').write(H+f'''<PermissionSet xmlns="http://soap.sforce.com/2006/04/metadata">
<label>SC Formula Probe Access</label>
{fp}</PermissionSet>
''')
if __name__=='__main__': write()
