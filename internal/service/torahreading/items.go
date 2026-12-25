package torahreading

import (
	"strconv"
	"strings"
	"time"

	"github.com/hebcal/hebcal-go/event"
	"github.com/hebcal/hebcal-go/hdate"
	"github.com/hebcal/hebcal-go/sedra"
	"github.com/hebcal/leyning"
	"github.com/hebcal/leyning/triennial"

	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/model"
)

// Items is every Torah reading from start through end, in order, as the items
// of the /leyning API: the weekly portion, the holidays and fasts with their
// Mincha, and the Monday and Thursday readings. A day without a reading has no
// item. The result is empty, not nil, when no day has one.
//
// With tri, a weekly portion on Shabbat also has its triennial reading. That
// is left out of the whole range when start is before the triennial cycle's
// first year, even if the range runs into it.
func Items(start, end model.GregDate, il, tri bool) []jsutil.OrderedObj {
	items := []jsutil.OrderedObj{}
	hd, last := start.HDate(), end.HDate().Abs()
	tri = tri && hd.Year() >= triennial.FirstYear
	for ; hd.Abs() <= last; hd = hd.Next() {
		for _, r := range leyning.OnDate(hd, il) {
			item := append(jsutil.OrderedObj{
				{Key: "date", Val: model.IsoGreg(hd)},
				{Key: "hdate", Val: model.HDateString(hd)},
			}, readingObj(r)...)
			if tri && r.Type == leyning.Shabbat {
				item = append(item, triennialObj(r, hd, il)...)
			}
			items = append(items, item)
		}
	}
	return items
}

// readingObj is a reading's members in the order the API has always had them,
// which is a different one for each type of reading.
func readingObj(r *leyning.Reading) jsutil.OrderedObj {
	obj := jsutil.OrderedObj{{Key: "name", Val: r.Name}, {Key: "type", Val: r.Type}}
	add := func(key string, val any) { obj = append(obj, jsutil.KV{Key: key, Val: val}) }
	addAliyot := func(key string, a leyning.Aliyot) {
		if len(a) != 0 {
			add(key, aliyotObj(a, r.Type != leyning.Holiday))
		}
	}
	addSummaryParts := func() {
		if len(r.SummaryParts) != 0 {
			parts := make([]jsutil.OrderedObj, len(r.SummaryParts))
			for i, p := range r.SummaryParts {
				parts[i] = passageObj(p)
			}
			add("summaryParts", parts) // a list even of one
		}
	}
	addOtherHaftarot := func() {
		if len(r.Sephardic) != 0 {
			add("seph", passagesVal(r.Sephardic))
			add("sephardic", r.SephardicSummary)
			add("sephardicNumV", leyning.NumVerses(r.Sephardic))
		}
		if len(r.Chabad) != 0 {
			add("chabad", passagesVal(r.Chabad))
		}
	}

	switch r.Type {
	case leyning.Weekday:
		add("parshaNum", numsVal(r.ParshaNum))
		addAliyot("weekday", r.Weekday)
		add("summary", r.Summary)

	case leyning.Shabbat:
		add("parshaNum", numsVal(r.ParshaNum))
		add("summary", r.Summary)
		addAliyot("fullkriyah", r.FullKriyah)
		add("haftara", r.HaftarahSummary)
		add("haft", passagesVal(r.Haftarah))
		// The other customs' Haftarot follow the theme when a special
		// Shabbat replaced them.
		special := reasonOf(r.Haftarah) != ""
		if !special {
			addOtherHaftarot()
		}
		if r.Admonition != 0 {
			add("admonition", r.Admonition)
		}
		if len(r.Consolation) != 0 {
			add("consolation", consolationVal(r.Consolation))
		}
		if special {
			addOtherHaftarot()
		}
		addSummaryParts()
		if reasons := reasonsObj(r); len(reasons) != 0 {
			add("reason", reasons)
		}

	default:
		addAliyot("fullkriyah", r.FullKriyah)
		// A megillah read by itself has its summary after it.
		_, hasReading := r.FullKriyah["1"]
		if hasReading {
			add("summary", r.Summary)
			addSummaryParts()
		}
		addAliyot("alt", r.Alt)
		if len(r.Haftarah) != 0 {
			add("haft", passagesVal(r.Haftarah))
			add("haftara", r.HaftarahSummary)
		}
		addOtherHaftarot()
		addAliyot("megillah", r.Megillah)
		if !hasReading && r.Summary != "" {
			add("summary", r.Summary)
		}
		if r.Note != "" {
			add("note", r.Note)
		}
	}
	return obj
}

// reasonsObj gathers the occasions for which parts of a weekly portion were
// replaced, by the part: an aliyah's number, "haftara" and the like, or "M".
func reasonsObj(r *leyning.Reading) jsutil.OrderedObj {
	var obj jsutil.OrderedObj
	add := func(key, reason string) {
		if reason != "" {
			obj = append(obj, jsutil.KV{Key: key, Val: reason})
		}
	}
	for _, num := range r.FullKriyah.Keys() {
		if num != "M" {
			add(num, r.FullKriyah[num].Reason)
		}
	}
	add("haftara", reasonOf(r.Haftarah))
	add("sephardic", reasonOf(r.Sephardic))
	add("chabad", reasonOf(r.Chabad))
	add("M", r.FullKriyah["M"].Reason)
	return obj
}

// aliyotObj is a Torah reading or megillah by aliyah. In a weekly portion's
// own division a remark on an aliyah ("some sources use 4:19-26") is served as
// its "reason", the member that otherwise says why it was replaced; remarks
// says to do so.
func aliyotObj(a leyning.Aliyot, remarks bool) jsutil.OrderedObj {
	obj := make(jsutil.OrderedObj, 0, len(a))
	for _, num := range a.Keys() {
		aliyah := a[num]
		if remarks && aliyah.Reason == "" && aliyah.Note != "" {
			p := passageObj(leyning.Aliyah{Book: aliyah.Book, Begin: aliyah.Begin, End: aliyah.End})
			p = append(p, jsutil.KV{Key: "reason", Val: aliyah.Note}, jsutil.KV{Key: "v", Val: aliyah.NumVerses})
			obj = append(obj, jsutil.KV{Key: num, Val: p})
			continue
		}
		obj = append(obj, jsutil.KV{Key: num, Val: passageObj(aliyah)})
	}
	return obj
}

func passageObj(a leyning.Aliyah) jsutil.OrderedObj {
	obj := make(jsutil.OrderedObj, 0, 7)
	if a.Parsha != 0 {
		obj = append(obj, jsutil.KV{Key: "p", Val: a.Parsha})
	}
	obj = append(obj, jsutil.KV{Key: "k", Val: a.Book}, jsutil.KV{Key: "b", Val: a.Begin}, jsutil.KV{Key: "e", Val: a.End})
	if a.Note != "" {
		obj = append(obj, jsutil.KV{Key: "note", Val: a.Note})
	}
	if a.NumVerses != 0 {
		obj = append(obj, jsutil.KV{Key: "v", Val: a.NumVerses})
	}
	if a.Reason != "" {
		obj = append(obj, jsutil.KV{Key: "reason", Val: a.Reason})
	}
	return obj
}

// passagesVal is a Haftarah: an object when it is one passage, and a list of
// them when it is several.
func passagesVal(passages []leyning.Aliyah) any {
	if len(passages) == 1 {
		return passageObj(passages[0])
	}
	list := make([]jsutil.OrderedObj, len(passages))
	for i, a := range passages {
		list[i] = passageObj(a)
	}
	return list
}

// numsVal is a portion's number, or the two of a doubled one as a list.
func numsVal(nums []int) any {
	if len(nums) == 1 {
		return nums[0]
	}
	return nums
}

// consolationVal is a number or, for the two Haftarot read as one when Rosh
// Chodesh displaced the first of them, the string "3,5".
func consolationVal(nums leyning.Ordinals) any {
	if len(nums) == 1 {
		return nums[0]
	}
	s := make([]string, len(nums))
	for i, n := range nums {
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, ",")
}

// triennialObj is the members the triennial cycle adds to a weekly portion:
// its aliyot, the year of the cycle from 1, and the Haftarah that goes with
// them, if it is not the full reading's.
func triennialObj(r *leyning.Reading, hd hdate.HDate, il bool) jsutil.OrderedObj {
	tri, err := triennial.ForParshaHaShavua(event.NewParshaEvent(hd, sedra.Parsha{Name: r.Parsha, Num: r.ParshaNum}, il))
	if err != nil {
		return nil
	}
	obj := jsutil.OrderedObj{
		{Key: "triennial", Val: aliyotObj(tri.Aliyot, true)},
		{Key: "triYear", Val: tri.Year},
	}
	if len(tri.Haftarah) != 0 {
		obj = append(obj,
			jsutil.KV{Key: "triHaftara", Val: leyning.Summarize(tri.Haftarah)},
			jsutil.KV{Key: "triHaft", Val: passagesVal(tri.Haftarah)})
	}
	return obj
}

// MaxDays is the most days after the first that a /leyning range can cover.
const MaxDays = 180

// Range is the range of days a request for start through end is answered
// with: only the first when end is before it, and never more than MaxDays
// after it.
func Range(start, end model.GregDate) (model.GregDate, model.GregDate) {
	s := start.Midnight(time.UTC)
	e := end.Midnight(time.UTC)
	if e.Before(s) {
		return start, start
	}
	if limit := s.AddDate(0, 0, MaxDays); e.After(limit) {
		return start, model.GregDateOf(limit)
	}
	return start, end
}
