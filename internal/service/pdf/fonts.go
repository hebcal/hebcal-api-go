package pdf

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io/fs"
	"math"
	"sync"

	gotextfont "github.com/go-text/typesetting/font"
	// Aliased because this package is itself named pdf; pdflib is seehuhn's
	// PDF writer, not anything in here.
	pdflib "seehuhn.de/go/pdf"
	"seehuhn.de/go/pdf/font"
	"seehuhn.de/go/pdf/font/cff"
	"seehuhn.de/go/pdf/font/cmap"
	"seehuhn.de/go/pdf/font/truetype"
	"seehuhn.de/go/sfnt"
	"seehuhn.de/go/sfnt/glyf"
	"seehuhn.de/go/sfnt/parser"

	"github.com/hebcal/hebcal-api-go/fonts"
)

// Font names used throughout the rendering code.
const (
	FontPlain      = "plain"
	FontSemi       = "semi"
	FontBold       = "bold"
	FontHebrew     = "hebrew"
	FontHebrewBold = "hebrew-bold"
)

// fontFiles maps each font name to its file. The Source Sans 3 faces are
// TrueType (glyf outlines); the Adobe Hebrew faces are OpenType/CFF, which is
// why they are embedded through a different package below.
var fontFiles = map[string]string{
	FontPlain:      "Source_Sans_Pro/SourceSansPro-Regular.ttf",
	FontSemi:       "Source_Sans_Pro/SourceSansPro-SemiBold.ttf",
	FontBold:       "Source_Sans_Pro/SourceSansPro-Bold.ttf",
	FontHebrew:     "Adobe_Hebrew/adobehebrew-regular.otf",
	FontHebrewBold: "Adobe_Hebrew/adobehebrew-bold.otf",
}

// FontSet holds the parsed fonts for the process.
//
// Parsing is done once at startup and the *sfnt.Font values are then shared by
// every request: sfnt.Font is read-only after parsing. Each request still
// builds its own embedded font instances (Instances below), which accumulate
// per-document subset state and so cannot be shared.
type FontSet struct {
	// parsed drives PDF embedding and subsetting (seehuhn).
	parsed map[string]*sfnt.Font
	// faces drive shaping (go-text/HarfBuzz). Both are parsed from the same
	// files, so glyph IDs from a face are valid indices into the matching
	// embedded font.
	faces map[string]*gotextfont.Face
	// hheaAscent holds the hhea ascender per font, which is what places a
	// baseline. See Ascent.
	hheaAscent map[string]float64
}

// LoadFonts parses every font in fsys once. fsys holds the Source_Sans_Pro
// and Adobe_Hebrew subdirectories; the server passes the faces compiled into
// the binary (see DefaultRenderer).
func LoadFonts(fsys fs.FS) (*FontSet, error) {
	set := &FontSet{
		parsed:     make(map[string]*sfnt.Font, len(fontFiles)),
		faces:      make(map[string]*gotextfont.Face, len(fontFiles)),
		hheaAscent: make(map[string]float64, len(fontFiles)),
	}
	for name, rel := range fontFiles {
		data, err := fs.ReadFile(fsys, rel)
		if err != nil {
			return nil, fmt.Errorf("loading font %s: %w", name, err)
		}
		f, err := sfnt.Read(bytes.NewReader(data), parser.NewBudget(int64(len(data))))
		if err != nil {
			return nil, fmt.Errorf("parsing font %s (%s): %w", name, rel, err)
		}
		if err := stripHinting(f); err != nil {
			return nil, fmt.Errorf("font %s (%s): %w", name, rel, err)
		}
		set.parsed[name] = f

		face, err := gotextfont.ParseTTF(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("shaping face %s (%s): %w", name, rel, err)
		}
		set.faces[name] = face

		asc, err := readHheaAscent(data)
		if err != nil {
			return nil, fmt.Errorf("font %s (%s): %w", name, rel, err)
		}
		set.hheaAscent[name] = asc
	}
	return set, nil
}

// stripHinting removes the TrueType hinting from a glyf-outline font: the
// fpgm, prep, cvt and gasp tables and every glyph's instructions. Hints grid-fit
// outlines to screen pixels, which a PDF viewer at print or zoom resolution
// does not need, and they would otherwise be copied into every document's
// subset -- for the Source Sans 3 faces about 4 KB of programs per font plus
// the per-glyph instructions, roughly doubling each subset. Outlines, advances
// and the hhea/OS/2 metrics are untouched, so nothing on the page moves.
//
// This runs on the parsed font in memory; the files under fonts/ stay as the
// foundry published them.
func stripHinting(f *sfnt.Font) error {
	o, ok := f.Outlines.(*glyf.Outlines)
	if !ok {
		return nil // CFF outlines carry no TrueType instructions
	}
	for _, tag := range []string{"fpgm", "prep", "cvt ", "gasp"} {
		delete(o.Tables, tag)
	}
	for _, g := range o.Glyphs {
		if g == nil {
			continue
		}
		switch d := g.Data.(type) {
		case glyf.SimpleGlyph:
			u, err := d.Unpack()
			if err != nil {
				return err
			}
			if len(u.Instructions) == 0 {
				continue
			}
			u.Instructions = nil
			g.Data = u.Pack()
		case glyf.CompositeGlyph:
			d.Instructions = nil
			g.Data = d
		}
	}
	if m := o.Maxp; m != nil {
		m.MaxZones = 1
		m.MaxTwilightPoints = 0
		m.MaxStorage = 0
		m.MaxFunctionDefs = 0
		m.MaxInstructionDefs = 0
		m.MaxStackElements = 0
		m.MaxSizeOfInstructions = 0
	}
	return nil
}

// DefaultRenderer returns the Renderer for the fonts compiled into the
// binary, parsing them on first use. Those files are part of the build, so a
// failure to parse them is a broken build and panics.
func DefaultRenderer() *Renderer { return defaultRenderer() }

var defaultRenderer = sync.OnceValue(func() *Renderer {
	set, err := LoadFonts(fonts.FS)
	if err != nil {
		panic("pdf: the embedded fonts: " + err.Error())
	}
	return NewRenderer(set)
})

// Instances holds the embedded-font instances for a single PDF document.
//
// These must not be shared between documents: each one accumulates the subset
// of glyphs actually used, and that subset belongs to one document's content.
type Instances struct {
	byName map[string]font.Layouter
	// shapes memoises shaping results for the life of one document. A calendar
	// shapes the same (font, size, string) many times over -- the day numbers,
	// the weekday headings, a repeated "Candle lighting" subject, and, within a
	// single event, the measuring pass and the drawing pass -- so ~83% of the
	// Shape calls in a typical render repeat one of a few hundred distinct keys.
	// Caching here rather than on the shared Renderer keeps it per-document:
	// bounded by one calendar's content, freed when the document is, and free of
	// the cross-goroutine locking a process-wide cache on the hot path would
	// need. The cached runs are only ever read (widths summed, glyphs shown),
	// never mutated, so sharing one slice between draws is safe.
	shapes map[shapeKey][]ShapedRun
}

// shapeKey identifies a shaping request within one document.
type shapeKey struct {
	font string
	size float64
	str  string
}

// Embed builds a fresh set of embedded instances for one document.
func (fs *FontSet) Embed() (*Instances, error) {
	in := &Instances{
		byName: make(map[string]font.Layouter, len(fs.parsed)),
		shapes: make(map[shapeKey][]ShapedRun),
	}
	for name, parsed := range fs.parsed {
		l, err := newIdentityComposite(parsed)
		if err != nil {
			return nil, fmt.Errorf("embedding font %s: %w", name, err)
		}
		in.byName[name] = l
	}
	return in, nil
}

// newIdentityComposite returns a composite (Type0/CID) font for one document,
// written with the Identity-H CMap and CIDs allocated in the order glyphs are
// first used.
//
// Composite rather than simple fonts: a simple font addresses at most 256
// glyphs through a custom encoding, and viewers differ in how they treat one
// whose encoding is not a standard base: Chrome's PDFium rendered the Hebrew
// noticeably heavier than macOS Preview did from the same file. Composite
// fonts sidestep that and lift the 256-glyph ceiling.
//
// Passing cmap.IdentityH to NewComposite would build the library's
// map-backed encoder, which costs more than the rest of the render (see
// identityEncoder). The font is instead constructed with cmap.UTF8H, a CMap
// without mappings whose encoder is cheap, and that encoder is replaced by an
// identityEncoder before any glyph is encoded. The replacement is complete:
// the font dictionary takes its CMap, widths and ToUnicode from the
// CIDEncoder field, and its CIDSystemInfo from the GID-to-CID mapping, which
// is the sequential one the library would choose for Identity-H.
// TestEmbedUsesIdentityH pins the result.
func newIdentityComposite(parsed *sfnt.Font) (font.Layouter, error) {
	enc := newIdentityEncoder(math.Round(parsed.GlyphWidthPDF(0)))
	if parsed.Outlines != nil && parsed.AsCFF() != nil {
		c, err := cff.NewComposite(parsed, &cff.OptionsComposite{
			CMap:     cmap.UTF8H,
			GIDToCID: cmap.NewGIDToCIDSequential(),
		})
		if err != nil {
			return nil, err
		}
		c.CIDEncoder = enc
		return c, nil
	}
	c, err := truetype.NewComposite(parsed, &truetype.OptionsComposite{
		CMap:     cmap.UTF8H,
		GIDToCID: cmap.NewGIDToCIDSequential(),
	})
	if err != nil {
		return nil, err
	}
	c.CIDEncoder = enc
	return c, nil
}

// Get returns the embedded instance for a registered font name.
func (in *Instances) Get(name string) font.Layouter {
	return in.byName[name]
}

// Ascent returns the font's ascender in PDF text-space units at the given size.
//
// The layout in render.go treats a y as the top of the text box and puts the
// baseline one ascender below it, while PDF coordinates run bottom-up from the
// page edge. That conversion needs the hhea table's ascender specifically.
// sfnt.Font.Ascent exposes the OS/2 typographic ascender instead. The two can
// disagree sharply -- 984 against 750 in Source Sans Pro 2.021 SemiBold --
// which puts every day number about 3.3pt too high in its cell. Every face
// compiled in today agrees on the two, but a font swap could change that.
func (fs *FontSet) Ascent(name string, size float64) float64 {
	f := fs.parsed[name]
	if f == nil || f.UnitsPerEm == 0 {
		return size * 0.75
	}
	asc, ok := fs.hheaAscent[name]
	if !ok {
		asc = float64(f.Ascent)
	}
	return asc / float64(f.UnitsPerEm) * size
}

// readHheaAscent returns the ascender from a font file's hhea table, the value
// the layout code uses as the font ascender (see Ascent).
func readHheaAscent(data []byte) (float64, error) {
	if len(data) < 12 {
		return 0, fmt.Errorf("too short for an sfnt header")
	}
	numTables := int(binary.BigEndian.Uint16(data[4:6]))
	for i := 0; i < numTables; i++ {
		rec := 12 + i*16
		if rec+16 > len(data) {
			break
		}
		if string(data[rec:rec+4]) != "hhea" {
			continue
		}
		off := int(binary.BigEndian.Uint32(data[rec+8 : rec+12]))
		// hhea: version (4 bytes) then ascender as an int16.
		if off+6 > len(data) {
			break
		}
		return float64(int16(binary.BigEndian.Uint16(data[off+4 : off+6]))), nil
	}
	return 0, fmt.Errorf("no hhea table")
}

// pdfVersion is the declared PDF feature level viewers see.
const pdfVersion = pdflib.V1_5
