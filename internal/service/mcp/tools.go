package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	humanize "github.com/dustin/go-humanize"
	"github.com/hebcal/hebcal-go/event"
	"github.com/hebcal/hebcal-go/hdate"
	"github.com/hebcal/hebcal-go/hebcal"
	"github.com/hebcal/hebcal-go/sedra"
	"github.com/hebcal/hebcal-go/zmanim"
	"github.com/hebcal/learning/dafyomi"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hebcal/hebcal-api-go/internal/jsutil"
	"github.com/hebcal/hebcal-api-go/internal/model"
	"github.com/hebcal/hebcal-api-go/internal/repository/readings"
	"github.com/hebcal/hebcal-api-go/internal/service/location"
	zmansvc "github.com/hebcal/hebcal-api-go/internal/service/zmanim"
)

// parseISODate parses a "YYYY-MM-DD" string into an HDate. ok is false when the
// string does not match the format.
func parseISODate(s string) (hdate.HDate, bool) {
	g, err := model.IsoDateStringToDate(s)
	if err != nil {
		return hdate.HDate{}, false
	}
	return g.HDate(), true
}

// renderEn renders an event's English description with the smart apostrophe
// ("Ta’anit Esther", "CH’’M") and the one-m Tamuz spelling that hebcal-go does
// not apply on its own.
func renderEn(ev event.CalEvent) string {
	return jsutil.SmartApostrophe(model.FixMonthSpelling(ev.Render("en")))
}

// convert-gregorian-to-hebrew

type convertGregorianToHebrewArgs struct {
	Date string `json:"date" jsonschema:"Gregorian date (in yyyy-MM-dd format) to convert"`
}

func (t *tools) convertGregorianToHebrew(_ context.Context, _ *mcpsdk.CallToolRequest, in convertGregorianToHebrewArgs) (*mcpsdk.CallToolResult, any, error) {
	hd, ok := parseISODate(in.Date)
	if !ok {
		return errorCard("Error parsing date: " + in.Date), nil, nil
	}
	return lines(
		"Hebrew year: "+strconv.Itoa(hd.Year()),
		"Hebrew month: "+model.HDMonthNameEn(hd),
		"Day of Hebrew month: "+strconv.Itoa(hd.Day()),
		"Date in Hebrew letters: "+model.GematriyaDate(hd),
		"Is leap year: "+strconv.FormatBool(hd.IsLeapYear()),
	), nil, nil
}

// convert-hebrew-to-gregorian

type convertHebrewToGregorianArgs struct {
	Day   int    `json:"day" jsonschema:"Hebrew day of month"`
	Month string `json:"month" jsonschema:"Hebrew month name transliterated, like Tishrei, Elul, Adar I or Adar II"`
	Year  int    `json:"year" jsonschema:"Hebrew year"`
}

func (t *tools) convertHebrewToGregorian(_ context.Context, _ *mcpsdk.CallToolRequest, in convertHebrewToGregorianArgs) (*mcpsdk.CallToolResult, any, error) {
	mon, err := hdate.MonthFromName(in.Month)
	if err != nil {
		return errorCard(`Cannot interpret "` + in.Month + `" as a Hebrew month name`), nil, nil
	}
	// hdate.New panics on an out-of-range year or day, so validate the request
	// first and report it as an error the model can correct. Mirror hdate.New's
	// own Adar2-in-a-common-year remap before the day-range check, since a
	// common year has no Adar II and its day count is Adar I's.
	if in.Year < 1 {
		return errorCard(fmt.Sprintf("Invalid Hebrew year %d", in.Year)), nil, nil
	}
	if mon == hdate.Adar2 && !hdate.IsLeapYear(in.Year) {
		mon = hdate.Adar1
	}
	if in.Day < 1 || in.Day > hdate.DaysInMonth(mon, in.Year) {
		return errorCard(fmt.Sprintf("Invalid Hebrew day %d for %s %d", in.Day, in.Month, in.Year)), nil, nil
	}
	hd := hdate.MustNew(in.Year, mon, in.Day)
	return textResult(model.IsoGreg(hd)), nil, nil
}

// yahrzeit

type yahrzeitArgs struct {
	Date        string `json:"date" jsonschema:"Gregorian date of death (in yyyy-MM-dd format)"`
	AfterSunset bool   `json:"afterSunset,omitempty" jsonschema:"True if the death occurred after sunset (the Hebrew date is then the next day); omit or false for before sunset"`
}

// beforeSunsetNote follows the table when the caller did not say whether the
// death was after sunset, since the answer moves every date by a day.
const beforeSunsetNote = "Assumes the death occurred before sunset. If it occurred after sunset, " +
	"call again with afterSunset set to true; the dates will differ."

func (t *tools) yahrzeit(_ context.Context, req *mcpsdk.CallToolRequest, in yahrzeitArgs) (*mcpsdk.CallToolResult, any, error) {
	hd, ok := parseISODate(in.Date)
	if !ok {
		return errorCard("Error parsing date: " + in.Date), nil, nil
	}
	out := doYahrzeit(hd, in.AfterSunset)
	if !hasArgument(req, "afterSunset") {
		out = append(out, "", beforeSunsetNote)
	}
	return textResult(strings.Join(out, "\n")), nil, nil
}

// hasArgument reports whether the call supplied the named argument. An
// optional boolean is a plain bool, not a pointer, so that its schema stays
// {"type":"boolean"} rather than a null union some clients cannot read; the
// raw arguments are what tell an omitted one from false.
func hasArgument(req *mcpsdk.CallToolRequest, name string) bool {
	if req == nil || req.Params == nil {
		return false
	}
	var args map[string]json.RawMessage
	if json.Unmarshal(req.Params.Arguments, &args) != nil {
		return false
	}
	_, ok := args[name]
	return ok
}

// doYahrzeit builds the yahrzeit markdown table for the anniversaries of
// origHd. It sweeps two years back through twenty years forward of the current
// Hebrew year, skipping years where the anniversary does not fall.
func doYahrzeit(origHd hdate.HDate, afterSunset bool) []string {
	if afterSunset {
		origHd = origHd.Next()
	}
	origHyear := origHd.Year()
	nowYear := model.HDateOf(time.Now()).Year()
	out := []string{
		"| Anniversary number | Gregorian date | Hebrew year | Hebrew day and month | Date in Hebrew letters |",
		"| ---- | ---- | ---- | ---- | ---- |",
	}
	for hyear := nowYear - 2; hyear <= nowYear+20; hyear++ {
		anniv, err := hdate.Yahrzeit(hyear, origHd)
		if err != nil {
			continue
		}
		out = append(out, fmt.Sprintf("| %d | %s | %d | %s | %s |",
			anniv.Year()-origHyear, model.IsoGreg(anniv), anniv.Year(),
			hebDayMonthEn(anniv), model.GematriyaDate(anniv)))
	}
	return out
}

// hebDayMonthEn renders a Hebrew date's day and month in English without the
// year: "24th of Tevet", "1st of Sh’vat". The apostrophe is smartened.
func hebDayMonthEn(hd hdate.HDate) string {
	return humanize.Ordinal(hd.Day()) + " of " + jsutil.SmartApostrophe(model.HDMonthNameEn(hd))
}

// torah-portion

type torahPortionArgs struct {
	Date string `json:"date" jsonschema:"Gregorian date in yyyy-MM-dd format"`
	IL   bool   `json:"il,omitempty" jsonschema:"True for the Israel reading schedule; omit or false for the Diaspora"`
}

func (t *tools) torahPortion(ctx context.Context, _ *mcpsdk.CallToolRequest, in torahPortionArgs) (*mcpsdk.CallToolResult, any, error) {
	hd, ok := parseISODate(in.Date)
	if !ok {
		return errorCard("Error parsing date: " + in.Date), nil, nil
	}
	il := in.IL
	s := sedra.New(hd.Year(), il)
	parsha := s.Lookup(hd)
	// The parsha is read on the Saturday on or after the date, which is what
	// the holiday lookup, "Date read" and the readings-svc lookup all key on.
	shabbat := hd.OnOrAfter(time.Saturday)

	// The name, Hebrew name and reading summary are the parts hebcal-go cannot
	// produce, so they come from readings-svc's /shabbatTorahReading. On a chag
	// it returns the holiday's own reading: the label ("Shmini Atzeret (on
	// Shabbat)"), that label in Hebrew, and the merged verse summary. A nil
	// client or an error leaves the reading empty and the tool falls back to
	// what hebcal-go can render.
	var reading readings.ShabbatReading
	if t.rd != nil {
		reading, _ = t.rd.ShabbatTorahReading(ctx, model.IsoGreg(shabbat), il)
	}

	var out []string
	if parsha.Chag {
		// hebcal-go has no ParshaEvent for a chag week, so the Hebrew name and
		// reading come straight from the sidecar's holiday reading when it is
		// available.
		if reading.Name != "" {
			out = append(out, "Torah portion: "+reading.Name)
			if reading.NameHe != "" {
				out = append(out, "Name in Hebrew: "+reading.NameHe)
			}
			if reading.Summary != "" {
				out = append(out, "Reading: "+reading.Summary)
			}
		} else {
			// Sidecar unavailable: sedra names the holiday reading itself
			// ("Pesach Shabbat Chol ha-Moed"), name only.
			out = append(out, "Torah portion: "+strings.Join(parsha.Name, "-"))
		}
	} else {
		out = append(out, "Torah portion: Parashat "+strings.Join(parsha.Name, "-"))
		pe := event.NewParshaEvent(shabbat, parsha, il)
		out = append(out, "Name in Hebrew: "+pe.Render("he"))
		if reading.Summary != "" {
			out = append(out, "Reading: "+reading.Summary)
		}
		for _, h := range hebcal.HolidaysOnDate(shabbat, il) {
			if h.Flags().Has(event.SpecialShabbat) {
				out = append(out, "Special Shabbat: "+renderEn(h))
				break
			}
		}
	}
	out = append(out, "Date read: "+model.IsoGreg(shabbat))
	return textResult(strings.Join(out, "\n")), nil, nil
}

// jewish-holidays-year

type jewishHolidaysYearArgs struct {
	Year int `json:"year" jsonschema:"Gregorian year"`
}

func (t *tools) jewishHolidaysYear(_ context.Context, _ *mcpsdk.CallToolRequest, in jewishHolidaysYearArgs) (*mcpsdk.CallToolResult, any, error) {
	events, err := hebcal.HebrewCalendar(&hebcal.Options{Year: in.Year, NoJulian: true})
	if err != nil {
		return errorCard("Error: " + err.Error()), nil, nil
	}
	out := []string{
		"| Gregorian date | Hebrew date | Holiday | Categories |",
		"| ---- | ---- | ---- | ---- |",
	}
	for _, ev := range events {
		hd := ev.Date()
		var cats []string
		for _, c := range ev.Categories() {
			if c != "holiday" {
				cats = append(cats, c)
			}
		}
		out = append(out, fmt.Sprintf("| %s | %s | %s | %s |",
			model.IsoGreg(hd), model.HDateString(hd), renderEn(ev), strings.Join(cats, ", ")))
	}
	return textResult(strings.Join(out, "\n")), nil, nil
}

// daf-yomi

type dafYomiArgs struct {
	Date string `json:"date" jsonschema:"Gregorian date in yyyy-MM-dd format"`
}

func (t *tools) dafYomi(_ context.Context, _ *mcpsdk.CallToolRequest, in dafYomiArgs) (*mcpsdk.CallToolResult, any, error) {
	hd, ok := parseISODate(in.Date)
	if !ok {
		return errorCard("Error parsing date: " + in.Date), nil, nil
	}
	daf, err := dafyomi.New(hd)
	if err != nil {
		return errorCard("Can't find Daf Yomi for date: " + in.Date), nil, nil
	}
	ev := dafyomi.NewDafYomiEvent(hd, daf)
	// hebcal-go's dafYomiEvent.Render is already the brief form ("Berakhot 2"),
	// with no "Daf Yomi:" prefix.
	return lines(
		"Daf Yomi (English): "+ev.Render("en"),
		"Daf Yomi (Hebrew): "+ev.Render("he"),
		"Hebrew date: "+model.HDateString(hd),
		"Read the text of the Daf at: "+ev.URL(),
	), nil, nil
}

// shabbat-times

type shabbatTimesArgs struct {
	Latitude  float64 `json:"latitude" jsonschema:"Latitude as decimal, valid range -90 to +90 (e.g. 41.85003)"`
	Longitude float64 `json:"longitude" jsonschema:"Longitude as decimal, valid range -180 to +180 (e.g. -87.65005)"`
	Tzid      string  `json:"tzid,omitempty" jsonschema:"Olson timezone ID (e.g. \"America/Chicago\", \"Europe/Moscow\"); omit to use the time zone the coordinates fall in"`
	StartDate string  `json:"startDate,omitempty" jsonschema:"Start date in yyyy-MM-dd format; omit for today at the location"`
	EndDate   string  `json:"endDate,omitempty" jsonschema:"End date in yyyy-MM-dd format; omit for one week after the start date"`
	Date      string  `json:"date,omitempty" jsonschema:"Another name for startDate, used only when startDate is omitted"`
}

// shabbatRange is the first and last day a shabbat-times call covers, given
// today's date at the location, and the lines that tell the caller so. A date
// the caller did not give is marked as such in its line. The default end is
// seven days on, not six, so that a range starting on Shabbat holds the whole
// of the next one.
func shabbatRange(in shabbatTimesArgs, today model.GregDate) (start, end model.GregDate, notes []string, err error) {
	start, startNote := today, " (not specified; using today at this location)"
	if given := cmp.Or(in.StartDate, in.Date); given != "" {
		if start, err = model.IsoDateStringToDate(given); err != nil {
			return start, end, nil, errors.New("Error parsing start date: " + given)
		}
		startNote = ""
	}
	end, endNote := model.GregFromRD(start.RD()+7), " (not specified; using one week after the start date)"
	if in.EndDate != "" {
		if end, err = model.IsoDateStringToDate(in.EndDate); err != nil {
			return start, end, nil, errors.New("Error parsing end date: " + in.EndDate)
		}
		endNote = ""
	}
	if end.RD() < start.RD() {
		return start, end, nil, fmt.Errorf("End date %s is before start date %s%s", end, start, startNote)
	}
	return start, end, []string{
		"Start date: " + dateAndWeekday(start) + startNote,
		"End date: " + dateAndWeekday(end) + endNote,
	}, nil
}

// dateAndWeekday renders "2026-12-23 (Wednesday)".
func dateAndWeekday(d model.GregDate) string {
	return d.String() + " (" + d.Noon(time.UTC).Weekday().String() + ")"
}

// todayAt is the civil date now in the named time zone.
func todayAt(tzid string) model.GregDate {
	now := time.Now()
	if tz, err := zmanim.LoadLocation(tzid); err == nil {
		now = now.In(tz)
	}
	return model.GregDateOf(now)
}

func (t *tools) shabbatTimes(_ context.Context, _ *mcpsdk.CallToolRequest, in shabbatTimesArgs) (*mcpsdk.CallToolResult, any, error) {
	loc, err := zmanim.NewLocation("", "", in.Latitude, in.Longitude, 0, in.Tzid)
	if err != nil {
		return errorCard(fmt.Sprintf("Latitude or longitude out of range: %v, %v", in.Latitude, in.Longitude)), nil, nil
	}
	// No time zone (or "auto"): use the one the coordinates fall in, which
	// NewLocation has just range-checked. An empty one would otherwise load
	// as UTC and give every time in the wrong zone without an error.
	if location.RequestedTzid(loc.TimeZoneID) == "" {
		loc.TimeZoneID = location.TimezoneAt(loc.Latitude, loc.Longitude)
		if loc.TimeZoneID == "" {
			return errorCard(fmt.Sprintf("No time zone found for %v, %v", in.Latitude, in.Longitude)), nil, nil
		}
	}
	start, end, rangeNotes, err := shabbatRange(in, todayAt(loc.TimeZoneID))
	if err != nil {
		return errorCard(err.Error()), nil, nil
	}
	il := loc.TimeZoneID == "Asia/Jerusalem"
	events, err := hebcal.HebrewCalendar(&hebcal.Options{
		CandleLighting: true,
		Location:       &loc,
		Start:          start.HDate(),
		End:            end.HDate(),
		Sedrot:         true,
		IL:             il,
	})
	if err != nil {
		return errorCard("Error: " + err.Error()), nil, nil
	}
	out := append([]string{"Time zone: " + loc.TimeZoneID}, rangeNotes...)
	out = append(out,
		"",
		"| Date | Time | Type | Associated Event |",
		"| ---- | ---- | ---- | ---- |",
	)
	for _, ev := range events {
		te, ok := ev.(event.Timed)
		if kind, _ := hebcal.TimedKindOf(ev); !ok || (kind != hebcal.CandleLighting && kind != hebcal.Havdalah) {
			continue
		}
		associated := ""
		if linked, ok := ev.(event.Linked); ok && linked.LinkedEvent() != nil {
			associated = linked.LinkedEvent().Render("en")
		}
		out = append(out, fmt.Sprintf("| %s | %s | %s | %s |",
			model.IsoGreg(te.Date()), te.Time().Format("15:04"), te.Desc(), associated))
	}
	return textResult(strings.Join(out, "\n")), nil, nil
}

// zmanim

type zmanimArgs struct {
	Latitude  float64 `json:"latitude" jsonschema:"Latitude as decimal, valid range -90 to +90 (e.g. 41.85003)"`
	Longitude float64 `json:"longitude" jsonschema:"Longitude as decimal, valid range -180 to +180 (e.g. -87.65005)"`
	Tzid      string  `json:"tzid,omitempty" jsonschema:"Olson timezone ID (e.g. \"America/Chicago\", \"Europe/Moscow\"); omit to use the time zone the coordinates fall in"`
	Date      string  `json:"date,omitempty" jsonschema:"Gregorian date in yyyy-MM-dd format; omit for today at the location"`
}

// zmanim lists one day's halachic times for a latitude and longitude. The
// location is resolved exactly as a /zmanim2?latitude=&longitude=&tzid= URL
// resolves it, and the times are those the /zmanim2 feed lists for that day:
// rounded to the minute, without elevation, the molad on the date it falls,
// and the Kiddush Levana times moved to the night.
func (t *tools) zmanim(_ context.Context, _ *mcpsdk.CallToolRequest, in zmanimArgs) (*mcpsdk.CallToolResult, any, error) {
	q := url.Values{
		"latitude":  {strconv.FormatFloat(in.Latitude, 'f', -1, 64)},
		"longitude": {strconv.FormatFloat(in.Longitude, 'f', -1, 64)},
	}
	if in.Tzid != "" {
		q.Set("tzid", in.Tzid)
	}
	// The lat/long branch never touches the database.
	loc, err := location.FromQuery(nil, q)
	if err != nil {
		return errorCard(err.Error()), nil, nil
	}
	var d model.GregDate
	if in.Date == "" {
		d = todayAt(loc.TimeZoneID)
	} else if d, err = model.IsoDateStringToDate(in.Date); err != nil {
		return errorCard("Error parsing date: " + in.Date), nil, nil
	}
	times, ok := zmansvc.DayZmanim(d, loc)
	if !ok {
		return errorCard(fmt.Sprintf("No zmanim available for %s on %s", loc.Name, d)), nil, nil
	}
	out := []string{
		"Location: " + loc.Name,
		"Date: " + dateAndWeekday(d),
		"Hebrew date: " + model.HDateString(d.HDate()),
		"",
		"| Time | Zman | Description |",
		"| ---- | ---- | ---- |",
	}
	for _, z := range times {
		// Chatzot HaLailah belongs to the date it was computed for but can
		// fall on the evening before or after it, so such a time says which.
		clock := z.Time.Format("15:04")
		if day := model.GregDateOf(z.Time); day != d {
			clock += " (" + day.String() + ")"
		}
		memo := strings.ReplaceAll(strings.TrimSpace(z.Memo), "|", `\|`)
		out = append(out, fmt.Sprintf("| %s | %s | %s |", clock, z.Title, memo))
	}
	return textResult(strings.Join(out, "\n")), nil, nil
}
