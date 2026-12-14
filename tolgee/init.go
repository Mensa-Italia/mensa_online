package tolgee

import (
	"encoding/json"
	"log"
	"strings"
	"time"

	"github.com/go-resty/resty/v2"
	"github.com/pocketbase/pocketbase/core"
)

type Language struct {
	Tag          string `json:"tag"`
	Tranlsations map[string]string
}

var translations map[string]Language
var baseLanguage = "en"

func Load(apikey string, app core.App) {
	log.Println("Loading Tolgee translations")
	_ = apikey
	_ = GetLanguages(app)
	log.Println("Tolgee translations loaded total languages: ", len(translations))
}

func GetLanguages(app core.App) error {
	arrayOfLanguages := strings.Split(getInternalConfig(app, "languages"), ",")

	languageList := make([]Language, len(arrayOfLanguages))
	for _, language := range arrayOfLanguages {
		buildLang := Language{
			Tag: language,
		}
		translationData, err := resty.New().SetTimeout(30 * time.Second).R().
			Get(strings.ReplaceAll(getInternalConfig(app, "i18n_flat_url"), "{locale}", buildLang.Tag))
		if err == nil {
			_ = json.Unmarshal(translationData.Body(), &buildLang.Tranlsations)
			log.Println("Loaded Tolgee language: ", buildLang.Tag, " total translations: ", len(buildLang.Tranlsations))
		}
		if language == getInternalConfig(app, "base_language") {
			baseLanguage = buildLang.Tag
		}
		languageList = append(languageList, buildLang)
	}
	translations = make(map[string]Language)
	for _, lang := range languageList {
		translations[lang.Tag] = lang
	}
	return nil
}

// resolveLanguage trova tra le lingue caricate quella di lang: il tag
// cosi` com'e` ("en"), altrimenti la sola lingua di un tag con regione. I
// dispositivi lo mandano in due forme, "en_US" (iOS) e "en-US" (Android): la
// seconda prima non veniva riconosciuta e la push arrivava nella lingua base.
func resolveLanguage(lang string) (string, bool) {
	lang = strings.TrimSpace(lang)
	if len(lang) < 2 {
		return "", false
	}
	if _, ok := translations[lang]; ok {
		return lang, true
	}
	if i := strings.IndexAny(lang, "_-"); i > 0 {
		if _, ok := translations[lang[:i]]; ok {
			return lang[:i], true
		}
	}
	return "", false
}

func GetTranslation(key string, lang string, namedArgs ...map[string]string) string {
	existinglangauge := baseLanguage

	if found, ok := resolveLanguage(lang); ok {
		existinglangauge = found
	}

	if _, ok := translations[existinglangauge].Tranlsations[key]; ok {
		translationToUse := translations[existinglangauge].Tranlsations[key]
		if len(namedArgs) > 0 {
			for k, v := range namedArgs[0] {
				translationToUse = strings.ReplaceAll(translationToUse, "{"+k+"}", v)
			}
		}
		return translationToUse
	} else {
		//_ = GetLanguages()
		return getTranslationInternal(key, lang, namedArgs...)
	}
}

func getTranslationInternal(key string, lang string, namedArgs ...map[string]string) string {
	existinglangauge := baseLanguage

	if found, ok := resolveLanguage(lang); ok {
		existinglangauge = found
	}

	if _, ok := translations[existinglangauge].Tranlsations[key]; ok {
		translationToUse := translations[existinglangauge].Tranlsations[key]
		if len(namedArgs) > 0 {
			for k, v := range namedArgs[0] {
				translationToUse = strings.ReplaceAll(translationToUse, "{"+k+"}", v)
			}
		}
		return translationToUse
	} else {
		return key
	}
}

func getInternalConfig(app core.App, key string) string {
	collection, err := app.FindCollectionByNameOrId("configs")
	if err != nil {
		return ""
	}

	record, err := app.FindFirstRecordByData(collection.Id, "key", key)
	if err != nil || record == nil {
		return ""
	}

	return record.GetString("value")
}
