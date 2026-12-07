package i18n

import (
	"regexp"
	"sort"
	"testing"
)

var placeholderRe = regexp.MustCompile(`\{[a-zA-Z0-9_]+\}`)

func TestLocaleParity(t *testing.T) {
	en, err := loadCatalog("en")
	if err != nil {
		t.Fatalf("load en: %v", err)
	}
	pt, err := loadCatalog("pt-BR")
	if err != nil {
		t.Fatalf("load pt-BR: %v", err)
	}

	for k, v := range en {
		pv, ok := pt[k]
		if !ok {
			t.Errorf("missing key %q in pt-BR", k)
			continue
		}
		if placeholders(v) != placeholders(pv) {
			t.Errorf("placeholder mismatch for %q: en=%q pt-BR=%q", k, placeholders(v), placeholders(pv))
		}
	}
	for k := range pt {
		if _, ok := en[k]; !ok {
			t.Errorf("extra key %q in pt-BR not present in en", k)
		}
	}
}

func placeholders(s string) string {
	m := placeholderRe.FindAllString(s, -1)
	sort.Strings(m)
	out := ""
	for _, x := range m {
		out += x + ","
	}
	return out
}
