# Turns probe state into internal/formula/testdata/corpus/*.json
import json, re, sys, decimal, importlib
import cases
OUT = sys.argv[1]
st = json.load(open('state.json'))['done']
inputs = json.load(open('state.json'))['inputs']
disc = json.load(open('disc_state.json'))['done']
tok = json.load(open('tokyo_state.json'))['done']
CAPT = '2026-12-13'
INPUT_FIELDS = ['Num__c', 'Cur__c', 'Pct__c', 'Text__c', 'Date__c', 'DateTime__c', 'Check__c', 'Pick__c']
EXCLUDE = {'math:div-third-s17', 'errors:exp-huge', 'date:text-today', 'date:text-now'}
HELPER = ' + '.join(['IF(Num__c > 1, Num__c, 0)'] * 40)
FORMULAS = {
    'logic:inline-ref': {'F013__c': dict(source='F012__c + 1', type='Number', scale=0, blanks='BlankAsZero'),
                         'F012__c': dict(source='1', type='Number', scale=0, blanks='BlankAsZero')},
    'math:inline-ref-expr-3': {'F014__c': dict(source=HELPER, type='Number', scale=2, blanks='BlankAsZero')},
}
def dt(v):
    m = re.fullmatch(r'(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d)\.(\d{3})\+0000', v)
    assert m, v
    return m.group(1) + ('' if m.group(2) == '000' else '.' + m.group(2)) + 'Z'
def num(v, scale):
    d = decimal.Decimal(v)
    q = d.quantize(decimal.Decimal(1).scaleb(-scale))
    assert q == d, (v, scale)
    return format(q, 'f')
def norm_input(f, v):
    if v is None: return None
    if f == 'DateTime__c': return dt(v)
    return v
def want(c, key, rec, v):
    t = c['type']
    dv = disc.get(key, {}).get('values', {}).get(rec, 'n/a')
    if t == 'Checkbox':
        if key in disc and dv is None: return {'error': True}
        assert isinstance(v, bool), (key, v); return {'value': v}
    if v is None:
        assert dv != 'n/a', ('undiscriminated null', key, rec)
        return {'error': True} if dv is None else {'value': None}
    if t in ('Number', 'Currency', 'Percent'): return {'value': num(v, c['scale'])}
    if t == 'DateTime': return {'value': dt(v)}
    return {'value': v}
def case(c, key, rec, v, tz, suffix):
    recs = c['recs']
    o = {'id': c['group'] + '-' + c['id'] + (('-' + rec) if recs and len(recs) > 1 or (recs and rec != 'typ') else '') + suffix,
         'source': c['source'], 'type': c['type'], 'scale': c['scale'], 'blanks': c['blanks'], 'tz': tz}
    ins = {}
    if recs:
        for f in INPUT_FIELDS:
            if re.search(re.escape(f), c['source'], re.I): ins[f] = norm_input(f, inputs[rec][f])
    o['inputs'] = ins
    if 'Account__r' in c['source']:
        p = inputs[rec]['parent']
        o['parent'] = None if p is None else {'Name': p['Name'], 'Acct_Num__c': p['Acct_Num__c']}
    if key in FORMULAS: o['formulas'] = FORMULAS[key]
    o['want'] = want(c, key, rec, v)
    o['evidence'] = 'observed'; o['captured'] = CAPT
    return o
groups = {g: [] for g in ['logic', 'math', 'text', 'date', 'null', 'errors', 'problems']}
for c in cases.C:
    key = c['group'] + ':' + c['id']
    d = st[key]
    if key in EXCLUDE: continue
    if d['status'] == 'problem': continue  # emitted below from the problem list
    for rec in (c['recs'] or ['typ']):
        groups[c['group']].append(case(c, key, rec, d['values'][rec], 'America/Los_Angeles', ''))
        if key in tok:
            tv = tok[key]['values'][rec]
            if tv != d['values'][rec] or c['group'] == 'date':
                groups[c['group']].append(case(c, key, rec, tv, 'Asia/Tokyo', '-tokyo'))
# ---- problems
def msg(p):
    return p.split(' <a href')[0].replace('Contact.', 'SC_Formula_Probe__c.')
CODES = [('does not exist', 'unknown-field'), ('Incorrect parameter type', 'wrong-arg-type'),
         ('Incorrect number of parameters', 'wrong-arg-count'), ('Unknown function', 'unknown-function'),
         ('is a picklist field', 'picklist-usage'), ('Formula result is data type', 'return-type'),
         ('Syntax error', 'syntax'), ('Formula is too long', 'too-long'), ('unique relationships', 'too-many-relationships'),
         ('Compiled formula is too big', 'too-big'), ('refers to itself', 'cycle')]
def code_of(m):
    return next(c for k, c in CODES if k in m)
plist = []
for mod, f in [('problems', 'prob_state.json'), ('problems2', 'prob2_state.json'), ('problems4', 'prob4_state.json'),
               ('problems5', 'prob5_state.json'), ('problems7', 'prob7_state.json')]:
    res = json.load(open(f)); m = importlib.import_module(mod)
    for p in m.P:
        fl = res[p['id']]['failures']
        if not fl: continue
        if p['id'] in ('per-object-relationships', 'too-big-expr-8', 'span-parent-20'): continue
        plist.append((p, msg(fl[0]['problem'])))
for key, code in [('logic:isblank-pick', 'picklist-usage'), ('math:trunc-neg', 'wrong-arg-count')]:
    c = next(x for x in cases.C if x['group'] + ':' + x['id'] == key)
    plist.append((dict(c, id=c['id'], code=code), msg(st[key]['problem'])))
cyc = json.load(open('cycle_real.json'))['details']['componentFailures']
cyc = cyc if isinstance(cyc, list) else [cyc]
plist.append((dict(id='cycle-pair', code='cycle', source='F013__c + 1', type='Number', scale=0, blanks='BlankAsZero',
                   field='F012__c', formulas={'F013__c': dict(source='F012__c + 1', type='Number', scale=0, blanks='BlankAsZero')}),
              msg(cyc[0]['problem'])))
for p, m in plist:
    o = {'id': 'problems-' + {'too-big-own-140': 'too-long-expression', 'syntax-line2': 'unknown-field-line2', 'syntax-line3-col': 'syntax-missing-paren-multiline'}.get(p['id'], p['id']), 'source': p['source'], 'type': p['type'], 'scale': p['scale'], 'blanks': p['blanks'],
         'tz': 'America/Los_Angeles', 'inputs': {}}
    if p['id'] == 'cycle-self': o['field'] = 'F000__c'
    if 'field' in p: o['field'] = p['field']
    if 'formulas' in p: o['formulas'] = p['formulas']
    if p['id'].startswith('too-big-expr'): o['formulas'] = {'F014__c': dict(source=HELPER, type='Number', scale=2, blanks='BlankAsZero')}
    o['want'] = {'problem': {'code': code_of(m), 'message': m}}
    o['evidence'] = 'observed'; o['captured'] = CAPT
    groups['problems'].append(o)
tot = 0
for g, L in groups.items():
    ids = [x['id'] for x in L]; assert len(ids) == len(set(ids)), [i for i in ids if ids.count(i) > 1]
    with open(f'{OUT}/{g}.json', 'w') as fh:
        fh.write('[\n' + ',\n'.join(json.dumps(x, ensure_ascii=False) for x in L) + '\n]\n')
    print(g, len(L)); tot += len(L)
print('total', tot)
