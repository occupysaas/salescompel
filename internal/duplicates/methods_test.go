package duplicates

import "testing"

// The examples the public pages give for each algorithm and method (S5, S11).
func TestDocumentedScores(t *testing.T) {
	near := func(name string, got, want, slack int) {
		t.Helper()
		if got < want-slack || got > want+slack {
			t.Errorf("%s = %d, want %d±%d", name, got, want, slack)
		}
	}
	near("edit distance, VP Sales", editScore("vp sales", "vp of sales"), 73, 0)
	near("jaro-winkler, Johnny", jaroWinklerScore("johnny", "johny"), 97, 0)
	near("initials", initialsScore("jonathan", "j"), 100, 0)
	near("acronym", acronymScore("advanced micro devices", "amd"), 100, 0)
	near("name variant", variantScore("bob", "robert"), 100, 0)
	near("name variant, Bob and Bill", variantScore("bob", "bill"), 0, 0)
	near("sound", soundScore("joseph", "josef"), 100, 0)
	near("word overlap", overlapScore("Director of Engineering", "Engineering Director"), 65, 3)
	near("syllables", syllableScore("Department of Energy", "Department of Labor"), 59, 4)
	near("phone", score(Phone, "1-415-555-1234", "1-415-555-5678"), 90, 0)
	near("street", score(Street, "123 Market Street, Suite 100", "123 Market Drive, Suite 300"), 70, 0)
	near("zip", score(Zip, "94104-1001", "94104"), 90, 0)
}

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		m     Method
		a, b  string
		blank bool
		match bool
		diff  string
	}{
		{Exact, "Acme", " acme ", false, true, Same},
		{Exact, "salesforce.com", "Salesforce", false, false, Different},
		{Exact, "iTest", "İTest", false, false, Different}, // the dotted I is not folded (S7)
		{Exact, "", "", false, false, Null},
		{Exact, "", "", true, true, Null},
		{Exact, "x", "", true, false, Different},
		{FirstName, "Bob", "Robert", false, true, Same},
		{FirstName, "Dr. Jane", "jane", false, true, Same},
		{FirstName, "J", "Jonathan", false, true, Same},
		{FirstName, "Mary", "Peter", false, false, Different},
		{LastName, "O'Reilly, Jr.", "oreilly", false, true, Same},
		{LastName, "Smith", "Smyth", false, true, Same},
		{LastName, "Smith", "Jones", false, false, Different},
		{CompanyName, "Intel Corp.", "intel", false, true, Same},
		{CompanyName, "International Business Machines", "IBM", false, true, Same},
		{CompanyName, "Department of Energy", "Department of Labor", false, false, Different},
		{CompanyName, "Orange Sporting Company", "Orange Sportng Inc", false, true, Same},
		{Phone, "(415) 555-1234", "+1 415 555 1234", false, true, Same},
		{Phone, "415-555-1234", "212-555-1234", false, false, Different},
		{City, "San Francisco", "San Fransisco", false, true, Same},
		{City, "Rome", "Paris", false, false, Different},
		{Street, "123 Broadway", "123 broadway", false, true, Same},
		{Street, "123 Market Street, Suite 100", "123 Market St Ste 100", false, true, Same},
		{Zip, "94104-1001", "94104", false, true, Same},
		{Zip, "94104", "94105", false, false, Different},
		{Title, "VP of Sales", "VP Sales", false, true, Same},
		{Title, "Engineer", "Accountant", false, false, Different},
		{websiteURL, "https://www.Example.com/about", "example.com", false, true, Same},
		{email, "A@Example.com", "a@example.com", false, true, Same},
	} {
		match, diff := compare(c.m, c.a, c.b, c.blank)
		if match != c.match || diff != c.diff {
			t.Errorf("%s %q %q: %v %s, want %v %s (score %d)", c.m, c.a, c.b, match, diff, c.match, c.diff, score(c.m, c.a, c.b))
		}
	}
}

func TestSoundKeyKeepsShortAndVoicedNamesApart(t *testing.T) {
	for _, pair := range [][2]string{{"Dan", "Tim"}, {"Lee", "Lowe"}} {
		if got := soundScore(pair[0], pair[1]); got != 0 {
			t.Errorf("soundScore(%q, %q) = %d, want 0", pair[0], pair[1], got)
		}
	}
}

func TestPhonePartsReadsTheLeadingNumber(t *testing.T) {
	want := phoneParts("415-555-1234")
	for _, s := range []string{"415-555-1234 #12", "415-555-1234 (mobile)", "415-555-1234 cell", "415-555-1234 ext. 12", "(415) 555-1234 x99", "415-555-1234, home"} {
		if got := phoneParts(s); got != want {
			t.Errorf("phoneParts(%q) = %v, want %v", s, got, want)
		}
	}
	if got := phoneParts("1-800-GO-FEDEX"); got != phoneParts("1-800-463-3339") {
		t.Errorf("vanity number: %v", got)
	}
}
