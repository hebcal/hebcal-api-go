package rssfeed

import (
	"testing"
	"time"

	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/repository/readings"
	"github.com/hebcal/hebcal-api-go/internal/service/ical"
)

// A portion's dated page identifies its item alone; a holiday page holds
// every day of the holiday, so its guid keeps the anchor -- of the
// untranslated description, whatever the feed's language.
func TestSedrotGUIDs(t *testing.T) {
	start := model.GregDate{Year: 2026, Month: 11, Day: 29}
	end := model.GregDate{Year: 2026, Month: 12, Day: 5}
	events, err := SedrotEvents(start, end, false)
	if err != nil {
		t.Fatal(err)
	}
	memos := ical.NewTorahMemos([]readings.TorahMemo{
		{Date: "2026-12-05", Desc: "Parashat Vayeshev", Memo: "Torah: Genesis 37:1-40:23; Numbers 7:1-17"},
		{Date: "2026-12-05", Desc: "Chanukah: 2 Candles", Memo: "Haftarah: Zechariah 2:14-4:7"},
	})
	for _, lang := range []string{"en", "es", "he"} {
		ch := Sedrot(events, memos, false, lang, Site+"/sedrot/index-"+lang+".xml", time.Now())
		got := map[string]bool{}
		for _, it := range ch.Items {
			got[it.GUID] = true
		}
		for _, g := range []string{
			"https://www.hebcal.com/sedrot/vayeshev-20261205",
			"https://www.hebcal.com/holidays/chanukah-2026#20261205-chanukah-2-candles",
		} {
			if !got[g] {
				t.Errorf("%s: no guid %s in %v", lang, g, got)
			}
		}
	}
}
