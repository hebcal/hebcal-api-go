package download

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/hebcal/hebcal-go/sedra"

	"github.com/hebcal/hebcal-api-go/internal/jsutil"
)

// utmSource is the utm_source of every tracked external link: "hebcal.com"
// rather than the format ("pdf", "ical"), so a Sefaria page can see where the
// visit came from.
const utmSource = "hebcal.com"

// parshaID maps a parsha slug to its ordinal, so a /sedrot/ URL can be
// shortened to the /s/<hyear>/<id> form the website prefers. The doubled
// portions share the id of their first half and are marked with a trailing
// "d" in the short URL.
var parshaID = func() map[string]int {
	m := make(map[string]int, 62)
	for i, name := range sedra.Parshiot() {
		m[jsutil.MakeAnchor(name)] = i + 1
	}
	// The first half is cut from the name, not the slug: "Achrei Mot" is
	// two words, so its slug has a hyphen of its own.
	for _, name := range doubledParshiyot {
		first, _, _ := strings.Cut(name, "-")
		if id, ok := m[jsutil.MakeAnchor(first)]; ok {
			m[jsutil.MakeAnchor(name)] = id
		}
	}
	return m
}()

// doubledParshiyot are the seven pairs that can be read together.
var doubledParshiyot = []string{
	"Vayakhel-Pekudei",
	"Tazria-Metzora",
	"Achrei Mot-Kedoshim",
	"Behar-Bechukotai",
	"Chukat-Balak",
	"Matot-Masei",
	"Nitzavim-Vayeilech",
}

// doubledSlugs is the set of doubled-parsha slugs, which take the "d" suffix.
var doubledSlugs = func() map[string]bool {
	m := make(map[string]bool, len(doubledParshiyot))
	for _, name := range doubledParshiyot {
		m[jsutil.MakeAnchor(name)] = true
	}
	return m
}()

// EventLink turns an event's canonical URL into the short, tracked form the
// calendar documents carry, e.g.
//
//	https://www.hebcal.com/sedrot/eikev-20260808  ->  https://hebcal.com/s/5786/46?uc=pdf-palo-alto-2026-2027
//	https://www.hebcal.com/holidays/sukkot-2026   ->  https://hebcal.com/h/5787/05?uc=pdf-palo-alto-2026-2027
//
// medium is the utm_medium an external link gets ("document" in a PDF,
// "icalendar" in a feed). Returns "" when the event has no page, so callers
// can skip the annotation.
func EventLink(rawURL string, hyear int, campaign, medium string, il bool) string {
	return EventLinkFrom(rawURL, hyear, campaign, "", medium, il)
}

// EventLinkFrom is EventLink for a feed whose subscription URL named its own
// utm_source. A page of hebcal.com's records the source and medium (us=, um=)
// only when the campaign is not one of the generated ical-/pdf- ones that
// already say where the link was found; an external page always takes
// utm_source, "hebcal.com" unless one was given.
func EventLinkFrom(rawURL string, hyear int, campaign, source, medium string, il bool) string {
	if rawURL == "" {
		return ""
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	q := u.Query()

	// Only hebcal.com's own holiday, parsha and Omer pages are shortened and
	// tracked with uc=. Everything else -- the Sefaria links the daily-learning
	// series carry -- keeps its host and takes full utm_* parameters. Rewriting
	// those to hebcal.com produced links like hebcal.com/Yoma.49a, which 404.
	shortenable := u.Host == "www.hebcal.com" &&
		(strings.HasPrefix(u.Path, "/holidays/") ||
			strings.HasPrefix(u.Path, "/sedrot/") ||
			strings.HasPrefix(u.Path, "/omer/"))
	if !shortenable {
		// The external pages (Sefaria, dafyomi.org) the daily-learning series
		// link to take full utm_* parameters, crediting hebcal.com unless a
		// source is given. Another hebcal.com page -- an RSS feed's own page
		// for an event without one -- asks for the Israel schedule on an
		// Israel calendar, and is credited only to a source that is given.
		raw := u.RawQuery
		if u.Host == "www.hebcal.com" {
			if il {
				raw = setParam(raw, "i", "on")
			}
		} else if source == "" {
			source = utmSource
		}
		u.RawQuery = appendParams(raw,
			[2]string{"utm_source", source},
			[2]string{"utm_medium", medium},
			[2]string{"utm_campaign", campaign})
		return u.String()
	}

	u.Host = "hebcal.com"

	// Israel calendars ask every page for the Israel schedule, not just the
	// events that are Israel-only. appendIsraelAndTracking does this with
	// searchParams.set() and does it *before* shortening, which matters twice:
	// a page whose canonical URL already carries i=on -- the Israel-only
	// modern holidays, ben-gurion-day and friends -- must come out with one
	// parameter rather than two, and a parsha link spends the i on its path
	// (/s/5786i/12) instead of repeating it in the query.
	if il {
		q.Set("i", "on")
	}
	switch {
	case strings.HasPrefix(u.Path, "/sedrot/"):
		// shortenSedrotUrl consumes the parameter only when it recognised the
		// path; the fallback that merely trims /sedrot/ to /s/ leaves it.
		if shortenSedrot(u, hyear, q.Get("i") == "on") {
			q.Del("i")
		}
	case strings.HasPrefix(u.Path, "/holidays/"):
		u.Path = shortHolidayPath(strings.TrimPrefix(u.Path, "/holidays/"), hyear)
	case strings.HasPrefix(u.Path, "/omer/"):
		u.Path = "/o/" + strings.TrimPrefix(u.Path, "/omer/")
	}

	var us, um string
	// No campaign at all (the JSON API's links) records source and medium too.
	if campaign == "" || (!strings.HasPrefix(campaign, "ical-") && !strings.HasPrefix(campaign, "pdf-")) {
		us, um = source, medium
	}
	u.RawQuery = appendParams(q.Encode(), [2]string{"us", us}, [2]string{"um", um}, [2]string{"uc", campaign})
	return u.String()
}

// setParam gives key the value v in a raw query string: in place of its
// first occurrence, dropping any others, or appended when absent.
func setParam(raw, key, v string) string {
	pair := url.QueryEscape(key) + "=" + url.QueryEscape(v)
	var out []string
	found := false
	for _, p := range strings.Split(raw, "&") {
		if p == "" {
			continue
		}
		k, _, _ := strings.Cut(p, "=")
		if uk, err := url.QueryUnescape(k); err == nil && uk == key {
			if !found {
				out = append(out, pair)
				found = true
			}
			continue
		}
		out = append(out, p)
	}
	if !found {
		out = append(out, pair)
	}
	return strings.Join(out, "&")
}

// appendParams adds parameters to a query string in the order given, skipping
// empty values.
//
// net/url's Values.Encode sorts keys, so it cannot reproduce the parameter
// order production emits. The URLs resolve identically either way, but matching
// the order keeps a link-by-link comparison against production a clean equality
// rather than one that needs normalising.
func appendParams(raw string, params ...[2]string) string {
	var b strings.Builder
	b.WriteString(raw)
	for _, p := range params {
		if p[1] == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('&')
		}
		b.WriteString(url.QueryEscape(p[0]))
		b.WriteByte('=')
		b.WriteString(url.QueryEscape(p[1]))
	}
	return b.String()
}

// shortenSedrot rewrites /sedrot/<parsha>-<YYYYMMDD> to /s/<hyear>[i]/<id>[d].
// If the path does not have that shape the prefix is simply trimmed to /s/.
//
// It reports whether the short form was produced, because that is the only
// case in which shortenSedrotUrl consumes the i=on parameter into the path.
func shortenSedrot(u *url.URL, hyear int, israel bool) bool {
	path := strings.TrimPrefix(u.Path, "/sedrot/")
	dash := strings.LastIndex(path, "-")
	if dash < 0 || len(path)-dash-1 != 8 {
		u.Path = "/s/" + path
		return false
	}
	slug := path[:dash]
	id, ok := parshaID[slug]
	if !ok {
		u.Path = "/s/" + path
		return false
	}
	p := "/s/" + strconv.Itoa(hyear)
	if israel {
		p += "i"
	}
	p += "/" + strconv.Itoa(id)
	if doubledSlugs[slug] {
		p += "d"
	}
	u.Path = p
	return true
}
