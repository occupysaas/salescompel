Z = 'BlankAsZero'
P = []
def add(id, code, src, typ, scale=0, slot=0):
    P.append(dict(group='problems', id=id, code=code, source=src, type=typ, scale=scale, blanks=Z, recs=[], slot=slot))
add('per-object-relationships', 'too-many-relationships', 'Account' + '.Parent' * 9 + '.Name', 'Text')
add('cycle-pair', 'cycle', 'F013__c + 1', 'Number', slot=12)
add('cycle-self', 'cycle', 'F000__c + 1', 'Number')
for n in (3, 4, 5, 6, 10):
    add(f'too-big-{n}', 'too-big', 'LEN(' + ' & '.join(['F014__c'] * n) + ')', 'Number')
