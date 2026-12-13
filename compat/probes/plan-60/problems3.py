Z = 'BlankAsZero'
P = []
def add(id, code, src, typ, scale=0):
    P.append(dict(group='problems', id=id, code=code, source=src, type=typ, scale=scale, blanks=Z, recs=[]))
add('span-parent-15', 'span-too-deep', 'Account__r' + '.Parent' * 14 + '.Name', 'Text')
paths = ['Account.Name', 'Account__r.Name', 'Owner.Alias', 'CreatedBy.Alias', 'LastModifiedBy.Alias', 'ReportsTo.LastName',
         'Account.Owner.Alias', 'Account.Parent.Name', 'Account.CreatedBy.Alias', 'Account__r.Owner.Alias',
         'Account__r.CreatedBy.Alias', 'Account__r.LastModifiedBy.Alias', 'Account.LastModifiedBy.Alias',
         'ReportsTo.Owner.Alias', 'Owner.Manager.Alias', 'CreatedBy.Manager.Alias', 'LastModifiedBy.Manager.Alias']
add('breadth-15', 'too-many-relationships', ' & '.join(paths[:15]), 'Text')
add('breadth-16', 'too-many-relationships', ' & '.join(paths[:16]), 'Text')
add('breadth-17', 'too-many-relationships', ' & '.join(paths[:17]), 'Text')
