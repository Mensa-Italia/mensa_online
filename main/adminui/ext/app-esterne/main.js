// Pagina "App esterne": app dei partner (ex_apps), chiavi API, consensi dei
// soci e richieste di export dei dati, con la coda delle richieste aperte.
// Helper condivisi in window.mensa (ext/common/main.js).
//
// I dati arrivano da /api/admin/exapps (main/adminui/exapps.go), che non
// manda mai le chiavi per intero. L'unica azione e` la revoca di una chiave,
// cioe` la cancellazione standard del record ex_keys: le richieste di export
// le decide solo il socio dall'app, e da qui non si toccano.

mensa.loadCss("app-esterne");
mensa.addHeaderLink({ href: "#/app-esterne", icon: "ri-apps-2-line", label: "App esterne", order: 70 });

app.routes.superuserOnly("#/app-esterne", (route) => pageExApps(route));
app.routes.superuserOnly("#/app-esterne/{id}", (route) => pageExApps(route));

// -------------------------------------------------------------------

// ogni quanto si ricaricano i dati: le richieste vivono 10 minuti
const REFRESH_MS = 30000;

const STATES = {
    pending: { label: "In attesa del socio", cls: "warning", icon: "ri-time-line" },
    approved: { label: "Approvata, da ritirare", cls: "info", icon: "ri-checkbox-circle-line" },
    consumed: { label: "Ritirata", cls: "success", icon: "ri-download-2-line" },
    denied: { label: "Rifiutata", cls: "danger", icon: "ri-close-circle-line" },
    expired: { label: "Scaduta", cls: "", icon: "ri-hourglass-line" },
};
const STATE_ORDER = ["pending", "approved", "consumed", "denied", "expired"];

const HISTORY = {
    created: "Creata, push al socio",
    approved: "Approvata dal socio",
    denied: "Rifiutata dal socio",
    consumed: "Dati ritirati dal partner",
    expired: "Scaduta",
    superseded: "Sostituita da una nuova richiesta del partner",
    expires: "Scade",
};

const SCOPES = { stamps: "Timbri", medals: "Medaglie" };

// permessi di ex_keys e di ex_granted_permissions
const PERMS = {
    CHECK_USER_EXISTENCE: "Verifica socio",
    CHECK_USER_NAME: "Nome del socio",
    GET_EVENTS: "Eventi",
    PUSH_PAYMENTS_DATA: "Dati pagamenti",
    GET_MEMBERS_HASH: "Hash dei soci",
    EXPORT_STAMPS: "Export timbri",
    EXPORT_MEDALS: "Export medaglie",
};

// permesso della chiave che serve a ritirare uno scope (exapp.permissionForScope)
const SCOPE_PERM = { stamps: "EXPORT_STAMPS", medals: "EXPORT_MEDALS" };

function recordHref(collection, id) {
    return `#/collections?collection=${encodeURIComponent(collection)}&record=${encodeURIComponent(id)}`;
}

function filterHref(collection, filter) {
    return `#/collections?collection=${encodeURIComponent(collection)}&filter=${encodeURIComponent(filter)}`;
}

function recordLink(collection, id) {
    return t.a(
        {
            href: recordHref(collection, id),
            className: "btn sm circle transparent secondary",
            ariaDescription: app.attrs.tooltip("Apri il record", "left"),
        },
        t.i({ className: "ri-database-2-line", ariaHidden: true }),
    );
}

function stateLabel(state, unclosed) {
    const s = STATES[state] || { label: state, cls: "" };
    return t.span(
        {
            className: `label ${s.cls}`,
            title: unclosed ? "Oltre la scadenza: la chiude exapp alla prossima lettura, o la pulizia periodica." : "",
        },
        s.label + (unclosed ? " (non ancora chiusa)" : ""),
    );
}

function permLabels(perms) {
    if (!perms?.length) {
        return t.span({ className: "txt-hint" }, "nessuno");
    }
    return t.span(
        { className: "mensa-exapps-perms" },
        perms.map((p) => t.span({ className: "label sm", title: p }, PERMS[p] || p)),
    );
}

function userCell(user) {
    if (!user?.id) {
        return t.span({ className: "txt-hint" }, "socio cancellato");
    }
    return t.a(
        { href: "#/utenti/" + encodeURIComponent(user.id), className: "mensa-exapps-user" },
        t.span({ className: "txt" }, user.name || user.username || user.id),
        t.small({ className: "txt-hint" }, user.id),
    );
}

// secondi rimasti adesso, partendo da quelli dati dal server al caricamento
function secondsLeft(req, loadedAt, now) {
    return Math.round((req.expires_in || 0) - (now - loadedAt) / 1000);
}

function formatLeft(sec) {
    if (sec <= 0) {
        return "scaduta";
    }
    if (sec < 60) {
        return `tra ${sec} s`;
    }
    return `tra ${Math.floor(sec / 60)} min ${String(sec % 60).padStart(2, "0")} s`;
}

function requestCounts(requests) {
    const items = STATE_ORDER.filter((s) => requests?.[s]).map((s) => {
        return t.span(
            { className: `label sm ${STATES[s].cls}`, title: STATES[s].label },
            t.i({ className: STATES[s].icon, ariaHidden: true }),
            String(requests[s]),
        );
    });
    if (!items.length) {
        return t.span({ className: "txt-hint" }, "nessuna");
    }
    return t.span({ className: "mensa-exapps-counts" }, items);
}

function pageExApps(route) {
    const appId = route?.params?.id || "";
    const uid = "mensa_exapps_" + app.utils.randomString();
    let refreshInterval;
    let tickInterval;

    app.store.title = "App esterne";

    const data = store({
        list: null,
        listLoadedAt: 0,
        isLoadingList: false,
        detail: null,
        detailLoadedAt: 0,
        isLoadingDetail: false,
        errorMsg: "",
        search: "",
        now: Date.now(),
        revokingId: "",
    });

    async function loadList() {
        data.isLoadingList = true;
        try {
            data.list = await mensa.api("/exapps", { requestKey: uid + "list" });
            data.listLoadedAt = Date.now();
            data.now = data.listLoadedAt;
            data.isLoadingList = false;
            if (!appId) {
                data.errorMsg = "";
            }
        } catch (err) {
            if (!err?.isAbort) {
                data.isLoadingList = false;
                data.errorMsg = mensa.errMessage(err, "Impossibile caricare le app esterne.");
            }
        }
    }

    async function loadDetail() {
        if (!appId) {
            return;
        }
        data.isLoadingDetail = !data.detail;
        try {
            data.detail = await mensa.api("/exapps/" + encodeURIComponent(appId), { requestKey: uid + "detail" });
            data.detailLoadedAt = Date.now();
            data.now = data.detailLoadedAt;
            app.store.title = data.detail.app.name || "App esterna";
            data.isLoadingDetail = false;
            data.errorMsg = "";
        } catch (err) {
            if (!err?.isAbort) {
                data.isLoadingDetail = false;
                data.errorMsg = mensa.errMessage(err, "App esterna non trovata.");
            }
        }
    }

    function reload() {
        loadList();
        loadDetail();
    }

    function revokeWithConfirm(key) {
        const d = data.detail;
        if (!d || data.revokingId) {
            return;
        }
        // permessi che l'app perde del tutto: nessun'altra chiave li ha
        const others = d.keys.filter((k) => k.id != key.id);
        const lost = key.permissions.filter((p) => !others.some((k) => k.permissions.includes(p)));
        const lostExport = Object.entries(SCOPE_PERM).filter(([, p]) => lost.includes(p)).map(([s]) => SCOPES[s].toLowerCase());

        app.modals.confirm(
            t.div(
                { className: "mensa-exapps-confirm" },
                t.h6(null, `Revocare la chiave ${key.masked || ""} di «${d.app.name || d.app.id}»?`),
                t.ul(
                    null,
                    t.li(null, "Il record ex_keys viene cancellato: da subito ogni chiamata del partner con questa chiave riceve 401."),
                    t.li(null, "Non si riattiva: una chiave nuova ha un valore diverso, da consegnare al partner."),
                    lost.length
                        ? t.li(null, "L'app perde i permessi: ", lost.map((p) => PERMS[p] || p).join(", "), ".")
                        : t.li(null, "Le altre chiavi dell'app hanno già gli stessi permessi."),
                    lostExport.length
                        ? t.li(
                            null,
                            `Senza ${lostExport.join(" e ")} il partner non può più ritirare quei dati, nemmeno dalle richieste già approvate dai soci.`,
                        )
                        : null,
                    t.li(null, "Nessuna notifica ai soci e nessuna chiamata al partner. I consensi dei soci e le richieste di export restano."),
                ),
            ),
            () => revoke(key),
            null,
            { yesButton: "Revoca la chiave", noButton: "Annulla" },
        );
    }

    async function revoke(key) {
        data.revokingId = key.id;
        try {
            await app.pb.collection("ex_keys").delete(key.id, { requestKey: null });
            app.toasts.success?.(`Chiave ${key.masked || ""} revocata.`);
            data.revokingId = "";
            reload();
        } catch (err) {
            data.revokingId = "";
            app.toasts.error?.(mensa.errMessage(err, "Revoca non riuscita."));
        }
    }

    loadList();
    loadDetail();
    refreshInterval = setInterval(() => {
        if (!document.hidden) {
            reload();
        }
    }, REFRESH_MS);
    // per i conti alla rovescia della coda
    tickInterval = setInterval(() => (data.now = Date.now()), 1000);

    return t.div(
        {
            pbEvent: "pageMensaExApps",
            className: "page page-mensa-exapps",
            onunmount: () => {
                clearInterval(refreshInterval);
                clearInterval(tickInterval);
                app.pb.cancelRequest(uid + "list");
                app.pb.cancelRequest(uid + "detail");
            },
        },
        appsSidebar(data, appId),
        t.div(
            { className: "page-content full-height" },
            t.header(
                { className: "page-header" },
                t.nav(
                    { className: "breadcrumbs" },
                    t.a({ className: "breadcrumb-item", href: "#/app-esterne" }, "App esterne"),
                    appId ? t.div({ className: "breadcrumb-item" }, () => data.detail?.app?.name || appId) : null,
                ),
                app.components.refreshButton({ tooltip: "Ricarica", onclick: reload }),
            ),
            t.div(
                { className: "wrapper lg m-b-base" },
                t.div(
                    { hidden: () => !data.errorMsg, className: "alert danger m-b-sm" },
                    t.p(null, () => data.errorMsg),
                ),
                () => appId ? detailView(data, { onrevoke: revokeWithConfirm }) : listView(data),
            ),
        ),
    );
}

function appsSidebar(data, activeId) {
    return app.components.pageSidebar(
        { className: "mensa-exapps-sidebar", widthHistoryKey: "mensaExAppsSidebarWidth" },
        t.div(
            { className: "sidebar-search" },
            t.div(
                { className: "fields" },
                t.div(
                    { className: "field" },
                    t.input({
                        className: "p-r-5",
                        type: "text",
                        placeholder: "Cerca per nome o id…",
                        value: () => data.search,
                        oninput: (e) => (data.search = e.target.value),
                    }),
                ),
                t.div(
                    { className: "field addon p-l-0 p-r-5 gap-0" },
                    t.button(
                        {
                            hidden: () => !data.search.length,
                            type: "button",
                            className: "btn sm circle transparent secondary",
                            ariaDescription: app.attrs.tooltip("Pulisci", "left"),
                            onclick: () => (data.search = ""),
                        },
                        t.i({ className: "ri-close-line", ariaHidden: true }),
                    ),
                ),
            ),
        ),
        t.nav(
            { className: "sidebar-content scrollable" },
            t.details(
                { className: "nav-group", open: true },
                t.summary(
                    { tabIndex: -1, onfocusout: () => false, onclick: () => false, onkeyup: () => false },
                    "App esterne",
                ),
                () => {
                    if (!data.list) {
                        return data.isLoadingList ? t.div({ className: "txt-center p-5" }, t.span({ className: "loader sm" })) : null;
                    }
                    const q = data.search.trim().toLowerCase();
                    const apps = data.list.apps.filter((a) => !q || (a.name || "").toLowerCase().includes(q) || a.id.includes(q));
                    if (!apps.length) {
                        return t.span({ className: "txt-hint p-5" }, q ? "Nessuna app trovata." : "Nessuna app.");
                    }
                    return apps.map((a) => {
                        const open = (a.requests.pending || 0) + (a.requests.approved || 0);
                        return t.a(
                            {
                                href: "#/app-esterne/" + a.id,
                                className: `nav-item ${a.id == activeId ? "active" : ""}`,
                                title: a.name || a.id,
                            },
                            t.span({ className: "txt txt-ellipsis" }, a.name || a.id),
                            open ? t.span({ className: "label sm warning m-l-auto", title: "Richieste aperte" }, String(open)) : null,
                        );
                    });
                },
            ),
        ),
    );
}

// ------------------------------------------------------------------- elenco

function listView(data) {
    const list = data.list;
    if (!list) {
        return data.isLoadingList ? t.div({ className: "block txt-center m-t-base" }, t.span({ className: "loader lg" })) : null;
    }
    return t.div(
        { className: "mensa-exapps-list" },
        queueSection(data, () => data.list.queue, () => data.listLoadedAt, true),
        list.orphan_keys
            ? t.div(
                { className: "alert warning m-b-sm" },
                t.p(
                    null,
                    `${list.orphan_keys} ${list.orphan_keys == 1 ? "chiave non è collegata" : "chiavi non sono collegate"} a nessuna app: `,
                    t.a({ href: filterHref("ex_keys", 'ex_app = ""') }, "aprile nella collection"),
                    ".",
                ),
            )
            : null,
        t.h5({ className: "mensa-exapps-title" }, "App"),
        list.apps.length
            ? t.div(
                { className: "mensa-exapps-table-wrapper" },
                t.table(
                    { className: "mensa-exapps-table" },
                    t.thead(
                        null,
                        t.tr(
                            null,
                            t.th(null, "App"),
                            t.th({ className: "txt-right" }, "Chiavi"),
                            t.th(null, "Permessi delle chiavi"),
                            t.th({ className: "txt-right", title: "Soci con un consenso in ex_granted_permissions" }, "Soci con accesso"),
                            t.th(null, "Richieste di export"),
                            t.th({ className: "min-width" }),
                        ),
                    ),
                    t.tbody(
                        null,
                        list.apps.map((a) => {
                            const open = (a.requests.pending || 0) + (a.requests.approved || 0);
                            return t.tr(
                                { className: open ? "mensa-exapps-row-open" : "" },
                                t.td(
                                    null,
                                    t.a(
                                        { href: "#/app-esterne/" + a.id, className: "mensa-exapps-app" },
                                        t.strong(null, a.name || a.id),
                                        a.description ? t.small({ className: "txt-hint txt-ellipsis" }, a.description) : null,
                                    ),
                                ),
                                t.td({ className: "txt-right" }, String(a.keys)),
                                t.td(null, permLabels(a.permissions)),
                                t.td({ className: "txt-right" }, String(a.grants)),
                                t.td(null, requestCounts(a.requests)),
                                t.td({ className: "min-width" }, recordLink("ex_apps", a.id)),
                            );
                        }),
                    ),
                ),
            )
            : t.p({ className: "txt-hint" }, "Nessuna app esterna."),
        t.p(
            { className: "txt-hint txt-sm m-t-sm" },
            "Le richieste di export vivono 10 minuti dalla creazione; quelle concluse si tengono 30 giorni. I dati si ricaricano ogni 30 secondi.",
        ),
    );
}

// Coda delle richieste aperte. getQueue e getLoadedAt sono funzioni perche'
// la coda si aggiorna col ricaricamento periodico.
function queueSection(data, getQueue, getLoadedAt, showApp) {
    return t.section(
        { className: () => `mensa-exapps-queue m-b-base ${getQueue().length ? "has-items" : ""}` },
        t.div(
            { className: "mensa-exapps-queue-header" },
            t.i({ className: "ri-inbox-line", ariaHidden: true }),
            t.h5(null, "Richieste in attesa"),
            t.span({ className: () => `label ${getQueue().length ? "warning" : ""}` }, () => String(getQueue().length)),
        ),
        () => {
            const queue = getQueue();
            if (!queue.length) {
                return t.p({ className: "txt-hint" }, "Nessuna richiesta aperta in questo momento.");
            }
            return t.div(
                { className: "mensa-exapps-table-wrapper" },
                t.table(
                    { className: "mensa-exapps-table" },
                    t.thead(
                        null,
                        t.tr(
                            null,
                            showApp ? t.th(null, "App") : null,
                            t.th(null, "Socio"),
                            t.th(null, "Dati"),
                            t.th(null, "Stato"),
                            t.th(null, "Creata"),
                            t.th(null, "Scadenza"),
                            t.th(null, "Callback del partner"),
                            t.th({ className: "min-width" }),
                        ),
                    ),
                    t.tbody(
                        null,
                        queue.map((r) => {
                            return t.tr(
                                null,
                                showApp ? t.td({ className: "txt-nowrap" }, t.a({ href: "#/app-esterne/" + r.app.id }, r.app.name || r.app.id)) : null,
                                t.td(null, userCell(r.user)),
                                t.td(null, SCOPES[r.scope] || r.scope),
                                t.td(null, stateLabel(r.state)),
                                t.td({ className: "txt-nowrap" }, mensa.formatDate(r.created)),
                                t.td(
                                    { className: "txt-nowrap" },
                                    t.span(
                                        { className: () => secondsLeft(r, getLoadedAt(), data.now) < 120 ? "txt-danger" : "" },
                                        () => formatLeft(secondsLeft(r, getLoadedAt(), data.now)),
                                    ),
                                ),
                                t.td({ className: "mensa-exapps-callback" }, r.callback || t.span({ className: "txt-hint" }, "—")),
                                t.td({ className: "min-width" }, recordLink("ex_export_requests", r.id)),
                            );
                        }),
                    ),
                ),
            );
        },
        t.p(
            { className: "txt-hint txt-sm m-t-sm" },
            "Approvare o rifiutare spetta solo al socio, dal foglio di conferma in app (consenso monouso): da qui non si decide. ",
            "Dopo la decisione è l'app del socio a chiamare la callback del partner, che poi ritira i dati con la sua chiave prima della scadenza.",
        ),
    );
}

// ------------------------------------------------------------------- scheda

function detailView(data, handlers) {
    const d = data.detail;
    if (!d) {
        return data.isLoadingDetail ? t.div({ className: "block txt-center m-t-base" }, t.span({ className: "loader lg" })) : null;
    }
    const a = d.app;
    const open = () => data.detail.requests.filter((r) => r.state == "pending" || r.state == "approved");

    return t.div(
        { className: "mensa-exapps-detail" },
        t.div(
            { className: "mensa-exapps-card m-b-base" },
            d.image
                ? t.img({ className: "mensa-exapps-icon", src: d.image, alt: "" })
                : t.div({ className: "mensa-exapps-icon placeholder" }, t.i({ className: "ri-apps-2-line", ariaHidden: true })),
            t.div(
                { className: "flex-fill" },
                t.h4(null, a.name || a.id),
                a.description ? t.p({ className: "m-t-5" }, a.description) : null,
                t.p(
                    { className: "txt-hint txt-sm m-t-5" },
                    "ID ",
                    t.code(null, a.id),
                    ` · creata il ${mensa.formatDay(a.created)} · aggiornata il ${mensa.formatDate(a.updated)}`,
                ),
                t.div({ className: "m-t-5" }, requestCounts(a.requests)),
            ),
            t.a(
                { href: recordHref("ex_apps", a.id), className: "btn sm outline" },
                t.i({ className: "ri-database-2-line", ariaHidden: true }),
                t.span({ className: "txt" }, "Apri il record"),
            ),
        ),

        queueSection(data, open, () => data.detailLoadedAt, false),

        t.h5({ className: "mensa-exapps-title" }, `Chiavi API (${d.keys.length})`),
        keysTable(data, handlers),

        t.h5({ className: "mensa-exapps-title" }, `Permessi concessi dai soci (${d.grants_total})`),
        grantsTable(d),

        t.h5({ className: "mensa-exapps-title" }, `Richieste di export (${d.requests_total})`),
        requestsTable(d),
    );
}

function keysTable(data, handlers) {
    const d = data.detail;
    if (!d.keys.length) {
        return t.p({ className: "txt-hint m-b-base" }, "Nessuna chiave: il partner non può chiamare le API.");
    }
    return t.div(
        { className: "mensa-exapps-table-wrapper m-b-base" },
        t.table(
            { className: "mensa-exapps-table" },
            t.thead(
                null,
                t.tr(
                    null,
                    t.th(null, "Chiave"),
                    t.th(null, "Descrizione"),
                    t.th(null, "Permessi"),
                    t.th(null, "Creata"),
                    t.th(null, "Aggiornata"),
                    t.th({ className: "min-width" }),
                ),
            ),
            t.tbody(
                null,
                d.keys.map((k) => {
                    return t.tr(
                        null,
                        t.td(
                            { className: "txt-nowrap" },
                            t.code({ title: "Mostrate solo le ultime 4 cifre" }, k.masked || "—"),
                        ),
                        t.td(null, k.description || t.span({ className: "txt-hint" }, "—")),
                        t.td(null, permLabels(k.permissions)),
                        t.td({ className: "txt-nowrap" }, mensa.formatDate(k.created)),
                        t.td({ className: "txt-nowrap" }, mensa.formatDate(k.updated)),
                        t.td(
                            { className: "min-width txt-nowrap" },
                            t.button(
                                {
                                    type: "button",
                                    className: () => `btn sm transparent danger ${data.revokingId == k.id ? "loading" : ""}`,
                                    disabled: () => !!data.revokingId,
                                    onclick: () => handlers.onrevoke(k),
                                },
                                t.i({ className: "ri-forbid-line", ariaHidden: true }),
                                t.span({ className: "txt" }, "Revoca"),
                            ),
                            recordLink("ex_keys", k.id),
                        ),
                    );
                }),
            ),
        ),
    );
}

function grantsTable(d) {
    if (!d.grants.length) {
        return t.p({ className: "txt-hint m-b-base" }, "Nessun socio ha concesso permessi a questa app.");
    }
    return t.div(
        { className: "m-b-base" },
        t.div(
            { className: "mensa-exapps-table-wrapper" },
            t.table(
                { className: "mensa-exapps-table" },
                t.thead(
                    null,
                    t.tr(
                        null,
                        t.th(null, "Socio"),
                        t.th(null, "Permessi"),
                        t.th(null, "Concessi il"),
                        t.th(null, "Aggiornati il"),
                        t.th({ className: "min-width" }),
                    ),
                ),
                t.tbody(
                    null,
                    d.grants.map((g) => {
                        return t.tr(
                            null,
                            t.td(null, userCell(g.user)),
                            t.td(null, permLabels(g.permissions)),
                            t.td({ className: "txt-nowrap" }, mensa.formatDate(g.created)),
                            t.td({ className: "txt-nowrap" }, mensa.formatDate(g.updated)),
                            t.td({ className: "min-width" }, recordLink("ex_granted_permissions", g.id)),
                        );
                    }),
                ),
            ),
        ),
        d.grants_total > d.grants.length
            ? t.p(
                { className: "txt-hint txt-sm m-t-5" },
                `Mostrati i ${d.grants.length} aggiornati più di recente su ${d.grants_total}: `,
                t.a({ href: filterHref("ex_granted_permissions", `ex_app = "${d.app.id}"`) }, "tutti nella collection"),
                ".",
            )
            : null,
    );
}

function requestsTable(d) {
    if (!d.requests.length) {
        return t.p({ className: "txt-hint" }, "Nessuna richiesta di export negli ultimi 30 giorni.");
    }
    return t.div(
        null,
        t.div(
            { className: "mensa-exapps-table-wrapper" },
            t.table(
                { className: "mensa-exapps-table" },
                t.thead(
                    null,
                    t.tr(
                        null,
                        t.th(null, "Socio"),
                        t.th(null, "Dati"),
                        t.th(null, "Stato"),
                        t.th(null, "Storico"),
                        t.th(null, "Callback del partner"),
                        t.th({ className: "min-width" }),
                    ),
                ),
                t.tbody(
                    null,
                    d.requests.map((r) => {
                        return t.tr(
                            null,
                            t.td(null, userCell(r.user)),
                            t.td(null, SCOPES[r.scope] || r.scope),
                            t.td(null, stateLabel(r.state, r.unclosed)),
                            t.td(null, historyList(r)),
                            t.td({ className: "mensa-exapps-callback" }, r.callback || t.span({ className: "txt-hint" }, "—")),
                            t.td({ className: "min-width" }, recordLink("ex_export_requests", r.id)),
                        );
                    }),
                ),
            ),
        ),
        d.requests_total > d.requests.length
            ? t.p(
                { className: "txt-hint txt-sm m-t-5" },
                `Mostrate le ${d.requests.length} più recenti su ${d.requests_total}: `,
                t.a({ href: filterHref("ex_export_requests", `ex_app = "${d.app.id}"`) }, "tutte nella collection"),
                ".",
            )
            : null,
    );
}

function historyList(r) {
    return t.ol(
        { className: "mensa-exapps-history" },
        r.history.map((h) => {
            return t.li(
                { className: `step-${h.kind}` },
                t.span({ className: "txt" }, HISTORY[h.kind] || h.kind),
                t.small({ className: "txt-hint" }, mensa.formatDate(h.at)),
            );
        }),
    );
}
