// Pagina "Configurazione": gli interruttori e i valori della collection
// configs, con le descrizioni del registro Go (main/adminui/config_keys.go).
// Helper condivisi in window.mensa (ext/common/main.js).
//
// Le booleane si salvano al clic (con conferma solo dove il registro la
// chiede), gli altri valori con il loro pulsante Salva. Ogni scrittura manda
// il valore che l'utente aveva sotto gli occhi: se nel frattempo e` cambiato
// il server risponde 409 e la pagina si ricarica.

mensa.loadCss("configurazione");
mensa.addHeaderLink({ href: "#/configurazione", icon: "ri-toggle-line", label: "Configurazione", order: 90 });

app.routes.superuserOnly("#/configurazione", () => pageConfig());

// -------------------------------------------------------------------

const CONFIG_KIND_HINT = {
    int: "Numero intero",
    date: "Data AAAA-MM-GG",
    string: "Testo",
    list: "Valori separati da virgola",
    url: "Indirizzo http(s)",
    text: "Testo libero",
};

function pageConfig() {
    const uid = "mensa_config_" + app.utils.randomString();

    app.store.title = "Configurazione";

    const data = store({
        isLoading: true,
        errorMsg: "",
        groups: [],
        keys: [],
        unknown: [],
        search: "",
        onlyIssues: false,
        // valore in modifica dei campi non booleani, per chiave
        drafts: {},
        // salvataggio in corso, per chiave
        saving: {},

        get issues() {
            return data.keys.filter((k) => k.warning).length + data.unknown.filter((u) => u.similar_to).length;
        },
        get missing() {
            return data.keys.filter((k) => !k.present).length;
        },
    });

    async function load() {
        data.isLoading = true;
        data.errorMsg = "";
        try {
            const res = await mensa.api("/config", { requestKey: uid + "load" });
            const drafts = {};
            for (const k of res.keys) {
                if (k.kind != "bool") {
                    drafts[k.key] = k.value;
                }
            }
            for (const u of res.unknown) {
                drafts[u.key] = u.raw;
            }
            data.drafts = drafts;
            data.saving = {};
            data.groups = res.groups;
            data.keys = res.keys;
            data.unknown = res.unknown;
            data.isLoading = false;
        } catch (err) {
            if (!err?.isAbort) {
                data.isLoading = false;
                data.errorMsg = mensa.errMessage(err, "Impossibile caricare la configurazione.");
            }
        }
    }

    // Scrive value nella chiave e aggiorna la riga con la risposta.
    async function save(item, value, isUnknown) {
        const key = item.key;
        if (data.saving[key]) {
            return;
        }
        data.saving[key] = true;
        try {
            const res = await mensa.api("/config/" + encodeURIComponent(key), {
                method: "PUT",
                body: { value, previous: item.raw },
            });
            const list = isUnknown ? data.unknown : data.keys;
            const idx = list.findIndex((k) => k.key == key);
            if (idx >= 0) {
                list[idx] = res;
            }
            data.drafts[key] = isUnknown ? res.raw : res.value;
            data.saving[key] = false;
            if (res.kind == "bool") {
                app.toasts.success?.(`${res.label}: ${res.active ? "accesa" : "spenta"}.`);
            } else {
                app.toasts.success?.(`Salvato: ${res.label || key}.`);
            }
        } catch (err) {
            data.saving[key] = false;
            app.toasts.error?.(mensa.errMessage(err, "Salvataggio non riuscito."));
            if (err?.status == 409) {
                load();
            }
        }
    }

    function confirmThen(message, fn) {
        if (!message) {
            fn();
            return;
        }
        app.modals.confirm(
            t.div(
                { className: "txt-center" },
                t.h6(null, "Confermi la modifica?"),
                t.p({ className: "txt-hint" }, message),
            ),
            fn,
            null,
            { yesButton: "Conferma", noButton: "Annulla" },
        );
    }

    // Salvataggio di una chiave registrata, con la conferma del registro.
    function saveKnown(item, value) {
        let message = "";
        if (item.kind == "bool") {
            message = value == "true" ? item.confirm_on : item.confirm_off;
        } else if (item.kind == "text" && !value.trim()) {
            // svuotare il messaggio urgente non manda niente
            message = "";
        } else {
            message = item.confirm;
        }
        confirmThen(message, () => save(item, value, false));
    }

    function matches(item) {
        if (data.onlyIssues && !item.warning && item.present && !item.similar_to) {
            return false;
        }
        const q = data.search.trim().toLowerCase();
        if (!q) {
            return true;
        }
        return [item.key, item.label, item.description].some((s) => (s || "").toLowerCase().includes(q));
    }

    load();

    return t.div(
        {
            pbEvent: "pageMensaConfig",
            className: "page page-mensa-config",
            onunmount: () => {
                app.pb.cancelRequest(uid + "load");
            },
        },
        t.div(
            { className: "page-content full-height" },
            t.header(
                { className: "page-header" },
                t.nav(
                    { className: "breadcrumbs" },
                    t.div({ className: "breadcrumb-item" }, "Configurazione"),
                ),
                t.div(
                    { className: "page-header-primary-btns" },
                    t.button(
                        {
                            type: "button",
                            className: () => `btn transparent secondary ${data.isLoading ? "loading" : ""}`,
                            disabled: () => data.isLoading,
                            onclick: load,
                        },
                        t.i({ className: "ri-refresh-line", ariaHidden: true }),
                        t.span({ className: "txt" }, "Ricarica"),
                    ),
                ),
            ),
            t.div(
                { className: "wrapper m-b-base" },
                t.p(
                    { className: "txt-hint m-b-sm" },
                    "Valori della collection configs letti dal backend. Le booleane valgono accese solo con \"true\" minuscolo: qualunque altro valore, o la chiave assente, vale spenta.",
                ),
                t.div(
                    { className: "mensa-config-toolbar m-b-base" },
                    t.div(
                        { className: "field mensa-config-search" },
                        t.input({
                            type: "text",
                            placeholder: "Cerca per nome, chiave o descrizione…",
                            value: () => data.search,
                            oninput: (e) => (data.search = e.target.value),
                        }),
                    ),
                    t.div(
                        { className: "field" },
                        t.input({
                            id: uid + "onlyIssues",
                            type: "checkbox",
                            className: "switch sm",
                            checked: () => data.onlyIssues,
                            onchange: (e) => (data.onlyIssues = e.target.checked),
                        }),
                        t.label(
                            { htmlFor: uid + "onlyIssues" },
                            t.span({ className: "txt" }, () => `Solo da sistemare o assenti (${data.issues + data.missing})`),
                        ),
                    ),
                ),
                t.div(
                    { hidden: () => !data.errorMsg, className: "alert danger m-b-sm" },
                    t.p(null, () => data.errorMsg),
                ),
                t.div(
                    { hidden: () => data.isLoading || !data.issues, className: "alert warning m-b-base" },
                    t.p(
                        null,
                        () => data.issues == 1
                            ? "1 valore salvato in un formato che il codice legge diversamente da come sembra: è segnalato qui sotto."
                            : `${data.issues} valori salvati in un formato che il codice legge diversamente da come sembra: sono segnalati qui sotto.`,
                    ),
                ),
                () => {
                    if (data.isLoading && !data.keys.length) {
                        return t.div({ className: "block txt-center p-10" }, t.span({ className: "loader lg" }));
                    }
                },
                () => data.groups.map((g) => {
                    const items = data.keys.filter((k) => k.group == g.id && matches(k));
                    if (!items.length) {
                        return null;
                    }
                    return t.section(
                        { className: "mensa-config-group" },
                        t.header(
                            { className: "mensa-config-group-header" },
                            t.h5(null, g.label),
                            t.small({ className: "txt-hint" }, g.description),
                        ),
                        t.div(
                            { className: "mensa-config-list" },
                            items.map((item) => keyRow(item, data, { saveKnown })),
                        ),
                    );
                }),
                () => {
                    const items = data.unknown.filter(matches);
                    if (!items.length) {
                        return null;
                    }
                    return t.section(
                        { className: "mensa-config-group" },
                        t.header(
                            { className: "mensa-config-group-header" },
                            t.h5(null, "Non usate dal backend"),
                            t.small(
                                { className: "txt-hint" },
                                "Chiavi presenti nel DB che il backend non legge. La collection configs è pubblica: alcune potrebbero servire all'app. Modificabili, ma non si creano da qui.",
                            ),
                        ),
                        t.div(
                            { className: "mensa-config-list" },
                            items.map((item) => unknownRow(item, data, { save })),
                        ),
                    );
                },
                () => {
                    if (data.isLoading || data.errorMsg) {
                        return null;
                    }
                    const any = data.keys.some(matches) || data.unknown.some(matches);
                    if (!any) {
                        return t.div({ className: "txt-hint txt-center p-10" }, "Nessuna chiave corrisponde alla ricerca.");
                    }
                },
            ),
        ),
    );
}

// -------------------------------------------------------------------

function keyRow(item, data, { saveKnown }) {
    const key = item.key;
    const inputId = "mensa-config-" + key;
    const critical = item.confirm || item.confirm_on || item.confirm_off;

    return t.div(
        { className: () => `mensa-config-row ${item.warning ? "has-warning" : ""}`, id: "mensa-config-row-" + key },
        t.div(
            { className: "mensa-config-info" },
            t.div(
                { className: "mensa-config-title" },
                t.label({ htmlFor: inputId, className: "mensa-config-label" }, item.label),
                t.code({ className: "mensa-config-key", title: "Chiave in configs" }, key),
                item.internal ? t.span({ className: "label sm" }, "Stato interno") : null,
                !item.present ? t.span({ className: "label sm info" }, "Assente: vale il default") : null,
                critical
                    ? t.i({
                        className: "ri-shield-keyhole-line txt-hint",
                        ariaDescription: app.attrs.tooltip("Chiede conferma prima di salvare"),
                    })
                    : null,
            ),
            t.p({ className: "mensa-config-desc" }, item.description),
            t.p(
                { className: "mensa-config-meta txt-hint" },
                item.present
                    ? (item.updated ? "Modificata il " + mensa.formatDate(item.updated) + " · " : "")
                    : item.default_note + " Si crea al primo salvataggio. · ",
                "Usata in ",
                item.usages.map((u, i) => [i ? ", " : "", t.code(null, u)]),
            ),
            item.warning ? warningBox(item, saveKnown) : null,
        ),
        t.div(
            { className: "mensa-config-control" },
            item.kind == "bool" ? boolControl(item, inputId, data, saveKnown) : valueControl(item, inputId, data, saveKnown),
        ),
    );
}

function boolControl(item, inputId, data, saveKnown) {
    return t.div(
        { className: "mensa-config-switch" },
        t.span({ className: "loader sm", hidden: () => !data.saving[item.key] }),
        t.div(
            { className: "field" },
            t.input({
                id: inputId,
                type: "checkbox",
                className: "switch",
                checked: item.active,
                disabled: () => !!data.saving[item.key],
                onchange: (e) => {
                    const want = e.target.checked;
                    // lo stato vero arriva dalla risposta del server
                    e.target.checked = item.active;
                    saveKnown(item, want ? "true" : "false");
                },
            }),
            t.label({ htmlFor: inputId }, t.span({ className: "txt" }, item.active ? "Accesa" : "Spenta")),
        ),
    );
}

function valueControl(item, inputId, data, saveKnown) {
    const key = item.key;
    const dirty = () => (data.drafts[key] ?? "") !== item.value;
    const attrs = {
        id: inputId,
        value: () => data.drafts[key] ?? "",
        placeholder: CONFIG_KIND_HINT[item.kind] || "",
        disabled: () => !!data.saving[key],
        oninput: (e) => (data.drafts[key] = e.target.value),
    };
    return t.div(
        { className: "mensa-config-value" },
        t.div(
            { className: "field" },
            item.kind == "text"
                ? t.textarea({ ...attrs, rows: 3 })
                : t.input({
                    ...attrs,
                    type: item.kind == "int" ? "number" : (item.kind == "date" ? "date" : "text"),
                    ...(item.kind == "int" ? { min: 0, step: 1 } : {}),
                    onkeydown: (e) => {
                        if (e.key == "Enter" && dirty()) {
                            e.preventDefault();
                            saveKnown(item, data.drafts[key] ?? "");
                        }
                    },
                }),
        ),
        t.div(
            { className: "mensa-config-value-btns" },
            t.button(
                {
                    type: "button",
                    className: "btn sm transparent secondary",
                    hidden: () => !dirty(),
                    disabled: () => !!data.saving[key],
                    onclick: () => (data.drafts[key] = item.value),
                },
                t.span({ className: "txt" }, "Annulla"),
            ),
            t.button(
                {
                    type: "button",
                    className: () => `btn sm ${data.saving[key] ? "loading" : ""}`,
                    disabled: () => !dirty() || !!data.saving[key],
                    onclick: () => saveKnown(item, data.drafts[key] ?? ""),
                },
                t.span({ className: "txt" }, "Salva"),
            ),
        ),
    );
}

// Avviso per un valore salvato male, con le correzioni possibili. Il valore
// resta com'e` finche` l'utente non sceglie.
function warningBox(item, saveKnown) {
    const actions = [];
    if (item.kind == "bool" && item.present) {
        if (item.value == "true") {
            actions.push(fixButton("Salva \"true\" (la accende)", () => saveKnown(item, "true")));
        }
        actions.push(fixButton("Salva \"false\"", () => saveKnown(item, "false")));
    } else if (item.present && item.value !== item.raw) {
        actions.push(fixButton(`Salva ripulito: "${item.value}"`, () => saveKnown(item, item.value)));
    }
    return t.div(
        { className: "alert warning mensa-config-warning" },
        t.p(null, t.i({ className: "ri-error-warning-line", ariaHidden: true }), " ", item.warning),
        actions.length ? t.div({ className: "mensa-config-fixes" }, actions) : null,
    );
}

function fixButton(label, onclick) {
    return t.button({ type: "button", className: "btn sm secondary", onclick }, t.span({ className: "txt" }, label));
}

function unknownRow(item, data, { save }) {
    const key = item.key;
    const inputId = "mensa-config-u-" + key;
    const dirty = () => (data.drafts[key] ?? "") !== item.raw;
    return t.div(
        { className: () => `mensa-config-row ${item.similar_to ? "has-warning" : ""}` },
        t.div(
            { className: "mensa-config-info" },
            t.div(
                { className: "mensa-config-title" },
                t.code({ className: "mensa-config-key" }, JSON.stringify(key)),
                t.span({ className: "label sm warning" }, "Non letta dal backend"),
            ),
            t.p(
                { className: "mensa-config-meta txt-hint" },
                item.updated ? "Modificata il " + mensa.formatDate(item.updated) : "",
            ),
            item.similar_to
                ? t.div(
                    { className: "alert warning mensa-config-warning" },
                    t.p(
                        null,
                        t.i({ className: "ri-error-warning-line", ariaHidden: true }),
                        " Sembra ",
                        t.code(null, item.similar_to),
                        " scritta con maiuscole o spazi diversi: il codice non la trova e usa quella giusta (o il suo default). Imposta il valore dalla chiave giusta e cancella questa dalla collection.",
                    ),
                    t.div(
                        { className: "mensa-config-fixes" },
                        fixButton("Vai alla chiave giusta", () => {
                            data.search = item.similar_to;
                            data.onlyIssues = false;
                        }),
                    ),
                )
                : null,
        ),
        t.div(
            { className: "mensa-config-control" },
            t.div(
                { className: "mensa-config-value" },
                t.div(
                    { className: "field" },
                    t.input({
                        id: inputId,
                        type: "text",
                        value: () => data.drafts[key] ?? "",
                        disabled: () => !!data.saving[key],
                        oninput: (e) => (data.drafts[key] = e.target.value),
                    }),
                ),
                t.div(
                    { className: "mensa-config-value-btns" },
                    t.button(
                        {
                            type: "button",
                            className: "btn sm transparent secondary",
                            hidden: () => !dirty(),
                            onclick: () => (data.drafts[key] = item.raw),
                        },
                        t.span({ className: "txt" }, "Annulla"),
                    ),
                    t.button(
                        {
                            type: "button",
                            className: () => `btn sm ${data.saving[key] ? "loading" : ""}`,
                            disabled: () => !dirty() || !!data.saving[key],
                            onclick: () => save(item, data.drafts[key] ?? "", true),
                        },
                        t.span({ className: "txt" }, "Salva"),
                    ),
                ),
            ),
        ),
    );
}
