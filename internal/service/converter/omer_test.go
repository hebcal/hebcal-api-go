package converter

import (
	"testing"

	"github.com/hebcal/hebcal-go/hdate"
)

// TestOmerDayMatchesRD checks omerDay against counting days from 16 Nisan
// for every day of a leap and a common year.
func TestOmerDayMatchesRD(t *testing.T) {
	for _, year := range []int{5784, 5785} {
		begin := hdate.MustToRD(year, hdate.Nisan, 16)
		start := hdate.MustToRD(year, hdate.Tishrei, 1)
		end := hdate.MustToRD(year+1, hdate.Tishrei, 1)
		for abs := start; abs < end; abs++ {
			hd := hdate.MustFromRD(abs)
			want := 0
			if abs >= begin && abs < begin+49 {
				want = int(abs-begin) + 1
			}
			if got := omerDay(hd); got != want {
				t.Errorf("omerDay(%v) = %d, want %d", hd, got, want)
			}
		}
	}
}
