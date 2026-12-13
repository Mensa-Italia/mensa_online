// Pagina "Documenti": elenco con ricerca e filtri, caricamento a mano e
// scheda del documento con lo stato della pipeline (riassunto AI, indice di
// ricerca). Route Go in main/adminui/documents.go, helper in window.mensa
// (ext/common/main.js).

mensa.loadCss("documenti");
mensa.addHeaderLink({ href: "#/documenti", icon: "ri-file-text-line", label: "Documenti", order: 40 });

app.routes.superuserOnly("#/documenti", (route) => pageDocuments(route));
app.routes.superuserOnly("#/documenti/{id}", (route) => pageDocuments(route));

// -------------------------------------------------------------------

// Nome del job di tools/dbtools.RetryMissingDocumentsResume (main/crons).
const RESUME_JOB = "Retry missing documents resume";

// "nuovo" non e` un id valido (gli id sono di 15 caratteri): niente
// collisioni con #/documenti/{id}.
const NEW_ID = "nuovo";

const CATEGORY_LABELS = {
    bilanci: "Bilanci",
    elezioni: "Elezioni",
    eventi_progetti: "Eventi e progetti",
    materiale_comunicazione: "Materiale di comunicazione",
    modulistica_contratti: "Modulistica e contratti",
    news_pubblicazioni: "News e pubblicazioni",
    normativa_interna: "Normativa interna",
    verbali_delibere: "Verbali e delibere",
    tesoreria_contabilita: "Tesoreria e contabilità",
    document: "Altro",
};

function categoryLabel(value) {
    if (!value) {
        return "Senza categoria";
    }
    return CATEGORY_LABELS[value] || value;
}

const ORIGIN_LABELS = { area32: "Area32", manual: "Caricato a mano" };

// Filtri dell'elenco: restano tra un'apertura e l'altra della pagina (anche
// passando per una scheda), finche` non si ricarica la dashboard.
const filters = {
    q: "",
    fulltext: true,
    category: "",
    visibility: "",
    origin: "",
    resume: "",
};

const FILTER_GROUPS = [
    {
        key: "visibility",
        title: "Visibilità",
        options: [
            { value: "", label: "Tutti", count: (s) => s.total },
            { value: "visible", label: "Visibili in app", count: (s) => s.total - s.hidden },
            { value: "hidden", label: "Nascosti", count: (s) => s.hidden },
        ],
    },
    {
        key: "origin",
        title: "Origine",
        options: [
            { value: "", label: "Tutte" },
            { value: "area32", label: "Area32", count: (s) => s.area32 },
            { value: "manual", label: "Caricati a mano", count: (s) => s.manual },
        ],
    },
    {
        key: "resume",
        title: "Riassunto AI",
        options: [
            { value: "", label: "Tutti" },
            { value: "yes", label: "Con riassunto", count: (s) => s.total - s.without_resume },
            { value: "no", label: "Senza riassunto", count: (s) => s.without_resume },
        ],
    },
];

function formatSize(bytes) {
    if (!bytes) {
        return "";
    }
    const units = ["B", "KB", "MB", "GB"];
    let i = 0;
    let n = bytes;
    while (n >= 1024 && i < units.length - 1) {
        n /= 1024;
        i++;
    }
    return n.toLocaleString("it-IT", { maximumFractionDigits: i ? 1 : 0 }) + " " + units[i];
}

// "2026-12-13" del giorno locale, per gli input date.
function toDateInput(str) {
    if (!str) {
        return "";
    }
    const d = new Date(String(str).replace(" ", "T"));
    if (isNaN(d)) {
        return "";
    }
    const pad = (n) => String(n).padStart(2, "0");
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

function todayInput() {
    return toDateInput(new Date().toISOString());
}

// Mezzanotte locale del giorno scelto, in UTC: come l'import da Area32 (che
// usa l'ora di Roma) se il browser e` in Italia.
function fromDateInput(value) {
    if (!value) {
        return "";
    }
    const [y, m, d] = value.split("-").map(Number);
    return new Date(y, m - 1, d).toISOString();
}

// Nome proposto dal nome del file: senza estensione, con spazi al posto di
// _ e -.
function nameFromFile(fileName) {
    return fileName.replace(/\.[^.]+$/, "").replace(/[_-]+/g, " ").replace(/\s+/g, " ").trim();
}

// Apre il file in una nuova scheda. Il file token serve perche` documents non
// ha file `protected` e l'hook di download (main.go) li vuole comunque
// autenticati; con S3 attivo il link fa redirect al bucket, che in una
// scheda nuova funziona (la CSP della dashboard bloccherebbe solo le
// anteprime incorporate).
async function openFile(file) {
    try {
        const token = await app.getFileToken();
        const url = app.pb.buildURL(file.url) + (token ? "?token=" + encodeURIComponent(token) : "");
        window.open(url, "_blank", "noreferrer,noopener");
    } catch (err) {
        app.toasts.error?.(mensa.errMessage(err, "Impossibile aprire il file."));
    }
}

function pageDocuments(route) {
    const routeId = route?.params?.id || "";
    const mode = !routeId ? "list" : routeId == NEW_ID ? "new" : "detail";
    const uid = "mensa_docs_" + app.utils.randomString();

    app.store.title = mode == "new" ? "Carica documento" : "Documenti";

    const data = store({
        // contatori per i filtri e le categorie dello schema
        stats: null,

        // elenco
        filters: { ...filters },
        items: [],
        page: 1,
        totalItems: 0,
        fulltextStatus: "off",
        isLoadingList: false,

        // scheda
        doc: null,
        isLoadingDoc: false,
        resumeJobExists: false,
        resumeJobStarted: false,

        errorMsg: "",
    });

    async function loadStats() {
        try {
            data.stats = await mensa.api("/documents/stats", { requestKey: uid + "stats" });
        } catch (err) {
            if (!err?.isAbort) {
                data.errorMsg = mensa.errMessage(err, "Impossibile caricare i contatori.");
            }
        }
    }

    async function loadList(reset = true) {
        if (reset) {
            data.page = 1;
        }
        data.isLoadingList = true;
        const f = data.filters;
        const params = new URLSearchParams({
            q: f.q.trim(),
            fulltext: f.fulltext ? "1" : "0",
            category: f.category,
            visibility: f.visibility,
            origin: f.origin,
            resume: f.resume,
            page: String(data.page),
        });
        try {
            const res = await mensa.api("/documents?" + params.toString(), { requestKey: uid + "list" });
            data.items = reset ? res.items : [...data.items, ...res.items];
            data.totalItems = res.totalItems;
            data.fulltextStatus = res.fulltext;
            data.isLoadingList = false;
        } catch (err) {
            if (!err?.isAbort) {
                data.isLoadingList = false;
                data.errorMsg = mensa.errMessage(err, "Impossibile caricare i documenti.");
            }
        }
    }

    const debouncedLoadList = mensa.debounce(() => loadList(true), 300);

    function setFilter(key, value) {
        filters[key] = value;
        data.filters[key] = value;
        if (mode != "list") {
            window.location.hash = "#/documenti";
            return;
        }
        if (key == "q") {
            debouncedLoadList();
        } else {
            debouncedLoadList.cancel();
            loadList(true);
        }
    }

    async function loadDoc() {
        data.isLoadingDoc = true;
        data.errorMsg = "";
        try {
            data.doc = await mensa.api("/documents/" + encodeURIComponent(routeId), { requestKey: uid + "doc" });
            app.store.title = data.doc.name || "Documento";
            data.isLoadingDoc = false;
        } catch (err) {
            if (!err?.isAbort) {
                data.isLoadingDoc = false;
                data.errorMsg = mensa.errMessage(err, "Documento non trovato.");
            }
        }
    }

    async function checkResumeJob() {
        try {
            const jobs = await app.pb.crons.getFullList({ requestKey: uid + "crons" });
            data.resumeJobExists = jobs.some((j) => j.id == RESUME_JOB);
        } catch (_) {
            data.resumeJobExists = false;
        }
    }

    loadStats();
    if (mode == "list") {
        loadList(true);
    } else if (mode == "detail") {
        loadDoc();
        checkResumeJob();
    }

    return t.div(
        {
            pbEvent: "pageMensaDocuments",
            className: "page page-mensa-documents",
            onunmount: () => {
                debouncedLoadList.cancel();
                ["stats", "list", "doc", "crons"].forEach((k) => app.pb.cancelRequest(uid + k));
            },
        },
        filtersSidebar(data, setFilter),
        t.div(
            { className: "page-content full-height" },
            t.header(
                { className: "page-header" },
                t.nav(
                    { className: "breadcrumbs" },
                    t.a({ className: "breadcrumb-item", href: "#/documenti" }, "Documenti"),
                    () => {
                        if (mode == "new") {
                            return t.div({ className: "breadcrumb-item" }, "Carica documento");
                        }
                        if (mode == "detail") {
                            return t.div({ className: "breadcrumb-item" }, () => data.doc?.name || routeId);
                        }
                    },
                ),
                t.div(
                    { className: "page-header-primary-btns" },
                    mode != "new"
                        ? t.a(
                            { className: "btn expanded-lg", href: "#/documenti/" + NEW_ID },
                            t.i({ className: "ri-upload-cloud-line", ariaHidden: true }),
                            t.span({ className: "txt" }, "Carica documento"),
                        )
                        : null,
                ),
            ),
            t.div(
                { className: "wrapper m-b-base" },
                t.div(
                    { hidden: () => !data.errorMsg, className: "alert danger m-b-sm" },
                    t.p(null, () => data.errorMsg),
                ),
                // solo la scheda si ricostruisce (al caricamento e dopo ogni
                // salvataggio); elenco e form di caricamento restano montati
                mode == "list"
                    ? documentsList(data, setFilter, () => {
                        data.page++;
                        loadList(false);
                    })
                    : mode == "new"
                    ? uploadForm(data)
                    : () => documentDetail(data, { reload: loadDoc, reloadStats: loadStats }),
            ),
        ),
    );
}

// -------------------------------------------------------------------
// Sidebar dei filtri

function filterLink(data, setFilter, key, opt) {
    return t.a(
        {
            href: "#/documenti",
            className: () => `nav-item ${data.filters[key] == opt.value ? "active" : ""}`,
            onclick: (e) => {
                e.preventDefault();
                setFilter(key, opt.value);
            },
        },
        t.span({ className: "txt" }, opt.label),
        () => {
            if (!opt.count || !data.stats) {
                return null;
            }
            return t.span({ className: "mensa-docs-count" }, String(opt.count(data.stats)));
        },
    );
}

function filtersSidebar(data, setFilter) {
    const summary = (txt) => t.summary(
        { tabIndex: -1, onfocusout: () => false, onclick: () => false, onkeyup: () => false },
        txt,
    );

    return app.components.pageSidebar(
        { className: "mensa-docs-sidebar", widthHistoryKey: "mensaDocsSidebarWidth" },
        t.nav(
            { className: "sidebar-content scrollable" },
            FILTER_GROUPS.map((g) => {
                return t.details(
                    { className: "nav-group compact", open: true },
                    summary(g.title),
                    g.options.map((opt) => filterLink(data, setFilter, g.key, opt)),
                );
            }),
            t.details(
                { className: "nav-group compact", open: true },
                summary("Categoria"),
                filterLink(data, setFilter, "category", { value: "", label: "Tutte" }),
                () => {
                    if (!data.stats) {
                        return t.div({ className: "txt-center p-5" }, t.span({ className: "loader sm" }));
                    }
                    return data.stats.categories.map((c) => {
                        const value = c.value || "none";
                        return filterLink(data, setFilter, "category", {
                            value,
                            label: categoryLabel(c.value),
                            count: () => c.count,
                        });
                    });
                },
            ),
        ),
    );
}

// -------------------------------------------------------------------
// Elenco

function originLabel(origin) {
    return t.span(
        { className: `label sm ${origin == "manual" ? "success" : "info"}` },
        ORIGIN_LABELS[origin] || origin,
    );
}

function documentsList(data, setFilter, onmore) {
    return t.div(
        { className: "mensa-docs-list" },
        t.div(
            { className: "mensa-docs-search" },
            t.div(
                { className: "field flex-fill" },
                t.input({
                    type: "search",
                    autocomplete: "off",
                    placeholder: "Cerca per nome o descrizione…",
                    ariaLabel: "Cerca documenti",
                    value: () => data.filters.q,
                    oninput: (e) => setFilter("q", e.target.value),
                }),
            ),
            t.div(
                { className: "field" },
                t.input({
                    id: "mensa-docs-fulltext",
                    type: "checkbox",
                    checked: () => data.filters.fulltext,
                    onchange: (e) => setFilter("fulltext", e.target.checked),
                }),
                t.label({ htmlFor: "mensa-docs-fulltext" }, "Anche nei riassunti AI"),
            ),
        ),
        t.div(
            { className: "flex m-b-sm txt-hint txt-sm" },
            t.span(null, () => {
                if (data.isLoadingList && !data.items.length) {
                    return "Caricamento…";
                }
                const n = data.totalItems;
                return n == 1 ? "1 documento" : `${n} documenti`;
            }),
            () => {
                if (data.filters.q.trim() && data.filters.fulltext && data.fulltextStatus == "unavailable") {
                    return t.span(
                        { className: "label sm warning" },
                        "Indice di ricerca non disponibile: cerco solo su nome e descrizione",
                    );
                }
            },
            () => {
                const s = data.stats;
                if (s && s.index_count != null && Math.abs(s.index_count - s.total) > 0) {
                    return t.span(
                        { className: "m-l-auto", title: "Documenti nel DB e nell'indice di ricerca dell'app" },
                        `Nell'indice: ${s.index_count} su ${s.total}`,
                    );
                }
            },
        ),
        t.div(
            { className: "table-wrapper" },
            t.table(
                { className: "mensa-docs-table" },
                t.thead(
                    null,
                    t.tr(
                        null,
                        t.th(null, "Documento"),
                        t.th({ className: "min-width" }, "Categoria"),
                        t.th({ className: "min-width" }, "Pubblicato"),
                        t.th({ className: "min-width" }, "Origine"),
                        t.th({ className: "min-width" }, "Stato"),
                    ),
                ),
                t.tbody(null, () => {
                    if (!data.items.length) {
                        return t.tr(
                            null,
                            t.td(
                                { colSpan: 5, className: "txt-center txt-hint" },
                                data.isLoadingList ? t.span({ className: "loader sm" }) : "Nessun documento trovato.",
                            ),
                        );
                    }
                    return data.items.map((d) => documentRow(d));
                }),
            ),
        ),
        () => {
            if (data.items.length >= data.totalItems) {
                return null;
            }
            return t.div(
                { className: "txt-center m-t-sm" },
                t.button(
                    {
                        type: "button",
                        className: () => `btn secondary ${data.isLoadingList ? "loading" : ""}`,
                        disabled: () => data.isLoadingList,
                        onclick: onmore,
                    },
                    t.span({ className: "txt" }, `Mostra altri (${data.totalItems - data.items.length})`),
                ),
            );
        },
    );
}

function documentRow(d) {
    const href = "#/documenti/" + d.id;
    return t.tr(
        {
            className: "mensa-docs-row",
            tabIndex: 0,
            onclick: (e) => {
                if (!e.target.closest("a")) {
                    window.location.hash = href;
                }
            },
            onkeydown: (e) => {
                if (e.key == "Enter") {
                    window.location.hash = href;
                }
            },
        },
        t.td(
            null,
            t.div(
                { className: "mensa-docs-name" },
                t.a({ href, className: "txt-bold" }, d.name || "(senza nome)"),
                d.match == "fulltext"
                    ? t.span(
                        { className: "label sm", title: "Trovato dall'indice di ricerca (riassunto AI o autore)" },
                        "nel riassunto",
                    )
                    : null,
            ),
            d.description ? t.div({ className: "txt-hint txt-sm txt-ellipsis mensa-docs-desc" }, d.description) : null,
        ),
        t.td({ className: "min-width" }, categoryLabel(d.category)),
        t.td({ className: "min-width" }, d.published ? mensa.formatDay(d.published) : t.span({ className: "txt-hint" }, "—")),
        t.td({ className: "min-width" }, originLabel(d.origin)),
        t.td(
            { className: "min-width" },
            t.div(
                { className: "mensa-docs-badges" },
                d.hidden ? t.span({ className: "label sm warning" }, "Nascosto") : null,
                !d.has_file ? t.span({ className: "label sm danger" }, "Senza file") : null,
                d.has_resume
                    ? t.span({ className: "label sm", title: "Riassunto AI presente" }, t.i({ className: "ri-sparkling-line", ariaHidden: true }), "Riassunto")
                    : t.span({ className: "txt-hint txt-sm" }, "Senza riassunto"),
            ),
        ),
    );
}

// -------------------------------------------------------------------
// Campi condivisi tra caricamento e scheda

// Le categorie arrivano dallo schema (stats); finche` non ci sono si usano
// quelle note. options e` una funzione: il select si aggiorna da solo senza
// ricostruire il form.
function categorySelect(id, data, getValue, setValue) {
    return app.components.select({
        id,
        name: "category",
        required: true,
        placeholder: "- Scegli -",
        options: () => {
            const values = data.stats?.categories?.map((c) => c.value).filter((v) => !!v) || Object.keys(CATEGORY_LABELS);
            return values.map((v) => ({ value: v, label: categoryLabel(v) }));
        },
        value: getValue,
        onchange: (opts) => setValue(opts?.[0]?.value || ""),
    });
}

function hiddenSwitch(id, getValue, setValue) {
    return t.div(
        { className: "field m-t-sm" },
        t.input({
            id,
            type: "checkbox",
            className: "switch",
            checked: getValue,
            onchange: (e) => setValue(e.target.checked),
        }),
        t.label({ htmlFor: id }, "Nascosto (non compare nell'app)"),
    );
}

// -------------------------------------------------------------------
// Caricamento

function uploadForm(data) {
    const form = store({
        file: null,
        name: "",
        nameTouched: false,
        description: "",
        category: "",
        published: todayInput(),
        hidden: false,
        isDragging: false,
        isSaving: false,
        errorMsg: "",
        get canSave() {
            return !form.isSaving && !!form.file && !!form.name.trim() && !!form.category;
        },
    });

    function pickFile(file) {
        if (!file) {
            return;
        }
        form.file = file;
        if (!form.nameTouched || !form.name.trim()) {
            form.name = nameFromFile(file.name);
        }
    }

    async function save() {
        if (!form.canSave) {
            return;
        }
        form.isSaving = true;
        form.errorMsg = "";
        const body = new FormData();
        body.append("file", form.file);
        body.append("name", form.name.trim());
        body.append("description", form.description.trim());
        body.append("category", form.category);
        body.append("published", form.published);
        body.append("hidden", form.hidden ? "true" : "false");
        try {
            const doc = await mensa.api("/documents", { method: "POST", body });
            app.toasts.success?.("Documento caricato.");
            window.location.hash = "#/documenti/" + doc.id;
        } catch (err) {
            form.isSaving = false;
            form.errorMsg = mensa.errMessage(err, "Caricamento non riuscito.");
        }
    }

    const fileInput = t.input({
        type: "file",
        hidden: true,
        onchange: (e) => {
            pickFile(e.target.files?.[0]);
            e.target.value = null;
        },
    });

    return t.form(
        {
            className: "mensa-docs-upload",
            inert: () => form.isSaving,
            onsubmit: (e) => {
                e.preventDefault();
                save();
            },
        },
        fileInput,
        t.div(
            {
                className: () => `mensa-docs-dropzone ${form.isDragging ? "dragging" : ""} ${form.file ? "has-file" : ""}`,
                tabIndex: 0,
                role: "button",
                onclick: () => fileInput.click(),
                onkeydown: (e) => {
                    if (e.key == "Enter" || e.key == " ") {
                        e.preventDefault();
                        fileInput.click();
                    }
                },
                ondragover: (e) => {
                    e.preventDefault();
                    form.isDragging = true;
                },
                ondragleave: () => (form.isDragging = false),
                ondrop: (e) => {
                    e.preventDefault();
                    form.isDragging = false;
                    pickFile(e.dataTransfer?.files?.[0]);
                },
            },
            () => {
                if (!form.file) {
                    return [
                        t.i({ className: "ri-upload-cloud-2-line", ariaHidden: true }),
                        t.strong(null, "Scegli il file o trascinalo qui"),
                        t.span({ className: "txt-hint txt-sm" }, "PDF o qualunque altro formato; un file per documento."),
                    ];
                }
                return [
                    t.i({ className: "ri-file-text-line", ariaHidden: true }),
                    t.strong(null, form.file.name),
                    t.span({ className: "txt-hint txt-sm" }, formatSize(form.file.size) + " · clicca per cambiarlo"),
                ];
            },
        ),
        t.div(
            { className: "grid m-t-sm" },
            t.div(
                { className: "col-lg-12" },
                t.div(
                    { className: "field" },
                    t.label({ htmlFor: "mensa-doc-name" }, "Nome (si vede in app)"),
                    t.input({
                        id: "mensa-doc-name",
                        type: "text",
                        required: true,
                        placeholder: "Es. Verbale del Consiglio del 12 dicembre 2026",
                        value: () => form.name,
                        oninput: (e) => {
                            form.name = e.target.value;
                            form.nameTouched = true;
                        },
                    }),
                ),
            ),
            t.div(
                { className: "col-lg-12" },
                t.div(
                    { className: "field" },
                    t.label({ htmlFor: "mensa-doc-description" }, "Descrizione (facoltativa)"),
                    t.textarea({
                        id: "mensa-doc-description",
                        rows: 3,
                        placeholder: "Entra nell'indice di ricerca dell'app insieme al nome.",
                        value: () => form.description,
                        oninput: (e) => (form.description = e.target.value),
                    }),
                ),
            ),
            t.div(
                { className: "col-lg-6" },
                t.div(
                    { className: "field" },
                    t.label({ htmlFor: "mensa-doc-category" }, "Categoria"),
                    categorySelect("mensa-doc-category", data, () => form.category, (v) => (form.category = v)),
                ),
            ),
            t.div(
                { className: "col-lg-6" },
                t.div(
                    { className: "field" },
                    t.label({ htmlFor: "mensa-doc-published" }, "Data del documento"),
                    t.input({
                        id: "mensa-doc-published",
                        type: "date",
                        value: () => form.published,
                        oninput: (e) => (form.published = e.target.value),
                    }),
                ),
            ),
        ),
        hiddenSwitch("mensa-doc-hidden", () => form.hidden, (v) => (form.hidden = v)),
        t.div(
            { className: "alert info m-t-base" },
            t.div(
                null,
                t.p(null, t.strong(null, "Cosa succede dopo il caricamento")),
                t.ul(
                    null,
                    t.li(null, "Il documento compare subito nell'app (se non è nascosto) e viene indicizzato per la ricerca con nome e descrizione."),
                    t.li(
                        null,
                        "Il riassunto AI non viene generato adesso: lo crea il job «",
                        RESUME_JOB,
                        "» (il 1° del mese alle 3:00), che puoi anche avviare dalla scheda del documento.",
                    ),
                    t.li(null, "Non parte nessuna notifica push (a differenza dei documenti nuovi presi da Area32)."),
                    () => {
                        const who = data.stats?.uploader_name;
                        return t.li(
                            null,
                            who
                                ? `Come autore del caricamento risulterà «${who}», lo stesso utente dei documenti importati da Area32.`
                                : "Il campo «caricato da» resta vuoto.",
                        );
                    },
                ),
            ),
        ),
        t.div(
            { hidden: () => !form.errorMsg, className: "alert danger m-t-sm" },
            t.p(null, () => form.errorMsg),
        ),
        t.div(
            { className: "flex m-t-sm" },
            t.a({ className: "btn transparent secondary m-r-auto", href: "#/documenti" }, t.span({ className: "txt" }, "Annulla")),
            t.button(
                {
                    type: "submit",
                    className: () => `btn expanded ${form.isSaving ? "loading" : ""}`,
                    disabled: () => !form.canSave,
                },
                t.i({ className: "ri-upload-cloud-line", ariaHidden: true }),
                t.span({ className: "txt" }, () => form.isSaving ? "Caricamento…" : "Carica documento"),
            ),
        ),
    );
}

// -------------------------------------------------------------------
// Scheda

function documentDetail(data, handlers) {
    if (data.isLoadingDoc && !data.doc) {
        return t.div({ className: "block txt-center m-t-base" }, t.span({ className: "loader lg" }));
    }
    const doc = data.doc;
    if (!doc) {
        return null;
    }

    return t.div(
        { className: "mensa-docs-detail" },
        t.div(
            { className: "mensa-docs-title" },
            t.h5(null, doc.name || "(senza nome)"),
            originLabel(doc.origin),
            doc.hidden ? t.span({ className: "label sm warning" }, "Nascosto") : null,
        ),
        metadataForm(data, doc, handlers),
        fileSection(doc, handlers),
        pipelineSection(data, doc, handlers),
        infoSection(doc),
        deleteSection(doc, handlers),
    );
}

function section(title, ...children) {
    return t.section({ className: "mensa-docs-section" }, t.h6({ className: "mensa-docs-section-title" }, title), ...children);
}

function metadataForm(data, doc, handlers) {
    const initial = {
        name: doc.name || "",
        description: doc.description || "",
        category: doc.category || "",
        published: toDateInput(doc.published),
        hidden: !!doc.hidden,
    };
    const form = store({
        ...initial,
        isSaving: false,
        get changed() {
            return Object.keys(initial).some((k) => form[k] != initial[k]);
        },
    });

    async function save() {
        if (!form.changed || form.isSaving) {
            return;
        }
        if (!form.name.trim()) {
            app.toasts.error?.("Il nome non può essere vuoto.");
            return;
        }
        form.isSaving = true;
        try {
            // il superuser salta le regole della collection; l'hook di update
            // riallinea l'indice di ricerca
            await app.pb.collection("documents").update(doc.id, {
                name: form.name.trim(),
                description: form.description.trim(),
                category: form.category,
                published: fromDateInput(form.published),
                hidden: form.hidden,
            }, { requestKey: null });
            app.toasts.success?.("Salvato.");
            await handlers.reload();
            handlers.reloadStats();
        } catch (err) {
            form.isSaving = false;
            app.toasts.error?.(mensa.errMessage(err, "Salvataggio non riuscito."));
        }
    }

    return section(
        "Dati del documento",
        t.form(
            {
                className: "mensa-docs-meta",
                inert: () => form.isSaving,
                onsubmit: (e) => {
                    e.preventDefault();
                    save();
                },
            },
            t.div(
                { className: "grid" },
                t.div(
                    { className: "col-lg-12" },
                    t.div(
                        { className: "field" },
                        t.label({ htmlFor: "mensa-edit-name" }, "Nome (si vede in app)"),
                        t.input({
                            id: "mensa-edit-name",
                            type: "text",
                            required: true,
                            value: () => form.name,
                            oninput: (e) => (form.name = e.target.value),
                        }),
                    ),
                ),
                t.div(
                    { className: "col-lg-12" },
                    t.div(
                        { className: "field" },
                        t.label({ htmlFor: "mensa-edit-description" }, "Descrizione"),
                        t.textarea({
                            id: "mensa-edit-description",
                            rows: 3,
                            value: () => form.description,
                            oninput: (e) => (form.description = e.target.value),
                        }),
                    ),
                ),
                t.div(
                    { className: "col-lg-6" },
                    t.div(
                        { className: "field" },
                        t.label({ htmlFor: "mensa-edit-category" }, "Categoria"),
                        categorySelect("mensa-edit-category", data, () => form.category, (v) => (form.category = v)),
                    ),
                ),
                t.div(
                    { className: "col-lg-6" },
                    t.div(
                        { className: "field" },
                        t.label({ htmlFor: "mensa-edit-published" }, "Data del documento"),
                        t.input({
                            id: "mensa-edit-published",
                            type: "date",
                            value: () => form.published,
                            oninput: (e) => (form.published = e.target.value),
                        }),
                    ),
                ),
            ),
            hiddenSwitch("mensa-edit-hidden", () => form.hidden, (v) => (form.hidden = v)),
            () => {
                if (!form.hidden) {
                    return null;
                }
                return t.p(
                    { className: "txt-hint txt-sm m-t-5" },
                    "Nascosto: sparisce dall'elenco dell'app, ma il titolo resta tra i risultati della ricerca dell'app (l'indice non esclude i nascosti).",
                );
            },
            t.div(
                { className: "flex m-t-sm" },
                t.p(
                    { className: "txt-hint txt-sm m-r-auto" },
                    doc.origin == "area32"
                        ? "Il sync con Area32 non riscrive i documenti già importati: le modifiche restano."
                        : "",
                ),
                t.button(
                    {
                        type: "submit",
                        className: () => `btn ${form.isSaving ? "loading" : ""}`,
                        disabled: () => !form.changed || form.isSaving,
                    },
                    t.span({ className: "txt" }, "Salva"),
                ),
            ),
        ),
    );
}

function fileSection(doc, handlers) {
    const local = store({ isReplacing: false });
    const fileInput = t.input({
        type: "file",
        hidden: true,
        onchange: (e) => {
            const file = e.target.files?.[0];
            e.target.value = null;
            if (file) {
                confirmReplace(file);
            }
        },
    });

    function confirmReplace(file) {
        const opts = store({ dropResume: !!doc.resume });
        app.modals.confirm(
            t.div(
                null,
                t.h6({ className: "txt-center m-b-sm" }, "Sostituire il file del documento?"),
                t.p(null, "Nuovo file: ", t.strong(null, file.name), " (" + formatSize(file.size) + ")."),
                t.p(
                    { className: "txt-hint" },
                    "Il file attual",
                    doc.file ? "e (" + doc.file.name + ")" : "e",
                    " viene cancellato e non si recupera. Nome, categoria e link al documento in app restano gli stessi.",
                ),
                doc.resume
                    ? t.div(
                        { className: "field m-t-sm" },
                        t.input({
                            id: "mensa-drop-resume",
                            type: "checkbox",
                            checked: () => opts.dropResume,
                            onchange: (e) => (opts.dropResume = e.target.checked),
                        }),
                        t.label(
                            { htmlFor: "mensa-drop-resume" },
                            "Elimina anche il riassunto AI, che descrive il file vecchio (verrà rigenerato dal job dei riassunti mancanti)",
                        ),
                    )
                    : null,
            ),
            async () => {
                local.isReplacing = true;
                const body = new FormData();
                body.append("file", file);
                body.append("drop_resume", opts.dropResume ? "true" : "false");
                try {
                    await mensa.api("/documents/" + encodeURIComponent(doc.id) + "/file", { method: "POST", body });
                    app.toasts.success?.("File sostituito.");
                    await handlers.reload();
                    handlers.reloadStats();
                } catch (err) {
                    local.isReplacing = false;
                    app.toasts.error?.(mensa.errMessage(err, "Sostituzione non riuscita."));
                }
            },
            null,
            { yesButton: "Sostituisci", noButton: "Annulla", className: "" },
        );
    }

    return section(
        "File",
        fileInput,
        t.div(
            { className: "mensa-docs-file" },
            t.i({ className: "ri-file-text-line", ariaHidden: true }),
            doc.file
                ? t.div(
                    { className: "flex-fill mensa-docs-file-name" },
                    t.strong({ className: "txt-ellipsis" }, doc.file.name),
                    t.span({ className: "txt-hint txt-sm" }, formatSize(doc.file.size) || "dimensione non disponibile"),
                )
                : t.div({ className: "flex-fill txt-hint" }, "Nessun file allegato."),
            doc.file
                ? t.button(
                    { type: "button", className: "btn sm outline", onclick: () => openFile(doc.file) },
                    t.i({ className: "ri-external-link-line", ariaHidden: true }),
                    t.span({ className: "txt" }, "Apri"),
                )
                : null,
            t.button(
                {
                    type: "button",
                    className: () => `btn sm transparent secondary ${local.isReplacing ? "loading" : ""}`,
                    disabled: () => local.isReplacing,
                    onclick: () => fileInput.click(),
                },
                t.i({ className: "ri-upload-2-line", ariaHidden: true }),
                t.span({ className: "txt" }, doc.file ? "Sostituisci" : "Carica file"),
            ),
        ),
    );
}

const INDEX_STATUS = {
    indexed: { cls: "success", label: "Presente nell'indice", help: "Il documento si trova cercandone il titolo nell'indice di ricerca dell'app." },
    missing: { cls: "warning", label: "Non trovato nell'indice", help: "Cercandone il titolo non salta fuori: reindicizzalo." },
    unavailable: { cls: "", label: "Indice non disponibile", help: "L'indice di ricerca non è attivo su questo server." },
};

function pipelineSection(data, doc, handlers) {
    const local = store({ isReindexing: false, indexStatus: doc.index?.status || "unavailable" });

    async function reindex() {
        local.isReindexing = true;
        try {
            const res = await mensa.api("/documents/" + encodeURIComponent(doc.id) + "/reindex", { method: "POST" });
            local.indexStatus = res.index?.status || local.indexStatus;
            app.toasts.success?.("Documento reindicizzato.");
        } catch (err) {
            app.toasts.error?.(mensa.errMessage(err, "Reindicizzazione non riuscita."));
        }
        local.isReindexing = false;
    }

    function confirmResumeJob() {
        const missing = data.stats?.without_resume;
        app.modals.confirm(
            t.div(
                null,
                t.h6({ className: "txt-center m-b-sm" }, "Generare adesso i riassunti mancanti?"),
                t.p(
                    null,
                    "Parte il job «" + RESUME_JOB + "», lo stesso che gira il 1° del mese: elabora ",
                    t.strong(null, missing != null ? `tutti i ${missing} documenti senza riassunto` : "tutti i documenti senza riassunto"),
                    ", non solo questo, dal più recente.",
                ),
                t.p(
                    { className: "txt-hint" },
                    "Gira in background e chiama Gemini per ogni documento (con un timeout di 2 minuti ciascuno): può richiedere molto tempo e ha un costo. Non invia notifiche. Ricarica la scheda più tardi per vedere il risultato.",
                ),
            ),
            async () => {
                try {
                    await app.pb.crons.run(RESUME_JOB, { requestKey: null });
                    data.resumeJobStarted = true;
                    app.toasts.success?.("Job dei riassunti avviato.");
                } catch (err) {
                    app.toasts.error?.(mensa.errMessage(err, "Avvio del job non riuscito."));
                }
            },
            null,
            { yesButton: "Avvia", noButton: "Annulla", className: "" },
        );
    }

    return section(
        "Elaborazione",
        t.div(
            { className: "mensa-docs-pipeline" },
            // riassunto AI
            t.div(
                { className: "mensa-docs-step" },
                t.div(
                    { className: "mensa-docs-step-head" },
                    t.i({ className: "ri-sparkling-line", ariaHidden: true }),
                    t.strong({ className: "flex-fill" }, "Riassunto AI"),
                    doc.resume
                        ? t.span({ className: "label sm success" }, "Generato il " + mensa.formatDate(doc.resume.created))
                        : t.span({ className: "label sm warning" }, "Non ancora generato"),
                ),
                doc.resume
                    ? t.details(
                        { className: "mensa-docs-resume" },
                        t.summary(null, "Mostra il riassunto"),
                        t.div({ className: "mensa-docs-resume-text" }, doc.resume.text || "(vuoto)"),
                    )
                    : t.div(
                        null,
                        t.p(
                            { className: "txt-hint txt-sm" },
                            doc.origin == "area32"
                                ? "Per i documenti di Area32 il riassunto si genera durante l'import: qui Gemini non ha risposto. "
                                : "I documenti caricati a mano non hanno il riassunto al caricamento. ",
                            "Lo genera il job «" + RESUME_JOB + "» (il 1° del mese alle 3:00); una volta pronto il documento viene reindicizzato col riassunto.",
                        ),
                        () => {
                            if (!data.resumeJobExists) {
                                return null;
                            }
                            return t.button(
                                {
                                    type: "button",
                                    className: "btn sm outline m-t-5",
                                    disabled: () => data.resumeJobStarted,
                                    onclick: confirmResumeJob,
                                },
                                t.i({ className: "ri-play-line", ariaHidden: true }),
                                t.span({ className: "txt" }, () => data.resumeJobStarted ? "Job avviato" : "Genera i riassunti mancanti"),
                            );
                        },
                    ),
            ),
            // indice di ricerca
            t.div(
                { className: "mensa-docs-step" },
                t.div(
                    { className: "mensa-docs-step-head" },
                    t.i({ className: "ri-search-line", ariaHidden: true }),
                    t.strong({ className: "flex-fill" }, "Indice di ricerca"),
                    () => {
                        const s = INDEX_STATUS[local.indexStatus] || INDEX_STATUS.unavailable;
                        return t.span({ className: `label sm ${s.cls}` }, s.label);
                    },
                ),
                t.p(
                    { className: "txt-hint txt-sm" },
                    () => (INDEX_STATUS[local.indexStatus] || INDEX_STATUS.unavailable).help,
                    " Nell'indice entrano nome, descrizione, riassunto e autore del caricamento; si aggiorna da solo a ogni modifica.",
                ),
                () => {
                    if (local.indexStatus == "unavailable") {
                        return null;
                    }
                    return t.button(
                        {
                            type: "button",
                            className: () => `btn sm outline m-t-5 ${local.isReindexing ? "loading" : ""}`,
                            disabled: () => local.isReindexing,
                            onclick: reindex,
                        },
                        t.i({ className: "ri-refresh-line", ariaHidden: true }),
                        t.span({ className: "txt" }, "Reindicizza"),
                    );
                },
            ),
        ),
    );
}

function infoSection(doc) {
    const rows = [
        ["Origine", doc.origin == "area32" ? "Importato da Area32 (uid derivato dal link)" : "Caricato a mano"],
        ["Caricato da", doc.uploaded_by ? (doc.uploaded_by.name || doc.uploaded_by.id) : "—"],
        ["Creato", mensa.formatDate(doc.created)],
        ["Ultima modifica", mensa.formatDate(doc.updated)],
    ];
    return section(
        "Informazioni",
        t.dl(
            { className: "mensa-docs-info" },
            rows.map(([k, v]) => [t.dt(null, k), t.dd(null, v)]),
            t.dt(null, "ID"),
            t.dd(null, t.code(null, doc.id), " ", app.components.copyButton(doc.id)),
            t.dt(null, "uid"),
            t.dd(null, doc.uid ? t.code(null, doc.uid) : "—"),
        ),
        t.p(
            { className: "txt-hint txt-sm" },
            t.a({ href: "#/collections?collection=documents&record=" + doc.id }, "Apri il record nella collection"),
        ),
    );
}

function deleteSection(doc, handlers) {
    if (!doc.can_delete) {
        return section(
            "Eliminazione",
            t.p(
                { className: "txt-hint txt-sm" },
                "I documenti importati da Area32 non si eliminano da qui: al giro successivo del sync verrebbero reimportati (con notifica push a tutti, se attiva). Per toglierlo dall'app, nascondilo.",
            ),
        );
    }

    function confirmDelete() {
        app.modals.confirm(
            t.div(
                { className: "txt-center" },
                t.h6(null, "Eliminare questo documento?"),
                t.p(
                    { className: "txt-hint" },
                    "Spariscono il record, il file e l'eventuale riassunto AI, e il documento esce dall'indice di ricerca. Non si recupera.",
                ),
            ),
            async () => {
                try {
                    await mensa.api("/documents/" + encodeURIComponent(doc.id), { method: "DELETE" });
                    app.toasts.success?.("Documento eliminato.");
                    window.location.hash = "#/documenti";
                } catch (err) {
                    app.toasts.error?.(mensa.errMessage(err, "Eliminazione non riuscita."));
                }
            },
            null,
            { yesButton: "Elimina", noButton: "Annulla" },
        );
    }

    return section(
        "Eliminazione",
        t.div(
            { className: "flex" },
            t.p({ className: "txt-hint txt-sm m-r-auto" }, "Documento caricato a mano: si può eliminare insieme al file e al riassunto."),
            t.button(
                { type: "button", className: "btn sm danger outline", onclick: confirmDelete },
                t.i({ className: "ri-delete-bin-line", ariaHidden: true }),
                t.span({ className: "txt" }, "Elimina"),
            ),
        ),
    );
}
