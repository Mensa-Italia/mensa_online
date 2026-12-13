package adminui

// Pagina "Documenti": elenco con ricerca e filtri, caricamento a mano,
// scheda con stato della pipeline (riassunto AI, indice di ricerca).
//
// Come funziona la pipeline (vedi tools/dbtools e main/hooks):
//   - il cron "Update documents data" (ogni ora 6-20) scarica da Area32 i
//     documenti con uid non ancora in DB, genera il riassunto con Gemini
//     PRIMA del salvataggio e lo mette in documents_elaborated (relazione
//     documents.elaborated). uid = UUID v3 (MD5) del link Area32,
//     uploaded_by = 5031;
//   - gli hook su documents (create/update/delete) aggiornano l'indice Bleve
//     con nome, descrizione, riassunto e nome di chi l'ha caricato;
//   - il cron "Retry missing documents resume" (il 1° del mese alle 3, o a
//     mano da Settings -> Crons) genera il riassunto dei documenti che non ce
//     l'hanno: e` l'unico modo in cui un documento caricato a mano lo riceve.
//
// I documenti caricati da qui hanno uid = UUID v4: non coincide mai con
// quelli di Area32 e l'indice unico su uid non da` conflitti.

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"mensadb/main/hooks"
	"mensadb/tools/search"

	"github.com/google/uuid"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"
	"github.com/pocketbase/pocketbase/tools/hook"
	"github.com/pocketbase/pocketbase/tools/router"
)

func init() {
	addRoutes(func(g *router.RouterGroup[*core.RequestEvent]) {
		g.GET("/documents", listDocuments)
		g.GET("/documents/stats", documentsStats)
		g.POST("/documents", createDocument).Bind(documentsBodyLimit())
		g.GET("/documents/{id}", getDocument)
		g.POST("/documents/{id}/file", replaceDocumentFile).Bind(documentsBodyLimit())
		g.POST("/documents/{id}/reindex", reindexDocument)
		g.DELETE("/documents/{id}", deleteDocument)
	})
}

const (
	documentsCollection = "documents"
	elaboratedColl      = "documents_elaborated"

	// area32UploaderID e` l'utente che UpdateDocuments (tools/dbtools) mette
	// come uploaded_by dei documenti importati da Area32. I documenti caricati
	// a mano lo ereditano, se esiste, cosi` in app si presentano allo stesso
	// modo.
	area32UploaderID = "5031"

	// defaultCategory e` quella che l'import da Area32 usa quando non
	// riconosce l'icona della categoria.
	defaultCategory = "document"

	// area32UIDPattern riconosce (con LIKE) gli UUID v3: il carattere 15 e` la
	// versione. Vedi isArea32UID.
	area32UIDPattern = "________-____-3___-____-____________"

	documentsPerPage = 50
	fulltextLimit    = 200
	indexCheckLimit  = 500
)

// Origin dice da dove viene un documento.
const (
	OriginArea32 = "area32"
	OriginManual = "manual"
)

// isArea32UID: uid generato da UpdateDocuments con uuid.NewMD5 (versione 3).
// Tutto il resto (UUID v4 di questa pagina, uid vuoti o scritti a mano dalla
// dashboard) conta come caricato a mano. Stessa regola di area32UIDPattern.
func isArea32UID(uid string) bool {
	if len(uid) != 36 {
		return false
	}
	for _, i := range []int{8, 13, 18, 23} {
		if uid[i] != '-' {
			return false
		}
	}
	return uid[14] == '3'
}

func documentOrigin(rec *core.Record) string {
	if isArea32UID(rec.GetString("uid")) {
		return OriginArea32
	}
	return OriginManual
}

// documentsBodyLimit alza il limite del body come fa PocketBase per le
// collection con campi file: il default (32 MB) e` troppo poco per un bilancio
// scansionato.
func documentsBodyLimit() *hook.Handler[*core.RequestEvent] {
	return &hook.Handler[*core.RequestEvent]{
		Id:       apis.DefaultBodyLimitMiddlewareId,
		Priority: apis.DefaultBodyLimitMiddlewarePriority,
		Func: func(e *core.RequestEvent) error {
			limit := apis.DefaultMaxBodySize
			if f := documentFileField(e.App); f != nil {
				limit += f.CalculateMaxBodySize()
			}
			return apis.BodyLimit(limit).Func(e)
		},
	}
}

func documentFileField(app core.App) *core.FileField {
	c, err := app.FindCachedCollectionByNameOrId(documentsCollection)
	if err != nil {
		return nil
	}
	f, _ := c.Fields.GetByName("file").(*core.FileField)
	return f
}

// documentCategories sono i valori ammessi dal campo select, letti dallo
// schema cosi` restano allineati.
func documentCategories(app core.App) []string {
	c, err := app.FindCachedCollectionByNameOrId(documentsCollection)
	if err != nil {
		return nil
	}
	if f, ok := c.Fields.GetByName("category").(*core.SelectField); ok {
		return f.Values
	}
	return nil
}

// ---------------------------------------------------------------------
// Elenco

// listFilters sono i parametri di GET /documents.
type listFilters struct {
	Q          string
	Fulltext   bool
	Category   string // "" = tutte, "none" = senza categoria
	Visibility string // "", "visible", "hidden"
	Origin     string // "", OriginArea32, OriginManual
	Resume     string // "", "yes", "no"
	Page       int
	PerPage    int
}

type documentListItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Published   string `json:"published"`
	Created     string `json:"created"`
	Hidden      bool   `json:"hidden"`
	Origin      string `json:"origin"`
	HasFile     bool   `json:"has_file"`
	HasResume   bool   `json:"has_resume"`
	// Match e` "fulltext" se il documento e` uscito solo dall'indice di
	// ricerca (quindi per il riassunto o per chi l'ha caricato), "" altrimenti.
	Match string `json:"match,omitempty"`
}

type documentListResponse struct {
	Items      []documentListItem `json:"items"`
	Page       int                `json:"page"`
	PerPage    int                `json:"perPage"`
	TotalItems int                `json:"totalItems"`
	// Fulltext: "ok", "off" (non richiesto o senza testo) o "unavailable"
	// (indice non inizializzato o in errore: si cerca solo su nome e
	// descrizione).
	Fulltext string `json:"fulltext"`
}

func parseListFilters(e *core.RequestEvent) listFilters {
	q := e.Request.URL.Query()
	f := listFilters{
		Q:          strings.TrimSpace(q.Get("q")),
		Fulltext:   q.Get("fulltext") != "0" && q.Get("fulltext") != "false",
		Category:   q.Get("category"),
		Visibility: q.Get("visibility"),
		Origin:     q.Get("origin"),
		Resume:     q.Get("resume"),
	}
	if len(f.Q) > 256 {
		f.Q = f.Q[:256]
	}
	f.Page, _ = strconv.Atoi(q.Get("page"))
	f.PerPage, _ = strconv.Atoi(q.Get("perPage"))
	return f
}

func listDocuments(e *core.RequestEvent) error {
	res, err := queryDocuments(e.App, parseListFilters(e))
	if err != nil {
		return e.InternalServerError("Lettura dei documenti non riuscita.", err)
	}
	return e.JSON(http.StatusOK, res)
}

// fulltextIDs cerca q nell'indice Bleve, solo tra i documenti. ok=false se
// l'indice non e` disponibile.
func fulltextIDs(q string, limit int) (ids []string, ok bool) {
	hits, err := search.Query(q, search.Filters{Types: []string{"document"}}, limit)
	if err != nil {
		return nil, false
	}
	ids = make([]string, 0, len(hits))
	for _, h := range hits {
		ids = append(ids, h.ID)
	}
	return ids, true
}

func queryDocuments(app core.App, f listFilters) (*documentListResponse, error) {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PerPage < 1 || f.PerPage > 200 {
		f.PerPage = documentsPerPage
	}

	res := &documentListResponse{Items: []documentListItem{}, Page: f.Page, PerPage: f.PerPage, Fulltext: "off"}

	var where []dbx.Expression
	var ftIDs []string
	if f.Q != "" {
		// ogni parola deve stare nel nome o nella descrizione...
		var words []dbx.Expression
		for _, w := range strings.Fields(f.Q) {
			words = append(words, dbx.Or(dbx.Like("name", w), dbx.Like("description", w)))
		}
		textMatch := dbx.And(words...)

		// ...oppure il documento e` tra i risultati dell'indice di ricerca,
		// che copre anche il riassunto AI
		if f.Fulltext {
			ids, ok := fulltextIDs(f.Q, fulltextLimit)
			if ok {
				res.Fulltext = "ok"
				ftIDs = ids
			} else {
				res.Fulltext = "unavailable"
			}
		}
		if len(ftIDs) > 0 {
			where = append(where, dbx.Or(textMatch, dbx.In("id", toAny(ftIDs)...)))
		} else {
			where = append(where, textMatch)
		}
	}

	switch f.Category {
	case "":
	case "none":
		where = append(where, dbx.HashExp{"category": ""})
	default:
		where = append(where, dbx.HashExp{"category": f.Category})
	}

	switch f.Visibility {
	case "visible":
		where = append(where, dbx.HashExp{"hidden": false})
	case "hidden":
		where = append(where, dbx.HashExp{"hidden": true})
	}

	switch f.Origin {
	case OriginArea32:
		where = append(where, dbx.NewExp("[[uid]] LIKE {:pat}", dbx.Params{"pat": area32UIDPattern}))
	case OriginManual:
		where = append(where, dbx.NewExp("[[uid]] NOT LIKE {:pat}", dbx.Params{"pat": area32UIDPattern}))
	}

	switch f.Resume {
	case "yes":
		where = append(where, dbx.NewExp("[[elaborated]] != ''"))
	case "no":
		where = append(where, dbx.HashExp{"elaborated": ""})
	}

	countQ := app.RecordQuery(documentsCollection).Select("count(*)")
	listQ := app.RecordQuery(documentsCollection)
	if len(where) > 0 {
		// con zero condizioni dbx scriverebbe "WHERE ()"
		cond := dbx.And(where...)
		countQ.AndWhere(cond)
		listQ.AndWhere(cond)
	}

	var total int
	if err := countQ.Row(&total); err != nil {
		return nil, err
	}
	res.TotalItems = total

	var records []*core.Record
	err := listQ.
		OrderBy("published DESC", "created DESC").
		Limit(int64(f.PerPage)).
		Offset(int64((f.Page - 1) * f.PerPage)).
		All(&records)
	if err != nil {
		return nil, err
	}

	for _, r := range records {
		item := documentListItem{
			ID:          r.Id,
			Name:        r.GetString("name"),
			Description: truncateRunes(r.GetString("description"), 240),
			Category:    r.GetString("category"),
			Published:   r.GetDateTime("published").String(),
			Created:     r.GetDateTime("created").String(),
			Hidden:      r.GetBool("hidden"),
			Origin:      documentOrigin(r),
			HasFile:     r.GetString("file") != "",
			HasResume:   r.GetString("elaborated") != "",
		}
		if len(ftIDs) > 0 && slices.Contains(ftIDs, r.Id) && !matchesAllWords(f.Q, item.Name, r.GetString("description")) {
			item.Match = "fulltext"
		}
		res.Items = append(res.Items, item)
	}
	return res, nil
}

// matchesAllWords replica in Go il filtro LIKE (case-insensitive) per capire
// se un risultato viene solo dall'indice.
func matchesAllWords(q, name, description string) bool {
	name, description = strings.ToLower(name), strings.ToLower(description)
	for _, w := range strings.Fields(strings.ToLower(q)) {
		if !strings.Contains(name, w) && !strings.Contains(description, w) {
			return false
		}
	}
	return true
}

func toAny(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// ---------------------------------------------------------------------
// Contatori per i filtri

type categoryCount struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

type documentsStatsResponse struct {
	Total         int             `json:"total"`
	Hidden        int             `json:"hidden"`
	Area32        int             `json:"area32"`
	Manual        int             `json:"manual"`
	WithoutResume int             `json:"without_resume"`
	WithoutFile   int             `json:"without_file"`
	Categories    []categoryCount `json:"categories"`
	// IndexCount e` quanti documenti ci sono nell'indice di ricerca, null se
	// l'indice non e` disponibile. Puo` superare Total se l'indice ha
	// documenti eliminati mentre il server era giu`.
	IndexCount *uint64 `json:"index_count"`
	// UploaderName e` chi risultera` come uploaded_by di un nuovo documento
	// ("" = nessuno).
	UploaderName string `json:"uploader_name"`
}

func documentsStats(e *core.RequestEvent) error {
	res, err := computeDocumentsStats(e.App)
	if err != nil {
		return e.InternalServerError("Lettura dei contatori non riuscita.", err)
	}
	return e.JSON(http.StatusOK, res)
}

func computeDocumentsStats(app core.App) (*documentsStatsResponse, error) {
	var row struct {
		Total         int `db:"total"`
		Hidden        int `db:"hidden"`
		Area32        int `db:"area32"`
		WithoutResume int `db:"without_resume"`
		WithoutFile   int `db:"without_file"`
	}
	err := app.DB().NewQuery(`
		SELECT
			count(*) AS total,
			coalesce(sum(CASE WHEN [[hidden]] = TRUE THEN 1 ELSE 0 END), 0) AS hidden,
			coalesce(sum(CASE WHEN [[uid]] LIKE {:pat} THEN 1 ELSE 0 END), 0) AS area32,
			coalesce(sum(CASE WHEN [[elaborated]] = '' THEN 1 ELSE 0 END), 0) AS without_resume,
			coalesce(sum(CASE WHEN [[file]] = '' THEN 1 ELSE 0 END), 0) AS without_file
		FROM {{documents}}`).
		Bind(dbx.Params{"pat": area32UIDPattern}).
		One(&row)
	if err != nil {
		return nil, err
	}

	res := &documentsStatsResponse{
		Total:         row.Total,
		Hidden:        row.Hidden,
		Area32:        row.Area32,
		Manual:        row.Total - row.Area32,
		WithoutResume: row.WithoutResume,
		WithoutFile:   row.WithoutFile,
		Categories:    []categoryCount{},
		UploaderName:  uploaderName(app, defaultUploader(app)),
	}

	var cats []categoryCount
	err = app.DB().NewQuery("SELECT [[category]] AS value, count(*) AS count FROM {{documents}} GROUP BY [[category]]").All(&cats)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, c := range cats {
		counts[c.Value] = c.Count
	}
	// nell'ordine dello schema, anche quelle a zero; poi eventuali valori
	// fuori schema e i documenti senza categoria ("")
	for _, v := range documentCategories(app) {
		res.Categories = append(res.Categories, categoryCount{Value: v, Count: counts[v]})
		delete(counts, v)
	}
	for _, c := range cats {
		if _, left := counts[c.Value]; left {
			res.Categories = append(res.Categories, categoryCount{Value: c.Value, Count: c.Count})
		}
	}

	if n, err := search.CountByType("document"); err == nil {
		res.IndexCount = &n
	}
	return res, nil
}

// ---------------------------------------------------------------------
// Scheda

type docUserRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type fileInfo struct {
	Name string `json:"name"`
	// Size in byte, 0 se non leggibile (es. S3 irraggiungibile).
	Size int64 `json:"size"`
	// URL e` il path same-origin di /api/files: con S3 attivo risponde con un
	// redirect al bucket, quindi va aperto in una nuova scheda e non usato
	// come src di un'immagine (CSP della dashboard).
	URL string `json:"url"`
}

type resumeInfo struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Created string `json:"created"`
	Updated string `json:"updated"`
}

type indexInfo struct {
	// Status: "indexed", "missing" o "unavailable" (indice non inizializzato).
	// La presenza si verifica cercando il titolo nell'indice: tools/search non
	// espone una lettura per id.
	Status string `json:"status"`
}

type documentDetail struct {
	ID          string      `json:"id"`
	UID         string      `json:"uid"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Category    string      `json:"category"`
	Published   string      `json:"published"`
	Hidden      bool        `json:"hidden"`
	Created     string      `json:"created"`
	Updated     string      `json:"updated"`
	Origin      string      `json:"origin"`
	UploadedBy  *docUserRef    `json:"uploaded_by"`
	File        *fileInfo   `json:"file"`
	Resume      *resumeInfo `json:"resume"`
	Index       indexInfo   `json:"index"`
	// CanDelete e` false per i documenti di Area32: il sync li
	// reimporterebbe (con notifica push a tutti, se attiva).
	CanDelete bool `json:"can_delete"`
}

func getDocument(e *core.RequestEvent) error {
	rec, err := e.App.FindRecordById(documentsCollection, e.Request.PathValue("id"))
	if err != nil {
		return e.NotFoundError("Documento non trovato.", err)
	}
	return e.JSON(http.StatusOK, buildDocumentDetail(e.App, rec, true))
}

func buildDocumentDetail(app core.App, rec *core.Record, withFileSize bool) documentDetail {
	d := documentDetail{
		ID:          rec.Id,
		UID:         rec.GetString("uid"),
		Name:        rec.GetString("name"),
		Description: rec.GetString("description"),
		Category:    rec.GetString("category"),
		Published:   rec.GetDateTime("published").String(),
		Hidden:      rec.GetBool("hidden"),
		Created:     rec.GetDateTime("created").String(),
		Updated:     rec.GetDateTime("updated").String(),
		Origin:      documentOrigin(rec),
		Index:       indexInfo{Status: indexStatus(rec)},
	}
	d.CanDelete = d.Origin == OriginManual

	if uid := rec.GetString("uploaded_by"); uid != "" {
		d.UploadedBy = &docUserRef{ID: uid, Name: uploaderName(app, uid)}
	}

	if name := rec.GetString("file"); name != "" {
		d.File = &fileInfo{
			Name: name,
			URL:  "/api/files/" + rec.Collection().Id + "/" + rec.Id + "/" + name,
		}
		if withFileSize {
			d.File.Size = fileSize(app, rec.BaseFilesPath()+"/"+name)
		}
	}

	if id := rec.GetString("elaborated"); id != "" {
		if el, err := app.FindRecordById(elaboratedColl, id); err == nil {
			d.Resume = &resumeInfo{
				ID:      el.Id,
				Text:    el.GetString("ia_resume"),
				Created: el.GetDateTime("created").String(),
				Updated: el.GetDateTime("updated").String(),
			}
		}
	}
	return d
}

func fileSize(app core.App, key string) int64 {
	fsys, err := app.NewFilesystem()
	if err != nil {
		return 0
	}
	defer func() { _ = fsys.Close() }()
	attrs, err := fsys.Attributes(key)
	if err != nil {
		return 0
	}
	return attrs.Size
}

func uploaderName(app core.App, userID string) string {
	if userID == "" {
		return ""
	}
	u, err := app.FindRecordById("users", userID)
	if err != nil {
		return ""
	}
	if n := u.GetString("name"); n != "" {
		return n
	}
	return u.GetString("username")
}

func defaultUploader(app core.App) string {
	if _, err := app.FindRecordById("users", area32UploaderID); err == nil {
		return area32UploaderID
	}
	return ""
}

func indexStatus(rec *core.Record) string {
	name := rec.GetString("name")
	if name == "" {
		// senza titolo la ricerca non lo troverebbe comunque per nome: si
		// prova con la descrizione
		name = rec.GetString("description")
	}
	if name == "" {
		name = rec.Id
	}
	ids, ok := fulltextIDs(name, indexCheckLimit)
	if !ok {
		return "unavailable"
	}
	if slices.Contains(ids, rec.Id) {
		return "indexed"
	}
	return "missing"
}

// ---------------------------------------------------------------------
// Caricamento

// newDocumentInput sono i campi del form multipart di POST /documents.
type newDocumentInput struct {
	Name        string
	Description string
	Category    string
	// Published "2006-01-02" (giorno, ora di Roma come l'import), "" = nessuna.
	Published string
	Hidden    bool
	File      *filesystem.File
}

var errBadInput = errors.New("dati non validi")

type inputError struct{ msg string }

func (e inputError) Error() string { return e.msg }
func (e inputError) Unwrap() error { return errBadInput }

func createDocument(e *core.RequestEvent) error {
	files, err := e.FindUploadedFiles("file")
	if err != nil || len(files) == 0 {
		return e.BadRequestError("Manca il file da caricare.", err)
	}
	if len(files) > 1 {
		return e.BadRequestError("Si carica un file alla volta.", nil)
	}

	in := newDocumentInput{
		Name:        e.Request.FormValue("name"),
		Description: e.Request.FormValue("description"),
		Category:    e.Request.FormValue("category"),
		Published:   e.Request.FormValue("published"),
		Hidden:      parseBool(e.Request.FormValue("hidden")),
		File:        files[0],
	}

	rec, err := createManualDocument(e.App, in)
	if err != nil {
		var ie inputError
		if errors.As(err, &ie) {
			return e.BadRequestError(ie.msg, nil)
		}
		e.App.Logger().Error("caricamento documento da dashboard fallito", "err", err, "name", in.Name)
		return e.BadRequestError("Caricamento non riuscito: "+err.Error(), err)
	}
	return e.JSON(http.StatusOK, buildDocumentDetail(e.App, rec, false))
}

func parseBool(s string) bool {
	b, _ := strconv.ParseBool(s)
	return b
}

func parsePublished(s string) (time.Time, error) {
	loc, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		loc = time.UTC
	}
	return time.ParseInLocation("2006-01-02", s, loc)
}

// createManualDocument salva un documento come farebbe l'import da Area32,
// tranne il riassunto (che arriva col cron dei riassunti mancanti) e la
// notifica push (che non parte).
func createManualDocument(app core.App, in newDocumentInput) (*core.Record, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, inputError{"Il nome del documento è obbligatorio."}
	}
	if in.File == nil {
		return nil, inputError{"Manca il file da caricare."}
	}
	category := strings.TrimSpace(in.Category)
	if category == "" {
		category = defaultCategory
	}
	if !slices.Contains(documentCategories(app), category) {
		return nil, inputError{"Categoria non valida: " + category}
	}

	collection, err := app.FindCollectionByNameOrId(documentsCollection)
	if err != nil {
		return nil, err
	}

	rec := core.NewRecord(collection)
	rec.Set("uid", uuid.NewString())
	rec.Set("name", name)
	rec.Set("description", strings.TrimSpace(in.Description))
	rec.Set("category", category)
	rec.Set("hidden", in.Hidden)
	if p := strings.TrimSpace(in.Published); p != "" {
		t, err := parsePublished(p)
		if err != nil {
			return nil, inputError{"Data di pubblicazione non valida (atteso AAAA-MM-GG)."}
		}
		rec.Set("published", t)
	}
	if u := defaultUploader(app); u != "" {
		rec.Set("uploaded_by", u)
	}
	rec.Set("file", in.File)

	// gli hook dell'indice partono dopo il salvataggio
	if err := app.Save(rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// ---------------------------------------------------------------------
// Sostituzione del file

func replaceDocumentFile(e *core.RequestEvent) error {
	rec, err := e.App.FindRecordById(documentsCollection, e.Request.PathValue("id"))
	if err != nil {
		return e.NotFoundError("Documento non trovato.", err)
	}
	files, err := e.FindUploadedFiles("file")
	if err != nil || len(files) == 0 {
		return e.BadRequestError("Manca il file da caricare.", err)
	}
	if len(files) > 1 {
		return e.BadRequestError("Si carica un file alla volta.", nil)
	}

	if err := replaceFile(e.App, rec, files[0], parseBool(e.Request.FormValue("drop_resume"))); err != nil {
		e.App.Logger().Error("sostituzione file documento fallita", "id", rec.Id, "err", err)
		return e.BadRequestError("Sostituzione non riuscita: "+err.Error(), err)
	}

	rec, err = e.App.FindRecordById(documentsCollection, rec.Id)
	if err != nil {
		return e.NotFoundError("Documento non trovato.", err)
	}
	return e.JSON(http.StatusOK, buildDocumentDetail(e.App, rec, true))
}

// replaceFile mette il nuovo file al posto del vecchio (PocketBase cancella il
// vecchio dopo il salvataggio). Con dropResume elimina anche il riassunto,
// che descriverebbe il file precedente: lo rigenera il cron dei riassunti
// mancanti. L'indice si aggiorna con l'hook di update.
func replaceFile(app core.App, rec *core.Record, file *filesystem.File, dropResume bool) error {
	return app.RunInTransaction(func(tx core.App) error {
		resumeID := rec.GetString("elaborated")
		rec.Set("file", file)
		if dropResume && resumeID != "" {
			rec.Set("elaborated", "")
			if rec.GetString("elaborated1") == resumeID {
				rec.Set("elaborated1", "")
			}
		}
		if err := tx.Save(rec); err != nil {
			return err
		}
		if dropResume && resumeID != "" {
			return deleteResume(tx, resumeID)
		}
		return nil
	})
}

func deleteResume(app core.App, id string) error {
	el, err := app.FindRecordById(elaboratedColl, id)
	if err != nil {
		return nil // gia` sparito
	}
	return app.Delete(el)
}

// ---------------------------------------------------------------------
// Reindicizzazione

type reindexResponse struct {
	Index indexInfo `json:"index"`
}

// reindexDocument fa quello che fa l'hook di create/update (e il comando
// search backfill) per un solo documento, in modo sincrono.
func reindexDocument(e *core.RequestEvent) error {
	rec, err := e.App.FindRecordById(documentsCollection, e.Request.PathValue("id"))
	if err != nil {
		return e.NotFoundError("Documento non trovato.", err)
	}
	if err := search.Upsert(hooks.BuildDocumentDoc(e.App, rec)); err != nil {
		if errors.Is(err, search.ErrNotInitialized) {
			return e.Error(http.StatusServiceUnavailable, "L'indice di ricerca non è attivo su questo server.", err)
		}
		return e.InternalServerError("Indicizzazione non riuscita: "+err.Error(), err)
	}
	return e.JSON(http.StatusOK, reindexResponse{Index: indexInfo{Status: indexStatus(rec)}})
}

// ---------------------------------------------------------------------
// Eliminazione

func deleteDocument(e *core.RequestEvent) error {
	rec, err := e.App.FindRecordById(documentsCollection, e.Request.PathValue("id"))
	if err != nil {
		return e.NotFoundError("Documento non trovato.", err)
	}
	if err := deleteManualDocument(e.App, rec); err != nil {
		var ie inputError
		if errors.As(err, &ie) {
			return e.Error(http.StatusConflict, ie.msg, nil)
		}
		return e.InternalServerError("Eliminazione non riuscita: "+err.Error(), err)
	}
	return e.NoContent(http.StatusNoContent)
}

// deleteManualDocument elimina un documento caricato a mano, il suo file e il
// suo riassunto. I documenti di Area32 non si eliminano: al giro successivo
// del sync tornerebbero (stesso uid assente in DB), con tanto di notifica
// push se notify_documents_new e` attivo. Per toglierli dall'app si
// nascondono.
//
// Prima il documento, poi il riassunto: al contrario PocketBase toglierebbe
// la relazione dal documento con un update, e l'hook di reindicizzazione
// potrebbe girare dopo quello che lo toglie dall'indice.
func deleteManualDocument(app core.App, rec *core.Record) error {
	if documentOrigin(rec) == OriginArea32 {
		return inputError{"I documenti importati da Area32 non si eliminano: il sync li reimporterebbe. Nascondilo."}
	}
	resumeIDs := []string{}
	for _, f := range []string{"elaborated", "elaborated1"} {
		if id := rec.GetString(f); id != "" && !slices.Contains(resumeIDs, id) {
			resumeIDs = append(resumeIDs, id)
		}
	}
	// anche quelli che puntano al documento senza essere collegati
	if orphans, err := app.FindAllRecords(elaboratedColl, dbx.HashExp{"document": rec.Id}); err == nil {
		for _, o := range orphans {
			if !slices.Contains(resumeIDs, o.Id) {
				resumeIDs = append(resumeIDs, o.Id)
			}
		}
	}
	return app.RunInTransaction(func(tx core.App) error {
		if err := tx.Delete(rec); err != nil {
			return err
		}
		for _, id := range resumeIDs {
			if err := deleteResume(tx, id); err != nil {
				return err
			}
		}
		return nil
	})
}
