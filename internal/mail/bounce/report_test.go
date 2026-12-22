package bounce

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// The token in the files of testdata.
const (
	testToken  = "abcdefghijklmnopqrstuvwxya"
	testReturn = "bounces+" + testKey + testToken + "@example.com"
)

func readFile(t testing.TB, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// edit replaces old, which must be there, so that a case can't pass on an
// unchanged file.
func edit(t testing.TB, s, old, new string) string {
	t.Helper()
	if !strings.Contains(s, old) {
		t.Fatalf("no %q in the file", old)
	}
	return strings.ReplaceAll(s, old, new)
}

// rep is what the files' report gives.
func rep(kind Kind, reason string) Report {
	r := Report{OrgKey: testKey, Token: testToken, Kind: kind, Reason: reason}
	if kind != None {
		r.Recipient = "ada@example.com"
	}
	return r
}

func parse(t *testing.T, message string) (Report, error) {
	t.Helper()
	return ParseReport(strings.NewReader(message), mustBase(t, "bounces@example.com"))
}

func want(t *testing.T, name, message string, w Report) {
	t.Helper()
	for ending, m := range map[string]string{"LF": message, "CRLF": strings.ReplaceAll(message, "\n", "\r\n")} {
		if got, err := parse(t, m); err != nil || got != w {
			t.Errorf("%s, %s: got %+v, %v, want %+v", name, ending, got, err, w)
		}
	}
}

func TestReportStatus(t *testing.T) {
	failed := edit(t, readFile(t, "failed.eml"), "Diagnostic-Code: smtp; 550 5.1.1 no such user\n", "")
	for kind, codes := range map[Kind][]string{
		Hard: {"5.1.1", "5.1.2", "5.1.3", "5.1.6", "5.1.10", "5.2.1"},
		Soft: {
			"5.1.7", "5.1.8", "5.7.1", "5.7.23", "5.7.26", "5.7.27", "5.0.0", "5.1.0", "5.1.4", "5.4.4", "5.4.6",
			"5.2.2", "4.2.1", "4.1.1", "4.4.7", "banana", "5.1.1.1", "5.1.11", "",
		},
	} {
		for _, code := range codes {
			want(t, "status "+code, edit(t, failed, "Status: 5.1.1", "Status: "+code), rep(kind, code))
		}
	}
	want(t, "no status", edit(t, failed, "Status: 5.1.1\n", ""), rep(Soft, ""))
	want(t, "comments", edit(t, edit(t, failed, "5.1.1", "5.1.1 (unknown)"), "Action: failed", "action: Failed (for good)"),
		rep(Hard, "5.1.1"))
	for _, action := range []string{"delayed", "delivered", "relayed", "expanded", "", "failed-not"} {
		want(t, "action "+action, edit(t, failed, "Action: failed", "Action: "+action), rep(None, ""))
	}
}

func TestReportGroups(t *testing.T) {
	failed := readFile(t, "failed.eml")
	hard := rep(Hard, "550 5.1.1 no such user")
	want(t, "as it is", failed, hard)
	want(t, "a delayed recipient first", edit(t, failed, "Final-Recipient:", "Action: delayed\nStatus: 4.4.7\n\n\nFinal-Recipient:"), hard)
	first := rep(Soft, "4.4.7")
	first.Recipient = "old@example.org"
	want(t, "the first failure counts", edit(t, failed, "Final-Recipient:", "Action: failed\nStatus: 4.4.7\nFinal-Recipient: RFC822 ;<old@example.org>\n\nFinal-Recipient:"), first)
	// Without a recipient a hard status is soft: it doesn't say whose address
	// failed (D80-10).
	first = rep(Soft, "550 5.1.1 no such user")
	first.Recipient = ""
	want(t, "no recipient named", edit(t, failed, "Final-Recipient: rfc822; ada@example.com\n", ""), first)
	want(t, "an empty recipient", edit(t, failed, "rfc822; ada@example.com", "rfc822; <>"), first)
	want(t, "a recipient of format characters only", edit(t, failed, "rfc822; ada@example.com", "rfc822; \u200b\u202e"), first)
	first = hard
	first.Recipient = "a \uFFFD@example.com"
	want(t, "a recipient with NUL and invalid UTF-8", edit(t, failed, "rfc822; ada@", "rfc822; a\x00\xff@"), first)
	want(t, "on SMTPUTF8 mail", edit(t, edit(t, failed, "message/delivery-status", "message/global-delivery-status"), "rfc822;", "utf-8;"), hard)

	status := failed[strings.Index(failed, "Reporting-MTA"):strings.Index(failed, "\n--report/1\nContent-Type: message/rfc822")]
	encoded := edit(t, failed, status, base64.StdEncoding.EncodeToString([]byte(status))+"\n")
	want(t, "base64", edit(t, encoded, "message/delivery-status\n", "message/delivery-status\nContent-Transfer-Encoding: BASE64\n"), hard)
	want(t, "quoted-printable", edit(t, edit(t, failed, "message/delivery-status\n", "message/delivery-status\nContent-Transfer-Encoding: quoted-printable\n"),
		"no such user", "no=20such=\n user"), hard)
}

func TestReportNotABounce(t *testing.T) {
	failed := readFile(t, "failed.eml")
	none := rep(None, "")
	for _, name := range []string{"auto-reply.eml", "plain.eml", "nested.eml"} {
		want(t, name, readFile(t, name), none)
	}
	want(t, "another report type", edit(t, failed, "report-type=delivery-status", "report-type=disposition-notification"), none)
	want(t, "no report type", edit(t, failed, "report-type=delivery-status;", ""), none)
	want(t, "not a report", edit(t, failed, "multipart/report", "multipart/mixed"), none)
	inner := failed[strings.Index(failed, "MIME-Version"):]
	want(t, "the returned original is a report", edit(t, edit(t, failed, "Action: failed", "Action: delayed"),
		"From: Sales <sales@example.com>\n", strings.ReplaceAll(inner, "report/1", "report/2")+"\nFrom: Sales <sales@example.com>\n"), none)
	want(t, "no status part", edit(t, failed, "message/delivery-status", "text/plain"), none)
}

func TestReportRecipient(t *testing.T) {
	want(t, "token elsewhere", readFile(t, "token-elsewhere.eml"), Report{})
	failed := readFile(t, "failed.eml")
	hard := rep(Hard, "550 5.1.1 no such user")
	to, delivered := "To: <"+testReturn+">\n", "Delivered-To: "+testReturn+"\n"
	head := edit(t, edit(t, failed, delivered, ""), "\n"+to, "\n")
	other := strings.Replace(testReturn, "+0", "+1", 1)
	for name, c := range map[string]struct {
		headers string
		want    Report
	}{
		"To only":                       {to, hard},
		"Delivered-To only":             {delivered, hard},
		"X-Original-To only":            {"X-Original-To: " + testReturn + "\n", hard},
		"upper case":                    {strings.ToUpper(to), hard},
		"beside a name and an address":  {"To: \"Mail, bounced\" <" + testReturn + ">, x@example.com\n", hard},
		"another header":                {"Cc: " + testReturn + "\nSubject: " + testReturn + "\n", Report{}},
		"none":                          {"", Report{}},
		"two in To":                     {"To: " + testReturn + ", " + other + "\n", Report{}},
		"two in two headers":            {to + "Delivered-To: " + other + "\n", Report{}},
		"two, the first of them twice":  {delivered + "To: " + other + ", " + testReturn + "\n", Report{}},
		"two, the second of them twice": {delivered + "To: " + other + ", " + other + "\n", Report{}},
	} {
		want(t, name, c.headers+head, c.want)
	}
}

func TestReason(t *testing.T) {
	failed := readFile(t, "failed.eml")
	for name, c := range map[string][2]string{
		"type cut":          {"smtp; 550 5.1.1 no such user", "550 5.1.1 no such user"},
		"no type":           {"550 5.1.1 no such; user", "550 5.1.1 no such; user"},
		"empty, so status":  {"smtp;  ", "5.1.1"},
		"control":           {"smtp; a\x00b\x1b[31mc\x07\x7f d", "a b [31mc d"},
		"folded":            {"smtp; 550\n\t  no such\n user", "550 no such user"},
		"invalid UTF-8":     {"smtp; caf\xe9 zu", "caf\uFFFD zu"},
		"C1 and separators": {"smtp; a\u0085b\u2028c", "a b c"},
		"format characters": {"smtp; a\u202eb\u200bc\u2066d\ufeffe", "a b c d e"},
		"only format":       {"smtp; \u200b\u202e", "5.1.1"},
		"300 characters":    {"smtp; " + strings.Repeat("é", 300), strings.Repeat("é", 255)},
		"cut at a space":    {"smtp; " + strings.Repeat("é", 254) + " end", strings.Repeat("é", 254)},
		"HTML stays text":   {"smtp; <b>no</b>", "<b>no</b>"},
	} {
		want(t, name, edit(t, failed, "smtp; 550 5.1.1 no such user", c[0]), rep(Hard, c[1]))
	}
	want(t, "status cleaned", edit(t, edit(t, failed, "Diagnostic-Code: smtp; 550 5.1.1 no such user\n", ""), "Status: 5.1.1", "Status: 5.1.1\x00 x"),
		rep(Soft, "5.1.1 x"))
}

type brokenReader struct{ error }

func (r brokenReader) Read([]byte) (int, error) { return 0, r.error }

func TestParseLimits(t *testing.T) {
	failed := readFile(t, "failed.eml")
	hard := rep(Hard, "550 5.1.1 no such user")
	big := strings.Repeat(strings.Repeat("x", 99)+"\n", maxReport/100+1)
	want(t, "a large original after the status", edit(t, failed, "Hello Ada\n", big), hard)
	want(t, "cut in the original", failed[:strings.Index(failed, "Hello Ada")], hard)
	want(t, "18 parts before the status", edit(t, failed, "This is a report in several parts.\n", strings.Repeat("\n--report/1\n\nx", 18)), hard)

	want(t, "cut in the header of the status part", failed[:strings.Index(failed, "\nReporting-MTA")], rep(None, ""))

	statusAt := strings.Index(failed, "Diagnostic-Code")
	for name, m := range map[string]string{
		"over 256 KiB before the status": edit(t, failed, "The message for", big+"The message for"),
		"no closing boundary":            failed[:statusAt],
		"cut before the status":          failed[:strings.Index(failed, "The message for")],
		"19 parts before the status":     edit(t, failed, "This is a report in several parts.\n", strings.Repeat("\n--report/1\n\nx", 19)),
		"10,000 parts":                   edit(t, failed, "This is a report in several parts.\n", strings.Repeat("\n--report/1\n\nx", 10000)),
		"status over 64 KiB":             edit(t, failed, "no such user", strings.Repeat("x", maxHeader)),
		"status line without a colon":    edit(t, failed, "Action: failed", "Action failed"),
		"bad base64":                     edit(t, failed, "message/delivery-status\n", "message/delivery-status\nContent-Transfer-Encoding: base64\n"),
		"no boundary":                    edit(t, failed, "\n\tboundary=\"report/1\"", ""),
	} {
		if got, err := parse(t, m); !errors.Is(err, ErrMalformed) || got != (Report{OrgKey: testKey, Token: testToken}) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	for name, m := range map[string]string{
		"empty": "", "header line without a colon": "To " + testReturn + "\n\n",
		"header over 64 KiB":              "X: " + strings.Repeat("x", maxHeader) + "\n" + failed,
		"folded header over 64 KiB":       "X: x\n" + strings.Repeat(" x\n", maxHeader/3+1) + failed,
		"header over 64 KiB and no blank": strings.Repeat("X: x\n", maxHeader),
	} {
		if got, err := parse(t, m); !errors.Is(err, ErrMalformed) || got != (Report{}) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	lost := errors.New("connection lost")
	if got, err := ParseReport(brokenReader{lost}, mustBase(t, "bounces@example.com")); err != lost || got != (Report{}) {
		t.Errorf("read error: %+v, %v", got, err)
	}
	if utf8.RuneCountInString(big) <= maxReport {
		t.Fatal("the large text isn't large")
	}
}
