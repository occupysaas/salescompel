# Turns the probe captures into internal/formula/testdata/corpus/*.json.
# Usage (from this directory): python3 gen_corpus.py <corpus dir>
# Reads (private, not committed): state.json, disc_state.json, tokyo_state.json, prob5_state.json,
# prob7_state.json, phase2/p2_problems.json, phase2/p3_cycles.json, phase2/p4_precedence.json.
import json, re, sys, decimal, importlib
import cases
OUT = sys.argv[1]
def load(path):
    try:
        with open(path) as fh: return json.load(fh)
    except FileNotFoundError:
        raise SystemExit('missing capture ' + path + ': run the probe step that writes it first')
S = load('state.json')
st, inputs = S['done'], S['inputs']
_missing = [c['group'] + ':' + c['id'] for c in cases.C if c['group'] + ':' + c['id'] not in st]
if _missing: raise SystemExit('probe run incomplete, missing from state.json: ' + ', '.join(_missing))
disc = load('disc_state.json')['done']
tok = load('tokyo_state.json')['done']
INPUT_FIELDS = ['Num__c', 'Cur__c', 'Pct__c', 'Text__c', 'Date__c', 'DateTime__c', 'Check__c', 'Pick__c']
EXCLUDE = {'math:div-third-s17', 'errors:exp-huge', 'date:text-today', 'date:text-now'}
Z = 'BlankAsZero'
HELPER = ' + '.join(['IF(Num__c > 1, Num__c, 0)'] * 40)
FORMULAS = {
    'logic:inline-ref': {'F013__c': dict(source='F012__c + 1', type='Number', scale=0, blanks=Z),
                         'F012__c': dict(source='1', type='Number', scale=0, blanks=Z)},
    'math:inline-ref-expr-3': {'F014__c': dict(source=HELPER, type='Number', scale=2, blanks=Z)},
}
# Related objects a relationship case needs, beyond the probe fields. Relationship name -> target object.
SCHEMA = {
    'SC_Formula_Probe__c': {'relationships': {'Account__r': 'Account', 'Owner': 'User', 'CreatedBy': 'User', 'LastModifiedBy': 'User'}},
    'Account': {'fields': {'Name': 'Text', 'Acct_Num__c': 'Number(18,2)'},
                'relationships': {'Parent': 'Account', 'Owner': 'User', 'CreatedBy': 'User', 'LastModifiedBy': 'User'}},
    'User': {'fields': {'Alias': 'Text', 'LastName': 'Text'}, 'relationships': {'Manager': 'User'}},
}
OTHER_REL = re.compile(r'(?<![\w.])(Owner|CreatedBy|LastModifiedBy)\.')
DEEP = re.compile(r'Account__r\.(?!(Name|Acct_Num__c)\b)')
def needs_schema(src): return bool(DEEP.search(src) or OTHER_REL.search(src))

def refs(src, formulas):
    """Probe input fields a formula reads, directly or through referenced formula fields."""
    srcs = [src] + [f['source'] for f in (formulas or {}).values()]
    found = set()
    for s in srcs:
        for f in INPUT_FIELDS:
            if re.search(r'(?<![\w.])' + re.escape(f) + r'(?!\w)', s, re.I): found.add(f)
    return [f for f in INPUT_FIELDS if f in found]
def dt(v):
    m = re.fullmatch(r'(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d)\.(\d{3})\+0000', v)
    assert m, v
    return m.group(1) + ('' if m.group(2) == '000' else '.' + m.group(2)) + 'Z'
def num(v, scale):
    d = decimal.Decimal(v)
    q = d.quantize(decimal.Decimal(1).scaleb(-scale))
    assert q == d, (v, scale)
    return format(q, 'f')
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
def case(c, key, rec, v, tz, suffix, captured):
    recs = c['recs']
    named = recs and (len(recs) > 1 or rec != 'typ')
    o = {'id': c['group'] + '-' + c['id'] + ('-' + rec if named else '') + suffix,
         'source': c['source'], 'type': c['type'], 'scale': c['scale'], 'blanks': c['blanks'], 'tz': tz}
    fm = FORMULAS.get(key)
    o['inputs'] = {f: (dt(inputs[rec][f]) if f == 'DateTime__c' and inputs[rec][f] else inputs[rec][f])
                   for f in refs(c['source'], fm)} if recs else {}
    if 'Account__r' in c['source']:
        p = inputs[rec]['parent']
        o['parent'] = None if p is None else {'Name': p['Name'], 'Acct_Num__c': p['Acct_Num__c']}
        if p is not None and '.Parent' in c['source']: o['parent']['Parent'] = None   # the probe accounts have no parent
    if needs_schema(c['source']): o['schema'] = SCHEMA
    if fm: o['formulas'] = fm
    o['want'] = want(c, key, rec, v)
    o['evidence'] = 'observed'; o['captured'] = captured; o['probe_host'] = 'Contact'
    return o

groups = {g: [] for g in ['logic', 'math', 'text', 'date', 'null', 'errors', 'problems']}
for c in cases.C:
    key = c['group'] + ':' + c['id']
    d = st[key]
    if key in EXCLUDE or d['status'] == 'problem': continue
    for rec in (c['recs'] or ['typ']):
        groups[c['group']].append(case(c, key, rec, d['values'][rec], 'America/Los_Angeles', '', d['captured']))
        if key in tok:
            tv = tok[key]['values'][rec]
            if tv != d['values'][rec] or c['group'] == 'date':
                groups[c['group']].append(case(c, key, rec, tv, 'Asia/Tokyo', '-tokyo', tok[key]['captured']))
# precedence cases observed on an Account formula field (fix round 1)
for cid, r in load('phase2/p4_precedence.json').items():
    groups['logic'].append({'id': 'logic-' + cid, 'source': r['source'], 'type': 'Number', 'scale': r['scale'], 'blanks': Z,
                            'tz': 'America/Los_Angeles', 'inputs': {}, 'want': {'value': num(r['value'], r['scale'])},
                            'evidence': 'observed', 'captured': r['captured'], 'probe_host': 'Account'})

# ---- problems
CODES = [('does not exist', 'unknown-field'), ('Incorrect parameter type', 'wrong-arg-type'),
         ('Incorrect number of parameters', 'wrong-arg-count'), ('Unknown function', 'unknown-function'),
         ('is a picklist field', 'picklist-usage'), ('Formula result is data type', 'return-type'),
         ('Syntax error', 'syntax'), ('Formula is too long', 'too-long'), ('unique relationships', 'too-many-relationships'),
         ('Compiled formula is too big', 'too-big'), ('refers to itself', 'cycle')]
def code_of(m): return next(c for k, c in CODES if k in m)
def observed(p): return p.split(' <a href')[0]          # drop the trailing HTML help link
def norm(m): return re.sub(r'\b(Contact|Account)\.(F\d{3}__c)', r'SC_Formula_Probe__c.\2', m)
RENAME = {'too-big-own-140': 'too-long-expression', 'syntax-line2': 'unknown-field-line2',
          'syntax-line3-col': 'syntax-missing-paren-multiline'}
plist = []   # (case dict, failure dict, captured, host)
p2 = load('phase2/p2_problems.json')
for mod in ('problems', 'problems2'):
    for p in importlib.import_module(mod).P:
        r = p2[p['id']]
        assert not r.get('unattributed') and not r['other'], p['id']
        if r['failures'] and p['id'] != 'span-parent-20':
            plist.append((p, r['failures'][0], r['captured'], 'Account'))
for mod, f, keep in [('problems5', 'prob5_state.json', {'too-big-expr-5', 'too-big-own-140'}),
                     ('problems7', 'prob7_state.json', {'relationships-16'})]:
    res = load(f)
    for p in importlib.import_module(mod).P:
        if p['id'] in keep:   # single-case dry runs into slot 0, so attribution is exact
            plist.append((p, res[p['id']]['failures'][0], res[p['id']]['captured'], 'Contact'))
for key in ('logic:isblank-pick', 'math:trunc-neg'):
    c = next(x for x in cases.C if x['group'] + ':' + x['id'] == key)
    plist.append((c, st[key], st[key]['captured'], 'Contact'))
cyc = load('phase2/p3_cycles.json')
N = lambda s: dict(source=s, type='Number', scale=0, blanks=Z)
for cid, run, src, fm in [('cycle-self', 'dry-self', 'F000__c + 1', None),
                          ('cycle-pair', 'real-both', 'F001__c + 1', {'F001__c': N('F000__c + 1')})]:
    r = cyc[run]; f = r['failures'][0]; assert f['field'] == 'Account.F000__c'
    plist.append((dict(id=cid, source=src, type='Number', scale=0, blanks=Z, field='F000__c', formulas=fm), f, r['captured'], 'Account'))
for p, f, captured, host in plist:
    raw = observed(f['problem'])
    o = {'id': 'problems-' + RENAME.get(p['id'], p['id']), 'source': p['source'], 'type': p['type'], 'scale': p['scale'],
         'blanks': p['blanks'], 'tz': 'America/Los_Angeles', 'inputs': {}}
    if p.get('field'): o['field'] = p['field']
    if p.get('formulas'): o['formulas'] = p['formulas']
    if p['id'] == 'too-big-expr-5': o['formulas'] = {'F014__c': dict(source=HELPER, type='Number', scale=2, blanks=Z)}
    if needs_schema(p['source']): o['schema'] = SCHEMA
    o['want'] = {'problem': {'code': code_of(raw), 'message': norm(raw)}}
    if norm(raw) != raw: o['observed_message'] = raw
    o['metadata_pos'] = {'line': f.get('line'), 'col': f.get('col')}
    o['evidence'] = 'observed'; o['captured'] = captured; o['probe_host'] = host
    groups['problems'].append(o)

tot = 0
allids = []
for g, L in groups.items():
    allids += [x['id'] for x in L]
    with open(f'{OUT}/{g}.json', 'w') as fh:
        fh.write('[\n' + ',\n'.join(json.dumps(x, ensure_ascii=False) for x in L) + '\n]\n')
    print(g, len(L)); tot += len(L)
assert len(allids) == len(set(allids)), [i for i in allids if allids.count(i) > 1]
print('total', tot)
