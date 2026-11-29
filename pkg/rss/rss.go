// Package rss writes RSS 2.0 documents (https://www.rssboard.org/rss-specification)
// with the Atom self link and the W3C geo extension.
package rss

import (
	"bytes"
	"encoding/xml"
	"net/http"
	"strconv"
	"time"
)

// ContentType is the media type of an RSS feed.
const ContentType = "application/rss+xml; charset=utf-8"

// Channel is a feed: its header and its items.
type Channel struct {
	Title       string
	Link        string
	SelfURL     string // the feed's own URL, written as <atom:link rel="self">
	Description string
	Language    string
	Copyright   string
	// LastBuildDate is written in RFC 1123 form, in GMT.
	LastBuildDate time.Time
	Items         []Item
}

// Item is one entry of a feed. Empty fields are left out.
type Item struct {
	Title       string
	Link        string
	GUID        string // never a permalink
	Description string
	Category    string
	PubDate     time.Time // omitted when zero
	// Geo is the point the item is about, written as geo:lat and geo:long.
	Geo *Point
}

// Point is a latitude and longitude in decimal degrees.
type Point struct {
	Lat, Long float64
}

// Date formats t as an RSS date: RFC 1123 in GMT, "Fri, 11 Dec 2026 21:10:00 GMT".
func Date(t time.Time) string {
	return t.UTC().Format(http.TimeFormat)
}

type xmlRSS struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Geo     string     `xml:"xmlns:geo,attr"`
	Atom    string     `xml:"xmlns:atom,attr"`
	Channel xmlChannel `xml:"channel"`
}

type xmlChannel struct {
	Title         string    `xml:"title"`
	Link          string    `xml:"link"`
	AtomLink      *atomLink `xml:"atom:link"`
	Description   string    `xml:"description"`
	Language      string    `xml:"language,omitempty"`
	Copyright     string    `xml:"copyright,omitempty"`
	LastBuildDate string    `xml:"lastBuildDate"`
	Items         []xmlItem `xml:"item"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
}

type xmlItem struct {
	Title       string   `xml:"title"`
	Link        string   `xml:"link,omitempty"`
	GUID        *xmlGUID `xml:"guid"`
	Description string   `xml:"description,omitempty"`
	Category    string   `xml:"category,omitempty"`
	PubDate     string   `xml:"pubDate,omitempty"`
	Lat         string   `xml:"geo:lat,omitempty"`
	Long        string   `xml:"geo:long,omitempty"`
}

type xmlGUID struct {
	IsPermaLink bool   `xml:"isPermaLink,attr"`
	Value       string `xml:",chardata"`
}

// Marshal writes the channel as an RSS 2.0 document.
func Marshal(ch *Channel) []byte {
	doc := xmlRSS{
		Version: "2.0",
		Geo:     "http://www.w3.org/2003/01/geo/wgs84_pos#",
		Atom:    "http://www.w3.org/2005/Atom",
		Channel: xmlChannel{
			Title:         ch.Title,
			Link:          ch.Link,
			Description:   ch.Description,
			Language:      ch.Language,
			Copyright:     ch.Copyright,
			LastBuildDate: Date(ch.LastBuildDate),
			Items:         make([]xmlItem, len(ch.Items)),
		},
	}
	if ch.SelfURL != "" {
		doc.Channel.AtomLink = &atomLink{Href: ch.SelfURL, Rel: "self", Type: "application/rss+xml"}
	}
	for i := range ch.Items {
		it := &ch.Items[i]
		x := xmlItem{
			Title:       it.Title,
			Link:        it.Link,
			Description: it.Description,
			Category:    it.Category,
		}
		if it.GUID != "" {
			x.GUID = &xmlGUID{Value: it.GUID}
		}
		if !it.PubDate.IsZero() {
			x.PubDate = Date(it.PubDate)
		}
		if it.Geo != nil {
			x.Lat = strconv.FormatFloat(it.Geo.Lat, 'f', -1, 64)
			x.Long = strconv.FormatFloat(it.Geo.Long, 'f', -1, 64)
		}
		doc.Channel.Items[i] = x
	}
	var b bytes.Buffer
	b.WriteString(xml.Header)
	enc := xml.NewEncoder(&b)
	enc.Indent("", "  ")
	// Only strings are encoded, so this cannot fail.
	if err := enc.Encode(doc); err != nil {
		panic(err)
	}
	b.WriteByte('\n')
	return b.Bytes()
}
