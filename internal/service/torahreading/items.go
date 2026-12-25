package torahreading

import (
	"fmt"
	"maps"
	"time"

	"github.com/hebcal/hebcal-go/event"
	"github.com/hebcal/hebcal-go/hdate"
	"github.com/hebcal/hebcal-go/sedra"
	"github.com/hebcal/leyning"
	"github.com/hebcal/leyning/triennial"

	"github.com/hebcal/hebcal-api-go/internal/model"
)

// Item is one Torah reading as the /leyning API serves it. Its fields are a
// leyning.Reading's and a triennial.Reading's, listed one by one so that a new
// one in the library does not appear in the API by itself.
type Item struct {
	Date         string           `json:"date"`
	HDate        string           `json:"hdate"`
	Name         leyning.Names    `json:"name"`
	Type         leyning.Type     `json:"type"`
	ParshaNum    any              `json:"parshaNum,omitempty"` // a number, or a list of two
	Summary      string           `json:"summary,omitempty"`
	SummaryParts []leyning.Aliyah `json:"summaryParts,omitempty"`
	FullKriyah   leyning.Aliyot   `json:"fullkriyah,omitempty"`
	Alt          leyning.Aliyot   `json:"alt,omitempty"`
	Weekday      leyning.Aliyot   `json:"weekday,omitempty"`
	Megillah     leyning.Aliyot   `json:"megillah,omitempty"`

	// Each Haftarah is as passages returns it.
	Haft          any    `json:"haft,omitempty"`
	Haftara       string `json:"haftara,omitempty"`
	Seph          any    `json:"seph,omitempty"`
	Sephardic     string `json:"sephardic,omitempty"`
	SephardicNumV int    `json:"sephardicNumV,omitempty"`
	Chabad        any    `json:"chabad,omitempty"`
	Admonition    int    `json:"admonition,omitempty"`
	Consolation   any    `json:"consolation,omitempty"` // a number, or "3,5"

	// Reason is why parts of a weekly portion were replaced, by the part: an
	// aliyah's number, "M", or "haftara" and the like.
	Reason map[string]string `json:"reason,omitempty"`
	Note   string            `json:"note,omitempty"`

	Triennial  leyning.Aliyot `json:"triennial,omitempty"`
	TriYear    int            `json:"triYear,omitempty"`
	TriHaft    any            `json:"triHaft,omitempty"`
	TriHaftara string         `json:"triHaftara,omitempty"`
}

// Items is every Torah reading from start through end, in order: the weekly
// portion, the holidays and fasts with their Mincha, and the Monday and
// Thursday readings. A day without a reading has no item. The result is empty,
// not nil, when no day has one.
//
// With tri, a weekly portion on Shabbat also has its triennial reading. That
// is left out of the whole range when start is before the triennial cycle's
// first year, even if the range runs into it.
func Items(start, end model.GregDate, il, tri bool) []Item {
	items := []Item{}
	hd, last := start.HDate(), end.HDate().Abs()
	tri = tri && hd.Year() >= triennial.FirstYear
	for ; hd.Abs() <= last; hd = hd.Next() {
		for _, r := range leyning.OnDate(hd, il) {
			item := newItem(hd, r)
			if tri && r.Type == leyning.Shabbat {
				item.addTriennial(r, hd, il)
			}
			items = append(items, item)
		}
	}
	return items
}

func newItem(hd hdate.HDate, r *leyning.Reading) Item {
	item := Item{
		Date: model.IsoGreg(hd), HDate: model.HDateString(hd),
		Name: r.Name, Type: r.Type, Note: r.Note,
		Summary: r.Summary, SummaryParts: r.SummaryParts,
		FullKriyah: r.FullKriyah, Alt: r.Alt, Weekday: r.Weekday, Megillah: r.Megillah,
		Haft: passages(r.Haftarah), Haftara: r.HaftarahSummary,
		Seph: passages(r.Sephardic), Sephardic: r.SephardicSummary,
		SephardicNumV: leyning.NumVerses(r.Sephardic),
		Chabad:        passages(r.Chabad),
		Admonition:    r.Admonition,
	}
	switch len(r.ParshaNum) {
	case 0:
	case 1:
		item.ParshaNum = r.ParshaNum[0]
	default:
		item.ParshaNum = r.ParshaNum
	}
	switch c := r.Consolation; len(c) {
	case 0:
	case 1:
		item.Consolation = c[0]
	default: // two read as one, when Rosh Chodesh displaced the first
		item.Consolation = fmt.Sprintf("%d,%d", c[0], c[1])
	}
	if r.Type == leyning.Shabbat {
		item.Reason = reasons(r)
		remarksAsReasons(item.FullKriyah)
	}
	return item
}

// addTriennial adds a weekly portion's reading in the triennial cycle, with
// the Haftarah that goes with it if that is not the full reading's.
func (item *Item) addTriennial(r *leyning.Reading, hd hdate.HDate, il bool) {
	tri, err := triennial.ForParshaHaShavua(event.NewParshaEvent(hd, sedra.Parsha{Name: r.Parsha, Num: r.ParshaNum}, il))
	if err != nil {
		return
	}
	remarksAsReasons(tri.Aliyot)
	item.Triennial, item.TriYear = tri.Aliyot, tri.Year
	item.TriHaft, item.TriHaftara = passages(tri.Haftarah), leyning.Summarize(tri.Haftarah)
}

// reasons is an Item's Reason.
func reasons(r *leyning.Reading) map[string]string {
	m := map[string]string{
		"haftara":   reasonOf(r.Haftarah),
		"sephardic": reasonOf(r.Sephardic),
		"chabad":    reasonOf(r.Chabad),
	}
	for num, a := range r.FullKriyah {
		m[num] = a.Reason
	}
	maps.DeleteFunc(m, func(_, reason string) bool { return reason == "" })
	return m
}

// remarksAsReasons moves each remark on a weekly portion's own aliyah ("some
// sources use 4:19-26") to its Reason, which is where the API has it. Reason
// otherwise says why an aliyah was replaced.
func remarksAsReasons(aliyot leyning.Aliyot) {
	for num, a := range aliyot {
		if a.Reason == "" && a.Note != "" {
			a.Reason, a.Note = a.Note, ""
			aliyot[num] = a
		}
	}
}

// passages is a Haftarah as the API has it: an object when it is one passage,
// a list of them when it is several, and nil when there is none.
func passages(haftarah []leyning.Aliyah) any {
	switch len(haftarah) {
	case 0:
		return nil
	case 1:
		return haftarah[0]
	}
	return haftarah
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
