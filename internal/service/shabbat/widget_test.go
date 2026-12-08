package shabbat

import (
	"encoding/json"
	"strings"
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

// The cfg=j2 script carries its HTML as one string literal that nothing in
// the HTML can end early: not a quote, not "</script>", not U+2028/U+2029.
func TestInsertScriptEscapes(t *testing.T) {
	html := "<p>a</script><script>alert(1)</script>\"'\\ & \u2028\u2029</p>"
	got := string(insertScript(html))
	line := strings.Split(got, "\n")[1]
	lit, ok := strings.CutPrefix(line, "  var html = ")
	if !ok || !strings.HasSuffix(lit, ";") {
		t.Fatalf("no html literal on line 2: %q", line)
	}
	lit = strings.TrimSuffix(lit, ";")
	if strings.ContainsAny(lit, "<>&\u2028\u2029") {
		t.Errorf("unescaped character in literal: %s", lit)
	}
	for _, want := range []string{"\\u003c/script\\u003e", "\\u0026", "\\u2028", "\\u2029", `\"`, `\\`} {
		if !strings.Contains(lit, want) {
			t.Errorf("literal lacks %s: %s", want, lit)
		}
	}
	var decoded string
	if err := json.Unmarshal([]byte(lit), &decoded); err != nil || decoded != html {
		t.Errorf("literal decodes to %q (%v), want %q", decoded, err, html)
	}
	if strings.Contains(got, "document.write") {
		t.Error("cfg=j2 must not use document.write")
	}
}
