package torahreading

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hebcal/hebcal-go/event"
	"github.com/hebcal/hebcal-go/hdate"
	"github.com/hebcal/hebcal-go/hebcal"

	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/model"
)

// events are the calendar's between two days, with every kind of all-day
// event switched on, those without a reading among them.
func events(t *testing.T, start, end hdate.HDate, il bool) []event.CalEvent {
	t.Helper()
	evs, err := hebcal.HebrewCalendar(&hebcal.Options{
		Start: start, End: end, IL: il, NoJulian: true,
		Sedrot: true, Omer: true, ShabbatMevarchim: true, Molad: true,
		YomKippurKatan: true, Yizkor: true, AddHebrewDates: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return evs
}

func day(y int, m time.Month, d int) hdate.HDate {
	return model.HDateOf(time.Date(y, m, d, 0, 0, 0, 0, time.UTC))
}

// TestMemo compares the text of every event of more than three years, on both
// schedules, with what hebcal.com's feeds have published. A subscriber sees a
// change in it as a change to the event. testdata is readings-svc's
// /torahMemo?start=2025-09-01&end=2028-12-31, and the same with &i=on.
func TestMemo(t *testing.T) {
	for il, name := range map[bool]string{false: "diaspora", true: "israel"} {
		raw, err := os.ReadFile("testdata/memo-" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var rows []struct{ Date, Desc, Memo string }
		if err := json.Unmarshal(raw, &rows); err != nil {
			t.Fatal(err)
		}
		want := map[string]string{}
		for _, r := range rows {
			want[r.Date+" "+r.Desc] = r.Memo
		}
		if len(want) < 300 {
			t.Fatalf("%s: only %d rows", name, len(want))
		}
		for _, ev := range events(t, day(2025, 9, 1), day(2028, 12, 31), il) {
			key := model.IsoGreg(ev.Date()) + " " + model.FixMonthSpelling(ev.Desc())
			if got := Memo(ev, il); got != want[key] {
				t.Errorf("%s: %s:\n got %q\nwant %q", name, key, got, want[key])
			}
			delete(want, key)
		}
		for key := range want {
			t.Errorf("%s: no event for %s", name, key)
		}
	}
}

func find(t *testing.T, hd hdate.HDate, il bool, desc string) event.CalEvent {
	t.Helper()
	for _, ev := range events(t, hd, hd, il) {
		if ev.Desc() == desc {
			return ev
		}
	}
	t.Fatalf("no %q on %v", desc, hd)
	return nil
}

// The keys' order, the reasons and the triennial cycle's own maftir.
func TestClassic(t *testing.T) {
	got := string(jsutil.Marshal(Classic(find(t, day(2026, 2, 14), false, "Parashat Mishpatim"), false)))
	const want = `{"1":"Exodus 21:1-21:19","2":"Exodus 21:20-22:3","3":"Exodus 22:4-22:26",` +
		`"4":"Exodus 22:27-23:5","5":"Exodus 23:6-23:19","6":"Exodus 23:20-23:25","7":"Exodus 23:26-24:18",` +
		`"torah":"Exodus 21:1-24:18, 30:11-16","haftarah":"II Kings 12:1-17 | Shabbat Shekalim",` +
		`"haftarah_sephardic":"II Kings 11:17-12:17 | Shabbat Shekalim","maftir":"Exodus 30:11-30:16 | Shabbat Shekalim",` +
		`"triennial":{`
	if !strings.HasPrefix(got, want) || !strings.HasSuffix(got, `,"maftir":"Exodus 30:11-30:16"}}`) {
		t.Errorf("got  %s\nwant %s...", got, want)
	}
}

// Where other sources divide a regular aliyah is a remark the readings carry,
// not a reason it was replaced, and is not in the answer.
func TestClassicWithoutNotes(t *testing.T) {
	got := string(jsutil.Marshal(Classic(find(t, day(2026, 10, 10), false, "Parashat Bereshit"), false)))
	if !strings.Contains(got, `"5":"Genesis 4:19-4:22","6":"Genesis 4:23-5:24"`) {
		t.Errorf("got %s", got)
	}
}

// The triennial cycle begins in Hebrew year 5745.
func TestClassicBeforeTriennial(t *testing.T) {
	for y, want := range map[int]bool{5744: false, 5745: true} {
		hd := hdate.MustNew(y, hdate.Cheshvan, 1).OnOrAfter(time.Saturday)
		for _, ev := range events(t, hd, hd, false) {
			if ev.Flags().Has(event.ParshaHashavua) {
				got := strings.Contains(string(jsutil.Marshal(Classic(ev, false))), `"triennial"`)
				if got != want {
					t.Errorf("%d: triennial = %v, want %v", y, got, want)
				}
			}
		}
	}
}

// An event without a reading has none even on a day that does, and Shushan
// Purim on Shabbat has always been an empty object.
func TestNoReading(t *testing.T) {
	for _, ev := range events(t, day(2026, 1, 1), day(2026, 12, 31), false) {
		if ev.Flags().HasAny(noReading) && (For(ev, false) != nil || Classic(ev, false) != nil || Memo(ev, false) != "") {
			t.Errorf("%v %s has a reading", ev.Date(), ev.Desc())
		}
	}
	shushan := find(t, day(2025, 3, 15), true, "Shushan Purim")
	if got := string(jsutil.Marshal(Classic(shushan, true))); got != "{}" {
		t.Errorf("Shushan Purim on Shabbat = %s, want {}", got)
	}
}
