package pdf

import (
	"bytes"
	"io/fs"
	"reflect"
	"testing"
	"testing/fstest"

	"seehuhn.de/go/sfnt"
	"seehuhn.de/go/sfnt/glyf"
	"seehuhn.de/go/sfnt/parser"

	"github.com/hebcal/hebcal-api-go/fonts"
)

// Ascent must come from the hhea table, which is what the layout code uses to
// place a baseline. sfnt.Font.Ascent exposes the OS/2 typographic ascender
// instead. The faces compiled in today agree on the two, but Source Sans Pro
// 2.021 SemiBold did not (984 against 750), which sat every day number about
// 3.3pt high in its cell; a font swap could bring that back.
func TestAscentComesFromHhea(t *testing.T) {
	fs := testFonts(t)
	tests := []struct {
		font string
		want float64 // hhea ascender, in units per em
	}{
		{FontPlain, 1000},
		{FontSemi, 1000},
		{FontBold, 1000},
		{FontHebrew, 727},
		{FontHebrewBold, 727},
	}
	for _, tt := range tests {
		f := fs.parsed[tt.font]
		if f == nil {
			t.Fatalf("%s not loaded", tt.font)
		}
		got := fs.Ascent(tt.font, float64(f.UnitsPerEm))
		if got != tt.want {
			t.Errorf("%s: Ascent at 1em = %v, want %v (the hhea ascender)", tt.font, got, tt.want)
		}
	}
}

func TestReadHheaAscent(t *testing.T) {
	data, err := fs.ReadFile(fonts.FS, fontFiles[FontSemi])
	if err != nil {
		t.Fatal(err)
	}
	got, err := readHheaAscent(data)
	if err != nil {
		t.Fatalf("readHheaAscent: %v", err)
	}
	if got != 1000 {
		t.Errorf("readHheaAscent(SemiBold) = %v, want 1000", got)
	}
	if _, err := readHheaAscent(data[:8]); err == nil {
		t.Error("expected an error for a truncated file")
	}
}

// Every face the renderer names is compiled in, so the server cannot start
// without one; a directory missing a face is an error, not a partial set.
func TestLoadFonts(t *testing.T) {
	if _, err := LoadFonts(fonts.FS); err != nil {
		t.Fatalf("LoadFonts(embedded): %v", err)
	}
	partial := fstest.MapFS{}
	for name, rel := range fontFiles {
		if name == FontHebrewBold {
			continue
		}
		data, err := fs.ReadFile(fonts.FS, rel)
		if err != nil {
			t.Fatal(err)
		}
		partial[rel] = &fstest.MapFile{Data: data}
	}
	if _, err := LoadFonts(partial); err == nil {
		t.Error("LoadFonts with a face missing: want an error")
	}
}

// Ascent falls back rather than dividing by zero when a font is unknown.
func TestAscentUnknownFont(t *testing.T) {
	fs := testFonts(t)
	if got := fs.Ascent("no-such-font", 14); got <= 0 {
		t.Errorf("Ascent(unknown) = %v, want a positive fallback", got)
	}
}

// Both font formats must load: the Source Sans 3 faces are TrueType and the
// Adobe Hebrew faces are OpenType/CFF, which are embedded through different
// code paths.
func TestBothFontFormatsLoadAndEmbed(t *testing.T) {
	fs := testFonts(t)
	for name := range fontFiles {
		if fs.parsed[name] == nil {
			t.Errorf("%s: not parsed", name)
		}
		if fs.faces[name] == nil {
			t.Errorf("%s: no shaping face", name)
		}
	}
	inst, err := fs.Embed()
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	for name := range fontFiles {
		if inst.Get(name) == nil {
			t.Errorf("%s: not embedded", name)
		}
	}
}

// Embedded instances accumulate the glyph subset used by one document, so each
// render needs its own; they cannot be shared across documents.
func TestEmbedReturnsIndependentInstances(t *testing.T) {
	fs := testFonts(t)
	a, err := fs.Embed()
	if err != nil {
		t.Fatal(err)
	}
	b, err := fs.Embed()
	if err != nil {
		t.Fatal(err)
	}
	if a.Get(FontPlain) == b.Get(FontPlain) {
		t.Error("Embed() returned the same instance twice; subsets would leak between documents")
	}
}

// Stripping the hints must leave every outline exactly as the foundry drew it:
// the same contours and points for a simple glyph, the same components for a
// composite one.
func TestStripHintingKeepsOutlines(t *testing.T) {
	for _, name := range []string{FontPlain, FontSemi, FontBold} {
		data, err := fs.ReadFile(fonts.FS, fontFiles[name])
		if err != nil {
			t.Fatal(err)
		}
		read := func() *sfnt.Font {
			f, err := sfnt.Read(bytes.NewReader(data), parser.NewBudget(int64(len(data))))
			if err != nil {
				t.Fatal(err)
			}
			return f
		}
		orig := read().Outlines.(*glyf.Outlines)
		f := read()
		if err := stripHinting(f); err != nil {
			t.Fatalf("%s: stripHinting: %v", name, err)
		}
		stripped := f.Outlines.(*glyf.Outlines)
		if _, ok := orig.Tables["fpgm"]; !ok {
			t.Errorf("%s: the font has no fpgm; this test no longer exercises anything", name)
		}
		for _, tag := range []string{"fpgm", "prep", "cvt ", "gasp"} {
			if _, ok := stripped.Tables[tag]; ok {
				t.Errorf("%s: %q survived", name, tag)
			}
		}
		for gid, g := range orig.Glyphs {
			h := stripped.Glyphs[gid]
			if (g == nil) != (h == nil) {
				t.Fatalf("%s glyph %d: nil-ness changed", name, gid)
			}
			if g == nil {
				continue
			}
			if g.Rect16 != h.Rect16 {
				t.Errorf("%s glyph %d: bbox %v became %v", name, gid, g.Rect16, h.Rect16)
			}
			switch d := g.Data.(type) {
			case glyf.SimpleGlyph:
				a, err := d.Unpack()
				if err != nil {
					t.Fatal(err)
				}
				b, err := h.Data.(glyf.SimpleGlyph).Unpack()
				if err != nil {
					t.Fatal(err)
				}
				if len(b.Instructions) != 0 {
					t.Errorf("%s glyph %d: instructions survived", name, gid)
				}
				if !reflect.DeepEqual(a.Contours, b.Contours) {
					t.Errorf("%s glyph %d: contours changed", name, gid)
				}
			case glyf.CompositeGlyph:
				e := h.Data.(glyf.CompositeGlyph)
				if e.Instructions != nil {
					t.Errorf("%s glyph %d: instructions survived", name, gid)
				}
				if !reflect.DeepEqual(d.Components, e.Components) {
					t.Errorf("%s glyph %d: components changed", name, gid)
				}
			}
		}
	}
}

// What reaches a document is the stripped font: no subset carries the
// hinting programs.
func TestEmbeddedSubsetsCarryNoHinting(t *testing.T) {
	all := inflateAll(renderCalendar(t, gregorianParams()))
	for _, tag := range []string{"fpgm", "prep"} {
		if bytes.Contains(all, []byte(tag)) {
			t.Errorf("an embedded font still carries a %q table", tag)
		}
	}
}
