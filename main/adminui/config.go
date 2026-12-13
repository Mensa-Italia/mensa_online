package adminui

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

// Pagina "Configurazione": legge e scrive le chiavi della collection
// configs. Il registro delle chiavi note sta in config_keys.go.

const configsCollection = "configs"

func init() {
	addRoutes(func(g *router.RouterGroup[*core.RequestEvent]) {
		g.GET("/config", configListHandler)
		// {key...}: una chiave sconosciuta potrebbe contenere "/"
		g.PUT("/config/{key...}", configUpdateHandler)
	})
}

// configValue e` lo stato di una chiave nel DB.
type configValue struct {
	// Present: c'e` un record con questa chiave.
	Present bool `json:"present"`
	// Raw e` il valore come sta nel DB ("" se assente).
	Raw string `json:"raw"`
	// Value e` il valore ripulito, da proporre nel form. Per le booleane e`
	// "true" solo se il valore salvato voleva dire acceso (anche "True").
	Value string `json:"value"`
	// Active, solo per le booleane, e` come il codice legge la chiave
	// adesso: acceso solo con "true" esatto.
	Active *bool `json:"active,omitempty"`
	// Warning spiega un valore salvato in un formato che il codice legge
	// male o non legge. Il valore non si tocca finche` non lo salva l'utente.
	Warning  string `json:"warning,omitempty"`
	RecordID string `json:"record_id,omitempty"`
	Updated  string `json:"updated,omitempty"`
}

type configItem struct {
	configKey
	configValue
}

// configUnknown e` una chiave presente nel DB ma che il backend non legge:
// puo` essere un residuo, un refuso o una chiave letta solo dall'app (la
// collection e` pubblica).
type configUnknown struct {
	Key string `json:"key"`
	configValue
	// SimilarTo e` la chiave registrata che questa sembra voler essere
	// (stessa a meno di maiuscole o spazi): il codice non la trova.
	SimilarTo string `json:"similar_to,omitempty"`
}

type configResponse struct {
	Groups  []configGroup   `json:"groups"`
	Keys    []configItem    `json:"keys"`
	Unknown []configUnknown `json:"unknown"`
}

type configUpdateRequest struct {
	Value string `json:"value"`
	// Previous, se presente, e` il valore grezzo che l'utente aveva sotto
	// gli occhi: se nel frattempo e` cambiato la scrittura viene rifiutata.
	Previous *string `json:"previous"`
}

func configListHandler(e *core.RequestEvent) error {
	resp, err := configBuildResponse(e.App)
	if err != nil {
		return e.InternalServerError("Lettura della configurazione non riuscita.", err)
	}
	return e.JSON(http.StatusOK, resp)
}

func configUpdateHandler(e *core.RequestEvent) error {
	key := e.Request.PathValue("key")
	var req configUpdateRequest
	if err := e.BindBody(&req); err != nil {
		return e.BadRequestError("Richiesta non valida.", err)
	}

	def := configFindKey(key)
	value := req.Value
	if def != nil {
		var err error
		if value, err = configCanonical(def.Kind, req.Value); err != nil {
			return e.BadRequestError(err.Error(), nil)
		}
	}

	record, err := configSave(e.App, key, value, req.Previous, def != nil)
	switch {
	case errors.Is(err, configErrNotFound):
		return e.NotFoundError("Chiave sconosciuta: si possono creare solo le chiavi usate dal codice.", nil)
	case errors.Is(err, configErrConflict):
		return e.Error(http.StatusConflict, "Il valore è stato cambiato da qualcun altro nel frattempo: ricarica la pagina.", nil)
	case err != nil:
		e.App.Logger().Error("salvataggio config da dashboard fallito", "key", key, "err", err)
		return e.InternalServerError("Salvataggio non riuscito.", err)
	}

	e.App.Logger().Info("config modificata da dashboard", "key", key, "value", record.GetString("value"))

	if def != nil {
		return e.JSON(http.StatusOK, configItem{configKey: *def, configValue: configValueOf(def.Kind, record)})
	}
	return e.JSON(http.StatusOK, configUnknown{Key: key, configValue: configValueOf("", record), SimilarTo: configSimilarKey(key)})
}

// configSaveError: gli esiti di configSave che l'handler traduce in 404 e
// 409. Costanti di un tipo a se`, cosi` errors.Is funziona e i nomi restano
// con il prefisso della pagina.
type configSaveError string

func (e configSaveError) Error() string { return string(e) }

const (
	configErrNotFound configSaveError = "chiave non trovata"
	configErrConflict configSaveError = "valore cambiato nel frattempo"
)

// configSave scrive value nella chiave key. Il record si crea solo per le
// chiavi registrate (create); hook di configs compresi: salvare
// developer_message manda la push a tutti, ed e` voluto.
func configSave(app core.App, key, value string, previous *string, create bool) (*core.Record, error) {
	var saved *core.Record
	err := app.RunInTransaction(func(tx core.App) error {
		collection, err := tx.FindCollectionByNameOrId(configsCollection)
		if err != nil {
			return fmt.Errorf("collection %s: %w", configsCollection, err)
		}
		record, _ := tx.FindFirstRecordByData(collection.Id, "key", key)
		if record == nil {
			if !create {
				return configErrNotFound
			}
			record = core.NewRecord(collection)
			record.Set("key", key)
		}
		if previous != nil && record.GetString("value") != *previous {
			return configErrConflict
		}
		record.Set("value", value)
		if err := tx.Save(record); err != nil {
			return err
		}
		saved = record
		return nil
	})
	return saved, err
}

func configBuildResponse(app core.App) (*configResponse, error) {
	records, err := app.FindAllRecords(configsCollection)
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]*core.Record, len(records))
	for _, r := range records {
		byKey[r.GetString("key")] = r
	}

	resp := &configResponse{Groups: configGroups, Keys: []configItem{}, Unknown: []configUnknown{}}
	for _, def := range configRegistry {
		item := configItem{configKey: def, configValue: configValueOf(def.Kind, byKey[def.Key])}
		resp.Keys = append(resp.Keys, item)
	}
	configCrossChecks(resp.Keys)

	for key, r := range byKey {
		if configFindKey(key) != nil {
			continue
		}
		resp.Unknown = append(resp.Unknown, configUnknown{Key: key, configValue: configValueOf("", r), SimilarTo: configSimilarKey(key)})
	}
	sort.Slice(resp.Unknown, func(i, j int) bool { return resp.Unknown[i].Key < resp.Unknown[j].Key })
	return resp, nil
}

// configCrossChecks aggiunge gli avvisi che dipendono da piu` chiavi.
func configCrossChecks(items []configItem) {
	get := func(key string) *configItem {
		for i := range items {
			if items[i].Key == key {
				return &items[i]
			}
		}
		return nil
	}
	base, langs := get("base_language"), get("languages")
	if base == nil || langs == nil || base.Value == "" || base.Warning != "" {
		return
	}
	for _, l := range strings.Split(langs.Value, ",") {
		if l == base.Value {
			return
		}
	}
	base.Warning = fmt.Sprintf("%q non è tra le Lingue: la lingua di riserva non cambia (dopo un riavvio resta l'inglese).", base.Value)
}

// configSimilarKey ritorna la chiave registrata uguale a key a meno di maiuscole
// e spazi, se key non e` gia` registrata.
func configSimilarKey(key string) string {
	norm := strings.ToLower(strings.TrimSpace(key))
	for _, def := range configRegistry {
		if def.Key != key && def.Key == norm {
			return def.Key
		}
	}
	return ""
}

// configValueOf legge il record (nil = chiave assente) secondo il tipo. Con kind
// vuoto (chiave sconosciuta) non interpreta niente.
func configValueOf(kind configKind, record *core.Record) configValue {
	v := configValue{}
	if record != nil {
		v.Present = true
		v.Raw = record.GetString("value")
		v.RecordID = record.Id
		v.Updated = record.GetDateTime("updated").String()
	}
	v.Value, v.Warning = configNormalize(kind, v.Raw)
	if kind == configKindBool {
		active := v.Raw == "true"
		v.Active = &active
	}
	return v
}

// configNormalize ripulisce un valore letto dal DB e dice se il codice lo
// legge in modo diverso da come sembra. Non cambia il significato: per le
// booleane Value e` "true" anche per "True", ma Active (calcolato a parte)
// resta false, perche` il codice confronta con "true" esatto.
func configNormalize(kind configKind, raw string) (string, string) {
	trimmed := strings.TrimSpace(raw)
	switch kind {
	case configKindBool:
		switch {
		case raw == "true", raw == "false", raw == "":
			if raw == "" {
				return "false", ""
			}
			return raw, ""
		case strings.EqualFold(trimmed, "true"):
			return "true", fmt.Sprintf("Il valore salvato è %q: il codice accetta solo \"true\" minuscolo e senza spazi, quindi adesso è SPENTA.", raw)
		case strings.EqualFold(trimmed, "false"):
			return "false", fmt.Sprintf("Il valore salvato è %q invece di \"false\": è spenta comunque.", raw)
		default:
			return "false", fmt.Sprintf("Valore non riconosciuto %q: il codice lo legge come spenta.", raw)
		}

	case configKindInt:
		if trimmed == "" {
			return "", configSpacesWarning(raw, trimmed)
		}
		if n, err := strconv.Atoi(trimmed); err != nil || n < 0 {
			return raw, fmt.Sprintf("%q non è un numero intero: il codice lo considera non valido.", raw)
		}
		if raw != trimmed {
			return trimmed, fmt.Sprintf("Il valore salvato è %q, con spazi ai lati: alcune letture lo considerano non valido.", raw)
		}
		return raw, ""

	case configKindDate:
		if trimmed == "" {
			return "", configSpacesWarning(raw, trimmed)
		}
		if _, err := time.Parse(time.DateOnly, trimmed); err != nil {
			return raw, fmt.Sprintf("%q non è una data AAAA-MM-GG: il codice non la riconosce.", raw)
		}
		if raw != trimmed {
			return trimmed, fmt.Sprintf("Il valore salvato è %q, con spazi ai lati: il codice non la riconosce.", raw)
		}
		return raw, ""

	case configKindList:
		canonical := configCanonicalList(raw)
		if canonical != raw {
			return canonical, fmt.Sprintf("Il valore salvato è %q, con spazi o voci vuote: il codice li prende come sono.", raw)
		}
		return raw, ""

	case configKindURL:
		if w := configSpacesWarning(raw, trimmed); w != "" {
			return trimmed, w
		}
		if trimmed != "" {
			if err := configCheckURL(trimmed); err != nil {
				return trimmed, err.Error()
			}
		}
		return trimmed, ""

	case configKindString:
		return trimmed, configSpacesWarning(raw, trimmed)
	}
	// configKindText e chiavi sconosciute: come sono
	return raw, ""
}

// configInputError e` un errore di validazione da mostrare cosi` com'e`
// all'utente: frase intera, con il punto.
type configInputError string

func (e configInputError) Error() string { return string(e) }

func configSpacesWarning(raw, trimmed string) string {
	if raw == trimmed {
		return ""
	}
	return fmt.Sprintf("Il valore salvato è %q, con spazi ai lati: il codice li prende come sono.", raw)
}

// configCanonical valida un valore scritto dall'utente e lo riporta al
// formato che il codice si aspetta. Il vuoto (equivalente alla chiave
// assente) e` ammesso per tutti i tipi tranne le booleane.
func configCanonical(kind configKind, input string) (string, error) {
	trimmed := strings.TrimSpace(input)
	switch kind {
	case configKindBool:
		switch strings.ToLower(trimmed) {
		case "true":
			return "true", nil
		case "false":
			return "false", nil
		}
		return "", configInputError("Valore non valido: usa true o false.")

	case configKindInt:
		if trimmed == "" {
			return "", nil
		}
		n, err := strconv.Atoi(trimmed)
		if err != nil || n < 0 {
			return "", configInputError("Serve un numero intero non negativo.")
		}
		return strconv.Itoa(n), nil

	case configKindDate:
		if trimmed == "" {
			return "", nil
		}
		d, err := time.Parse(time.DateOnly, trimmed)
		if err != nil {
			return "", configInputError("Serve una data nel formato AAAA-MM-GG.")
		}
		return d.Format(time.DateOnly), nil

	case configKindList:
		canonical := configCanonicalList(input)
		if strings.ContainsAny(canonical, " \t\n") {
			return "", configInputError("Le voci non possono contenere spazi.")
		}
		return canonical, nil

	case configKindURL:
		if trimmed == "" {
			return "", nil
		}
		if err := configCheckURL(trimmed); err != nil {
			return "", err
		}
		return trimmed, nil

	case configKindString:
		if strings.ContainsAny(trimmed, "\n\r") {
			return "", configInputError("Il valore deve stare su una riga.")
		}
		return trimmed, nil
	}
	return input, nil
}

// configCanonicalList: voci separate da virgola, senza spazi ne` voci vuote.
func configCanonicalList(raw string) string {
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ",")
}

func configCheckURL(s string) error {
	u, err := url.Parse(strings.ReplaceAll(s, "{locale}", "it"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return configInputError("Serve un indirizzo http:// o https://.")
	}
	if !strings.Contains(s, "{locale}") {
		return configInputError("Manca {locale}: senza, tutte le lingue scaricano lo stesso file.")
	}
	return nil
}
