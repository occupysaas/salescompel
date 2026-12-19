#!/usr/bin/env bash
# probe.sh child | VARIANT...: deploy each probe and try to activate it. Results go to ../results/probes.md.
# The active version is left active, so run.sh can call it.
cd "$(dirname "$0")"; . ./obs.sh
R=../results/probes.md
for v in "$@"; do
  f=P67_Probe; if [ "$v" = child ]; then f=P65_Obs5_SelfUpdate; python3 gen_flows.py child; else python3 gen_flows.py parent "$v"; fi || continue
  ds=$(cd .. && timeout 300 sf project deploy start -m Flow:$f --target-org "$ORG" --json 2>/dev/null | python3 -c 'import json,sys
d=json.load(sys.stdin); r=d.get("result") or {}
f=(r.get("details") or {}).get("componentFailures") or []
f=f if isinstance(f,list) else [f]
print("deploy "+str(r.get("status") or d.get("message"))+"".join(" | "+x.get("problem","") for x in f))')
  line="$v: $ds"
  if [[ $ds == "deploy Succeeded" ]]; then
    n=$(latest $f); id=$(sf data query --use-tooling-api -q "SELECT Id FROM FlowDefinition WHERE DeveloperName='$f'" --json --target-org "$ORG" 2>/dev/null | python3 -c 'import json,sys;print(json.load(sys.stdin)["result"]["records"][0]["Id"])')
    line="$line; v$n activate: $(req "activate probe $v ($f v$n)" PATCH "$V/tooling/sobjects/FlowDefinition/$id" "{\"Metadata\":{\"activeVersionNumber\":$n}}" | tr '\n' ' ')"
  fi
  echo "$line" | tee -a $R
  case $line in *"HTTP/1.1 204"*) ok=1;; *) ok=0;; esac
done
[ "$ok" = 1 ]  # the last probe must be the active version
