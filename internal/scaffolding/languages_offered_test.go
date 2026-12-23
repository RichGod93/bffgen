package scaffolding

import (
	"strings"
	"testing"
)

// init offers exactly the languages that generate a project; the help text lists the same ones, and
// the known but not yet generated targets are refused with a reason.
func TestOfferedLanguages(t *testing.T) {
	var names []string
	for _, l := range GetSupportedLanguages() {
		if _, unavailable := UnavailableLanguageReason(string(l.Type)); unavailable {
			t.Errorf("%s is offered but marked unavailable", l.Type)
		}
		names = append(names, string(l.Type))
	}
	if got := strings.Join(names, ", "); got != SupportedLanguageNames {
		t.Errorf("SupportedLanguageNames = %q, offered languages are %q", SupportedLanguageNames, got)
	}
	for _, lang := range []LanguageType{LanguageNodeApollo, LanguageGoGqlgen} {
		if IsValidLanguage(string(lang)) {
			t.Errorf("%s should not be offered until it generates a project", lang)
		}
		if reason, ok := UnavailableLanguageReason(string(lang)); !ok || reason == "" {
			t.Errorf("%s has no unavailable reason", lang)
		}
	}
}
