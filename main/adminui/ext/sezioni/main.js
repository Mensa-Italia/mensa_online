// Pagina "Sezioni": le sedi regionali (local_offices) con soci, admin,
// classifica, movimenti del registro, eventi e statistiche. Sola lettura,
// tranne il ricalcolo delle statistiche (lo stesso del cron). Dati da
// /api/admin/offices (main/adminui/offices.go); helper in window.mensa
// (ext/common/main.js).

mensa.loadCss("sezioni");
mensa.addHeaderLink({ href: "#/sezioni", icon: "ri-map-pin-line", label: "Sezioni", order: 35 });

app.routes.superuserOnly("#/sezioni", (route) => pageOffices(route));
app.routes.superuserOnly("#/sezioni/{id}", (route) => pageOffices(route));

// -------------------------------------------------------------------

// L'elenco resta in memoria tra una sezione e l'altra: la sidebar non
// lampeggia a ogni click, e si ricarica comunque in background.
let officesCache = null;
let officesLastTab = "overview";
let officesSort = "name";

const OFFICE_TABS = [
    { id: "overview", label: "Panoramica", icon: "ri-dashboard-line" },
    { id: "people", label: "Persone", icon: "ri-team-line" },
    { id: "members", label: "Soci", icon: "ri-user-follow-line" },
    { id: "events", label: "Eventi", icon: "ri-calendar-event-line" },
    { id: "stats", label: "Statistiche", icon: "ri-bar-chart-2-line" },
    { id: "links", label: "Link", icon: "ri-links-line" },
];

// Etichette dei movimenti, come nell'export dell'area segreteria
// (main/api/cs/local_office_export.go).
const CHANGE_KINDS = {
    joined: { label: "Nuovo socio", cls: "success" },
    moved_in: { label: "Arrivato da altra regione", cls: "info" },
    left: { label: "Non rinnovato", cls: "danger" },
    moved_out: { label: "Trasferito in altra regione", cls: "warning" },
};

const OFFICE_SORTS = {
    name: (a, b) => a.name.localeCompare(b.name, "it"),
    members: (a, b) => b.members_active - a.members_active,
    ranking: (a, b) => (a.ranking?.position || 999) - (b.ranking?.position || 999),
    changes: (a, b) => (b.last_change || "").localeCompare(a.last_change || ""),
    warnings: (a, b) => b.warnings.length - a.warnings.length,
};

function num(n) {
    return Number(n || 0).toLocaleString("it-IT");
}

function recordHref(collection, id) {
    return `#/collections?collection=${encodeURIComponent(collection)}&record=${encodeURIComponent(id)}`;
}

function recordLink(collection, id, label = "record") {
    return t.a(
        {
            href: recordHref(collection, id),
            className: "mensa-record-link txt-hint",
            title: `Apri in ${collection}`,
        },
        t.i({ className: "ri-database-2-line", ariaHidden: true }),
        t.span({ className: "txt" }, label),
    );
}

function userLink(id, name) {
    if (!id) {
        return t.span({ className: "txt-hint" }, "—");
    }
    return t.a({ href: "#/utenti/" + encodeURIComponent(id), title: "Tessera " + id }, name || id);
}

function changeLabel(kind) {
    const k = CHANGE_KINDS[kind] || { label: kind, cls: "" };
    return t.span({ className: `label sm ${k.cls}` }, k.label);
}

// "▲ 2" se la posizione e` salita rispetto all'ultimo snapshot giornaliero.
function rankDelta(r) {
    if (!r || !r.previous_position || !r.position) {
        return null;
    }
    const d = r.previous_position - r.position;
    if (d == 0) {
        return t.span({ className: "mensa-delta txt-hint", title: "Stessa posizione di ieri" }, "=");
    }
    return t.span(
        {
            className: `mensa-delta ${d > 0 ? "up" : "down"}`,
            title: `Ieri ${r.previous_position}ª (${num(r.previous_score)} punti)`,
        },
        (d > 0 ? "▲ " : "▼ ") + Math.abs(d),
    );
}

function pageOffices(route) {
    const officeId = route?.params?.id || "";
    const uid = "mensa_offices_" + app.utils.randomString();

    app.store.title = "Sezioni";

    const data = store({
        list: officesCache?.offices || [],
        rankingTotal: officesCache?.ranking_total || 0,
        statsComputedAt: officesCache?.stats_computed_at || "",
        statsSeason: officesCache?.stats_season || "",
        isLoadingList: false,
        search: "",
        sort: officesSort,

        detail: null,
        isLoadingDetail: false,
        tab: officesLastTab,
        changesFilter: "",

        exportKind: "new",
        exportFrom: "",
        exportTo: "",
        isExporting: false,

        isRefreshingStats: false,
        errorMsg: "",

        get filtered() {
            const q = data.search.trim().toLowerCase();
            let list = data.list;
            if (q) {
                list = list.filter((o) => {
                    return [o.name, o.region, o.region_key, o.slug, o.id, ...o.officers.map((p) => p.name)]
                        .some((v) => (v || "").toLowerCase().includes(q));
                });
            }
            return [...list].sort(OFFICE_SORTS[data.sort] || OFFICE_SORTS.name);
        },
    });

    async function loadList() {
        data.isLoadingList = true;
        try {
            const res = await mensa.api("/offices", { requestKey: uid + "list" });
            officesCache = res;
            data.list = res.offices || [];
            data.rankingTotal = res.ranking_total || 0;
            data.statsComputedAt = res.stats_computed_at || "";
            data.statsSeason = res.stats_season || "";
            data.isLoadingList = false;
        } catch (err) {
            if (!err?.isAbort) {
                data.isLoadingList = false;
                data.errorMsg = mensa.errMessage(err, "Impossibile caricare le sezioni.");
            }
        }
    }

    async function loadDetail() {
        if (!officeId) {
            return;
        }
        data.isLoadingDetail = true;
        try {
            const res = await mensa.api("/offices/" + encodeURIComponent(officeId), { requestKey: uid + "detail" });
            data.detail = res;
            app.store.title = res.name || "Sezione";
            data.isLoadingDetail = false;
        } catch (err) {
            if (!err?.isAbort) {
                data.isLoadingDetail = false;
                data.errorMsg = mensa.errMessage(err, "Sezione non trovata.");
            }
        }
    }

    function reload() {
        data.errorMsg = "";
        loadList();
        loadDetail();
    }

    function refreshStatsWithConfirm() {
        if (data.isRefreshingStats) {
            return;
        }
        app.modals.confirm(
            t.div(
                { className: "txt-center" },
                t.h6(null, "Ricalcolare le statistiche di tutte le sezioni?"),
                t.p(
                    { className: "txt-hint" },
                    "È lo stesso calcolo che parte ogni quarto d'ora dopo le classifiche (officestats): riscrive "
                        + "local_office_stats, local_office_stats_monthly e le cifre dell'associazione. "
                        + "Non tocca le classifiche e non manda notifiche.",
                ),
            ),
            refreshStats,
            null,
            { yesButton: "Ricalcola", noButton: "Annulla" },
        );
    }

    async function refreshStats() {
        data.isRefreshingStats = true;
        data.errorMsg = "";
        try {
            const res = await mensa.api("/offices/refresh-stats", { method: "POST" });
            data.isRefreshingStats = false;
            app.toasts.success?.(`Statistiche ricalcolate in ${res.took}.`);
            reload();
        } catch (err) {
            data.isRefreshingStats = false;
            data.errorMsg = mensa.errMessage(err, "Ricalcolo non riuscito.");
        }
    }

    // L'export e` quello dell'area segreteria dell'app
    // (GET /api/cs/local-office/{id}/members-export): un .xlsx, che un
    // superuser puo` scaricare per qualunque sezione e con tutte le uscite.
    async function downloadExport() {
        if (!officeId || data.isExporting) {
            return;
        }
        data.isExporting = true;
        data.errorMsg = "";
        const params = new URLSearchParams({ kind: data.exportKind });
        if (data.exportKind != "active") {
            if (data.exportFrom) {
                params.set("from", data.exportFrom);
            }
            if (data.exportTo) {
                params.set("to", data.exportTo);
            }
        }
        try {
            const res = await fetch(
                app.pb.buildURL(`/api/cs/local-office/${encodeURIComponent(officeId)}/members-export?${params}`),
                { headers: { Authorization: app.pb.authStore.token } },
            );
            if (!res.ok) {
                let msg = "Export non riuscito.";
                try {
                    msg = (await res.json())?.message || msg;
                } catch (_) {
                    // corpo non JSON: resta il messaggio generico
                }
                throw new Error(msg);
            }
            const blob = await res.blob();
            const m = (res.headers.get("Content-Disposition") || "").match(/filename="([^"]+)"/);
            const url = URL.createObjectURL(blob);
            const a = t.a({ href: url, download: m ? m[1] : `soci-${officeId}.xlsx` });
            document.body.appendChild(a);
            a.click();
            a.remove();
            setTimeout(() => URL.revokeObjectURL(url), 10000);
            data.isExporting = false;
        } catch (err) {
            data.isExporting = false;
            data.errorMsg = mensa.errMessage(err, "Export non riuscito.");
        }
    }

    loadList();
    loadDetail();

    const searchInput = mensa.debounce((v) => (data.search = v), 150);

    return t.div(
        {
            pbEvent: "pageMensaOffices",
            className: "page page-mensa-offices",
            onunmount: () => {
                searchInput.cancel();
                app.pb.cancelRequest(uid + "list");
                app.pb.cancelRequest(uid + "detail");
            },
        },
        officesSidebar(data, officeId, searchInput),
        t.div(
            { className: "page-content full-height" },
            t.header(
                { className: "page-header" },
                t.nav(
                    { className: "breadcrumbs" },
                    t.a({ className: "breadcrumb-item", href: "#/sezioni" }, "Sezioni"),
                    () => {
                        if (officeId) {
                            return t.div({ className: "breadcrumb-item" }, () => data.detail?.name || officeId);
                        }
                    },
                ),
                app.components.refreshButton({ tooltip: "Ricarica", onclick: reload }),
                t.div(
                    { className: "page-header-primary-btns" },
                    t.button(
                        {
                            type: "button",
                            className: () => `btn outline expanded-lg ${data.isRefreshingStats ? "loading" : ""}`,
                            disabled: () => data.isRefreshingStats,
                            onclick: refreshStatsWithConfirm,
                        },
                        t.i({ className: "ri-calculator-line", ariaHidden: true }),
                        t.span({ className: "txt" }, "Ricalcola statistiche"),
                    ),
                ),
            ),
            t.div(
                { className: "wrapper m-b-base" },
                t.div(
                    { hidden: () => !data.errorMsg, className: "alert danger m-b-sm" },
                    t.p(null, () => data.errorMsg),
                ),
                () => {
                    if (!officeId) {
                        return officesOverview(data);
                    }
                    if (data.isLoadingDetail && !data.detail) {
                        return t.div({ className: "block txt-center m-t-base" }, t.span({ className: "loader lg" }));
                    }
                    if (data.detail) {
                        return officeDetail(data.detail, data, { ondownload: downloadExport });
                    }
                },
            ),
        ),
    );
}

// -------------------------------------------------------------------
// Sidebar

function officesSidebar(data, activeId, onsearch) {
    return app.components.pageSidebar(
        { className: "mensa-offices-sidebar", widthHistoryKey: "mensaOfficesSidebarWidth" },
        t.div(
            { className: "sidebar-search" },
            t.div(
                { className: "fields" },
                t.div(
                    { className: "field" },
                    t.input({
                        className: "p-r-5",
                        type: "text",
                        placeholder: "Cerca sezione, regione, segretario…",
                        oninput: (e) => onsearch(e.target.value),
                    }),
                ),
            ),
        ),
        () => {
            if (data.isLoadingList && !data.list.length) {
                return t.div({ className: "sidebar-content txt-center" }, t.span({ className: "loader sm" }));
            }
        },
        t.nav(
            { className: "sidebar-content scrollable" },
            t.details(
                { className: "nav-group", open: true },
                t.summary(
                    { tabIndex: -1, onfocusout: () => false, onclick: () => false, onkeyup: () => false },
                    () => `Sezioni (${data.filtered.length})`,
                ),
                () => {
                    if (!data.isLoadingList && !data.filtered.length) {
                        return t.span({ className: "txt-hint p-5" }, "Nessuna sezione trovata.");
                    }
                    return data.filtered.map((o) => {
                        return t.a(
                            {
                                href: "#/sezioni/" + o.id,
                                className: `nav-item ${o.id == activeId ? "active" : ""}`,
                                title: o.region,
                            },
                            t.span(
                                { className: "mensa-office-item" },
                                t.span({ className: "txt txt-ellipsis" }, o.name || o.id),
                                t.small(
                                    { className: "txt-hint" },
                                    `${num(o.members_active)} soci`
                                        + (o.ranking ? ` · ${o.ranking.position}ª` : ""),
                                ),
                            ),
                            o.warnings.length
                                ? t.i({
                                    className: "ri-error-warning-line mensa-warn-icon",
                                    ariaDescription: app.attrs.tooltip(o.warnings.join("\n"), "right"),
                                })
                                : null,
                        );
                    });
                },
            ),
        ),
    );
}

// -------------------------------------------------------------------
// Elenco

function sortTh(data, key, label, extraClass = "") {
    return t.th(
        {
            className: () => `sort-handle ${extraClass} ${data.sort == key ? (key == "name" ? "asc" : "desc") : ""}`,
            onclick: () => {
                data.sort = key;
                officesSort = key;
            },
        },
        label,
    );
}

function officesOverview(data) {
    return t.div(
        { className: "mensa-offices-overview" },
        t.div(
            { className: "flex m-b-sm mensa-overview-head" },
            t.p(
                { className: "txt-hint txt-sm m-r-auto" },
                () => {
                    const parts = [`${data.list.length} sezioni`];
                    if (data.statsComputedAt) {
                        parts.push(`statistiche ${data.statsSeason} aggiornate il ${mensa.formatDate(data.statsComputedAt)}`);
                    }
                    if (data.rankingTotal) {
                        parts.push(`${data.rankingTotal} in classifica regioni`);
                    }
                    return parts.join(" · ");
                },
            ),
            t.span({ className: "txt-hint txt-sm" }, "Clic sull'intestazione per ordinare"),
        ),
        t.div(
            { className: "mensa-table-wrap" },
            t.table(
                { className: "mensa-offices-table" },
                t.thead(
                    null,
                    t.tr(
                        null,
                        sortTh(data, "name", "Sezione"),
                        sortTh(data, "members", "Soci attivi", "txt-right"),
                        t.th({ className: "txt-right", title: "Nuovi negli ultimi 7 / 30 giorni" }, "Nuovi 7g / 30g"),
                        t.th({ className: "txt-right", title: "Usciti negli ultimi 30 giorni" }, "Usciti 30g"),
                        t.th(null, "Segretario"),
                        t.th({ className: "txt-right", title: "Admin (segretari e co-segretari) / assistenti al test" }, "Admin / Ass."),
                        sortTh(data, "ranking", "Classifica"),
                        sortTh(data, "changes", "Ultimo movimento"),
                        sortTh(data, "warnings", "Avvisi"),
                    ),
                ),
                t.tbody(
                    null,
                    () => {
                        if (!data.filtered.length) {
                            return t.tr(
                                null,
                                t.td(
                                    { colSpan: 9, className: "txt-center txt-hint" },
                                    data.isLoadingList ? t.span({ className: "loader sm" }) : "Nessuna sezione.",
                                ),
                            );
                        }
                        return data.filtered.map((o) => officeRow(o, data.rankingTotal));
                    },
                ),
            ),
        ),
    );
}

function officeRow(o, rankingTotal) {
    const go = () => (window.location.hash = "#/sezioni/" + o.id);
    return t.tr(
        {
            className: "handle",
            tabIndex: 0,
            onclick: (e) => {
                if (!e.target.closest("a")) {
                    go();
                }
            },
            onkeydown: (e) => {
                if (e.key == "Enter") {
                    go();
                }
            },
        },
        t.td(
            null,
            t.a({ href: "#/sezioni/" + o.id, className: "txt-bold" }, o.name || o.id),
            t.div({ className: "txt-hint txt-sm" }, o.region_key && o.region_key != o.name ? o.region_key : o.region),
        ),
        t.td(
            { className: "txt-right" },
            o.has_stats ? num(o.members_active) : t.span({ title: "Dal registro: statistiche non calcolate" }, num(o.members_active) + "*"),
        ),
        t.td({ className: "txt-right" }, `${num(o.members_new_7d)} / ${num(o.members_new_30d)}`),
        t.td({ className: "txt-right" }, num(o.members_left_30d)),
        t.td(
            null,
            o.officers.length
                ? o.officers.flatMap((p, i) => [i ? ", " : "", userLink(p.id, p.name)])
                : t.span({ className: "label sm warning" }, "Nessuno"),
        ),
        t.td({ className: "txt-right" }, `${o.admins} / ${o.assistants}`),
        t.td(
            null,
            o.ranking
                ? t.span(
                    { className: "mensa-rank" },
                    t.strong(null, `${o.ranking.position}ª`),
                    t.span({ className: "txt-hint" }, rankingTotal ? ` / ${rankingTotal}` : ""),
                    t.span({ className: "txt-hint" }, ` · ${num(o.ranking.score)} pt`),
                    rankDelta(o.ranking),
                )
                : t.span({ className: "txt-hint" }, "—"),
        ),
        t.td(
            null,
            o.last_change
                ? t.span(
                    { className: "mensa-last-change" },
                    t.span(null, mensa.formatDay(o.last_change)),
                    changeLabel(o.last_change_kind),
                )
                : t.span({ className: "txt-hint" }, "—"),
        ),
        t.td(
            null,
            o.warnings.length
                ? t.span(
                    {
                        className: "label sm warning",
                        ariaDescription: app.attrs.tooltip(o.warnings.join("\n"), "left"),
                    },
                    t.i({ className: "ri-error-warning-line", ariaHidden: true }),
                    String(o.warnings.length),
                )
                : t.span({ className: "txt-hint" }, "—"),
        ),
    );
}

// -------------------------------------------------------------------
// Scheda sezione

function officeDetail(d, data, handlers) {
    return t.div(
        { className: "mensa-office-detail" },
        officeHead(d),
        d.warnings.length
            ? t.div(
                { className: "alert warning m-b-sm" },
                t.ul({ className: "mensa-warnings" }, d.warnings.map((w) => t.li(null, w))),
            )
            : null,
        t.div(
            { className: "tabs-header m-b-sm" },
            OFFICE_TABS.map((tab) => {
                return t.button(
                    {
                        type: "button",
                        className: () => `tab-item ${data.tab == tab.id ? "active" : ""}`,
                        onclick: () => {
                            data.tab = tab.id;
                            officesLastTab = tab.id;
                        },
                    },
                    t.i({ className: tab.icon, ariaHidden: true }),
                    t.span({ className: "txt" }, tab.label + tabCount(d, tab.id)),
                );
            }),
        ),
        () => {
            switch (data.tab) {
                case "people":
                    return tabPeople(d);
                case "members":
                    return tabMembers(d, data, handlers);
                case "events":
                    return tabEvents(d);
                case "stats":
                    return tabStats(d);
                case "links":
                    return tabLinks(d);
                default:
                    return tabOverview(d);
            }
        },
    );
}

function tabCount(d, tab) {
    const n = {
        people: d.admin_list.length + d.assistant_list.length,
        members: d.changes.length,
        events: d.events.length,
        links: d.linktree.length,
    }[tab];
    return n ? ` (${n})` : "";
}

function officeHead(d) {
    return t.div(
        { className: "mensa-office-head m-b-sm" },
        d.image
            ? t.img({ className: "mensa-office-logo", src: d.image, alt: "Logo " + d.name })
            : t.div({ className: "mensa-office-logo empty" }, t.i({ className: "ri-map-pin-line", ariaHidden: true })),
        t.div(
            { className: "flex-fill" },
            t.h5(null, d.name),
            t.div(
                { className: "txt-hint txt-sm mensa-office-meta" },
                t.span(null, "Regione: ", t.strong(null, d.region || "—")),
                t.span(null, "Chiave: ", t.code(null, d.region_key || "—")),
                d.slug ? t.span(null, "Slug: ", t.code(null, d.slug)) : null,
                recordLink("local_offices", d.id),
            ),
        ),
    );
}

function kpi(label, value, help) {
    return t.div(
        { className: "mensa-kpi", title: help || "" },
        t.div({ className: "mensa-kpi-value" }, value),
        t.div({ className: "mensa-kpi-label" }, label),
    );
}

function tabOverview(d) {
    const s = d.stats;
    const lb = d.leaderboard;
    return t.div(
        { className: "mensa-tab" },
        s
            ? t.div(
                { className: "mensa-kpis" },
                kpi("Soci attivi", num(s.members_active), "Registro soci, regione accorpata"),
                kpi("Nuovi 7 giorni", num(s.members_new_7d), "Nuovi soci e arrivati da altre regioni"),
                kpi("Nuovi 30 giorni", num(s.members_new_30d)),
                kpi("Usciti 30 giorni", num(s.members_left_30d), "Non rinnovati e trasferiti"),
                kpi("Eventi in stagione", num(s.events_season), "Della sezione o con indirizzo in regione"),
                kpi("Eventi in arrivo", num(s.events_upcoming)),
                kpi("Presenze in stagione", num(s.attendance_season), "Timbratori come nelle classifiche"),
                kpi("Convenzioni attive", num(s.deals_active), "Locali, con indirizzo in regione"),
            )
            : t.div(
                { className: "alert info m-b-sm" },
                t.p(null, `Statistiche non ancora calcolate: dal registro risultano ${num(d.members_active)} soci attivi. Usa "Ricalcola statistiche".`),
            ),
        s
            ? t.p({ className: "txt-hint txt-sm m-t-5" }, `Stagione ${s.season}, calcolate il ${mensa.formatDate(s.computed_at)}.`)
            : null,
        t.div(
            { className: "mensa-overview-grid m-t-base" },
            t.div(
                { className: "mensa-card" },
                t.h6({ className: "m-b-sm" }, "Classifica regioni"),
                lb
                    ? t.div(
                        null,
                        t.div(
                            { className: "mensa-rank-big" },
                            t.strong(null, `${lb.position}ª`),
                            t.span({ className: "txt-hint" }, ` su ${lb.total}`),
                            t.span(null, ` · ${num(lb.score)} punti`),
                            rankDelta(lb),
                        ),
                        rankNeighbours(d),
                    )
                    : t.p({ className: "txt-hint" }, "Non in classifica (la classifica si ricalcola ogni quarto d'ora)."),
            ),
            t.div(
                { className: "mensa-card" },
                t.h6({ className: "m-b-sm" }, "Segreteria"),
                d.admin_list.length
                    ? t.ul(
                        { className: "mensa-plain-list" },
                        d.admin_list.map((p) => {
                            return t.li(
                                null,
                                userLink(p.id, p.name),
                                " ",
                                t.span({ className: `label sm ${p.is_officer ? "success" : ""}` }, p.is_officer ? "Segretario" : "Co-segretario"),
                                p.is_active ? null : t.span({ className: "label sm danger m-l-5" }, "Non attivo"),
                            );
                        }),
                    )
                    : t.p({ className: "txt-hint" }, "Nessun admin."),
                t.p(
                    { className: "txt-hint txt-sm m-t-sm" },
                    `${d.assistant_list.length} assistenti al test · ${d.upcoming_tests} test in programma · ${d.links} link attivi`,
                ),
            ),
        ),
        d.bio
            ? t.div({ className: "mensa-card m-t-base" }, t.h6({ className: "m-b-5" }, "Presentazione (bio)"), t.p({ className: "mensa-pre" }, d.bio))
            : null,
        t.p(
            { className: "txt-hint txt-sm m-t-sm" },
            `ID ${d.id} · creata il ${mensa.formatDay(d.created)} · modificata il ${mensa.formatDate(d.updated)}`,
        ),
    );
}

function rankNeighbours(d) {
    if (!d.neighbours.length) {
        return null;
    }
    return t.table(
        { className: "mensa-mini-table m-t-sm" },
        t.tbody(
            null,
            d.neighbours.map((n) => {
                return t.tr(
                    { className: n.id == d.id ? "mensa-current" : "" },
                    t.td({ className: "min-width" }, `${n.position}ª`),
                    t.td(null, n.id == d.id ? t.strong(null, n.name) : t.a({ href: "#/sezioni/" + n.id }, n.name)),
                    t.td({ className: "txt-right" }, num(n.score) + " pt"),
                );
            }),
        ),
    );
}

// -------------------------------------------------------------------
// Persone

function syncNotice() {
    return t.div(
        { className: "alert info m-b-sm" },
        t.p(
            null,
            "Segretari, co-segretari e assistenti al test arrivano dalla pagina referenti di mensa.it "
                + "(gruppi-locali-referenti): li sincronizza ogni notte il cron delle 03:01 UTC (tools/localofficesync), "
                + "che collega le persone tramite l'alias @mensa.it del registro soci. "
                + "Un'aggiunta o una rimozione fatta a mano qui verrebbe annullata al giro successivo: "
                + "le correzioni vanno fatte alla fonte. Chi non ha alias_mail nel registro non viene collegato.",
        ),
    );
}

function personTable(people, opts = {}) {
    if (!people.length) {
        return t.p({ className: "txt-hint m-b-base" }, opts.empty || "Nessuno.");
    }
    return t.div(
        { className: "mensa-table-wrap m-b-base" },
        t.table(
            null,
            t.thead(
                null,
                t.tr(
                    null,
                    t.th(null, "Nome"),
                    t.th(null, "Tessera"),
                    opts.roles ? t.th(null, "Ruolo") : null,
                    t.th(null, "Alias @mensa.it"),
                    t.th(null, "Stato"),
                    t.th({ className: "min-width" }, ""),
                ),
            ),
            t.tbody(
                null,
                people.map((p) => {
                    return t.tr(
                        null,
                        t.td(null, userLink(p.id, p.name || "(senza nome)")),
                        t.td(null, t.code(null, p.id)),
                        opts.roles
                            ? t.td(
                                null,
                                t.span({ className: `label sm ${p.is_officer ? "success" : ""}` }, p.is_officer ? "Segretario" : "Co-segretario"),
                            )
                            : null,
                        t.td(
                            null,
                            p.email
                                ? t.span({ className: "mensa-inline" }, t.span(null, p.email), app.components.copyButton(p.email))
                                : t.span({ className: "txt-hint" }, "—"),
                        ),
                        t.td(
                            null,
                            !p.in_registry
                                ? t.span({ className: "label sm danger" }, "Non nel registro")
                                : p.is_active
                                ? t.span({ className: "label sm success" }, "Attivo")
                                : t.span({ className: "label sm danger" }, "Non attivo"),
                            " ",
                            p.has_app ? t.span({ className: "label sm", title: "Ha un account nell'app (users)" }, "App") : null,
                        ),
                        t.td({ className: "min-width" }, opts.collection && p.record_id ? recordLink(opts.collection, p.record_id) : null),
                    );
                }),
            ),
        ),
    );
}

function tabPeople(d) {
    return t.div(
        { className: "mensa-tab" },
        syncNotice(),
        t.h6({ className: "m-b-sm" }, "Amministratori"),
        personTable(d.admin_list, { roles: true, collection: "local_offices_admins", empty: "Nessun admin collegato." }),
        t.h6({ className: "m-b-sm" }, "Assistenti al test"),
        personTable(d.assistant_list, { collection: "local_offices_test_assistants", empty: "Nessun assistente collegato." }),
        t.h6({ className: "m-b-sm" }, "Date dei test"),
        t.p(
            { className: "txt-hint txt-sm m-b-sm" },
            "Le inseriscono gli admin della sezione dall'app. In programma e quelle dell'ultimo anno.",
        ),
        testDatesTable(d.test_dates),
    );
}

function testDatesTable(dates) {
    if (!dates.length) {
        return t.p({ className: "txt-hint" }, "Nessuna data.");
    }
    const now = new Date();
    return t.div(
        { className: "mensa-table-wrap" },
        t.table(
            null,
            t.thead(
                null,
                t.tr(
                    null,
                    t.th(null, "Data"),
                    t.th(null, "Luogo"),
                    t.th({ className: "txt-right" }, "Posti"),
                    t.th(null, "Assistenti"),
                    t.th(null, "Note"),
                    t.th({ className: "min-width" }, ""),
                ),
            ),
            t.tbody(
                null,
                dates.map((td) => {
                    const future = new Date(td.date.replace(" ", "T")) >= now;
                    return t.tr(
                        { className: future ? "" : "mensa-past" },
                        t.td(
                            null,
                            mensa.formatDate(td.date),
                            future ? t.span({ className: "label sm success m-l-5" }, "In programma") : null,
                        ),
                        t.td(null, td.location || "—"),
                        t.td({ className: "txt-right" }, td.max_participants ? num(td.max_participants) : "—"),
                        t.td(
                            null,
                            td.assistants.length
                                ? td.assistants.flatMap((p, i) => [i ? ", " : "", p.in_registry ? userLink(p.id, p.name) : t.span({ className: "txt-hint", title: "Non nel registro" }, p.id)])
                                : t.span({ className: "txt-hint" }, "—"),
                        ),
                        t.td({ className: "mensa-notes" }, td.notes || ""),
                        t.td({ className: "min-width" }, recordLink("local_offices_test_dates", td.id)),
                    );
                }),
            ),
        ),
    );
}

// -------------------------------------------------------------------
// Soci: movimenti, accoglienza, export

function tabMembers(d, data, handlers) {
    return t.div(
        { className: "mensa-tab" },
        t.div(
            { className: "flex m-b-sm mensa-wrap-row" },
            t.h6({ className: "m-r-auto" }, `Movimenti del registro (ultimi ${d.changes_days} giorni)`),
            t.div(
                { className: "mensa-chip-filter" },
                [["", "Tutti"], ["in", "Ingressi"], ["out", "Uscite"]].map(([v, label]) => {
                    return t.button(
                        {
                            type: "button",
                            className: () => `btn sm ${data.changesFilter == v ? "" : "transparent secondary"}`,
                            onclick: () => (data.changesFilter = v),
                        },
                        label,
                    );
                }),
            ),
        ),
        () => changesTable(d, data.changesFilter),
        t.p(
            { className: "txt-hint txt-sm m-t-5 m-b-base" },
            "Da members_registry_changes (tools/memberchanges): confronto del registro prima e dopo ogni sync con Area32. "
                + "Gli admin della sezione, dall'app, vedono le uscite solo degli ultimi 7 giorni.",
        ),
        exportBox(data, handlers),
        t.h6({ className: "m-t-base m-b-sm" }, "Messaggio di benvenuto ai nuovi soci"),
        welcomes(d),
    );
}

function changesTable(d, filter) {
    let rows = d.changes;
    if (filter == "in") {
        rows = rows.filter((c) => c.kind == "joined" || c.kind == "moved_in");
    } else if (filter == "out") {
        rows = rows.filter((c) => c.kind == "left" || c.kind == "moved_out");
    }
    if (!rows.length) {
        return t.p({ className: "txt-hint" }, "Nessun movimento nel periodo.");
    }
    return t.div(
        { className: "mensa-table-wrap mensa-scroll-y" },
        t.table(
            null,
            t.thead(
                { className: "sticky" },
                t.tr(
                    null,
                    t.th(null, "Giorno"),
                    t.th(null, "Movimento"),
                    t.th(null, "Socio"),
                    t.th(null, "Tessera"),
                    t.th(null, "Oggi"),
                    t.th({ className: "min-width" }, ""),
                ),
            ),
            t.tbody(
                null,
                rows.map((c) => {
                    return t.tr(
                        null,
                        t.td(null, mensa.formatDay(c.day)),
                        t.td(null, changeLabel(c.kind)),
                        t.td(null, userLink(c.member, c.name)),
                        t.td(null, t.code(null, c.member)),
                        t.td(
                            null,
                            c.is_active
                                ? t.span({ className: "label sm success" }, "Attivo")
                                : t.span({ className: "label sm" }, "Non attivo"),
                        ),
                        t.td({ className: "min-width" }, recordLink("members_registry_changes", c.id)),
                    );
                }),
            ),
        ),
    );
}

function exportBox(data, handlers) {
    return t.form(
        {
            className: "mensa-card mensa-export",
            inert: () => data.isExporting,
            onsubmit: (e) => {
                e.preventDefault();
                handlers.ondownload();
            },
        },
        t.h6({ className: "m-b-5" }, "Esporta soci (.xlsx)"),
        t.p(
            { className: "txt-hint txt-sm m-b-sm" },
            "Lo stesso file dell'area segreteria dell'app. Senza date: ultimi 30 giorni. Le mail sono gli alias @mensa.it.",
        ),
        t.div(
            { className: "mensa-export-fields" },
            t.div(
                { className: "field" },
                t.label({ htmlFor: "mensa-export-kind" }, "Elenco"),
                t.select(
                    {
                        id: "mensa-export-kind",
                        value: () => data.exportKind,
                        onchange: (e) => (data.exportKind = e.target.value),
                    },
                    t.option({ value: "new" }, "Nuovi soci e arrivati"),
                    t.option({ value: "left" }, "Usciti e trasferiti"),
                    t.option({ value: "active" }, "Tutti i soci attivi"),
                ),
            ),
            t.div(
                { className: "field", hidden: () => data.exportKind == "active" },
                t.label({ htmlFor: "mensa-export-from" }, "Dal"),
                t.input({
                    id: "mensa-export-from",
                    type: "date",
                    value: () => data.exportFrom,
                    onchange: (e) => (data.exportFrom = e.target.value),
                }),
            ),
            t.div(
                { className: "field", hidden: () => data.exportKind == "active" },
                t.label({ htmlFor: "mensa-export-to" }, "Al"),
                t.input({
                    id: "mensa-export-to",
                    type: "date",
                    value: () => data.exportTo,
                    onchange: (e) => (data.exportTo = e.target.value),
                }),
            ),
            t.button(
                {
                    type: "submit",
                    className: () => `btn outline ${data.isExporting ? "loading" : ""}`,
                    disabled: () => data.isExporting,
                },
                t.i({ className: "ri-file-excel-2-line", ariaHidden: true }),
                t.span({ className: "txt" }, "Scarica"),
            ),
        ),
    );
}

function welcomes(d) {
    if (!d.welcomes.length) {
        return t.p({ className: "txt-hint" }, "Nessun messaggio di benvenuto impostato.");
    }
    return d.welcomes.map((w) => {
        return t.details(
            { className: "mensa-card mensa-welcome m-b-sm" },
            t.summary(
                null,
                t.strong(null, w.subject || "(senza oggetto)"),
                t.span({ className: "txt-hint txt-sm m-l-5" }, "aggiornato il " + mensa.formatDate(w.updated)),
            ),
            w.plain_text
                ? t.p({ className: "mensa-pre m-t-sm" }, w.plain_text)
                : t.p({ className: "txt-hint m-t-sm" }, "Testo semplice vuoto."),
            t.p(
                { className: "txt-hint txt-sm m-t-5" },
                w.has_html ? "C'è anche una versione HTML (non mostrata qui). " : "",
                recordLink("local_offices_welcomes_new_members", w.id, "apri il record"),
            ),
        );
    });
}

// -------------------------------------------------------------------
// Eventi

function tabEvents(d) {
    return t.div(
        { className: "mensa-tab" },
        t.p(
            { className: "txt-hint txt-sm m-b-sm" },
            `Eventi della sezione o con l'indirizzo in regione (come li contano le statistiche): in arrivo e degli ultimi ${d.events_days} giorni.`,
        ),
        !d.events.length
            ? t.p({ className: "txt-hint" }, "Nessun evento nel periodo.")
            : t.div(
                { className: "mensa-table-wrap" },
                t.table(
                    null,
                    t.thead(
                        null,
                        t.tr(
                            null,
                            t.th(null, "Data"),
                            t.th(null, "Evento"),
                            t.th(null, "Tipo"),
                            t.th(null, "Luogo"),
                            t.th(null, "Organizzatore"),
                            t.th({ className: "txt-right", title: "Timbri presi sui timbri collegati all'evento" }, "Timbri"),
                            t.th({ className: "min-width" }, ""),
                        ),
                    ),
                    t.tbody(
                        null,
                        d.events.map((e) => {
                            const future = new Date(e.when_start.replace(" ", "T")) > new Date();
                            return t.tr(
                                { className: future ? "" : "mensa-past" },
                                t.td(null, mensa.formatDate(e.when_start)),
                                t.td(null, t.a({ href: "#/eventi/" + encodeURIComponent(e.id) }, e.name || e.id)),
                                t.td(
                                    null,
                                    t.span(
                                        { className: "mensa-labels" },
                                        t.span({ className: `label sm ${e.own ? "info" : ""}` }, e.own ? "Sezione" : "In regione"),
                                        e.is_national ? t.span({ className: "label sm danger" }, "Nazionale") : null,
                                        e.is_spot ? t.span({ className: "label sm" }, "Spot") : null,
                                        future ? t.span({ className: "label sm success" }, "In arrivo") : null,
                                    ),
                                ),
                                t.td(null, [e.place, e.state].filter(Boolean).join(" · ") || t.span({ className: "txt-hint" }, "—")),
                                t.td(null, userLink(e.owner, e.owner_name)),
                                t.td({ className: "txt-right" }, num(e.stamps)),
                                t.td({ className: "min-width" }, recordLink("events", e.id)),
                            );
                        }),
                    ),
                ),
            ),
    );
}

// -------------------------------------------------------------------
// Statistiche e classifica

function tabStats(d) {
    const lb = d.leaderboard;
    const maxActive = Math.max(1, ...d.monthly.map((m) => m.members_active));
    return t.div(
        { className: "mensa-tab" },
        t.h6({ className: "m-b-sm" }, "Mese per mese"),
        !d.monthly.length
            ? t.p({ className: "txt-hint m-b-base" }, "Nessuna riga in local_office_stats_monthly.")
            : t.div(
                { className: "mensa-table-wrap m-b-base" },
                t.table(
                    null,
                    t.thead(
                        null,
                        t.tr(
                            null,
                            t.th(null, "Mese"),
                            t.th(null, "Stagione"),
                            t.th(null, "Soci a fine mese"),
                            t.th({ className: "txt-right" }, "Nuovi"),
                            t.th({ className: "txt-right" }, "Usciti"),
                            t.th({ className: "txt-right" }, "Eventi"),
                            t.th({ className: "txt-right" }, "Presenze"),
                            t.th({ className: "txt-right" }, "Persone diverse"),
                        ),
                    ),
                    t.tbody(
                        null,
                        [...d.monthly].reverse().map((m) => {
                            return t.tr(
                                null,
                                t.td(null, monthLabel(m.month)),
                                t.td({ className: "txt-hint" }, m.season),
                                t.td(
                                    null,
                                    t.div(
                                        { className: "mensa-bar-cell" },
                                        t.span({ className: "mensa-bar", style: `width:${Math.round(100 * m.members_active / maxActive)}%` }),
                                        t.span({ className: "mensa-bar-value" }, num(m.members_active)),
                                    ),
                                ),
                                t.td({ className: "txt-right" }, m.members_new ? "+" + num(m.members_new) : "0"),
                                t.td({ className: "txt-right" }, m.members_left ? "−" + num(m.members_left) : "0"),
                                t.td({ className: "txt-right" }, num(m.events)),
                                t.td({ className: "txt-right" }, num(m.attendance)),
                                t.td({ className: "txt-right" }, num(m.distinct_attendees)),
                            );
                        }),
                    ),
                ),
            ),
        t.p(
            { className: "txt-hint txt-sm m-b-base" },
            "I soci a fine mese sono ricostruiti all'indietro dai movimenti: dove i movimenti mancano la curva resta piatta.",
        ),
        t.h6({ className: "m-b-sm" }, "Classifica regioni: come si arriva al punteggio"),
        lb
            ? t.div(
                null,
                t.div(
                    { className: "mensa-kpis" },
                    kpi("Posizione", `${lb.position}ª / ${lb.total}`),
                    kpi("Punteggio", num(lb.score), "Partecipazione × comunità + nazionali ospitati"),
                    kpi("Partecipazione", num(lb.participation), "Eventi non nazionali degli ultimi 12 mesi in regione"),
                    kpi("Comunità", lb.community_pct + "%", "Fattore comunità"),
                    kpi("Nazionali", `${num(lb.national_points)} pt · ${lb.national_events} ev.`, "Nazionali ospitati negli ultimi 24 mesi"),
                    kpi("Eventi (validi / tot.)", `${lb.events_scoring} / ${lb.events_total}`),
                    kpi("Timbratori", `${num(lb.distinct_attendees)} (${lb.reach_pct}%)`, "Persone diverse e quota sui soci della regione"),
                    kpi("Soci effettivi", `${num(lb.effective_attendees)} (${lb.core_pct}%)`, "(somma timbri)² / somma(timbri²)"),
                    kpi("Presenze", num(lb.attendance_total)),
                    kpi("Quota media", lb.avg_share_pct + "%", "Timbratori / soci della regione, in media sugli eventi"),
                ),
                d.secretaries.length
                    ? t.p(
                        { className: "txt-sm m-t-sm" },
                        "Classifica segretari: ",
                        d.secretaries.flatMap((s, i) => [i ? ", " : "", userLink(s.id, s.name), ` (${s.position}ª)`]),
                    )
                    : null,
            )
            : t.p({ className: "txt-hint" }, "La sezione non è in view_leaderboard_regioni."),
    );
}

function monthLabel(month) {
    const [y, m] = (month || "").split("-").map(Number);
    if (!y || !m) {
        return month;
    }
    return new Date(y, m - 1, 15).toLocaleDateString("it-IT", { month: "long", year: "numeric" });
}

// -------------------------------------------------------------------
// Link (linktree)

function tabLinks(d) {
    if (!d.linktree.length) {
        return t.p({ className: "txt-hint" }, "Nessun link.");
    }
    const children = {};
    const top = [];
    for (const l of d.linktree) {
        if (l.parent) {
            (children[l.parent] = children[l.parent] || []).push(l);
        } else {
            top.push(l);
        }
    }
    const known = new Set(d.linktree.map((l) => l.id));
    // un link con un parent che non c'e` piu` finisce in cima, non sparisce
    for (const parent in children) {
        if (!known.has(parent)) {
            top.push(...children[parent]);
        }
    }

    function item(l) {
        return t.li(
            { className: `mensa-link-item ${l.active ? "" : "inactive"}` },
            l.kind == "section"
                ? t.strong(null, l.title || "(sezione senza titolo)")
                : t.span(
                    { className: "mensa-inline" },
                    l.icon ? t.code({ className: "txt-hint" }, l.icon) : null,
                    t.span(null, l.title || "(senza titolo)"),
                    l.url
                        ? t.a({ href: l.url, target: "_blank", rel: "noopener noreferrer", className: "txt-hint txt-sm" }, l.url)
                        : null,
                ),
            l.active ? null : t.span({ className: "label sm m-l-5" }, "Disattivato"),
            recordLink("local_offices_links", l.id, ""),
            children[l.id]?.length ? t.ul(null, children[l.id].map(item)) : null,
        );
    }

    return t.div(
        { className: "mensa-tab" },
        t.p(
            { className: "txt-hint txt-sm m-b-sm" },
            "Il linktree della pagina della sezione nell'app, nell'ordine di sort_order. I disattivati non si vedono in app.",
        ),
        t.ul({ className: "mensa-linktree" }, top.map(item)),
    );
}
