# Source me. req LABEL METHOD PATH [BODY]: runs one REST request on the reference org,
# appends label, request and response to observation-log.md and prints the response.
ORG=${ORG:-salescompel-reference-admin-fresh}
LOG=${LOG:-$(dirname "${BASH_SOURCE[0]:-$0}")/../observation-log.md}
V=/services/data/v66.0
req() {
  local label=$1 method=$2 rpath=$3 body=$4
  if [ -n "$body" ]; then out=$(sf api request rest "$rpath" --method "$method" --body "$body" --include --target-org "$ORG" 2>/dev/null)
  else out=$(sf api request rest "$rpath" --method "$method" --include --target-org "$ORG" 2>/dev/null); fi
  out=$(printf '%s\n' "$out" | sed 's/\x1b\[[0-9;]*m//g' | awk 'NR==1{print;next} /^[[{]/{f=1} f')
  { printf '### %s\n%s %s\n' "$label" "$method" "$rpath"; [ -n "$body" ] && printf '%s\n' "$body"; printf '%s\n\n' "$out"; } >> "$LOG"
  printf '%s\n' "$out"
}
activate() { # DeveloperName version(0=deactivate)
  id=$(sf data query --use-tooling-api -q "SELECT Id FROM FlowDefinition WHERE DeveloperName='$1'" --json --target-org "$ORG" 2>/dev/null | python3 -c 'import json,sys;print(json.load(sys.stdin)["result"]["records"][0]["Id"])')
  req "activate $1 v$2" PATCH "$V/tooling/sobjects/FlowDefinition/$id" "{\"Metadata\":{\"activeVersionNumber\":$2}}" >/dev/null
  echo "activated $1 $2"
}
