import os,sys
root='force-app/main/default'
def w(p,s):
    os.makedirs(os.path.dirname(p),exist_ok=True); open(p,'w').write(s)
H='<?xml version="1.0" encoding="UTF-8"?>\n'
def field(obj,name,body):
    w(f'{root}/objects/{obj}/fields/{name}.field-meta.xml',H+f'<CustomField xmlns="http://soap.sforce.com/2006/04/metadata">\n  <fullName>{name}</fullName>\n{body}\n</CustomField>\n')
P='Contact'
field(P,'Num__c','<label>Num</label><type>Number</type><precision>18</precision><scale>4</scale>')
field(P,'Cur__c','<label>Cur</label><type>Currency</type><precision>16</precision><scale>2</scale>')
field(P,'Pct__c','<label>Pct</label><type>Percent</type><precision>5</precision><scale>2</scale>')
field(P,'Text__c','<label>Text</label><type>Text</type><length>255</length>')
field(P,'Date__c','<label>Date</label><type>Date</type>')
field(P,'DateTime__c','<label>DateTime</label><type>DateTime</type>')
field(P,'Check__c','<label>Check</label><type>Checkbox</type><defaultValue>false</defaultValue>')
field(P,'Pick__c','''<label>Pick</label><type>Picklist</type><valueSet><restricted>true</restricted><valueSetDefinition><sorted>false</sorted>
<value><fullName>A</fullName><default>false</default><label>A</label></value>
<value><fullName>B</fullName><default>false</default><label>B</label></value>
<value><fullName>C</fullName><default>false</default><label>C</label></value>
</valueSetDefinition></valueSet>''')
field(P,'Account__c','<label>Account</label><type>Lookup</type><referenceTo>Account</referenceTo><relationshipName>SC_Probe_Contacts</relationshipName><relationshipLabel>SC Probe Contacts</relationshipLabel><deleteConstraint>SetNull</deleteConstraint>')
field('Account','Acct_Num__c','<label>Acct Num</label><type>Number</type><precision>18</precision><scale>2</scale>')
