package webconfig

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

// SiteAssets names the versioned files under /i/ that a page of the website
// links to. www serves them; when a page rendered here outlives one, www
// redirects the old name to the current file.
type SiteAssets struct {
	Sprite  string `json:"sprite"`
	MainCSS string `json:"mainCss"`
}

//go:embed siteAssets.json
var siteAssetsJSON []byte

// CriticalConverterCSS is the part of the site's stylesheet the converter
// page needs for its first paint, inlined ahead of the full stylesheet.
//
//go:embed critical-converter.css
var CriticalConverterCSS string

// Assets are the names in siteAssets.json.
var Assets = func() SiteAssets {
	var a SiteAssets
	if err := json.Unmarshal(siteAssetsJSON, &a); err != nil {
		panic(fmt.Sprintf("webconfig: siteAssets.json: %v", err))
	}
	return a
}()
