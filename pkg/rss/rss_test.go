package rss

import (
	"encoding/xml"
	"strings"
	"testing"
	"time"
)

func TestMarshal(t *testing.T) {
	build := time.Date(2026, 11, 29, 21, 57, 24, 0, time.UTC)
	ch := &Channel{
		Title:         "Shabbat Times for Tel Aviv & Jaffa",
		Link:          "https://www.hebcal.com/shabbat?geonameid=293397&lg=s",
		SelfURL:       "https://www.hebcal.com/shabbat?cfg=r&geonameid=293397",
		Description:   "x",
		Language:      "en-US",
		LastBuildDate: build,
		Items: []Item{
			{Title: "Candle lighting: 4:10pm", GUID: "g1", Category: "candles",
				Description: "<p>a</p>", PubDate: build, Geo: &Point{32.08088, 0.00001}},
			{Title: "Hebrew date"},
		},
	}
	got := string(Marshal(ch))
	for _, want := range []string{
		`<?xml version="1.0" encoding="UTF-8"?>`,
		`<rss version="2.0" xmlns:geo="http://www.w3.org/2003/01/geo/wgs84_pos#" xmlns:atom="http://www.w3.org/2005/Atom">`,
		`<title>Shabbat Times for Tel Aviv &amp; Jaffa</title>`,
		`<link>https://www.hebcal.com/shabbat?geonameid=293397&amp;lg=s</link>`,
		`<atom:link href="https://www.hebcal.com/shabbat?cfg=r&amp;geonameid=293397" rel="self" type="application/rss+xml"></atom:link>`,
		`<lastBuildDate>Sun, 29 Nov 2026 21:57:24 GMT</lastBuildDate>`,
		`<guid isPermaLink="false">g1</guid>`,
		`<description>&lt;p&gt;a&lt;/p&gt;</description>`,
		`<geo:lat>32.08088</geo:lat>`,
		`<geo:long>0.00001</geo:long>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in\n%s", want, got)
		}
	}
	// The second item has nothing but a title.
	if strings.Count(got, "<guid") != 1 || strings.Count(got, "<pubDate>") != 1 {
		t.Errorf("empty fields written:\n%s", got)
	}
	var v struct {
		Items []struct {
			Description string `xml:"description"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal([]byte(got), &v); err != nil || v.Items[0].Description != "<p>a</p>" {
		t.Errorf("round trip: %v %+v", err, v)
	}
}
