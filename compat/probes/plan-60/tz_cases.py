import re, json, cases as base
st = json.load(open('state.json'))
PAT = re.compile(r'DateTime__c|DATEVALUE|DATETIMEVALUE|UNIXTIMESTAMP|FROMUNIXTIME|TODAY|NOW')
C = [c for c in base.C if PAT.search(c['source']) and st['done'][c['group'] + ':' + c['id']]['status'] == 'ok']
