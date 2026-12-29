package download

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/hebcal/hebcal-go/hebcal"

	"github.com/hebcal/hebcal-api-go/internal/model"
)

// holidaySlugs lists the holiday pages of hebcal.com. A page's index is its
// ID in a short URL, /h/<hyear>/<id>, written as two hex digits.
//
// The IDs are permanent: they are printed in PDFs and saved in calendars, so
// never reorder or remove an entry. A new holiday goes at the end, whatever
// its place in the year. 0x00 is reserved, and names no holiday. There is
// room for 255.
var holidaySlugs = [...]string{
	0x01: "rosh-hashana",
	0x02: "tzom-gedaliah",
	0x03: "shabbat-shuva",
	0x04: "yom-kippur",
	0x05: "sukkot",
	0x06: "shmini-atzeret",
	0x07: "simchat-torah",
	0x08: "swords-of-iron-war-memorial-day",
	0x09: "rosh-chodesh-cheshvan",
	0x0a: "yom-haaliyah-school-observance",
	0x0b: "yitzhak-rabin-memorial-day",
	0x0c: "sigd",
	0x0d: "rosh-chodesh-kislev",
	0x0e: "ben-gurion-day",
	0x0f: "chanukah",
	0x10: "chag-habanot",
	0x11: "rosh-chodesh-tevet",
	0x12: "asara-btevet",
	0x13: "hebrew-language-day",
	0x14: "rosh-chodesh-shvat",
	0x15: "shabbat-shirah",
	0x16: "tu-bishvat",
	0x17: "rosh-chodesh-adar", // the only Adar of a common year
	0x18: "rosh-chodesh-adar-i",
	0x19: "family-day",
	0x1a: "purim-katan",
	0x1b: "shushan-purim-katan",
	0x1c: "shabbat-shekalim",
	0x1d: "rosh-chodesh-adar-ii",
	0x1e: "shabbat-zachor",
	0x1f: "taanit-esther",
	0x20: "purim",
	0x21: "shushan-purim",
	0x22: "purim-meshulash",
	0x23: "shabbat-parah",
	0x24: "shabbat-hachodesh",
	0x25: "rosh-chodesh-nisan",
	0x26: "birkat-hachamah", // once in 28 years
	0x27: "shabbat-hagadol",
	0x28: "yom-haaliyah",
	0x29: "taanit-bechorot",
	0x2a: "pesach",
	0x2b: "yom-hashoah",
	0x2c: "rosh-chodesh-iyyar",
	0x2d: "yom-hazikaron",
	0x2e: "yom-haatzmaut",
	0x2f: "herzl-day",
	0x30: "pesach-sheni",
	0x31: "lag-baomer",
	0x32: "yom-yerushalayim",
	0x33: "rosh-chodesh-sivan",
	0x34: "shavuot",
	0x35: "rosh-chodesh-tamuz",
	0x36: "tzom-tammuz",
	0x37: "jabotinsky-day",
	0x38: "rosh-chodesh-av",
	0x39: "shabbat-chazon",
	0x3a: "tisha-bav",
	0x3b: "shabbat-nachamu",
	0x3c: "tu-bav",
	0x3d: "rosh-chodesh-elul",
	0x3e: "rosh-hashana-labehemot",
	0x3f: "leil-selichot",
}

// holidayID is the index of each page in holidaySlugs.
var holidayID = func() map[string]int {
	m := make(map[string]int, len(holidaySlugs))
	for id, slug := range holidaySlugs {
		if slug != "" {
			m[slug] = id
		}
	}
	return m
}()

// splitHolidayPage splits the last part of a /holidays/ path, a slug followed
// by a Gregorian year or a YYYYMMDD date ("asara-btevet-20261220"), into the
// slug and the year. ok is false for a page of any other shape.
func splitHolidayPage(page string) (slug string, gy int, ok bool) {
	dash := strings.LastIndexByte(page, '-')
	if dash < 0 {
		return "", 0, false
	}
	suffix := page[dash+1:]
	if len(suffix) == 8 {
		suffix = suffix[:4]
	}
	gy, err := strconv.Atoi(suffix)
	return page[:dash], gy, err == nil
}

// shortHolidayPath is the /h/<hyear>/<id> path of a holiday page such as
// "sukkot-2026", linked from an event in Hebrew year hyear. A page without an
// ID, or a year that cannot be the page's, gets /h/<page>, which redirects
// too.
func shortHolidayPath(page string, hyear int) string {
	slug, gy, ok := splitHolidayPage(page)
	id, known := holidayID[slug]
	if !ok || !known {
		return "/h/" + page
	}
	// Erev Rosh Hashana is the last day of the year before the one its page
	// is about.
	if slug == "rosh-hashana" {
		hyear = gy + 3761
	}
	if d := hyear - gy; (d != 3760 && d != 3761) || !model.YearIsSupported(hyear, true) {
		return "/h/" + page
	}
	return fmt.Sprintf("/h/%d/%02x", hyear, id)
}

// HolidayPageURL is the hebcal.com page of the holiday numbered id in Hebrew
// year hyear, or "" if there is no such holiday that year. A holiday observed
// only in the other schedule than il's is found there.
//
// Where a holiday's days have different pages (a Rosh Chodesh Tevet that
// begins on December 31), it is the page of the first day.
func HolidayPageURL(hyear, id int, il bool) string {
	if id <= 0 || id >= len(holidaySlugs) || !model.YearIsSupported(hyear, true) {
		return ""
	}
	for _, schedule := range [...]bool{il, !il} {
		for _, ev := range hebcal.HolidaysForYear(hyear, schedule) {
			raw := ev.URL()
			u, err := url.Parse(raw)
			if err != nil {
				continue
			}
			slug, _, ok := splitHolidayPage(strings.TrimPrefix(u.Path, "/holidays/"))
			if ok && slug == holidaySlugs[id] {
				return raw
			}
		}
	}
	return ""
}
