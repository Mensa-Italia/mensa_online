package tolgee

import "testing"

// La lingua di una push e` quella del dispositivo: arriva come "en", "en_US"
// (iOS) o "en-US" (Android) e deve trovare lo stesso catalogo.
func TestGetTranslationLanguageForms(t *testing.T) {
	oldTranslations, oldBase := translations, baseLanguage
	t.Cleanup(func() { translations, baseLanguage = oldTranslations, oldBase })

	translations = map[string]Language{
		"it": {Tag: "it", Tranlsations: map[string]string{"saluto": "Ciao {name}"}},
		"en": {Tag: "en", Tranlsations: map[string]string{"saluto": "Hello {name}"}},
	}
	baseLanguage = "it"

	args := map[string]string{"name": "Ada"}
	cases := map[string]string{
		"en":    "Hello Ada",
		"en_US": "Hello Ada",
		"en-US": "Hello Ada",
		"it":    "Ciao Ada",
		"it-IT": "Ciao Ada",
		"de":    "Ciao Ada", // lingua non caricata: quella base
		"de-DE": "Ciao Ada",
		"":      "Ciao Ada",
		" ":     "Ciao Ada",
		"-":     "Ciao Ada",
	}
	for lang, want := range cases {
		if got := GetTranslation("saluto", lang, args); got != want {
			t.Errorf("GetTranslation(%q) = %q, atteso %q", lang, got, want)
		}
	}
	if got := GetTranslation("manca", "en-US"); got != "manca" {
		t.Errorf("chiave senza traduzione: %q, attesa la chiave", got)
	}
}
