// Pagina "Eventi": elenco con filtri e scheda di ogni evento con tutto quello
// che vi e` collegato (timbri e riscatti, programma e iscritti, ticket,
// organizzatore, sezione, luogo). Solo lettura: le modifiche si fanno dai
// record della collection o dalla pagina Timbri. Helper condivisi in
// window.mensa (ext/common/main.js); dati da /api/admin/events
// (main/adminui/events*.go).

mensa.loadCss("eventi");
mensa.addHeaderLink({ href: "#/eventi", icon: "ri-calendar-event-line", label: "Eventi", order: 30 });

app.routes.superuserOnly("#/eventi", (route) => pageEventsList(route));
app.routes.superuserOnly("#/eventi/{id}", (route) => pageEventDetail(route));

// -------------------------------------------------------------------
// Helper locali (candidati a ext/common se servono anche altrove)

// link al record nella dashboard di PocketBase
function evRecordURL(collection, id) {
    return `#/collections?collection=${encodeURIComponent(collection)}&record=${encodeURIComponent(id)}`;
}

function evRecordLink(collection, id, label = "Record") {
    return t.a(
        {
            href: evRecordURL(collection, id),
            className: "mensa-ev-reclink",
            title: `Apri il record in ${collection}`,
        },
        t.i({ className: "ri-database-2-line", ariaHidden: true }),
        t.span({ className: "txt" }, label),
    );
}

function evUserLink(id, name, email) {
    if (!id) {
        return t.span({ className: "txt-hint" }, "—");
    }
    return t.a({ href: "#/utenti/" + encodeURIComponent(id), title: email || id }, name || email || id);
}

function evExternalLink(href, label) {
    return t.a(
        { href, target: "_blank", rel: "noopener noreferrer", className: "mensa-ev-extlink" },
        t.span({ className: "txt" }, label || href),
        t.i({ className: "ri-external-link-line", ariaHidden: true }),
    );
}

function evParseDate(str) {
    if (!str) {
        return null;
    }
    const d = new Date(String(str).replace(" ", "T"));
    return isNaN(d) ? null : d;
}

// "13 dic 2026, 18:00 – 22:00" o "13 dic 2026, 18:00 – 15 dic 2026, 12:00"
function evFormatRange(start, end) {
    const s = evParseDate(start);
    const e = evParseDate(end);
    if (!s) {
        return end ? "fine " + mensa.formatDate(end) : "data non indicata";
    }
    if (!e || e.getTime() == s.getTime()) {
        return mensa.formatDate(start);
    }
    if (s.toDateString() == e.toDateString()) {
        return mensa.formatDate(start) + " – " + e.toLocaleTimeString("it-IT", { timeStyle: "short" });
    }
    return mensa.formatDate(start) + " – " + mensa.formatDate(end);
}

// "past" | "now" | "future"
function evTiming(start, end) {
    const now = Date.now();
    const s = evParseDate(start);
    const e = evParseDate(end) || s;
    if (e && e.getTime() < now) {
        return "past";
    }
    if (s && s.getTime() > now) {
        return "future";
    }
    return s ? "now" : "future";
}

const EV_TIMING_LABELS = {
    past: { label: "Concluso", className: "" },
    now: { label: "In corso", className: "success" },
    future: { label: "In programma", className: "info" },
};

// stati dei pagamenti Stripe (payments.status)
const EV_PAYMENT_STATUS = {
    succeeded: "riuscito",
    processing: "in elaborazione",
    canceled: "annullato",
    requires_action: "da completare",
    requires_capture: "da incassare",
    requires_confirmation: "da confermare",
    requires_payment_method: "senza metodo di pagamento",
};

const EV_INKS = { black: "nero", red: "rosso", gold: "oro", blue: "blu" };

function evMoney(n) {
    return Number(n || 0).toLocaleString("it-IT", { style: "currency", currency: "EUR" });
}

function evPlural(n, one, many) {
    return `${n} ${n == 1 ? one : many}`;
}

// Campi dell'elenco che finiscono nella query string (dell'API e dell'hash)
const EV_FILTER_KEYS = ["q", "period", "from", "to", "national", "spot", "public", "local_office", "region", "owner", "sort", "page"];

const EV_PERIODS = [
    { value: "future", label: "In corso e futuri" },
    { value: "past", label: "Passati" },
    { value: "range", label: "Intervallo di date" },
];

const EV_SORTS = [
    { value: "-when_start", label: "Data, dal più recente" },
    { value: "when_start", label: "Data, dal più vecchio" },
    { value: "-redemptions", label: "Più riscatti del timbro" },
];

const EV_TRISTATE = [
    { value: "true", label: "Sì" },
    { value: "false", label: "No" },
];

// -------------------------------------------------------------------
// Elenco

function pageEventsList(route) {
    const uid = "mensa_events_" + app.utils.randomString();
    const watchers = [];

    app.store.title = "Eventi";

    const initial = {};
    for (const k of EV_FILTER_KEYS) {
        initial[k] = route?.query?.[k]?.[0] || "";
    }
    if (!initial.sort) {
        initial.sort = "-when_start";
    }

    const data = store({
        f: initial,
        items: [],
        totalItems: 0,
        totalPages: 0,
        isLoading: false,
        errorMsg: "",
        localOffices: [],
        regions: [],

        get page() {
            return Math.max(1, parseInt(data.f.page, 10) || 1);
        },
        get hasFilters() {
            return EV_FILTER_KEYS.some((k) => k != "sort" && k != "page" && !!data.f[k]);
        },
    });

    function queryString() {
        const params = new URLSearchParams();
        for (const k of EV_FILTER_KEYS) {
            const v = data.f[k];
            if (!v) {
                continue;
            }
            if ((k == "from" || k == "to") && data.f.period != "range") {
                continue;
            }
            params.set(k, v);
        }
        return params;
    }

    async function load() {
        data.isLoading = true;
        data.errorMsg = "";
        const params = queryString();
        app.utils.replaceHashQueryParams(Object.fromEntries(EV_FILTER_KEYS.map((k) => [k, params.get(k) || ""])));
        try {
            const res = await mensa.api("/events?" + params.toString(), { requestKey: uid + "list" });
            data.items = res.items || [];
            data.totalItems = res.totalItems || 0;
            data.totalPages = res.totalPages || 0;
            data.isLoading = false;
        } catch (err) {
            if (!err?.isAbort) {
                data.isLoading = false;
                data.errorMsg = mensa.errMessage(err, "Impossibile caricare gli eventi.");
            }
        }
    }

    async function loadFilters() {
        try {
            const res = await mensa.api("/events/filters", { requestKey: uid + "filters" });
            data.localOffices = res.local_offices || [];
            data.regions = res.regions || [];
        } catch (err) {
            if (!err?.isAbort) {
                app.toasts.error?.(mensa.errMessage(err, "Impossibile caricare i filtri."));
            }
        }
    }

    const loadDebounced = mensa.debounce(load, 300);

    // set cambia un filtro e torna alla prima pagina
    function set(key, value, debounce = false) {
        data.f[key] = value || "";
        if (key != "page") {
            data.f.page = "";
        }
        if (debounce) {
            loadDebounced();
        } else {
            loadDebounced.cancel();
            load();
        }
    }

    function reset() {
        for (const k of EV_FILTER_KEYS) {
            data.f[k] = k == "sort" ? data.f.sort : "";
        }
        loadDebounced.cancel();
        load();
    }

    loadFilters();
    load();

    return t.div(
        {
            pbEvent: "pageMensaEvents",
            className: "page page-mensa-events",
            onunmount: () => {
                loadDebounced.cancel();
                app.pb.cancelRequest(uid + "list");
                app.pb.cancelRequest(uid + "filters");
                watchers.forEach((w) => w?.unwatch());
            },
        },
        t.div(
            { className: "page-content full-height" },
            t.header(
                { className: "page-header" },
                t.nav(
                    { className: "breadcrumbs" },
                    t.div({ className: "breadcrumb-item" }, "Eventi"),
                ),
                t.div(
                    { className: "inline-flex gap-5" },
                    t.button(
                        {
                            type: "button",
                            className: "btn sm circle transparent secondary",
                            ariaDescription: app.attrs.tooltip("Aggiorna"),
                            onclick: () => load(),
                        },
                        t.i({ className: "ri-refresh-line", ariaHidden: true }),
                    ),
                ),
            ),
            t.div(
                { className: "wrapper mensa-ev-wrapper m-b-base" },
                filtersBar(data, set, reset),
                t.div(
                    { hidden: () => !data.errorMsg, className: "alert danger m-b-sm" },
                    t.p(null, () => data.errorMsg),
                ),
                t.div(
                    { className: "mensa-ev-summary txt-hint txt-sm m-b-5" },
                    () => {
                        if (data.isLoading && !data.items.length) {
                            return "Caricamento…";
                        }
                        return evPlural(data.totalItems, "evento", "eventi")
                            + (data.totalPages > 1 ? ` · pagina ${data.page} di ${data.totalPages}` : "");
                    },
                    t.span({ className: "loader sm", hidden: () => !data.isLoading }),
                ),
                eventsTable(data, set),
                pagination(data, set),
            ),
        ),
    );
}

function filtersBar(data, set, reset) {
    const tristate = (key, label) => {
        return t.div(
            { className: "mensa-ev-f" },
            t.div(
                { className: "field" },
                t.label({ htmlFor: "mensa-ev-f-" + key }, label),
                app.components.select({
                    id: "mensa-ev-f-" + key,
                    placeholder: "Tutti",
                    options: EV_TRISTATE,
                    value: () => data.f[key],
                    onchange: (sel) => set(key, sel?.[0]?.value),
                }),
            ),
        );
    };

    return t.form(
        {
            className: "mensa-ev-filters m-b-sm",
            onsubmit: (e) => {
                e.preventDefault();
                set("q", data.f.q);
            },
        },
        t.div(
            { className: "mensa-ev-filters-grid" },
            t.div(
                { className: "mensa-ev-f-wide" },
                t.div(
                    { className: "field" },
                    t.label({ htmlFor: "mensa-ev-f-q" }, "Nome o id"),
                    t.input({
                        id: "mensa-ev-f-q",
                        type: "search",
                        autocomplete: "off",
                        placeholder: "Cerca evento…",
                        value: () => data.f.q,
                        oninput: (e) => set("q", e.target.value, true),
                    }),
                ),
            ),
            t.div(
                { className: "mensa-ev-f-wide" },
                t.div(
                    { className: "field" },
                    t.label({ htmlFor: "mensa-ev-f-period" }, "Periodo"),
                    app.components.select({
                        id: "mensa-ev-f-period",
                        placeholder: "Tutti",
                        options: EV_PERIODS,
                        value: () => data.f.period,
                        onchange: (sel) => set("period", sel?.[0]?.value),
                    }),
                ),
            ),
            () => {
                if (data.f.period != "range") {
                    return null;
                }
                return [
                    t.div(
                        { className: "mensa-ev-f" },
                        t.div(
                            { className: "field" },
                            t.label({ htmlFor: "mensa-ev-f-from" }, "Dal"),
                            t.input({
                                id: "mensa-ev-f-from",
                                type: "date",
                                value: () => data.f.from,
                                onchange: (e) => set("from", e.target.value),
                            }),
                        ),
                    ),
                    t.div(
                        { className: "mensa-ev-f" },
                        t.div(
                            { className: "field" },
                            t.label({ htmlFor: "mensa-ev-f-to" }, "Al"),
                            t.input({
                                id: "mensa-ev-f-to",
                                type: "date",
                                value: () => data.f.to,
                                onchange: (e) => set("to", e.target.value),
                            }),
                        ),
                    ),
                ];
            },
            t.div(
                { className: "mensa-ev-f-wide" },
                t.div(
                    { className: "field" },
                    t.label({ htmlFor: "mensa-ev-f-sort" }, "Ordine"),
                    app.components.select({
                        id: "mensa-ev-f-sort",
                        placeholder: EV_SORTS[0].label,
                        options: EV_SORTS,
                        value: () => data.f.sort || "-when_start",
                        onchange: (sel) => set("sort", sel?.[0]?.value || "-when_start"),
                    }),
                ),
            ),
            t.div(
                { className: "mensa-ev-f" },
                t.div(
                    { className: "field" },
                    t.label({ htmlFor: "mensa-ev-f-lo" }, "Sezione"),
                    app.components.select({
                        id: "mensa-ev-f-lo",
                        placeholder: "Tutte",
                        noItemsFoundText: "Nessuna sezione",
                        options: () => data.localOffices.map((lo) => ({ value: lo.id, label: lo.name || lo.id })),
                        value: () => data.f.local_office,
                        onchange: (sel) => set("local_office", sel?.[0]?.value),
                    }),
                ),
            ),
            t.div(
                { className: "mensa-ev-f" },
                t.div(
                    { className: "field" },
                    t.label({ htmlFor: "mensa-ev-f-region" }, "Regione"),
                    app.components.select({
                        id: "mensa-ev-f-region",
                        placeholder: "Tutte",
                        noItemsFoundText: "Nessuna regione",
                        options: () => data.regions.map((r) => ({ value: r, label: r })),
                        value: () => data.f.region,
                        onchange: (sel) => set("region", sel?.[0]?.value),
                    }),
                ),
            ),
            t.div(
                { className: "mensa-ev-f" },
                t.div(
                    { className: "field" },
                    t.label({ htmlFor: "mensa-ev-f-owner" }, "Organizzatore"),
                    t.input({
                        id: "mensa-ev-f-owner",
                        type: "search",
                        autocomplete: "off",
                        placeholder: "Nome, email o id…",
                        value: () => data.f.owner,
                        oninput: (e) => set("owner", e.target.value, true),
                    }),
                ),
            ),
            tristate("national", "Nazionale"),
            tristate("spot", "Spot"),
            tristate("public", "Pubblico"),
        ),
        t.div(
            { className: "flex m-t-5", hidden: () => !data.hasFilters },
            t.p(
                { className: "txt-hint txt-sm m-r-auto" },
                "La regione è quella della sezione o, se manca, dell'indirizzo dell'evento.",
            ),
            t.button(
                { type: "button", className: "btn sm transparent secondary", onclick: reset },
                t.i({ className: "ri-close-line", ariaHidden: true }),
                t.span({ className: "txt" }, "Azzera filtri"),
            ),
        ),
    );
}

function eventsTable(data, set) {
    return t.div(
        { className: "mensa-ev-table-wrapper" },
        t.table(
            { className: "mensa-ev-table" },
            t.thead(
                null,
                t.tr(
                    null,
                    t.th(
                        {
                            className: () => `sort-handle ${data.f.sort == "when_start" ? "asc" : data.f.sort == "-when_start" ? "desc" : ""}`,
                            tabIndex: 0,
                            title: "Ordina per data",
                            onclick: () => set("sort", data.f.sort == "-when_start" ? "when_start" : "-when_start"),
                        },
                        "Data",
                    ),
                    t.th(null, "Evento"),
                    t.th(null, "Sezione / luogo"),
                    t.th(null, "Organizzatore"),
                    t.th(
                        {
                            className: () => `sort-handle txt-right ${data.f.sort == "-redemptions" ? "desc" : ""}`,
                            tabIndex: 0,
                            title: "Ordina per riscatti",
                            onclick: () => set("sort", "-redemptions"),
                        },
                        "Riscatti",
                    ),
                    t.th({ className: "txt-right", title: "Iscrizioni al programma" }, "Iscritti"),
                    t.th({ className: "txt-right" }, "Ticket"),
                ),
            ),
            t.tbody(
                null,
                () => {
                    if (!data.items.length) {
                        return t.tr(
                            null,
                            t.td(
                                { colSpan: 99, className: "txt-center txt-hint p-10" },
                                data.isLoading ? t.span({ className: "loader sm" }) : "Nessun evento trovato.",
                            ),
                        );
                    }
                    return data.items.map((ev) => eventRow(ev));
                },
            ),
        ),
    );
}

function eventRow(ev) {
    const href = "#/eventi/" + ev.id;
    const timing = evTiming(ev.when_start, ev.when_end);
    const place = [ev.local_office_name, ev.position_name].filter(Boolean);
    return t.tr(
        {
            className: `mensa-ev-row timing-${timing}`,
            onclick: (e) => {
                // i link interni (organizzatore) funzionano da soli
                if (!e.target.closest("a")) {
                    window.location.hash = href;
                }
            },
        },
        t.td(
            { className: "mensa-ev-col-date" },
            t.div(null, mensa.formatDay(ev.when_start) || "—"),
            t.small({ className: "txt-hint" }, evParseDate(ev.when_start)?.toLocaleTimeString("it-IT", { timeStyle: "short" }) || ""),
        ),
        t.td(
            { className: "mensa-ev-col-name" },
            t.a({ href, className: "mensa-ev-name" }, ev.name || ev.id),
            t.div(
                { className: "mensa-ev-labels" },
                timing == "now" ? t.span({ className: "label sm success" }, "In corso") : null,
                ev.is_national ? t.span({ className: "label sm danger" }, "Nazionale") : null,
                ev.is_spot ? t.span({ className: "label sm warning" }, "Spot") : null,
                ev.is_public ? t.span({ className: "label sm info" }, "Pubblico") : null,
                ev.stamps == 0 && !ev.is_spot ? t.span({ className: "label sm", title: "Nessun timbro collegato" }, "Senza timbro") : null,
            ),
        ),
        t.td(
            { className: "mensa-ev-col-place" },
            t.div({ className: "txt-ellipsis" }, place[0] || t.span({ className: "txt-hint" }, "—")),
            t.small({ className: "txt-hint txt-ellipsis" }, [place[1] && place[1] != place[0] ? place[1] : "", ev.region].filter(Boolean).join(" · ")),
        ),
        t.td(
            { className: "mensa-ev-col-owner" },
            evUserLink(ev.owner_id, ev.owner_name, ev.owner_email),
        ),
        t.td(
            { className: "txt-right" },
            ev.stamps > 0
                ? t.strong(null, String(ev.redemptions))
                : t.span({ className: "txt-hint" }, "—"),
            ev.stamps > 1 ? t.small({ className: "txt-hint", title: "Timbri collegati" }, ` (${ev.stamps} timbri)`) : null,
        ),
        t.td({ className: "txt-right" }, ev.subscriptions ? String(ev.subscriptions) : t.span({ className: "txt-hint" }, "—")),
        t.td({ className: "txt-right" }, ev.tickets ? String(ev.tickets) : t.span({ className: "txt-hint" }, "—")),
    );
}

function pagination(data, set) {
    return t.div(
        { className: "mensa-ev-pagination m-t-sm", hidden: () => data.totalPages <= 1 },
        t.button(
            {
                type: "button",
                className: "btn sm outline",
                disabled: () => data.page <= 1 || data.isLoading,
                onclick: () => set("page", String(data.page - 1)),
            },
            t.i({ className: "ri-arrow-left-s-line", ariaHidden: true }),
            t.span({ className: "txt" }, "Precedenti"),
        ),
        t.span({ className: "txt-hint txt-sm" }, () => `Pagina ${data.page} di ${data.totalPages}`),
        t.button(
            {
                type: "button",
                className: "btn sm outline",
                disabled: () => data.page >= data.totalPages || data.isLoading,
                onclick: () => set("page", String(data.page + 1)),
            },
            t.span({ className: "txt" }, "Successivi"),
            t.i({ className: "ri-arrow-right-s-line", ariaHidden: true }),
        ),
    );
}

// -------------------------------------------------------------------
// Scheda evento

function pageEventDetail(route) {
    const eventId = route?.params?.id || "";
    const uid = "mensa_event_" + app.utils.randomString();

    app.store.title = "Evento";

    const data = store({
        ev: null,
        isLoading: true,
        errorMsg: "",
        redemptionSearch: "",
    });

    async function load() {
        data.isLoading = true;
        data.errorMsg = "";
        try {
            data.ev = await mensa.api("/events/" + encodeURIComponent(eventId), { requestKey: uid + "event" });
            app.store.title = data.ev.event.name || "Evento";
            data.isLoading = false;
        } catch (err) {
            if (!err?.isAbort) {
                data.isLoading = false;
                data.errorMsg = mensa.errMessage(err, "Evento non trovato.");
            }
        }
    }

    load();

    return t.div(
        {
            pbEvent: "pageMensaEvent",
            className: "page page-mensa-event",
            onunmount: () => app.pb.cancelRequest(uid + "event"),
        },
        t.div(
            { className: "page-content full-height" },
            t.header(
                { className: "page-header" },
                t.nav(
                    { className: "breadcrumbs" },
                    t.a({ className: "breadcrumb-item", href: "#/eventi" }, "Eventi"),
                    t.div({ className: "breadcrumb-item" }, () => data.ev?.event?.name || eventId),
                ),
                t.div(
                    { className: "inline-flex gap-5" },
                    t.button(
                        {
                            type: "button",
                            className: "btn sm circle transparent secondary",
                            ariaDescription: app.attrs.tooltip("Aggiorna"),
                            onclick: () => load(),
                        },
                        t.i({ className: "ri-refresh-line", ariaHidden: true }),
                    ),
                    t.a(
                        { className: "btn sm outline", href: evRecordURL("events", eventId) },
                        t.i({ className: "ri-database-2-line", ariaHidden: true }),
                        t.span({ className: "txt" }, "Apri il record"),
                    ),
                ),
            ),
            t.div(
                { className: "wrapper mensa-ev-detail m-b-base" },
                t.div(
                    { hidden: () => !data.errorMsg, className: "alert danger m-b-sm" },
                    t.p(null, () => data.errorMsg),
                ),
                () => {
                    if (data.isLoading && !data.ev) {
                        return t.div({ className: "block txt-center m-t-base" }, t.span({ className: "loader lg" }));
                    }
                    if (!data.ev) {
                        return null;
                    }
                    return eventDetail(data.ev, data);
                },
            ),
        ),
    );
}

function evSection(title, icon, count, ...children) {
    return t.section(
        { className: "mensa-ev-section" },
        t.h6(
            { className: "mensa-ev-section-title" },
            t.i({ className: icon, ariaHidden: true }),
            t.span({ className: "txt" }, title),
            count !== null && count !== undefined ? t.span({ className: "label sm" }, String(count)) : null,
        ),
        ...children,
    );
}

function evStat(value, label, help) {
    return t.div(
        { className: "mensa-ev-stat", title: help || "" },
        t.strong(null, String(value)),
        t.span({ className: "txt-hint txt-sm" }, label),
    );
}

function evInfoRow(label, ...value) {
    return t.div(
        { className: "mensa-ev-info-row" },
        t.span({ className: "mensa-ev-info-label" }, label),
        t.div({ className: "mensa-ev-info-value" }, ...value),
    );
}

function eventDetail(d, data) {
    const ev = d.event;
    const timing = evTiming(ev.when_start, ev.when_end);
    const timingLabel = EV_TIMING_LABELS[timing];

    return t.div(
        { className: "mensa-ev-detail-content" },

        // intestazione
        t.div(
            { className: `mensa-ev-hero ${ev.image ? "has-image" : ""}` },
            ev.image
                ? t.a(
                    { href: ev.image, target: "_blank", className: "mensa-ev-cover", title: "Copertina (anteprima)" },
                    t.img({ src: ev.image, alt: "Copertina dell'evento" }),
                )
                : null,
            t.div(
                { className: "mensa-ev-hero-body" },
                t.h4({ className: "mensa-ev-title" }, ev.name || ev.id),
                t.div(
                    { className: "mensa-ev-labels m-b-sm" },
                    t.span({ className: `label ${timingLabel.className}` }, timingLabel.label),
                    ev.is_national ? t.span({ className: "label danger" }, "Nazionale") : t.span({ className: "label" }, "Locale"),
                    ev.is_spot ? t.span({ className: "label warning" }, "Spot") : null,
                    ev.is_public ? t.span({ className: "label info" }, "Pubblico") : t.span({ className: "label" }, "Solo soci"),
                ),
                evInfoRow("Quando", evFormatRange(ev.when_start, ev.when_end)),
                evInfoRow(
                    "Sezione",
                    d.local_office
                        ? [
                            t.a({ href: "#/eventi?local_office=" + encodeURIComponent(d.local_office.id), title: "Eventi della sezione" }, d.local_office.name),
                            d.region ? t.span({ className: "txt-hint" }, " · " + d.region) : null,
                        ]
                        : t.span({ className: "txt-hint" }, d.region ? "nessuna · regione " + d.region : "nessuna"),
                ),
                evInfoRow(
                    "Organizzatore",
                    d.owner
                        ? [
                            evUserLink(d.owner.id, d.owner.name, d.owner.email),
                            d.owner.email ? t.span({ className: "txt-hint" }, " · " + d.owner.email) : null,
                        ]
                        : t.span({ className: "txt-hint" }, "non indicato"),
                ),
                ev.contact ? evInfoRow("Contatto", t.a({ href: "mailto:" + ev.contact }, ev.contact)) : null,
                d.position
                    ? evInfoRow(
                        "Luogo",
                        [d.position.name, d.position.address].filter(Boolean).join(" — ") || "—",
                        d.position.state ? t.span({ className: "txt-hint" }, " · " + d.position.state) : null,
                    )
                    : null,
            ),
        ),

        // numeri
        t.div(
            { className: "mensa-ev-stats" },
            evStat(d.stamps.length, d.stamps.length == 1 ? "timbro" : "timbri", "Timbri collegati all'evento (stamp.event)"),
            evStat(d.redemptions_total, "riscatti", `${evPlural(d.distinct_users, "socio diverso", "soci diversi")}`),
            evStat(d.subscriptions_total, "iscrizioni", `Somma delle quantità: ${d.places_total}`),
            evStat(d.schedule.length, d.schedule.length == 1 ? "voce di programma" : "voci di programma"),
            evStat(d.tickets.length, "ticket", "Ticket dell'app esterna con riferimento a questo evento"),
        ),

        // link
        evSection(
            "Link",
            "ri-links-line",
            null,
            t.div(
                { className: "mensa-ev-links" },
                evLinkRow("Link pubblico", d.public_url, "Pagina di condivisione (anteprima social, rimanda all'app)."),
                ev.info_link ? evLinkRow("Informazioni", ev.info_link) : null,
                ev.booking_link ? evLinkRow("Prenotazione", ev.booking_link) : null,
            ),
        ),

        ev.description
            ? evSection("Descrizione", "ri-file-text-line", null, t.div({ className: "mensa-ev-description" }, ev.description))
            : null,

        stampsSection(d),
        redemptionsSection(d, data),
        scheduleSection(d),
        ticketsSection(d),
        relatedSection(d),

        t.p(
            { className: "txt-hint txt-sm m-t-base" },
            "ID evento: ",
            t.code(null, ev.id),
            ` · creato ${mensa.formatDate(ev.created)} · modificato ${mensa.formatDate(ev.updated)}`,
            ev.image_error ? " · " + ev.image_error : "",
        ),
    );
}

function evLinkRow(label, value, help) {
    return t.div(
        { className: "mensa-ev-link" },
        t.div(
            { className: "field" },
            t.label(null, label),
            t.div(
                { className: "mensa-ev-link-row" },
                t.input({ type: "text", readOnly: true, value, onfocus: (e) => e.target.select() }),
                app.components.copyButton(value),
                t.a(
                    {
                        href: value,
                        target: "_blank",
                        rel: "noopener noreferrer",
                        className: "btn sm transparent secondary",
                        title: "Apri",
                    },
                    t.i({ className: "ri-external-link-line", ariaHidden: true }),
                ),
            ),
        ),
        help ? t.div({ className: "field-help" }, help) : null,
    );
}

function stampsSection(d) {
    const warnings = [];

    if (d.unlinked_stamps.length) {
        warnings.push(t.div(
            { className: "alert warning m-t-sm" },
            t.p(
                null,
                d.unlinked_stamps.length == 1
                    ? "C'è un timbro con lo stesso nome che non è collegato a nessun evento:"
                    : "Ci sono timbri con lo stesso nome non collegati a nessun evento:",
            ),
            t.ul(
                null,
                d.unlinked_stamps.map((s) => t.li(
                    null,
                    t.a({ href: "#/timbri/" + s.id }, s.name || s.id),
                    t.span({ className: "txt-hint" }, " · creato " + mensa.formatDate(s.created)),
                )),
            ),
            t.p(null, "Se è di questo evento, collegalo dalla pagina Timbri."),
        ));
    }

    if (d.redemptions_by_name != d.redemptions_total) {
        warnings.push(t.div(
            { className: "alert info m-t-sm" },
            t.p(
                null,
                `Classifiche, medaglie e view_stats_events collegano ancora i timbri per nome: per loro questo evento ha ${evPlural(d.redemptions_by_name, "riscatto", "riscatti")}, `
                    + `contro ${d.redemptions_total} dei timbri collegati.`
                    + (d.same_name_events.length ? " Il nome è condiviso con altri eventi (vedi in fondo)." : ""),
            ),
        ));
    }

    return evSection(
        "Timbri",
        "ri-qr-code-line",
        d.stamps.length,
        d.stamps.length
            ? t.div(
                { className: "mensa-ev-stamps" },
                d.stamps.map((s) => t.div(
                    { className: "mensa-ev-stamp" },
                    s.image
                        ? t.img({ src: s.image, alt: "Timbro" })
                        : t.div({ className: "mensa-ev-stamp-noimg txt-hint" }, t.i({ className: "ri-image-line", ariaHidden: true })),
                    t.div(
                        { className: "mensa-ev-stamp-body" },
                        t.a({ href: "#/timbri/" + s.id, className: "txt-bold" }, s.description || s.id),
                        t.div(
                            { className: "txt-hint txt-sm" },
                            `Creato ${mensa.formatDate(s.created)}`,
                            s.ink ? ` · inchiostro ${EV_INKS[s.ink] || s.ink}` : "",
                        ),
                        t.div(
                            { className: "txt-sm" },
                            t.strong(null, evPlural(s.redemptions, "riscatto", "riscatti")),
                            s.redemptions
                                ? t.span(
                                    { className: "txt-hint" },
                                    s.redemptions == 1
                                        ? ` · ${mensa.formatDate(s.first_redeemed)}`
                                        : ` · dal ${mensa.formatDate(s.first_redeemed)} al ${mensa.formatDate(s.last_redeemed)}`,
                                )
                                : null,
                        ),
                        s.has_code
                            ? null
                            : t.div({ className: "txt-sm txt-danger" }, "Nessun codice in stamp_secret: non si può riscattare."),
                        t.div(
                            { className: "mensa-ev-actions" },
                            t.a(
                                { href: "#/timbri/" + s.id, className: "btn sm outline" },
                                t.i({ className: "ri-qr-code-line", ariaHidden: true }),
                                t.span({ className: "txt" }, "Link e QR"),
                            ),
                            evRecordLink("stamp", s.id),
                        ),
                    ),
                )),
            )
            : t.div(
                { className: "mensa-ev-empty" },
                t.p({ className: "txt-hint" }, d.event.is_spot
                    ? "Nessun timbro: è un evento spot, alla creazione non ne viene generato uno."
                    : "Nessun timbro collegato a questo evento."),
                t.a(
                    { href: "#/timbri", className: "btn sm outline" },
                    t.i({ className: "ri-add-line", ariaHidden: true }),
                    t.span({ className: "txt" }, "Crea un timbro dalla pagina Timbri"),
                ),
            ),
        ...warnings,
    );
}

function redemptionsSection(d, data) {
    if (!d.redemptions_total) {
        return null;
    }
    const multiStamp = d.stamps.length > 1;
    const filtered = () => {
        const q = data.redemptionSearch.trim().toLowerCase();
        if (!q) {
            return d.redemptions;
        }
        return d.redemptions.filter((r) => (r.user_name + " " + r.user_email).toLowerCase().includes(q));
    };

    return evSection(
        "Chi ha riscattato",
        "ri-user-received-2-line",
        d.redemptions_total,
        d.redemptions.length > 10
            ? t.div(
                { className: "field m-b-sm mensa-ev-inline-search" },
                t.input({
                    type: "search",
                    placeholder: "Filtra per nome o email…",
                    value: () => data.redemptionSearch,
                    oninput: (e) => (data.redemptionSearch = e.target.value),
                }),
            )
            : null,
        t.div(
            { className: "mensa-ev-subtable" },
            t.table(
                null,
                t.thead(
                    null,
                    t.tr(
                        null,
                        t.th(null, "Socio"),
                        t.th(null, "Email"),
                        multiStamp ? t.th(null, "Timbro") : null,
                        t.th(null, "Riscattato il"),
                        t.th({ className: "min-width" }),
                    ),
                ),
                t.tbody(
                    null,
                    () => filtered().map((r) => t.tr(
                        null,
                        t.td(null, evUserLink(r.user_id, r.user_name, r.user_email)),
                        t.td({ className: "txt-hint" }, r.user_email),
                        multiStamp ? t.td(null, t.a({ href: "#/timbri/" + r.stamp_id }, r.stamp_description)) : null,
                        t.td(null, mensa.formatDate(r.created)),
                        t.td({ className: "min-width" }, evRecordLink("stamp_users", r.id, "")),
                    )),
                ),
            ),
        ),
        d.redemptions.length < d.redemptions_total
            ? t.p({ className: "txt-hint txt-sm m-t-5" }, `Mostrati i ${d.redemptions.length} più recenti su ${d.redemptions_total}.`)
            : null,
    );
}

function scheduleSection(d) {
    if (!d.schedule.length) {
        return evSection(
            "Programma",
            "ri-list-check-2",
            0,
            t.p({ className: "txt-hint" }, "Nessuna voce di programma (events_schedule)."),
        );
    }
    return evSection(
        "Programma e iscritti",
        "ri-list-check-2",
        d.schedule.length,
        t.p(
            { className: "txt-hint txt-sm m-b-sm" },
            `${evPlural(d.subscriptions_total, "iscrizione", "iscrizioni")}, somma delle quantità ${d.places_total}.`,
        ),
        d.schedule.map((item) => scheduleItem(item)),
    );
}

function scheduleItem(item) {
    return t.details(
        { className: "mensa-ev-schedule-item", open: item.subscribers.length > 0 && item.subscribers.length <= 15 },
        t.summary(
            null,
            t.div(
                { className: "mensa-ev-schedule-head" },
                t.strong(null, item.title || item.id),
                t.span({ className: "txt-hint txt-sm" }, evFormatRange(item.when_start, item.when_end)),
                item.alternative_of
                    ? t.span({ className: "label sm", title: "Alternativa di un'altra voce" }, "alternativa di " + (item.alternative_of_title || item.alternative_of))
                    : null,
                item.price ? t.span({ className: "label sm" }, evMoney(item.price)) : null,
                item.is_subscriptable ? t.span({ className: "label sm success" }, "Iscrizioni aperte") : null,
                t.span(
                    { className: "m-l-auto txt-sm" },
                    evPlural(item.subscribers.length, "iscritto", "iscritti"),
                    item.paid ? t.span({ className: "txt-hint" }, ` · ${item.paid} pagati`) : null,
                ),
            ),
        ),
        t.div(
            { className: "mensa-ev-schedule-body" },
            item.description ? t.div({ className: "mensa-ev-description txt-sm m-b-sm" }, item.description) : null,
            t.div(
                { className: "mensa-ev-meta txt-sm txt-hint m-b-sm" },
                item.max_external_guests ? t.span(null, `Max ospiti esterni: ${item.max_external_guests}`) : null,
                item.info_link ? evExternalLink(item.info_link, "Informazioni") : null,
                evRecordLink("events_schedule", item.id, "Record della voce"),
            ),
            item.subscribers.length
                ? t.div(
                    { className: "mensa-ev-subtable" },
                    t.table(
                        null,
                        t.thead(
                            null,
                            t.tr(
                                null,
                                t.th(null, "Socio"),
                                t.th({ className: "txt-right" }, "Q.tà"),
                                t.th(null, "Pagamento"),
                                t.th(null, "Visibile", ),
                                t.th(null, "Iscritto il"),
                                t.th(null, "Dati"),
                                t.th({ className: "min-width" }),
                            ),
                        ),
                        t.tbody(null, item.subscribers.map((s) => subscriberRow(s))),
                    ),
                )
                : t.p({ className: "txt-hint txt-sm" }, "Nessun iscritto."),
        ),
    );
}

function subscriberRow(s) {
    const payment = [];
    if (s.paid) {
        payment.push(t.span({ className: "label sm success" }, "Pagato"));
    } else {
        payment.push(t.span({ className: "label sm" }, "Non pagato"));
    }
    if (s.payment_id) {
        payment.push(" ");
        payment.push(t.a(
            { href: evRecordURL("payments", s.payment_id), title: "Record del pagamento (importo Stripe in centesimi)" },
            [EV_PAYMENT_STATUS[s.payment_status] || s.payment_status || "pagamento", s.payment_amount ? evMoney(s.payment_amount / 100) : ""].filter(Boolean).join(" · "),
        ));
    }
    const hasData = s.partecipation_data && !(typeof s.partecipation_data == "object" && Object.keys(s.partecipation_data).length == 0);
    return t.tr(
        null,
        t.td(
            null,
            evUserLink(s.user_id, s.user_name, s.user_email),
            s.user_email ? t.div({ className: "txt-hint txt-sm" }, s.user_email) : null,
        ),
        t.td({ className: "txt-right" }, String(s.qt || 0)),
        t.td(null, ...payment),
        t.td(null, s.show ? "sì" : t.span({ className: "txt-hint" }, "no")),
        t.td(null, mensa.formatDate(s.created)),
        t.td(
            null,
            hasData
                ? t.details(
                    { className: "mensa-ev-json" },
                    t.summary(null, "mostra"),
                    t.pre(null, JSON.stringify(s.partecipation_data, null, 2)),
                )
                : t.span({ className: "txt-hint" }, "—"),
        ),
        t.td({ className: "min-width" }, evRecordLink("events_schedule_subscribers", s.id, "")),
    );
}

function ticketsSection(d) {
    if (!d.tickets.length) {
        return null;
    }
    return evSection(
        "Ticket",
        "ri-ticket-2-line",
        d.tickets.length,
        t.div(
            { className: "mensa-ev-subtable" },
            t.table(
                null,
                t.thead(
                    null,
                    t.tr(
                        null,
                        t.th(null, "Ticket"),
                        t.th(null, "Socio"),
                        t.th(null, "Inizio"),
                        t.th(null, "Scadenza"),
                        t.th(null, "Registrato il"),
                        t.th({ className: "min-width" }),
                    ),
                ),
                t.tbody(
                    null,
                    d.tickets.map((tk) => t.tr(
                        null,
                        t.td(
                            null,
                            t.div(null, tk.name || tk.id),
                            tk.description ? t.div({ className: "txt-hint txt-sm" }, tk.description) : null,
                        ),
                        t.td(null, evUserLink(tk.user_id, tk.user_name, tk.user_email)),
                        t.td(null, mensa.formatDate(tk.start_date)),
                        t.td(null, mensa.formatDate(tk.deadline || tk.end_date)),
                        t.td(null, mensa.formatDate(tk.created)),
                        t.td({ className: "min-width" }, evRecordLink("tickets", tk.id, "")),
                    )),
                ),
            ),
        ),
    );
}

// organizzatore, sezione, luogo ed eventi omonimi, con i link ai record
function relatedSection(d) {
    const cards = [];

    if (d.owner) {
        cards.push(t.div(
            { className: "mensa-ev-card" },
            t.div({ className: "mensa-ev-card-title" }, t.i({ className: "ri-user-star-line", ariaHidden: true }), "Organizzatore"),
            t.div(null, evUserLink(d.owner.id, d.owner.name, d.owner.email)),
            t.div({ className: "txt-hint txt-sm" }, d.owner.email),
            t.div(
                { className: "txt-sm m-t-5" },
                t.a({ href: "#/eventi?owner=" + encodeURIComponent(d.owner.id) }, evPlural(d.owner.events_count, "evento organizzato", "eventi organizzati")),
            ),
            t.div(
                { className: "txt-sm", title: "view_can_user_create_event: meno di due eventi non conclusi, o potere events/super" },
                d.owner.can_create_events
                    ? t.span({ className: "txt-success" }, "Può creare altri eventi")
                    : t.span({ className: "txt-warning" }, "Ha raggiunto il limite di eventi aperti"),
            ),
            t.div({ className: "mensa-ev-actions" }, evRecordLink("users", d.owner.id)),
        ));
    }

    if (d.local_office) {
        cards.push(t.div(
            { className: "mensa-ev-card" },
            t.div({ className: "mensa-ev-card-title" }, t.i({ className: "ri-community-line", ariaHidden: true }), "Sezione"),
            t.div(null, t.a({ href: "#/eventi?local_office=" + encodeURIComponent(d.local_office.id) }, d.local_office.name)),
            t.div({ className: "txt-hint txt-sm" }, d.local_office.region || "regione non indicata"),
            t.div({ className: "mensa-ev-actions" }, evRecordLink("local_offices", d.local_office.id)),
        ));
    }

    if (d.position) {
        const p = d.position;
        const hasCoords = !!(p.lat || p.lon);
        cards.push(t.div(
            { className: "mensa-ev-card" },
            t.div({ className: "mensa-ev-card-title" }, t.i({ className: "ri-map-pin-line", ariaHidden: true }), "Luogo"),
            t.div(null, p.name || "—"),
            p.address ? t.div({ className: "txt-hint txt-sm" }, p.address) : null,
            t.div({ className: "txt-hint txt-sm" }, [p.state, hasCoords ? `${p.lat}, ${p.lon}` : ""].filter(Boolean).join(" · ")),
            t.div(
                { className: "mensa-ev-actions" },
                hasCoords
                    ? evExternalLink(`https://www.openstreetmap.org/?mlat=${p.lat}&mlon=${p.lon}#map=17/${p.lat}/${p.lon}`, "Mappa")
                    : null,
                evRecordLink("positions", p.id),
            ),
        ));
    }

    if (d.same_name_events.length) {
        cards.push(t.div(
            { className: "mensa-ev-card" },
            t.div({ className: "mensa-ev-card-title" }, t.i({ className: "ri-file-copy-2-line", ariaHidden: true }), "Eventi con lo stesso nome"),
            t.ul(
                { className: "mensa-ev-plain-list txt-sm" },
                d.same_name_events.map((e) => t.li(
                    null,
                    t.a({ href: "#/eventi/" + e.id }, mensa.formatDay(e.when_start) || e.id),
                )),
            ),
            t.div({ className: "txt-hint txt-sm" }, "Per le statistiche legate al nome contano come un unico evento."),
        ));
    }

    if (!cards.length) {
        return null;
    }
    return evSection("Collegamenti", "ri-node-tree", null, t.div({ className: "mensa-ev-cards" }, cards));
}
