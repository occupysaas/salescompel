#!/usr/bin/env bash
# probe.sh VARIANT...: deploy each activation probe as a new P67_Probe version, try to activate it,
# log the deploy and activation results to ../results/probes.md, then deactivate.
cd "$(dirname "$0")"; . ./obs.sh
R=../results/probes.md
for v in "$@"; do
  python3 gen_flows.py probe "$v" || continue
  d=$(cd .. && timeout 600 sf project deploy start -m Flow:P67_Probe --target-org "$ORG" --json 2>/dev/null)
  ds=$(printf '%s' "$d" | python3 -c 'import json,sys
d=json.load(sys.stdin); r=d.get("result") or {}
f=(r.get("details") or {}).get("componentFailures") or []
f=f if isinstance(f,list) else [f]
print("deploy "+str(r.get("status") or d.get("message"))+"".join(" | "+x.get("problem","") for x in f))')
  if [[ $ds == "deploy Succeeded" ]]; then
    n=$(latest P67_Probe); id=$(sf data query --use-tooling-api -q "SELECT Id FROM FlowDefinition WHERE DeveloperName='P67_Probe'" --json --target-org "$ORG" 2>/dev/null | python3 -c 'import json,sys;print(json.load(sys.stdin)["result"]["records"][0]["Id"])')
    a=$(req "activate probe $v (P67_Probe v$n)" PATCH "$V/tooling/sobjects/FlowDefinition/$id" "{\"Metadata\":{\"activeVersionNumber\":$n}}" | tr '\n' ' ')
    activate P67_Probe 0 >/dev/null
    line="$v: $ds; v$n activate: $a"
  else line="$v: $ds"; fi
  echo "$line" | tee -a $R
done
