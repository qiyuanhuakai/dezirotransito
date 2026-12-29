// Package locales embeds the translations shared by the desktop UI and installer prompts.
package locales

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync/atomic"
)

//go:embed en.json
var englishCatalog []byte

//go:embed eo.json
var esperantoCatalog []byte

var appLanguage atomic.Pointer[map[string]string]
var catalogs = map[string]map[string]string{
	"en": decodeCatalog(englishCatalog),
	"eo": decodeCatalog(esperantoCatalog),
}

// Simplified Chinese is the source catalog. Messages use the same formatting
// arguments in all three languages.
func decodeCatalog(data []byte) map[string]string {
	var catalog map[string]string
	if err := json.Unmarshal(data, &catalog); err != nil {
		panic(fmt.Errorf("decode translation catalog: %w", err))
	}
	return catalog
}

func SetLanguage(tag string) {
	catalog := catalogs[tag]
	appLanguage.Store(&catalog)
}

func Translate(message string) string {
	if catalog := appLanguage.Load(); catalog != nil {
		if replacement, exists := (*catalog)[message]; exists {
			return replacement
		}
	}
	return message
}
