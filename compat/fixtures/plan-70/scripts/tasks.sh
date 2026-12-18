#!/usr/bin/env bash
# tasks.sh: list every P70 Task (including deleted ones) with its creator and time; logged.
cd "$(dirname "$0")"; . ./obs.sh
q="SELECT Subject, CreatedDate, CreatedBy.Username, IsDeleted FROM Task WHERE Subject LIKE 'P70|%' ORDER BY CreatedDate"
req "queryAll P70 tasks" GET "$V/queryAll?q=$(python3 -c 'import sys,urllib.parse;print(urllib.parse.quote(sys.argv[1]))' "$q")" | python3 -c '
import json,sys
t=sys.stdin.read(); d=json.loads(t[t.index("{"):])
for r in d["records"]: print(r["CreatedDate"][11:19], r["CreatedBy"]["Username"].split("@")[0], "DEL" if r["IsDeleted"] else "   ", r["Subject"])'
