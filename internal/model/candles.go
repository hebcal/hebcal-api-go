package model

import (
	"github.com/hebcal/hebcal-go/hebcal"

	"github.com/hebcal/hebcal-api-go/internal/jsutil"
)

// defaultCandleMins is the usual candle-lighting offset, in minutes before
// sunset, outside Israel (location.DefaultCandleMins).
const defaultCandleMins = 18

// SetCandleHavdalah reads the candle-lighting and Havdalah parameters -- b,
// m, M and td -- into o. get returns a parameter's value, or "" when it is
// absent. locationMins is the location's own candle-lighting offset (18, or
// an Israeli city's custom) and israel whether the location is in Israel.
//
// Havdalah: M=on (or the old lowercase m=on) asks for tzeit at 8.5°, td for
// tzeit at that many degrees, m for that many minutes after sunset. With both
// td and m, M decides: M=on or no M keeps td. A zero or unparsable td is
// ignored. m=0 means no Havdalah at all, which sets SuppressHavdalah, since
// hebcal-go reads a zero HavdalahMins as "use the default". When nothing
// survives -- including a request that names no preference -- Havdalah is at
// tzeit, 8.5°. HavdalahMins and HavdalahDeg come out mutually exclusive.
//
// Candle-lighting: b minutes before sunset, else the location's offset. In
// Israel an explicit b=18 -- what the web form submits by default -- still
// yields the city's custom. b=0, candle-lighting at sunset itself, sets
// CandleLightingAtSunset, since a zero CandleLightingMins means "use the
// default".
func SetCandleHavdalah(o *hebcal.Options, get func(string) string, locationMins int, israel bool) {
	mStr, tdStr, bigM := get("m"), get("td"), get("M")
	mIsOn := mStr == "on" // the lowercase spelling of M=on
	if mIsOn {
		mStr = ""
	}
	havdalahTzeit := mIsOn || jsutil.IsOn(bigM) ||
		(bigM == "" && mStr == "" && tdStr == "")
	if tdStr != "" && mStr != "" {
		if havdalahTzeit || bigM == "" {
			mStr = ""
		} else {
			tdStr = ""
		}
	}
	o.HavdalahDeg, o.HavdalahMins, o.SuppressHavdalah = 0, 0, false
	if tdStr != "" {
		if deg, err := jsutil.ParseFloat(tdStr); err == nil && deg != 0 {
			o.HavdalahDeg = deg
			havdalahTzeit = false
			mStr = ""
		}
	}
	if havdalahTzeit {
		o.HavdalahDeg = 8.5 // 3 small stars
		mStr = ""
	}
	if mStr != "" {
		if m, ok := jsutil.ParseInt(mStr); ok {
			if m == 0 {
				o.SuppressHavdalah = true
			} else {
				o.HavdalahMins = m
			}
		}
	}
	if o.HavdalahMins == 0 && o.HavdalahDeg == 0 {
		o.HavdalahDeg = 8.5
	}

	o.CandleLightingMins = locationMins
	if b, ok := jsutil.ParseInt(get("b")); ok {
		if !(israel && b == defaultCandleMins && locationMins != defaultCandleMins) {
			o.CandleLightingMins = b
		}
	}
	o.CandleLightingAtSunset = o.CandleLightingMins == 0
}
