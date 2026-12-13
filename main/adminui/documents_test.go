package adminui

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"mensadb/main/hooks"
	_ "mensadb/migrations"
	"mensadb/tools/search"

	"github.com/google/uuid"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/filesystem"
)

// Con Go 1.27 serve GOEXPERIMENT=nojsonv2 (vedi migrations).

// Namespace qualunque: conta solo che uuid.NewMD5 dia un UUID v3, come in
// UpdateDocuments.
var testDocsNS = uuid.MustParse("6ba7b811-9dad-11d1-80b4-00c04fd430c8")

const testPDF = "%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[]/Count 0>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n"

func newDocsApp(t *testing.T) *tests.TestApp {
	t.Helper()
	app, err := tests.NewTestAppWithConfig(core.BaseAppConfig{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Cleanup)
	return app
}

func pdfFile(t *testing.T, name string) *filesystem.File {
	t.Helper()
	f, err := filesystem.NewFileFromBytes([]byte(testPDF), name)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

type seedDoc struct {
	name, description, category, uid string
	hidden                           bool
	resume                           string
	published                        string
}

// seed salva un documento come farebbe UpdateDocuments (o la dashboard, per i
// uid non v3) e, se c'e`, il suo riassunto.
func seed(t *testing.T, app core.App, d seedDoc) *core.Record {
	t.Helper()
	c, err := app.FindCollectionByNameOrId(documentsCollection)
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(c)
	r.Set("name", d.name)
	r.Set("description", d.description)
	r.Set("category", d.category)
	r.Set("uid", d.uid)
	r.Set("hidden", d.hidden)
	if d.published != "" {
		r.Set("published", d.published)
	}
	r.Set("file", pdfFile(t, "doc.pdf"))
	if err := app.Save(r); err != nil {
		t.Fatal(err)
	}
	if d.resume != "" {
		ec, _ := app.FindCollectionByNameOrId(elaboratedColl)
		el := core.NewRecord(ec)
		el.Set("document", r.Id)
		el.Set("ia_resume", d.resume)
		if err := app.Save(el); err != nil {
			t.Fatal(err)
		}
		r.Set("elaborated", el.Id)
		if err := app.Save(r); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func area32UID(link string) string {
	return uuid.NewMD5(testDocsNS, []byte(link)).String()
}

func TestIsArea32UID(t *testing.T) {
	cases := map[string]bool{
		area32UID("https://www.cloud32.it/x"): true,
		uuid.NewString():                      false,
		"":                                    false,
		"manuale":                             false,
		"12345678-1234-3234-1234-12345678901": false, // 35 caratteri
	}
	for uid, want := range cases {
		if got := isArea32UID(uid); got != want {
			t.Errorf("isArea32UID(%q) = %v, atteso %v", uid, got, want)
		}
	}
}

func TestCreateManualDocument(t *testing.T) {
	app := newDocsApp(t)

	// senza l'utente 5031 uploaded_by resta vuoto
	rec, err := createManualDocument(app, newDocumentInput{
		Name:      "  Verbale CD  ",
		Published: "2026-03-01",
		File:      pdfFile(t, "verbale.pdf"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec.GetString("name") != "Verbale CD" || rec.GetString("category") != defaultCategory {
		t.Errorf("nome/categoria: %q %q", rec.GetString("name"), rec.GetString("category"))
	}
	if documentOrigin(rec) != OriginManual {
		t.Errorf("origine = %s", documentOrigin(rec))
	}
	if u, err := uuid.Parse(rec.GetString("uid")); err != nil || u.Version() != 4 {
		t.Errorf("uid %q non e` un UUID v4", rec.GetString("uid"))
	}
	if rec.GetString("uploaded_by") != "" {
		t.Errorf("uploaded_by = %q", rec.GetString("uploaded_by"))
	}
	if rec.GetString("file") == "" {
		t.Error("file non salvato")
	}
	// mezzanotte di Roma (ora solare) = 23:00 UTC del giorno prima
	if got := rec.GetDateTime("published").String(); got != "2026-02-28 23:00:00.000Z" {
		t.Errorf("published = %s", got)
	}

	// con l'utente 5031 lo eredita; un secondo documento non urta l'indice
	// unico su uid
	users, _ := app.FindCollectionByNameOrId("users")
	u := core.NewRecord(users)
	u.Id = area32UploaderID
	u.Set("name", "Segreteria")
	u.Set("email", "segreteria@example.com")
	u.SetPassword("Password12345")
	if err := app.SaveNoValidate(u); err != nil {
		t.Fatal(err)
	}
	rec2, err := createManualDocument(app, newDocumentInput{Name: "Bilancio", Category: "bilanci", Hidden: true, File: pdfFile(t, "b.pdf")})
	if err != nil {
		t.Fatal(err)
	}
	if rec2.GetString("uploaded_by") != area32UploaderID || !rec2.GetBool("hidden") || rec2.GetString("category") != "bilanci" {
		t.Errorf("secondo documento: %v", rec2.PublicExport())
	}
	if !rec2.GetDateTime("published").IsZero() {
		t.Errorf("published dovrebbe restare vuoto: %s", rec2.GetDateTime("published"))
	}

	for _, in := range []newDocumentInput{
		{Name: "", File: pdfFile(t, "x.pdf")},
		{Name: "x"},
		{Name: "x", Category: "inventata", File: pdfFile(t, "x.pdf")},
		{Name: "x", Published: "01/03/2026", File: pdfFile(t, "x.pdf")},
	} {
		if _, err := createManualDocument(app, in); err == nil {
			t.Errorf("input non valido accettato: %+v", in)
		}
	}
}

func TestQueryDocuments(t *testing.T) {
	app := newDocsApp(t)

	a := seed(t, app, seedDoc{name: "Bilancio 2025", description: "Consuntivo", category: "bilanci", uid: area32UID("a"), published: "2026-01-10 00:00:00.000Z", resume: "Il tesoriere illustra le entrate"})
	b := seed(t, app, seedDoc{name: "Verbale assemblea", category: "verbali_delibere", uid: area32UID("b"), published: "2026-02-10 00:00:00.000Z", hidden: true})
	c := seed(t, app, seedDoc{name: "Modulo rimborso", description: "Da compilare", category: "modulistica_contratti", uid: uuid.NewString(), published: "2026-03-10 00:00:00.000Z"})
	d := seed(t, app, seedDoc{name: "Vecchio modulo", category: "", uid: "storico-senza-uuid"})

	ids := func(f listFilters) []string {
		t.Helper()
		res, err := queryDocuments(app, f)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, it := range res.Items {
			out = append(out, it.ID)
		}
		if res.TotalItems != len(out) && f.PerPage == 0 {
			t.Errorf("totalItems %d, items %d", res.TotalItems, len(out))
		}
		return out
	}
	eq := func(name string, got []string, want ...string) {
		t.Helper()
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s: %v, atteso %v", name, got, want)
		}
	}

	// pubblicazione piu` recente prima, quelli senza data in fondo
	eq("tutti", ids(listFilters{}), c.Id, b.Id, a.Id, d.Id)
	eq("area32", ids(listFilters{Origin: OriginArea32}), b.Id, a.Id)
	eq("a mano", ids(listFilters{Origin: OriginManual}), c.Id, d.Id)
	eq("nascosti", ids(listFilters{Visibility: "hidden"}), b.Id)
	eq("visibili", ids(listFilters{Visibility: "visible"}), c.Id, a.Id, d.Id)
	eq("con riassunto", ids(listFilters{Resume: "yes"}), a.Id)
	eq("senza riassunto", ids(listFilters{Resume: "no"}), c.Id, b.Id, d.Id)
	eq("categoria", ids(listFilters{Category: "bilanci"}), a.Id)
	eq("senza categoria", ids(listFilters{Category: "none"}), d.Id)
	eq("parole su nome e descrizione", ids(listFilters{Q: "modulo compilare"}), c.Id)
	eq("case-insensitive", ids(listFilters{Q: "MODULO"}), c.Id, d.Id)
	eq("filtri combinati", ids(listFilters{Q: "modulo", Origin: OriginManual, Category: "modulistica_contratti"}), c.Id)

	// senza indice si cerca solo su nome e descrizione
	res, err := queryDocuments(app, listFilters{Q: "tesoriere", Fulltext: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Fulltext != "unavailable" || len(res.Items) != 0 {
		t.Errorf("senza indice: %s %v", res.Fulltext, res.Items)
	}

	res, err = queryDocuments(app, listFilters{PerPage: 2, Page: 2})
	if err != nil {
		t.Fatal(err)
	}
	if res.TotalItems != 4 || len(res.Items) != 2 || res.Items[0].ID != a.Id {
		t.Errorf("pagina 2: %+v", res)
	}
	if res.Items[0].Origin != OriginArea32 || !res.Items[0].HasResume || !res.Items[0].HasFile {
		t.Errorf("item: %+v", res.Items[0])
	}
}

// withSearchIndex inizializza l'indice Bleve globale in una cartella
// temporanea e lo chiude alla fine del test.
func withSearchIndex(t *testing.T) {
	t.Helper()
	if err := search.Init(filepath.Join(t.TempDir(), "idx")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = search.Shutdown() })
}

func TestFulltextAndIndexStatus(t *testing.T) {
	app := newDocsApp(t)
	withSearchIndex(t)

	a := seed(t, app, seedDoc{name: "Bilancio 2025", category: "bilanci", uid: area32UID("a"), resume: "Il tesoriere illustra le entrate"})
	b := seed(t, app, seedDoc{name: "Tesoriere: nomina", category: "verbali_delibere", uid: uuid.NewString()})
	// gli hook non sono registrati nel test: indicizziamo a mano solo a e b
	for _, r := range []*core.Record{a, b} {
		if err := search.Upsert(hooks.BuildDocumentDoc(app, r)); err != nil {
			t.Fatal(err)
		}
	}
	c := seed(t, app, seedDoc{name: "Mai indicizzato", uid: uuid.NewString()})

	res, err := queryDocuments(app, listFilters{Q: "tesoriere", Fulltext: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Fulltext != "ok" || len(res.Items) != 2 {
		t.Fatalf("fulltext: %+v", res)
	}
	match := map[string]string{}
	for _, it := range res.Items {
		match[it.ID] = it.Match
	}
	if match[a.Id] != "fulltext" || match[b.Id] != "" {
		t.Errorf("match: %v", match)
	}

	// fulltext spento: solo nome e descrizione
	res, err = queryDocuments(app, listFilters{Q: "tesoriere"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Fulltext != "off" || len(res.Items) != 1 || res.Items[0].ID != b.Id {
		t.Errorf("fulltext spento: %+v", res)
	}

	if s := indexStatus(a); s != "indexed" {
		t.Errorf("a: %s", s)
	}
	if s := indexStatus(c); s != "missing" {
		t.Errorf("c: %s", s)
	}
}

// ---------------------------------------------------------------------
// HTTP

type docsServer struct {
	app   *tests.TestApp
	mux   http.Handler
	token string
}

func newDocsServer(t *testing.T) *docsServer {
	t.Helper()
	app := newDocsApp(t)

	supers, err := app.FindCollectionByNameOrId(core.CollectionNameSuperusers)
	if err != nil {
		t.Fatal(err)
	}
	su := core.NewRecord(supers)
	su.SetEmail("admin@example.com")
	su.SetPassword("Password12345")
	if err := app.Save(su); err != nil {
		t.Fatal(err)
	}
	token, err := su.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}

	r, err := apis.NewRouter(app)
	if err != nil {
		t.Fatal(err)
	}
	Register(&core.ServeEvent{App: app, Router: r})
	mux, err := r.BuildMux()
	if err != nil {
		t.Fatal(err)
	}
	return &docsServer{app: app, mux: mux, token: token}
}

func (s *docsServer) do(t *testing.T, method, path string, body io.Reader, contentType string, auth bool) (int, []byte) {
	t.Helper()
	req := httptest.NewRequest(method, path, body)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if auth {
		req.Header.Set("Authorization", s.token)
	}
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

func multipartBody(t *testing.T, fields map[string]string, fileName string) (io.Reader, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	if fileName != "" {
		fw, err := w.CreateFormFile("file", fileName)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write([]byte(testPDF))
	}
	_ = w.Close()
	return &buf, w.FormDataContentType()
}

func TestDocumentsAPI(t *testing.T) {
	s := newDocsServer(t)

	// solo superuser
	if code, _ := s.do(t, http.MethodGet, "/api/admin/documents", nil, "", false); code != http.StatusUnauthorized {
		t.Fatalf("senza token: %d", code)
	}

	// caricamento
	body, ct := multipartBody(t, map[string]string{
		"name": "Regolamento", "description": "Testo approvato", "category": "normativa_interna",
		"published": "2026-12-01", "hidden": "false",
	}, "regolamento.pdf")
	code, out := s.do(t, http.MethodPost, "/api/admin/documents", body, ct, true)
	if code != http.StatusOK {
		t.Fatalf("create: %d %s", code, out)
	}
	var created documentDetail
	if err := json.Unmarshal(out, &created); err != nil {
		t.Fatal(err)
	}
	if created.Origin != OriginManual || created.File == nil || !strings.HasSuffix(created.File.URL, created.File.Name) || !created.CanDelete {
		t.Errorf("creato: %+v", created)
	}
	if created.Index.Status != "unavailable" {
		t.Errorf("indice: %s", created.Index.Status)
	}

	body, ct = multipartBody(t, map[string]string{"name": "Senza file"}, "")
	if code, out := s.do(t, http.MethodPost, "/api/admin/documents", body, ct, true); code != http.StatusBadRequest {
		t.Errorf("senza file: %d %s", code, out)
	}
	body, ct = multipartBody(t, map[string]string{"name": "x", "category": "boh"}, "x.pdf")
	if code, out := s.do(t, http.MethodPost, "/api/admin/documents", body, ct, true); code != http.StatusBadRequest || !strings.Contains(string(out), "Categoria non valida") {
		t.Errorf("categoria: %d %s", code, out)
	}

	// scheda
	code, out = s.do(t, http.MethodGet, "/api/admin/documents/"+created.ID, nil, "", true)
	if code != http.StatusOK {
		t.Fatalf("get: %d %s", code, out)
	}
	var got documentDetail
	_ = json.Unmarshal(out, &got)
	if got.File == nil || got.File.Size != int64(len(testPDF)) || got.Name != "Regolamento" {
		t.Errorf("scheda: %+v", got)
	}

	// elenco e contatori
	area := seed(t, s.app, seedDoc{name: "Bilancio", category: "bilanci", uid: area32UID("x"), resume: "riassunto"})
	code, out = s.do(t, http.MethodGet, "/api/admin/documents?origin=manual&q=regolamento", nil, "", true)
	if code != http.StatusOK || !strings.Contains(string(out), created.ID) || strings.Contains(string(out), area.Id) {
		t.Errorf("elenco: %d %s", code, out)
	}
	code, out = s.do(t, http.MethodGet, "/api/admin/documents/stats", nil, "", true)
	var stats documentsStatsResponse
	_ = json.Unmarshal(out, &stats)
	if code != http.StatusOK || stats.Total != 2 || stats.Area32 != 1 || stats.Manual != 1 || stats.WithoutResume != 1 || stats.IndexCount != nil {
		t.Errorf("stats: %d %s", code, out)
	}
	if len(stats.Categories) != len(documentCategories(s.app)) {
		t.Errorf("categorie: %+v", stats.Categories)
	}

	// reindicizzazione senza indice: 503
	if code, out := s.do(t, http.MethodPost, "/api/admin/documents/"+created.ID+"/reindex", nil, "", true); code != http.StatusServiceUnavailable {
		t.Errorf("reindex senza indice: %d %s", code, out)
	}

	// sostituzione del file: con drop_resume il riassunto sparisce
	oldResume := area.GetString("elaborated")
	body, ct = multipartBody(t, map[string]string{"drop_resume": "true"}, "bilancio-corretto.pdf")
	code, out = s.do(t, http.MethodPost, "/api/admin/documents/"+area.Id+"/file", body, ct, true)
	if code != http.StatusOK {
		t.Fatalf("replace: %d %s", code, out)
	}
	_ = json.Unmarshal(out, &got)
	if got.Resume != nil || got.File == nil || !strings.HasPrefix(got.File.Name, "bilancio_corretto") {
		t.Errorf("dopo la sostituzione: %+v", got)
	}
	if _, err := s.app.FindRecordById(elaboratedColl, oldResume); err == nil {
		t.Error("riassunto non eliminato")
	}

	// eliminazione: Area32 no, a mano si`
	if code, out := s.do(t, http.MethodDelete, "/api/admin/documents/"+area.Id, nil, "", true); code != http.StatusConflict {
		t.Errorf("delete area32: %d %s", code, out)
	}
	if _, err := s.app.FindRecordById(documentsCollection, area.Id); err != nil {
		t.Error("documento Area32 eliminato")
	}
	if code, out := s.do(t, http.MethodDelete, "/api/admin/documents/"+created.ID, nil, "", true); code != http.StatusNoContent {
		t.Errorf("delete: %d %s", code, out)
	}
	if _, err := s.app.FindRecordById(documentsCollection, created.ID); err == nil {
		t.Error("documento non eliminato")
	}
}

func TestReplaceFileKeepsResume(t *testing.T) {
	app := newDocsApp(t)
	d := seed(t, app, seedDoc{name: "Bilancio", uid: area32UID("k"), resume: "riassunto"})
	oldFile := d.GetString("file")
	if err := replaceFile(app, d, pdfFile(t, "nuovo.pdf"), false); err != nil {
		t.Fatal(err)
	}
	d, _ = app.FindRecordById(documentsCollection, d.Id)
	if d.GetString("elaborated") == "" || d.GetString("file") == oldFile {
		t.Errorf("dopo la sostituzione: %v", d.PublicExport())
	}
}

func TestDeleteManualDocumentRemovesResumes(t *testing.T) {
	app := newDocsApp(t)
	d := seed(t, app, seedDoc{name: "Circolare", uid: uuid.NewString(), resume: "riassunto"})
	resumeID := d.GetString("elaborated")

	// un riassunto orfano che punta al documento senza essere collegato
	ec, _ := app.FindCollectionByNameOrId(elaboratedColl)
	other := seed(t, app, seedDoc{name: "Altro", uid: uuid.NewString()})
	orphan := core.NewRecord(ec)
	orphan.Set("document", other.Id)
	orphan.Set("ia_resume", "orfano")
	if err := app.Save(orphan); err != nil {
		t.Fatal(err)
	}

	if err := deleteManualDocument(app, d); err != nil {
		t.Fatal(err)
	}
	if _, err := app.FindRecordById(elaboratedColl, resumeID); err == nil {
		t.Error("riassunto rimasto")
	}
	if err := deleteManualDocument(app, other); err != nil {
		t.Fatal(err)
	}
	if _, err := app.FindRecordById(elaboratedColl, orphan.Id); err == nil {
		t.Error("riassunto orfano rimasto")
	}
}
