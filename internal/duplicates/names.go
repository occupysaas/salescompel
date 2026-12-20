package duplicates

import "strings"

// nameGroups lists first names that are commonly used for one another. The
// list is SalesCompel's own and short: a name outside it matches only by
// spelling or sound.
var nameGroups = []string{
	"alexander alex al xander sasha", "alexandra alex alexa sandra sasha", "andrew andy drew", "anthony tony",
	"barbara barb", "benjamin ben benny", "catherine katherine kathryn cathy kathy kate katie kat", "charles charlie chuck chas",
	"christopher chris kit", "christina christine chris tina chrissy", "daniel dan danny", "david dave davey",
	"deborah debra deb debbie", "donald don donnie", "dorothy dot dottie", "douglas doug", "edward ed eddie ted ned",
	"elizabeth liz beth betty eliza lizzie betsy libby", "eugene gene", "frederick fred freddie", "gabriel gabe",
	"gerald gerry jerry", "gregory greg", "henry hank harry hal", "jacob jake", "james jim jimmy jamie", "jeffrey jeff",
	"jennifer jen jenny", "jessica jess jessie", "john johnny jack jon", "jonathan jon jonny", "joseph joe joey",
	"joshua josh", "judith judy", "kenneth ken kenny", "kimberly kim", "lawrence larry",
	"leonard leo len lenny", "margaret maggie meg peggy marge margie greta", "matthew matt", "michael mike mikey mick",
	"nathaniel nathan nate nat", "nicholas nick nicky", "pamela pam", "patricia pat patty trish tricia", "patrick pat paddy",
	"peter pete", "philip phillip phil", "rebecca becky becca", "richard rick ricky dick rich richie", "robert bob bobby rob robbie bert",
	"ronald ron ronnie", "samuel sam sammy", "samantha sam sammy", "stephen steven steve stevie", "susan sue susie suzy",
	"theodore ted teddy theo", "thomas tom tommy", "timothy tim timmy", "victoria vicky tori", "vincent vince vinny",
	"walter walt wally", "william will bill billy willy liam", "zachary zach zack",
}

var nameVariants = func() map[string][]int {
	m := map[string][]int{}
	for i, group := range nameGroups {
		for _, name := range strings.Fields(group) {
			m[name] = append(m[name], i)
		}
	}
	return m
}()

// variantScore matches two first names that stand for one another, such as
// "bob" and "robert".
func variantScore(a, b string) int {
	for _, x := range nameVariants[a] {
		for _, y := range nameVariants[b] {
			if x == y && a != b {
				return 100
			}
		}
	}
	return 0
}

// variantInitials returns the first letters of a first name and of the names
// it stands for, to find candidates for a fuzzy first-name match.
func variantInitials(name string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(n string) {
		if n == "" {
			return
		}
		if first := string([]rune(n)[:1]); !seen[first] {
			seen[first] = true
			out = append(out, first)
		}
	}
	add(name)
	for _, i := range nameVariants[name] {
		for _, n := range strings.Fields(nameGroups[i]) {
			add(n)
		}
	}
	return out
}
