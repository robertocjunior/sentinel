// Package i18n loads embedded translation catalogs and formats localized messages
// with {placeholder} substitution and English fallback (same convention as navi).
package i18n

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
	"sync"

	"github.com/robertocjunior/sentinel/locales"
)

var (
	mu       sync.RWMutex
	fallback = map[string]string{}
	active   = map[string]string{}
	langCode = "en"
)

func init() {
	_ = Init("pt-BR")
}

// Init loads the English fallback catalog and the requested language catalog.
func Init(lang string) error {
	en, err := loadCatalog("en")
	if err != nil {
		return err
	}
	act := en
	chosen := "en"
	if norm := normalizeLang(lang); norm != "en" {
		if cat, err := loadCatalog(norm); err == nil {
			act = cat
			chosen = norm
		}
	}
	mu.Lock()
	fallback = en
	active = act
	langCode = chosen
	mu.Unlock()
	return nil
}

// Lang returns the active locale code.
func Lang() string {
	mu.RLock()
	defer mu.RUnlock()
	return langCode
}

// T translates key and replaces alternating "name", value pairs for {name} placeholders.
func T(key string, kv ...any) string {
	mu.RLock()
	tpl, ok := active[key]
	if !ok {
		tpl, ok = fallback[key]
	}
	mu.RUnlock()
	if !ok {
		return key
	}
	for i := 0; i+1 < len(kv); i += 2 {
		k := fmt.Sprint(kv[i])
		v := fmt.Sprint(kv[i+1])
		tpl = strings.ReplaceAll(tpl, "{"+k+"}", v)
	}
	return tpl
}

func normalizeLang(lang string) string {
	l := strings.TrimSpace(lang)
	switch strings.ToLower(l) {
	case "pt", "pt-br", "pt_br":
		return "pt-BR"
	default:
		return "en"
	}
}

func loadCatalog(lang string) (map[string]string, error) {
	out := map[string]string{}
	entries, err := fs.ReadDir(locales.FS, lang)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := fs.ReadFile(locales.FS, lang+"/"+e.Name())
		if err != nil {
			return nil, err
		}
		var chunk map[string]string
		if err := json.Unmarshal(raw, &chunk); err != nil {
			return nil, fmt.Errorf("invalid locale %s/%s: %w", lang, e.Name(), err)
		}
		for k, v := range chunk {
			out[k] = v
		}
	}
	return out, nil
}
