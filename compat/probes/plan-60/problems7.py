Z = 'BlankAsZero'
P = []
paths = ['Owner.Alias', 'CreatedBy.Alias', 'LastModifiedBy.Alias', 'Owner.Manager.Alias', 'CreatedBy.Manager.Alias',
         'LastModifiedBy.Manager.Alias', 'Account__r.Name', 'Account__r.Owner.Alias', 'Account__r.CreatedBy.Alias',
         'Account__r.LastModifiedBy.Alias', 'Account__r.Parent.Name', 'Account__r.Owner.Manager.Alias',
         'Account__r.Parent.Owner.Alias', 'Account__r.Parent.Parent.Name', 'Owner.Manager.Manager.Alias',
         'Account__r.CreatedBy.Manager.Alias']
for n in (15, 16):
    P.append(dict(group='problems', id=f'relationships-{n}', code='too-many-relationships', source=' & '.join(paths[:n]), type='Text', scale=0, blanks=Z, recs=[]))
