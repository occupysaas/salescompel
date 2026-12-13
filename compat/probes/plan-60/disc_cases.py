# Discriminators: tell #Error! (whole formula null) from a genuine blank result.
import json, cases as base
st = json.load(open('state.json'))
C = []
for c in base.C:
    d = st['done'].get(c['group'] + ':' + c['id'])
    if d is None: continue   # not run yet (e.g. helper cases before step 7)
    if d['status'] != 'ok': continue
    recs = c['recs'] or ['typ']
    vals = [d['values'][r] for r in recs]
    if c['type'] == 'Checkbox':
        if c['group'] != 'errors' and not c['id'].startswith(('isblank', 'isnull')): continue
        src = '"[" & IF(' + c['source'] + ', "T", "F") & "]"'
    else:
        if all(v is not None for v in vals): continue
        src = '"[" & IF(ISBLANK(' + c['source'] + '), "B", "V") & "]"'
    C.append(dict(group=c['group'], id=c['id'], source=src, type='Text', scale=0, blanks=c['blanks'], recs=c['recs']))
