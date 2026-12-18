# entry.sh VARIANT VERSION: activate flow E's version, then run the entry-condition probes.
. "$(dirname "$0")/obs.sh"
v=$1; ver=$2
activate P65_Obs5_SelfUpdate "$ver"
mk() { req "entry $v create $1" POST $V/sobjects/Opportunity "{\"Name\":\"P68 E $v $1\",\"StageName\":\"Prospecting\",\"CloseDate\":\"2027-01-31\",\"Amount\":10,\"P68Mode__c\":\"$2\"}" | grep -o '006[A-Za-z0-9]*' | head -1; }
up() { req "entry $v update $1 $3" PATCH "$V/sobjects/Opportunity/$1" "$2" >/dev/null; }
rd() { req "entry $v read $2" GET "$V/sobjects/Opportunity/$1?fields=P68Tag__c" | grep Tag | sed "s/^/$2 /"; }
r1=$(mk e e); rd $r1 "create-meets"
up $r1 '{"Amount":20}' "still-meets-amount-changed"; rd $r1 "after-update-still-meets-amount-changed"
up $r1 '{"Description":"x"}' "still-meets-nothing-changed"; rd $r1 "after-update-still-meets-desc-only"
r2=$(mk x x); rd $r2 "create-fails"
up $r2 '{"P68Mode__c":"e"}' "fails-to-meets"; rd $r2 "after-update-fails-to-meets"
up $r2 '{"P68Mode__c":"e","Amount":30}' "meets-amount-changed"; rd $r2 "after-update-meets-amount-changed"
activate P65_Obs5_SelfUpdate 0
