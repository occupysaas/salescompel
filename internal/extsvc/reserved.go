package extsvc

import "strings"

// apexReserved are the words the Apex Developer Guide reserves as keywords
// (docs/compat/plan-105-external-services.md, "Apex reserved words", S8), in
// lower case, and "type", which S8's example and S15 encode as z0type
// although Apex does not reserve it. The special words that Apex allows as
// identifiers (after, before, count, excludes, first, includes, last, order,
// sharing, with) are not in it.
var apexReserved = func() map[string]bool {
	const words = `abstract activate and any array as asc autonomous begin bigdecimal blob
boolean break bulk by byte case cast catch char class collect commit const
continue currency date datetime decimal default delete desc do double else
end enum exception exit export extends false final finally float for from
global goto group having hint if implements import in inner insert
instanceof int integer interface into join like limit list long loop map
merge new not null nulls number object of on or outer override package
parallel pragma private protected public retrieve return rollback select
set short sobject sort static string super switch synchronized system
testmethod then this throw time transaction trigger true try undelete
update upsert using virtual void webservice when where while
type`
	set := make(map[string]bool)
	for _, w := range strings.Fields(words) {
		set[w] = true
	}
	return set
}()

// isReserved reports whether name is a reserved word, ignoring case (Apex
// identifiers ignore case; assumed for External Services).
func isReserved(name string) bool {
	return apexReserved[strings.ToLower(name)]
}
