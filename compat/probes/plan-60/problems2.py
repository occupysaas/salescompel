Z = 'BlankAsZero'
P = []
def add(id, code, src, typ, scale=0):
    P.append(dict(group='problems', id=id, code=code, source=src, type=typ, scale=scale, blanks=Z, recs=[]))
for n in (11, 12, 14, 16, 20, 25):
    add(f'span-parent-{n}', 'span-too-deep', 'Account__r' + '.Parent' * (n - 1) + '.Name', 'Text')
add('span-owner-chain', 'span-too-deep', 'Account__r' + '.Owner.Manager' * 6 + '.Alias', 'Text')
add('span-mixed-12', 'span-too-deep', 'Account__r' + '.Parent' * 5 + '.Owner' + '.Manager' * 5 + '.Alias', 'Text')
