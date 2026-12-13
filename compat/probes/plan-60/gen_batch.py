import os, sys, glob, json
from xml.sax.saxutils import escape
import cases, permset
root = 'force-app/main/default/objects/Contact/fields'
H = '<?xml version="1.0" encoding="UTF-8"?>\n'
def fname(i): return f'F{i:03d}__c'
def field_xml(i, c):
    t = c['type']
    num = f'<precision>18</precision><scale>{c["scale"]}</scale>' if t in ('Number', 'Currency', 'Percent') else ''
    return (H + '<CustomField xmlns="http://soap.sforce.com/2006/04/metadata">\n'
            f'  <fullName>{fname(i)}</fullName>\n  <label>F{i:03d}</label>\n'
            f'  <formula>{escape(c["source"])}</formula>\n'
            f'  <formulaTreatBlanksAs>{c["blanks"]}</formulaTreatBlanksAs>\n'
            f'  <type>{t}</type>{num}\n</CustomField>\n')
def write(idx):
    for p in glob.glob(root + '/F[0-9][0-9][0-9]__c.field-meta.xml'): os.remove(p)
    for i in idx:
        open(f'{root}/{fname(i)}.field-meta.xml', 'w').write(field_xml(i, cases.C[i]))
    permset.write([fname(i) for i in idx])
if __name__ == '__main__':
    a, b = int(sys.argv[1]), int(sys.argv[2])
    skip = set(json.load(open('skip.json'))) if os.path.exists('skip.json') else set()
    write([i for i in range(a, min(b, len(cases.C))) if i not in skip])
