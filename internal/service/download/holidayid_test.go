package download

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/hebcal/hebcal-go/event"
	"github.com/hebcal/hebcal-go/hebcal"
)

// Every holiday page linked from any supported year has an ID, and its short
// link leads back to it, in both schedules.
func TestHolidayShortLinksRoundTrip(t *testing.T) {
	const chunks = 8 // the years are split up only to use every CPU
	var seen [len(holidaySlugs)]atomic.Bool
	var wg sync.WaitGroup
	for first := 5513; first < 5513+chunks; first++ {
		wg.Go(func() {
			for hy := first; hy <= 6260; hy += chunks {
				for _, il := range []bool{false, true} {
					checkShortLinks(t, hy, il, seen[:])
				}
			}
		})
	}
	wg.Wait()
	for id, slug := range holidaySlugs {
		if slug != "" && !seen[id].Load() {
			t.Errorf("ID %02x (%s) names no holiday", id, slug)
		}
	}
}

var shortHolidayLink = regexp.MustCompile(`^https://hebcal\.com/h/(\d{4})/([0-9a-f]{2})(\?i=on)?$`)

// checkShortLinks follows the short link of every holiday of a year, noting
// each ID it meets in seen.
func checkShortLinks(t *testing.T, hy int, il bool, seen []atomic.Bool) {
	done := make(map[string]bool)
	for _, ev := range hebcal.HolidaysForYear(hy, il) {
		raw := ev.URL()
		// Shabbat Mevarchim has no page: a calendar replaces these with an
		// event that has no URL.
		if raw == "" || ev.Flags().Has(event.ShabbatMevarchim) {
			continue
		}
		link := EventLinkFrom(raw, ev.Date().Year(), "", "", "", il)
		if done[raw+link] {
			continue
		}
		done[raw+link] = true
		m := shortHolidayLink.FindStringSubmatch(link)
		if m == nil {
			// The page is Rosh Hashana of the first unsupported year.
			if hy != 6260 || ev.Desc() != "Erev Rosh Hashana" {
				t.Errorf("%d %s: link = %q", hy, ev.Desc(), link)
			}
			continue
		}
		if il != (m[3] != "") {
			t.Errorf("%d il=%v %s: link = %q", hy, il, ev.Desc(), link)
		}
		year, _ := strconv.Atoi(m[1])
		id, _ := strconv.ParseInt(m[2], 16, 0)
		if int(id) >= len(seen) {
			t.Errorf("%d %s: link = %q", hy, ev.Desc(), link)
			continue
		}
		seen[id].Store(true)
		// The days of an Israel festival do not all carry i=on; the link does,
		// and the redirect keeps it, so only the page is compared.
		got, _, _ := strings.Cut(HolidayPageURL(year, int(id), il), "?")
		want, _, _ := strings.Cut(raw, "?")
		// 1 Tevet in January leads to the page of the December it began in.
		if got != want && (ev.Desc() != "Rosh Chodesh Tevet" || ev.Date().Day() != 1) {
			t.Errorf("%d il=%v %s: %s leads to %q, want %q", hy, il, ev.Desc(), link, got, want)
		}
	}
}

// The IDs are printed in calendars people keep, so they never change. A new
// holiday is added at the end, here too.
func TestHolidayIDsArePermanent(t *testing.T) {
	const want = "rosh-hashana tzom-gedaliah shabbat-shuva yom-kippur sukkot shmini-atzeret simchat-torah " +
		"swords-of-iron-war-memorial-day rosh-chodesh-cheshvan yom-haaliyah-school-observance " +
		"yitzhak-rabin-memorial-day sigd rosh-chodesh-kislev ben-gurion-day chanukah chag-habanot " +
		"rosh-chodesh-tevet asara-btevet hebrew-language-day rosh-chodesh-shvat shabbat-shirah tu-bishvat " +
		"rosh-chodesh-adar rosh-chodesh-adar-i family-day purim-katan shushan-purim-katan shabbat-shekalim " +
		"rosh-chodesh-adar-ii shabbat-zachor taanit-esther purim shushan-purim purim-meshulash shabbat-parah " +
		"shabbat-hachodesh rosh-chodesh-nisan birkat-hachamah shabbat-hagadol yom-haaliyah taanit-bechorot " +
		"pesach yom-hashoah rosh-chodesh-iyyar yom-hazikaron yom-haatzmaut herzl-day pesach-sheni lag-baomer " +
		"yom-yerushalayim rosh-chodesh-sivan shavuot rosh-chodesh-tamuz tzom-tammuz jabotinsky-day " +
		"rosh-chodesh-av shabbat-chazon tisha-bav shabbat-nachamu tu-bav rosh-chodesh-elul " +
		"rosh-hashana-labehemot leil-selichot"
	if holidaySlugs[0] != "" {
		t.Errorf("ID 00 is reserved, but names %q", holidaySlugs[0])
	}
	if got := strings.Join(holidaySlugs[1:], " "); got != want {
		t.Errorf("holiday IDs changed:\n got %s\nwant %s", got, want)
	}
}

// The Hebrew year is the holiday's, not always the event's, and a page the
// short form cannot name keeps its own name.
func TestShortHolidayPath(t *testing.T) {
	tests := []struct {
		page  string
		hyear int
		want  string
	}{
		{"rosh-hashana-2026", 5786, "/h/5787/01"}, // Erev Rosh Hashana
		{"rosh-hashana-2026", 5787, "/h/5787/01"},
		{"chanukah-2024", 5785, "/h/5785/0f"},
		{"asara-btevet-20200107", 5780, "/h/5780/12"},
		{"asara-btevet-20201225", 5781, "/h/5781/12"},
		{"no-such-holiday-2026", 5786, "/h/no-such-holiday-2026"},
		{"-2026", 5786, "/h/-2026"}, // not the reserved ID 00
		{"sukkot-2026", 0, "/h/sukkot-2026"},
		{"sukkot", 5787, "/h/sukkot"},
		{"2026-2027", 5787, "/h/2026-2027"},
		{"", 5787, "/h/"},
	}
	for _, tt := range tests {
		if got := shortHolidayPath(tt.page, tt.hyear); got != tt.want {
			t.Errorf("shortHolidayPath(%q, %d) = %q, want %q", tt.page, tt.hyear, got, tt.want)
		}
	}
}
