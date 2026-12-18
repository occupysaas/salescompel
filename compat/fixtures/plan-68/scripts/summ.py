import json,sys,collections
t=sys.stdin.read(); status=t.split('\n',1)[0]; body=t.split('\n',1)[1]
try: d=json.loads(body)
except Exception: print(status, body[:600]); sys.exit()
if isinstance(d,list) and d and 'success' in d[0]:
    c=collections.Counter((r['success'], json.dumps(r['errors'])[:400]) for r in d)
    print(status, [(k,v) for k,v in c.items()])
    bad=[i for i,r in enumerate(d) if not r['success']]; print(' failed indexes:', bad[:10])
else: print(status, json.dumps(d)[:800])
