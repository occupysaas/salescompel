#!/usr/bin/env bash
# run.sh: the runtime observations. Each group activates one P67_Probe variant, then calls it.
cd "$(dirname "$0")"; . ./obs.sh
trap 'activate P67_Probe 0; activate P65_Obs5_SelfUpdate 0' EXIT
F="$V/actions/custom/flow/P67_Probe"
call() { req "$1" POST "$F" "{\"inputs\":$2}" | tail -n +2 | cut -c1-1500; echo; }
mails() { sf api request rest "$V/limits" --target-org "$ORG" 2>/dev/null | python3 -c 'import json,sys;d=json.load(sys.stdin);print("limits '"$1"'",d["SingleEmail"],d["DailyWorkflowEmails"])' | tee -a ../results/limits.txt; }
many() { python3 -c 'import json,sys;print(json.dumps([{"mode":sys.argv[2],"text":"b%d"%i} for i in range(int(sys.argv[1]))]))' "$1" "$2"; }
./probe.sh child || exit 1
./probe.sh run || exit 1
call "run: values" '[{"mode":"ok","text":"hello","num":4.25}]'
call "run: nulls" '[{"mode":"ok"}]'
call "run: one of three children fails" '[{"mode":"ok","text":"A"},{"mode":"fail","text":"B"},{"mode":"ok","text":"C"}]'
call "run: single child failure" '[{"mode":"fail","text":"D"}]'
req "run: 150 interviews, one Get Records in the child" POST "$F" "{\"inputs\":$(many 150 query)}" | tail -n +2 | python3 -c 'import json,sys
d=json.load(sys.stdin); print(len(d),"results, ok:",sum(x["isSuccess"] for x in d), [x["errors"] for x in d if not x["isSuccess"]][:1])' | tee -a ../results/bulk.txt
soql "SELECT Name FROM Account WHERE Name LIKE 'P71%' AND (NOT Name LIKE 'P71 parent before b%') AND CreatedDate = TODAY ORDER BY Name"
mails before
./probe.sh mail_ok || exit 1; call "mail: ok" '[{}]'; sleep 20; mails "after one sent"
./probe.sh mail_rollback || exit 1; call "mail: sent, then a failing Create" '[{}]'; sleep 20; mails "after one rolled back"
./probe.sh mail_bad || exit 1; call "mail: bad address with a fault path" '[{}]'; mails "after a bad address"
activate P65_Obs5_SelfUpdate 0
./probe.sh run || exit 1; call "run: inactive child" '[{"mode":"ok","text":"I"}]'
