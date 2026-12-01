package shabbat

import (
	"testing"
	"time"
)

func TestWidgetDate(t *testing.T) {
	d := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	for lang, want := range map[string]string{
		"en": "Friday, Dec 4",
		"he": "שישי, דצמבר 4", // Hebrew spells the month out
		"fr": "vendredi, déc. 4",
		"ru": "пятница, дек. 4",
	} {
		if got := widgetDate(d, lang); got != want {
			t.Errorf("widgetDate(%s) = %q, want %q", lang, got, want)
		}
	}
}

func TestDocumentWrite(t *testing.T) {
	got := string(documentWrite([]byte("<a href=\"x\">a\\b</a>\n<b>\n")))
	want := "document.write(\"<a href=\\\"x\\\">a\\\\b</a>\");\n" +
		"document.write(\"<b>\");\n" +
		"document.write(\"\");\n"
	if got != want {
		t.Errorf("documentWrite:\n got %q\nwant %q", got, want)
	}
}
