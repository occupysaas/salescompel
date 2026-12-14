import os, glob, cases, permset
from gen_batch import field_xml as _fx
root = 'force-app/main/default/objects/Contact/fields'
NSLOT = 16
def slot(k): return f'F{k:03d}__c'
def write(assign):
    """assign: list of (slot index, case dict) - writes only these slot files (plus permset for all slots)."""
    for p in glob.glob(root + '/F[0-9][0-9][0-9]__c.field-meta.xml'): os.remove(p)
    for k, c in assign:
        open(f'{root}/{slot(k)}.field-meta.xml', 'w').write(_fx(k, c))
    permset.write([slot(k) for k in range(NSLOT)])
