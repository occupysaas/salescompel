Z = 'BlankAsZero'
P = []
def add(id, code, src, typ, scale=0, slot=0):
    P.append(dict(group='problems', id=id, code=code, source=src, type=typ, scale=scale, blanks=Z, recs=[], slot=slot))
for n in (2, 3, 5, 8):
    add(f'too-big-expr-{n}', 'too-big', ' + '.join(['F014__c'] * n), 'Number', 2)
add('too-big-own-140', 'too-big', ' + '.join(['IF(Num__c > 1, Num__c, 0)'] * 140), 'Number', 2)
