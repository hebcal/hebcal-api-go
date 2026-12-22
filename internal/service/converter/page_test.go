package converter

import (
	"html"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hebcal/hebcal-api-go/internal/model"
)

var testToday = model.GregDate{Year: 2026, Month: time.July, Day: 5}

func renderPage(t *testing.T, query string) string {
	t.Helper()
	q, err := url.ParseQuery(query)
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParsePageQuery(q, testToday)
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	body, err := RenderPage(p, q, testToday, nil, "n0nce")
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return string(body)
}

var (
	resultsRE = regexp.MustCompile(`(?s)<div id="converter-results".*?</div>`)
	tagRE     = regexp.MustCompile(`<[^>]*>`)
)

// results is the text of the page's result list, a line per item.
func results(body string) string {
	var out []string
	for _, line := range strings.Split(resultsRE.FindString(body), "\n") {
		if line = strings.Join(strings.Fields(html.UnescapeString(tagRE.ReplaceAllString(line, ""))), " "); line != "" {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// TestPageResults pins the conversion shown for dates of every era, before
// and after sunset, in Israel and the Diaspora, in several languages.
func TestPageResults(t *testing.T) {
	for _, c := range []struct{ query, want string }{
		{"gd=5&gm=7&gy=2026&g2h=1",
			"Sun, 5 July 2026 = 20th of Tamuz, 5786\nכ׳ בְּתַמּוּז תשפ״ו\nParashat Matot-Masei"},
		{"gd=5&gm=7&gy=2026&gs=on&g2h=1",
			"Sun, 5 July 2026 after sunset = 21st of Tamuz, 5786\nכ״א בְּתַמּוּז תשפ״ו\nParashat Matot-Masei"},
		{"gd=29&gm=4&gy=2027&g2h=1",
			"Thu, 29 April 2027 = 22nd of Nisan, 5787\nכ״ב בְּנִיסָן תשפ״ז\nParashat Achrei Mot\n7th day of the Omer\n🫓 Pesach VIII 🫓 in the Diaspora"},
		{"gd=29&gm=4&gy=2027&gs=on&i=on&g2h=1",
			"Thu, 29 April 2027 after sunset = 23rd of Nisan, 5787\nכ״ג בְּנִיסָן תשפ״ז\nParashat Achrei Mot\n8th day of the Omer"},
		{"gd=3&gm=10&gy=2026&g2h=1&lg=fr",
			"sam., 3 octobre 2026 = 22. Tishrei, 5787\nכ״ב בְּתִשְׁרֵי תשפ״ז\n✡️ Chemini Atzéret ✡️"},
		{"gd=3&gm=10&gy=2026&i=on&g2h=1&lg=he",
			"ש׳, 3 אוקטובר 2026 = כ״ב תִּשְׁרֵי תשפ״ז\nכ״ב בְּתִשְׁרֵי תשפ״ז\n✡️ שְׁמִינִי עֲצֶרֶת ✡️"},
		{"gd=12&gm=9&gy=2026&g2h=1&lg=h",
			"ש׳, 12 ספטמבר 2026 = א׳ תִּשְׁרֵי תשפ״ז\nא׳ בְּתִשְׁרֵי תשפ״ז\n🍏🍯 רֹאשׁ הַשָּׁנָה תשפ״ז 🍏🍯"},
		{"gd=16&gm=5&gy=2026&g2h=1",
			"Sat, 16 May 2026 = 29th of Iyyar, 5786\nכ״ט בְּאִיָיר תשפ״ו\nParashat Bamidbar\n44th day of the Omer"},
		{"gd=30&gm=5&gy=2026&g2h=1",
			"Sat, 30 May 2026 = 14th of Sivan, 5786\nי״ד בְּסִיוָן תשפ״ו\nParashat Nasso in the Diaspora\nParashat Beha’alotcha in Israel"},
		{"gd=30&gm=5&gy=2026&i=on&g2h=1",
			"Sat, 30 May 2026 = 14th of Sivan, 5786\nי״ד בְּסִיוָן תשפ״ו\nParashat Nasso in the Diaspora\nParashat Beha’alotcha in Israel"},
		{"gd=29&gm=2&gy=2000&g2h=1&lg=ru",
			"втр, 29 февраля 2000 = 23. Адар I, 5760\nכ״ג בַּאֲדָר א׳ תש״ס\nГлава Ваякгель\nHebrew year 5760 was a leap year (note month: Adar I)"},
		{"h2g=1&hy=5786&hm=Kislev&hd=25&lg=es",
			"25º Kislev, 5786 = lun., 15 diciembre 2025\nכ״ה בְּכִסְלֵו תשפ״ו\n🕎 Jánuca día 1 🕎\nParashá Miketz"},
		{"h2g=1&hy=1&hm=Tishrei&hd=1",
			"1st of Tishrei, 1 = Mon, 7 September 3761 B.C.E.\nא׳ בְּתִשְׁרֵי א׳"},
		{"gd=1&gm=1&gy=0&g2h=1",
			"Sat, 1 January 0001 B.C.E. = 8th of Sh’vat, 3760\nח׳ בִּשְׁבָט ג׳תש״ס\nParashat Bo"},
		{"gd=28&gm=2&gy=1700&gs=on&g2h=1",
			"Sun, 28 February 1700 after sunset = 10th of Adar, 5460\nי׳ בַּאֲדָר ת״ס\nParashat Ki Tisa\nHebrew year 5460 was not a leap year (note month: Adar)"},
		{"gd=1&gm=3&gy=1700&g2h=1",
			"Mon, 1 March 1700 = 10th of Adar, 5460\nי׳ בַּאֲדָר ת״ס\nParashat Ki Tisa\nHebrew year 5460 was not a leap year (note month: Adar)"},
		{"gd=14&gm=9&gy=1752&g2h=1",
			"Thu, 14 September 1752 = 6th of Tishrei, 5513\nו׳ בְּתִשְׁרֵי תקי״ג\nParashat Ha’azinu"},
		{"gd=1&gm=5&gy=3500&g2h=1&lg=de",
			"Di., 1 Mai 3500 = 9. Ijar, 7260\nט׳ בְּאִיָיר ז׳ר״ס\n24. Tag des Omer\nParascha Acharei Mot-Kedoschim in the Diaspora\nParascha Emor in Israel"},
		{"gd=31&gm=12&gy=9999&gs=on&g2h=1",
			"Fri, 31 December 9999 after sunset = 29th of Cheshvan, 13760\nכ״ט בְּחֶשְׁוָן יג׳תש״ס\nParashat Toldot"},
	} {
		if got := results(renderPage(t, c.query)); got != c.want {
			t.Errorf("%s:\ngot  %q\nwant %q", c.query, got, c.want)
		}
	}
}

// TestPageParts looks for what surrounds the conversion.
func TestPageParts(t *testing.T) {
	const (
		nofollow = `<meta name="robots" content="nofollow">`
		early    = "very early years"
		reform   = "Results for year 1752"
	)
	for _, c := range []struct {
		query       string
		has, hasNot []string
	}{
		{"gd=5&gm=7&gy=2026&g2h=1",
			[]string{`href="/holidays/2025-2026"`, `href="/converter/csv?hd=20&amp;hm=Tamuz&amp;hy=5786&amp;h2g=1"`,
				`<link rel="canonical" href="https://www.hebcal.com/converter?gd=5&amp;gm=7&amp;gy=2026&amp;g2h=1">`},
			[]string{nofollow, early, reform, "/yahrzeit?", "leap year"}},
		{"gd=5&gm=7&gy=2026&gs=on&i=on&g2h=1",
			[]string{`href="/holidays/2025-2026?i=on"`, `name="gs" value="on" checked`, `<input type="hidden" name="i" value="on">`,
				`gy=2026&amp;gs=on&amp;i=on&amp;g2h=1">`}, nil},
		{"gd=1&gm=1&gy=1700&g2h=1", []string{nofollow, reform}, []string{early, "/holidays/1", "/converter/csv"}},
		{"gd=1&gm=1&gy=-500&g2h=1", []string{nofollow, early}, []string{reform}},
		{"gd=1&gm=1&gy=2127&g2h=1", []string{nofollow}, nil},
		// the first day of the calendar has no day before it
		{"h2g=1&hy=1&hm=Tishrei&hd=1", []string{`rel="next"`}, []string{`rel="prev"`, "previous date"}},
		// a date that not every year has points to the Yahrzeit calculator
		{"h2g=1&hy=5785&hm=Kislev&hd=30", []string{"/yahrzeit?y1=2024&amp;m1=12&amp;d1=31&amp;s1=off"}, nil},
	} {
		body := renderPage(t, c.query)
		for _, s := range c.has {
			if !strings.Contains(body, s) {
				t.Errorf("%s: %q is missing", c.query, s)
			}
		}
		for _, s := range c.hasNot {
			if strings.Contains(body, s) {
				t.Errorf("%s: has %q", c.query, s)
			}
		}
	}
}

// TestPageLeapDay verifies that the table of future years shows 29 February as
// the 28th in a common year, 1900 and 2100 included.
func TestPageLeapDay(t *testing.T) {
	for query, want := range map[string][]string{
		"gd=29&gm=2&gy=2096&g2h=1": {"2096-02-29", "2100-02-28", "2104-02-29"},
		"gd=29&gm=2&gy=1880&g2h=1": {"1876-02-29", "1880-02-29", "1900-02-28", "1904-02-29"},
	} {
		body := renderPage(t, query)
		for _, date := range want {
			if !strings.Contains(body, `<time datetime="`+date+`">`) {
				t.Errorf("%s: no row for %s", query, date)
			}
		}
	}
}
