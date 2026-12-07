package jsutil

import "testing"

func TestCleanQueryValue(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"Jerusalem", "Jerusalem"},
		{"שלום", "שלום"},
		{`<>&"'` + "`", ""},
		{"a<b>c", "abc"},
		{"<script>alert('x')</script>", "scriptalert(x)/script"},
		{"שלום<>", "שלום"},
		// Invalid UTF-8 becomes U+FFFD, whether or not anything is dropped.
		{"x\xffy", "x�y"},
		{"x\xff<y", "x�y"},
		{"<\xff\xfe>", "��"},
	}
	for _, c := range cases {
		if got := CleanQueryValue(c.in); got != c.want {
			t.Errorf("CleanQueryValue(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestCleanQueryValueNoAlloc(t *testing.T) {
	in := "Jerusalem, Israel 12345"
	if n := testing.AllocsPerRun(100, func() { sink = CleanQueryValue(in) }); n != 0 {
		t.Errorf("CleanQueryValue on a clean value allocated %v times", n)
	}
}

var sink string

func BenchmarkCleanQueryValue(b *testing.B) {
	for _, tc := range []struct{ name, in string }{
		{"clean", "Jerusalem, Israel 12345"},
		{"dirty", "Jerusalem<script>alert('x')</script>"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				sink = CleanQueryValue(tc.in)
			}
		})
	}
}
