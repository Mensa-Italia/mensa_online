// Pagina "Pagamenti": pagamenti, ordini boutique, biglietti e anomalie, in
// sola lettura. Dati e anomalie arrivano da /api/admin/payments*
// (payments*.go): niente chiamate a Stripe o Printful.
//
// Route: #/pagamenti?tab=pagamenti|ordini|biglietti|anomalie (i filtri stanno
// nella query, cosi` un link si puo` girare) e #/pagamenti/{id}, la "pratica":
// id di un pagamento, di un ordine, di un biglietto o id Stripe (pi_…).

mensa.loadCss("pagamenti");
mensa.addHeaderLink({ href: "#/pagamenti", icon: "ri-bank-card-line", label: "Pagamenti", order: 60 });

app.routes.superuserOnly("#/pagamenti", (route) => pagePayments(route));
app.routes.superuserOnly("#/pagamenti/{id}", (route) => pagePayments(route));

// -------------------------------------------------------------------

const PAY_TABS = [
    { id: "pagamenti", label: "Pagamenti", icon: "ri-bank-card-line" },
    { id: "ordini", label: "Ordini boutique", icon: "ri-shopping-bag-3-line" },
    { id: "biglietti", label: "Biglietti", icon: "ri-coupon-3-line" },
    { id: "anomalie", label: "Anomalie", icon: "ri-alarm-warning-line" },
];

// filtri di ogni scheda: sono anche le chiavi della query dell'hash
const PAY_FILTERS = {
    pagamenti: ["q", "status", "type", "from", "to", "page"],
    ordini: ["q", "status", "payment_status", "from", "to", "page"],
    biglietti: ["q", "problem", "from", "to", "page"],
    anomalie: ["info"],
};

const PAYMENT_STATUSES = [
    { value: "succeeded", label: "Riuscito", cls: "success" },
    { value: "processing", label: "In elaborazione", cls: "warning" },
    { value: "requires_action", label: "Richiede azione (3DS)", cls: "" },
    { value: "requires_confirmation", label: "Da confermare", cls: "" },
    { value: "requires_payment_method", label: "Senza metodo di pagamento", cls: "" },
    { value: "requires_capture", label: "Da incassare", cls: "warning" },
    { value: "canceled", label: "Annullato", cls: "" },
];

const ORDER_STATUSES = [
    { value: "processing", label: "In lavorazione", cls: "" },
    { value: "ordered", label: "Ordinato", cls: "info" },
    { value: "shipping", label: "In spedizione", cls: "info" },
    { value: "shipped", label: "Spedito", cls: "success" },
    { value: "delivered", label: "Consegnato", cls: "success" },
];

const SEVERITY = {
    danger: { label: "Grave", icon: "ri-error-warning-line" },
    warning: { label: "Da verificare", icon: "ri-alert-line" },
    info: { label: "Info", icon: "ri-information-line" },
};

const LOG_GROUPS = {
    stripe_webhook: "Webhook Stripe",
    printful_webhook: "Webhook Printful",
    payment_api: "API pagamenti (app)",
    tickets: "Biglietti da app esterna",
};

const eurFormat = new Intl.NumberFormat("it-IT", { style: "currency", currency: "EUR" });

// gli importi nel DB sono in centesimi (come per Stripe)
function money(cents) {
    return eurFormat.format((Number(cents) || 0) / 100);
}

function statusInfo(list, value) {
    return list.find((s) => s.value == value) || { value, label: value || "vuoto", cls: "danger" };
}

function statusLabel(list, value) {
    const s = statusInfo(list, value);
    return t.span({ className: `label ${s.cls}` }, s.label);
}

function recordLink(collection, id, text = "record") {
    return t.a(
        {
            href: `#/collections?collection=${encodeURIComponent(collection)}&record=${encodeURIComponent(id)}`,
            className: "mensa-pay-reclink",
            title: `Apri il record in ${collection}`,
        },
        t.i({ className: "ri-database-2-line", ariaHidden: true }),
        t.span({ className: "txt" }, text),
    );
}

function caseHref(id) {
    return "#/pagamenti/" + encodeURIComponent(id);
}

function copyable(value) {
    if (!value) {
        return t.span({ className: "txt-hint" }, "—");
    }
    return t.span(
        { className: "mensa-pay-copy" },
        t.code(null, value),
        app.components.copyButton(value),
    );
}

function userCell(user) {
    if (!user) {
        return t.span({ className: "txt-hint" }, "nessun socio");
    }
    if (!user.exists) {
        return t.span({ className: "txt-danger", title: "Utente non trovato" }, user.id + " (non esiste)");
    }
    return t.span(
        { className: "mensa-pay-user" },
        t.span({ className: "txt-ellipsis" }, user.name || user.email || user.id),
        t.small({ className: "txt-hint txt-ellipsis" }, user.email),
    );
}

function worstSeverity(list) {
    if (!list?.length) {
        return "";
    }
    return list.find((a) => a.severity == "danger") ? "danger"
        : list.find((a) => a.severity == "warning") ? "warning" : "info";
}

// badge compatto per le tabelle; il dettaglio e` nel title
function anomalyBadge(list) {
    if (!list?.length) {
        return null;
    }
    const sev = worstSeverity(list);
    return t.span(
        {
            className: `label sm mensa-pay-sev ${sev}`,
            title: list.map((a) => "• " + a.message).join("\n"),
        },
        t.i({ className: SEVERITY[sev].icon, ariaHidden: true }),
        list.length > 1 ? String(list.length) : SEVERITY[sev].label,
    );
}

function anomalyAlerts(list) {
    if (!list?.length) {
        return null;
    }
    return t.div(
        { className: "mensa-pay-alerts" },
        list.map((a) =>
            t.div(
                { className: `alert ${a.severity} mensa-pay-alert` },
                t.i({ className: SEVERITY[a.severity]?.icon || "ri-information-line", ariaHidden: true }),
                t.span(null, a.message),
            )
        ),
    );
}

function kvTable(rows) {
    return t.dl(
        { className: "mensa-pay-kv" },
        rows.filter(Boolean).map(([k, v]) => [t.dt(null, k), t.dd(null, v)]),
    );
}

function plainValue(v) {
    if (v === null || v === undefined || v === "") {
        return "—";
    }
    if (typeof v == "object") {
        return JSON.stringify(v);
    }
    return String(v);
}

// -------------------------------------------------------------------

function pagePayments(route) {
    const caseId = route?.params?.id ? decodeURIComponent(route.params.id) : "";
    const query = route?.query || {};
    const q1 = (k) => query[k]?.[0] || "";
    const tab = PAY_TABS.some((x) => x.id == q1("tab")) ? q1("tab") : "pagamenti";
    const uid = "mensa_pay_" + app.utils.randomString();

    app.store.title = "Pagamenti";

    const data = store({
        q: q1("q"),
        status: q1("status"),
        type: q1("type"),
        payment_status: q1("payment_status"),
        problem: q1("problem"),
        info: q1("info"),
        from: q1("from"),
        to: q1("to"),
        page: parseInt(q1("page")) || 1,

        list: null,
        isLoading: false,
        errorMsg: "",
        caseData: null,
        notFound: false,
        anomalyCount: null,
        jump: "",
    });

    function filterParams() {
        const out = {};
        for (const k of PAY_FILTERS[tab]) {
            const v = data[k];
            if (v && !(k == "page" && v == 1)) {
                out[k] = String(v);
            }
        }
        return out;
    }

    function syncHash() {
        const params = { tab: tab == "pagamenti" ? "" : tab };
        for (const k of ["q", "status", "type", "payment_status", "problem", "info", "from", "to", "page"]) {
            params[k] = "";
        }
        Object.assign(params, filterParams());
        app.utils.replaceHashQueryParams(params);
    }

    async function loadList() {
        const path = {
            pagamenti: "/payments",
            ordini: "/payments/orders",
            biglietti: "/payments/tickets",
            anomalie: "/payments/anomalies",
        }[tab];
        data.isLoading = true;
        data.errorMsg = "";
        syncHash();
        try {
            const res = await mensa.api(path, { query: filterParams(), requestKey: uid + "list" });
            data.list = res;
            data.isLoading = false;
            if (tab == "anomalie") {
                data.anomalyCount = (res.counts?.danger || 0) + (res.counts?.warning || 0);
            }
        } catch (err) {
            if (!err?.isAbort) {
                data.isLoading = false;
                data.errorMsg = mensa.errMessage(err, "Caricamento non riuscito.");
            }
        }
    }

    const reloadDebounced = mensa.debounce(() => {
        data.page = 1;
        loadList();
    }, 350);

    function setFilter(k, v) {
        data[k] = v;
        data.page = 1;
        loadList();
    }

    async function loadAnomalyCount() {
        try {
            const res = await mensa.api("/payments/anomalies", { requestKey: uid + "count" });
            data.anomalyCount = (res.counts?.danger || 0) + (res.counts?.warning || 0);
        } catch (_) {
            // il contatore e` un di piu`
        }
    }

    async function loadCase() {
        data.isLoading = true;
        data.errorMsg = "";
        data.notFound = false;
        try {
            data.caseData = await mensa.api("/payments/case/" + encodeURIComponent(caseId), { requestKey: uid + "case" });
            app.store.title = "Pratica " + caseId;
            data.isLoading = false;
        } catch (err) {
            if (!err?.isAbort) {
                data.isLoading = false;
                data.notFound = err?.status == 404;
                data.errorMsg = mensa.errMessage(err, "Caricamento non riuscito.");
            }
        }
    }

    function jump() {
        const v = data.jump.trim();
        if (!v) {
            return;
        }
        // un id (pagamento, ordine, biglietto, pi_…) apre la pratica, il
        // resto (nomi, email) diventa una ricerca nell'elenco
        if (/^[A-Za-z0-9_]{5,}$/.test(v)) {
            window.location.hash = caseHref(v);
        } else {
            window.location.hash = "#/pagamenti?q=" + encodeURIComponent(v);
        }
    }

    if (caseId) {
        loadCase();
        loadAnomalyCount();
    } else {
        loadList();
        if (tab != "anomalie") {
            loadAnomalyCount();
        }
    }

    const ctx = { data, tab, caseId, setFilter, reloadDebounced, loadList };

    return t.div(
        {
            pbEvent: "pageMensaPayments",
            className: "page page-mensa-payments",
            onunmount: () => {
                reloadDebounced.cancel();
                app.pb.cancelRequest(uid + "list");
                app.pb.cancelRequest(uid + "count");
                app.pb.cancelRequest(uid + "case");
            },
        },
        paySidebar(ctx, jump),
        t.div(
            { className: "page-content full-height" },
            t.header(
                { className: "page-header" },
                t.nav(
                    { className: "breadcrumbs" },
                    t.a({ className: "breadcrumb-item", href: "#/pagamenti" }, "Pagamenti"),
                    caseId
                        ? t.div({ className: "breadcrumb-item" }, "Pratica " + caseId)
                        : t.div({ className: "breadcrumb-item" }, PAY_TABS.find((x) => x.id == tab).label),
                ),
                t.div(
                    { className: "page-header-primary-btns" },
                    t.button(
                        {
                            type: "button",
                            className: () => `btn transparent secondary circle ${data.isLoading ? "loading" : ""}`,
                            title: "Ricarica",
                            onclick: () => (caseId ? loadCase() : loadList()),
                        },
                        t.i({ className: "ri-refresh-line", ariaHidden: true }),
                    ),
                ),
            ),
            t.div(
                { className: "wrapper m-b-base" },
                caseId ? null : filtersBar(ctx),
                t.div(
                    { hidden: () => !data.errorMsg, className: "alert danger m-t-sm m-b-sm" },
                    t.p(null, () => data.errorMsg),
                    () => {
                        if (data.notFound) {
                            return t.p(
                                null,
                                "Se è un nome o un'email, ",
                                t.a({ href: "#/pagamenti?q=" + encodeURIComponent(caseId) }, "cercalo nell'elenco dei pagamenti"),
                                ".",
                            );
                        }
                    },
                ),
                () => {
                    if (caseId) {
                        if (!data.caseData) {
                            return data.isLoading ? t.div({ className: "block txt-center m-t-base" }, t.span({ className: "loader lg" })) : null;
                        }
                        return caseView(data.caseData);
                    }
                    if (!data.list) {
                        return data.isLoading ? t.div({ className: "block txt-center m-t-base" }, t.span({ className: "loader lg" })) : null;
                    }
                    return listView(ctx, data.list);
                },
            ),
        ),
    );
}

function paySidebar(ctx, jump) {
    const { data, tab, caseId } = ctx;
    return app.components.pageSidebar(
        { className: "mensa-pay-sidebar", widthHistoryKey: "mensaPaySidebarWidth" },
        t.div(
            { className: "sidebar-search" },
            t.form(
                {
                    className: "fields",
                    onsubmit: (e) => {
                        e.preventDefault();
                        jump();
                    },
                },
                t.div(
                    { className: "field" },
                    t.input({
                        type: "text",
                        placeholder: "Id, pi_…, email o nome",
                        title: "Un id (pagamento, ordine, biglietto, pi_…) apre la pratica; un nome o un'email cerca tra i pagamenti",
                        value: () => data.jump,
                        oninput: (e) => (data.jump = e.target.value),
                    }),
                ),
                t.div(
                    { className: "field addon p-l-0 p-r-5 gap-0" },
                    t.button(
                        { type: "submit", className: "btn sm circle transparent secondary", title: "Vai" },
                        t.i({ className: "ri-arrow-right-line", ariaHidden: true }),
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
                    "Viste",
                ),
                PAY_TABS.map((x) =>
                    t.a(
                        {
                            href: x.id == "pagamenti" ? "#/pagamenti" : "#/pagamenti?tab=" + x.id,
                            className: `nav-item ${!caseId && tab == x.id ? "active" : ""}`,
                        },
                        t.i({ className: x.icon, ariaHidden: true }),
                        t.span({ className: "txt" }, x.label),
                        x.id == "anomalie"
                            ? () => {
                                if (!data.anomalyCount) {
                                    return null;
                                }
                                return t.span({ className: "label sm danger m-l-auto" }, String(data.anomalyCount));
                            }
                            : null,
                    )
                ),
            ),
            t.div(
                { className: "mensa-pay-sidebar-help txt-hint txt-sm" },
                "Caso tipico «ho pagato ma non vedo niente»: cerca il socio per nome o email, apri il pagamento e guarda anomalie, ordine e webhook.",
            ),
        ),
    );
}

// -------------------------------------------------------------------
// filtri

function selectField(id, label, value, options, onchange) {
    return t.div(
        { className: "field mensa-pay-filter" },
        t.label({ htmlFor: id }, label),
        t.select(
            { id, onchange: (e) => onchange(e.target.value) },
            options.map((o) => t.option({ value: o.value, selected: () => value() == o.value }, o.label)),
        ),
    );
}

function dateField(id, label, value, onchange) {
    return t.div(
        { className: "field mensa-pay-filter" },
        t.label({ htmlFor: id }, label),
        t.input({ id, type: "date", value, onchange: (e) => onchange(e.target.value) }),
    );
}

function filtersBar(ctx) {
    const { data, tab, setFilter, reloadDebounced } = ctx;

    if (tab == "anomalie") {
        return t.div(
            { className: "mensa-pay-filters" },
            t.div(
                { className: "field mensa-pay-check" },
                t.input({
                    id: "mensa-pay-info",
                    type: "checkbox",
                    checked: () => data.info == "1",
                    onchange: (e) => setFilter("info", e.target.checked ? "1" : ""),
                }),
                t.label({ htmlFor: "mensa-pay-info" }, "Mostra anche le segnalazioni informative (checkout abbandonati, biglietti scaduti, ordini pagati da poco)"),
            ),
        );
    }

    const fields = [
        t.div(
            { className: "field mensa-pay-filter mensa-pay-search" },
            t.label({ htmlFor: "mensa-pay-q" }, tab == "biglietti" ? "Cerca (biglietto, socio, dati cliente, id)" : "Cerca (socio, email, id, pi_…)"),
            t.input({
                id: "mensa-pay-q",
                type: "search",
                autocomplete: "off",
                placeholder: "Es. Rossi, mario@…, pi_3P…",
                value: () => data.q,
                oninput: (e) => {
                    data.q = e.target.value;
                    reloadDebounced();
                },
            }),
        ),
    ];

    if (tab == "pagamenti") {
        fields.push(
            selectField("mensa-pay-status", "Stato", () => data.status, [{ value: "", label: "Tutti" }, ...PAYMENT_STATUSES], (v) => setFilter("status", v)),
            selectField("mensa-pay-type", "Tipo", () => data.type, [
                { value: "", label: "Tutti" },
                { value: "donazione", label: "Donazione" },
                { value: "boutique", label: "Boutique" },
            ], (v) => setFilter("type", v)),
        );
    }
    if (tab == "ordini") {
        fields.push(
            selectField("mensa-pay-ostatus", "Stato ordine", () => data.status, [{ value: "", label: "Tutti" }, ...ORDER_STATUSES], (v) => setFilter("status", v)),
            selectField("mensa-pay-pstatus", "Pagamento", () => data.payment_status, [{ value: "", label: "Tutti" }, ...PAYMENT_STATUSES], (v) => setFilter("payment_status", v)),
        );
    }
    if (tab == "biglietti") {
        fields.push(
            selectField("mensa-pay-problem", "Mostra", () => data.problem, [
                { value: "", label: "Tutti" },
                { value: "no_user", label: "Senza socio valido" },
            ], (v) => setFilter("problem", v)),
        );
    }
    fields.push(
        dateField("mensa-pay-from", "Dal", () => data.from, (v) => setFilter("from", v)),
        dateField("mensa-pay-to", "Al", () => data.to, (v) => setFilter("to", v)),
        t.div(
            { className: "mensa-pay-filter mensa-pay-reset" },
            t.button(
                {
                    type: "button",
                    className: "btn sm transparent secondary",
                    hidden: () => !(data.q || data.status || data.type || data.payment_status || data.problem || data.from || data.to),
                    onclick: () => {
                        for (const k of ["q", "status", "type", "payment_status", "problem", "from", "to"]) {
                            data[k] = "";
                        }
                        data.page = 1;
                        ctx.loadList();
                    },
                },
                t.i({ className: "ri-close-line", ariaHidden: true }),
                t.span({ className: "txt" }, "Azzera filtri"),
            ),
        ),
    );

    return t.div({ className: "mensa-pay-filters" }, fields);
}

// -------------------------------------------------------------------
// elenchi

function listView(ctx, res) {
    switch (ctx.tab) {
        case "ordini":
            return t.div(null, ordersSummary(res), ordersTable(res.items), pager(ctx, res));
        case "biglietti":
            return t.div(null, ticketsSummary(res), ticketsTable(res.items), pager(ctx, res));
        case "anomalie":
            return t.div(null, ...anomaliesView(res));
        default:
            return t.div(null, paymentsSummary(res), paymentsTable(res.items), pager(ctx, res));
    }
}

function tile(label, value, sub, cls = "") {
    return t.div(
        { className: `mensa-pay-tile ${cls}` },
        t.div({ className: "mensa-pay-tile-label" }, label),
        t.div({ className: "mensa-pay-tile-value" }, value),
        sub ? t.div({ className: "mensa-pay-tile-sub" }, sub) : null,
    );
}

function paymentsSummary(res) {
    const by = Object.fromEntries((res.totals || []).map((x) => [x.status, x]));
    const ok = by.succeeded || { count: 0, amount: 0, boutique_count: 0, boutique_amount: 0 };
    const pendingStatuses = ["requires_action", "requires_confirmation", "requires_payment_method", "requires_capture"];
    const pending = pendingStatuses.reduce((acc, s) => acc + (by[s]?.count || 0), 0);
    return t.div(
        { className: "mensa-pay-tiles" },
        tile(
            "Incassato",
            money(ok.amount),
            `${ok.count} riusciti · donazioni ${money(ok.amount - ok.boutique_amount)} · boutique ${money(ok.boutique_amount)}`,
            "success",
        ),
        tile("Non completati", String(pending), "da confermare, 3DS, senza metodo, da incassare"),
        tile("In elaborazione", String(by.processing?.count || 0), money(by.processing?.amount || 0)),
        tile("Annullati", String(by.canceled?.count || 0)),
        tile("Totale nel filtro", String(res.total_items)),
    );
}

function ordersSummary(res) {
    const totals = res.totals || [];
    const paid = totals.reduce((acc, x) => acc + x.paid, 0);
    const paidTotal = totals.reduce((acc, x) => acc + x.paid_total, 0);
    return t.div(
        { className: "mensa-pay-tiles" },
        tile("Ordini pagati", money(paidTotal), `${paid} su ${res.total_items}`, "success"),
        ORDER_STATUSES.map((s) => {
            const x = totals.find((y) => y.status == s.value);
            return tile(s.label, String(x?.count || 0));
        }),
    );
}

function ticketsSummary(res) {
    return t.div(
        { className: "mensa-pay-tiles" },
        tile("Biglietti", String(res.total_items)),
        tile("Senza socio valido", String(res.no_user), "il socio non li vede in app", res.no_user ? "danger" : ""),
    );
}

function pager(ctx, res) {
    if (!res.total_pages || res.total_pages <= 1) {
        return null;
    }
    const go = (p) => {
        ctx.data.page = p;
        ctx.loadList();
    };
    return t.div(
        { className: "mensa-pay-pager" },
        t.button(
            { type: "button", className: "btn sm secondary", disabled: res.page <= 1, onclick: () => go(res.page - 1) },
            t.i({ className: "ri-arrow-left-s-line", ariaHidden: true }),
            t.span({ className: "txt" }, "Precedenti"),
        ),
        t.span({ className: "txt-hint" }, `Pagina ${res.page} di ${res.total_pages} · ${res.total_items} risultati`),
        t.button(
            { type: "button", className: "btn sm secondary", disabled: res.page >= res.total_pages, onclick: () => go(res.page + 1) },
            t.span({ className: "txt" }, "Successivi"),
            t.i({ className: "ri-arrow-right-s-line", ariaHidden: true }),
        ),
    );
}

function emptyRow(cols, text) {
    return t.tr(null, t.td({ colSpan: cols, className: "txt-center txt-hint p-10" }, text));
}

// riga cliccabile: apre la pratica (il link nella prima cella resta per la
// tastiera e per aprire in un'altra scheda)
function rowProps(id) {
    return {
        className: "mensa-pay-row",
        onclick: (e) => {
            if (e.target.closest("a, button")) {
                return;
            }
            window.location.hash = caseHref(id);
        },
    };
}

function paymentsTable(items) {
    return t.div(
        { className: "mensa-pay-table-wrapper" },
        t.table(
            { className: "mensa-pay-table" },
            t.thead(
                null,
                t.tr(
                    null,
                    t.th(null, "Data"),
                    t.th(null, "Socio"),
                    t.th(null, "Tipo"),
                    t.th({ className: "txt-right" }, "Importo"),
                    t.th(null, "Stato"),
                    t.th(null, "Id Stripe"),
                    t.th(null, "Anomalie"),
                ),
            ),
            t.tbody(
                null,
                !items.length ? emptyRow(7, "Nessun pagamento con questi filtri.") : items.map((p) =>
                    t.tr(
                        rowProps(p.id),
                        t.td({ className: "min-width" }, t.a({ href: caseHref(p.id) }, mensa.formatDate(p.created))),
                        t.td(null, userCell(p.user)),
                        t.td(
                            null,
                            p.type == "boutique"
                                ? t.span({ className: "label sm info" }, t.i({ className: "ri-shopping-bag-3-line", ariaHidden: true }), "Boutique")
                                : t.span({ className: "label sm" }, "Donazione"),
                        ),
                        t.td({ className: "txt-right txt-nowrap" }, money(p.amount)),
                        t.td(null, statusLabel(PAYMENT_STATUSES, p.status)),
                        t.td(null, p.stripe_code ? t.code({ className: "txt-sm" }, p.stripe_code) : t.span({ className: "txt-hint" }, "—")),
                        t.td(null, anomalyBadge(p.anomalies)),
                    )
                ),
            ),
        ),
    );
}

function productsText(products) {
    if (!products?.length) {
        return "—";
    }
    return products.map((p) => (p.exists ? p.name || p.id : `${p.id} (non più in catalogo)`)).join(", ");
}

function deliveryShort(o) {
    const d = o.delivery;
    if (d) {
        const parts = [d.name, d.city, d.country || d.country_code].filter((x) => typeof x == "string" && x);
        return parts.length ? parts.join(", ") : "presente";
    }
    return o.delivery_text ? o.delivery_text.slice(0, 40) : "—";
}

function ordersTable(items) {
    return t.div(
        { className: "mensa-pay-table-wrapper" },
        t.table(
            { className: "mensa-pay-table" },
            t.thead(
                null,
                t.tr(
                    null,
                    t.th(null, "Data"),
                    t.th(null, "Socio"),
                    t.th(null, "Articoli"),
                    t.th({ className: "txt-right" }, "Totale"),
                    t.th(null, "Stato ordine"),
                    t.th(null, "Pagamento"),
                    t.th(null, "Spedizione"),
                    t.th(null, "Anomalie"),
                ),
            ),
            t.tbody(
                null,
                !items.length ? emptyRow(8, "Nessun ordine con questi filtri.") : items.map((o) =>
                    t.tr(
                        rowProps(o.id),
                        t.td({ className: "min-width" }, t.a({ href: caseHref(o.id) }, mensa.formatDate(o.created))),
                        t.td(null, userCell(o.user)),
                        t.td({ className: "mensa-pay-products" }, productsText(o.products)),
                        t.td({ className: "txt-right txt-nowrap" }, money(o.total)),
                        t.td(null, statusLabel(ORDER_STATUSES, o.status)),
                        t.td(
                            null,
                            !o.payment
                                ? t.span({ className: "label sm danger" }, "nessuno")
                                : !o.payment.exists
                                ? t.span({ className: "label sm danger" }, "non esiste")
                                : statusLabel(PAYMENT_STATUSES, o.payment.status),
                        ),
                        t.td({ className: "txt-hint" }, deliveryShort(o)),
                        t.td(null, anomalyBadge(o.anomalies)),
                    )
                ),
            ),
        ),
    );
}

function ticketsTable(items) {
    return t.div(
        { className: "mensa-pay-table-wrapper" },
        t.table(
            { className: "mensa-pay-table" },
            t.thead(
                null,
                t.tr(
                    null,
                    t.th(null, "Ricevuto"),
                    t.th(null, "Biglietto"),
                    t.th(null, "Socio"),
                    t.th(null, "Inizio"),
                    t.th(null, "Visibile fino a"),
                    t.th(null, "Anomalie"),
                ),
            ),
            t.tbody(
                null,
                !items.length ? emptyRow(6, "Nessun biglietto con questi filtri.") : items.map((tk) =>
                    t.tr(
                        rowProps(tk.id),
                        t.td({ className: "min-width" }, t.a({ href: caseHref(tk.id) }, mensa.formatDate(tk.created))),
                        t.td(
                            null,
                            t.span(
                                { className: "mensa-pay-user" },
                                t.span({ className: "txt-ellipsis" }, tk.name || tk.id),
                                t.small({ className: "txt-hint txt-ellipsis" }, tk.description),
                            ),
                        ),
                        t.td(null, tk.user ? userCell(tk.user) : t.span({ className: "label sm danger" }, "nessuno")),
                        t.td({ className: "txt-nowrap" }, mensa.formatDate(tk.start_date) || "—"),
                        t.td({ className: "txt-nowrap" }, mensa.formatDate(tk.deadline) || "—"),
                        t.td(null, anomalyBadge(tk.anomalies)),
                    )
                ),
            ),
        ),
    );
}

// -------------------------------------------------------------------
// anomalie

const KIND_LABELS = { payment: "Pagamento", order: "Ordine", ticket: "Biglietto" };

function logsLink(filter, text) {
    return t.a({ href: "#/logs?filter=" + encodeURIComponent(filter) }, text);
}

function healthBox(h) {
    const providers = h.providers || [];
    const logs = h.logs || {};
    const stripe = providers.find((p) => p.provider == "stripe");
    return t.div(
        { className: "mensa-pay-card m-b-base" },
        t.h6({ className: "mensa-pay-card-title" }, t.i({ className: "ri-pulse-line", ariaHidden: true }), "Salute dei webhook"),
        anomalyAlerts(h.anomalies),
        t.div(
            { className: "mensa-pay-tiles" },
            ["stripe", "printful"].map((name) => {
                const p = providers.find((x) => x.provider == name);
                return tile(
                    name == "stripe" ? "Ultimo webhook Stripe" : "Ultimo webhook Printful",
                    p ? mensa.formatDate(p.last) : "mai",
                    p ? `${p.last7} negli ultimi 7 giorni · ${p.last30} in 30 · ${p.total} in tutto` : "nessun evento registrato",
                );
            }),
            tile(
                "Aperti dopo l'ultimo webhook Stripe",
                String(h.pending_after_last_stripe || 0),
                stripe ? "pagamenti creati dopo, non riusciti né annullati" : "pagamenti non riusciti né annullati",
            ),
        ),
        t.p(
            { className: "txt-hint txt-sm m-t-sm" },
            "processed_webhook_events registra un evento prima di elaborarlo e senza dire a cosa si riferisce: \"ricevuto\" non vuol dire \"andato a buon fine\". L'esito sta nei log delle richieste qui sotto.",
        ),
        t.h6({ className: "m-t-sm m-b-5" }, "Dai log di PocketBase"),
        () => {
            if (!logs.enabled) {
                return t.div({ className: "alert warning" }, t.p(null, "I log delle richieste sono disattivati (Impostazioni › Logs): non si vede l'esito dei webhook."));
            }
            if (logs.error) {
                return t.div({ className: "alert danger" }, t.p(null, logs.error));
            }
            return t.div(
                null,
                t.p(
                    { className: "txt-hint txt-sm" },
                    `I log durano ${logs.max_days} giorni. `,
                    logs.log_auth_id ? "L'id di chi fa la richiesta è salvato." : "L'id di chi fa la richiesta NON è salvato (Logs › \"log auth id\"): dalla pratica non si vedono i tentativi del socio.",
                    " ",
                    logsLink("data.url ~ '/api/payment/webhook' || data.url ~ '/api/cs/webhook/'", "Apri i webhook nei log"),
                ),
                logs.groups?.length
                    ? t.div(
                        { className: "mensa-pay-tiles" },
                        logs.groups.map((g) =>
                            tile(
                                LOG_GROUPS[g.group] || g.group,
                                g.total == 1 ? "1 richiesta" : `${g.total} richieste`,
                                (g.errors ? `${g.errors} con errore · ` : "nessun errore · ") + "ultima " + mensa.formatDate(g.last),
                                g.errors ? "danger" : "",
                            )
                        ),
                    )
                    : t.p({ className: "txt-hint" }, "Nessuna richiesta di pagamenti o webhook nei log."),
                logs.problems?.length ? t.h6({ className: "m-t-sm m-b-5" }, "Errori recenti") : null,
                logs.problems?.length ? logsTable(logs.problems) : null,
            );
        },
    );
}

function anomaliesView(res) {
    const items = res.items || [];
    return [
        healthBox(res.health || {}),
        t.div(
            { className: "mensa-pay-tiles" },
            tile("Gravi", String(res.counts?.danger || 0), null, res.counts?.danger ? "danger" : ""),
            tile("Da verificare", String(res.counts?.warning || 0), null, res.counts?.warning ? "warning" : ""),
            res.counts?.info ? tile("Informative", String(res.counts.info)) : null,
        ),
        res.truncated ? t.div({ className: "alert warning m-b-sm" }, t.p(null, "Mostrate solo le prime 500.")) : null,
        t.div(
            { className: "mensa-pay-table-wrapper" },
            t.table(
                { className: "mensa-pay-table" },
                t.thead(
                    null,
                    t.tr(
                        null,
                        t.th(null, "Cosa"),
                        t.th(null, "Socio"),
                        t.th({ className: "txt-right" }, "Importo"),
                        t.th(null, "Data"),
                        t.th(null, "Problema"),
                    ),
                ),
                t.tbody(
                    null,
                    !items.length ? emptyRow(5, "Nessuna anomalia.") : items.map((it) =>
                        t.tr(
                            rowProps(it.id),
                            t.td(
                                { className: "min-width" },
                                t.span(
                                    { className: "mensa-pay-user" },
                                    t.a({ href: caseHref(it.id) }, KIND_LABELS[it.kind] || it.kind),
                                    it.kind == "ticket" ? t.small({ className: "txt-hint txt-ellipsis" }, it.title) : null,
                                ),
                            ),
                            t.td(null, userCell(it.user)),
                            t.td({ className: "txt-right txt-nowrap" }, it.kind == "ticket" ? "—" : money(it.amount)),
                            t.td({ className: "txt-nowrap" }, mensa.formatDate(it.created)),
                            t.td(
                                { className: "mensa-pay-problems" },
                                it.anomalies.map((a) =>
                                    t.div(
                                        { className: `mensa-pay-problem ${a.severity}` },
                                        t.i({ className: SEVERITY[a.severity].icon, ariaHidden: true }),
                                        t.span(null, a.message),
                                    )
                                ),
                            ),
                        )
                    ),
                ),
            ),
        ),
        t.p(
            { className: "txt-hint txt-sm m-t-sm" },
            "Soglie: in elaborazione oltre " + Math.round((res.thresholds_hours?.processing_stale || 0) / 24)
                + " giorni; ordine pagato non inoltrato oltre " + Math.round((res.thresholds_hours?.paid_order_stuck || 0) / 24)
                + "; \"ordinato\" oltre " + Math.round((res.thresholds_hours?.ordered_stuck || 0) / 24)
                + "; \"in spedizione\" oltre " + Math.round((res.thresholds_hours?.shipping_stuck || 0) / 24)
                + "; nessun webhook Stripe oltre " + Math.round((res.thresholds_hours?.stripe_silence || 0) / 24) + ".",
        ),
    ];
}

function logsTable(entries) {
    if (!entries?.length) {
        return t.p({ className: "txt-hint" }, "Nessuna voce.");
    }
    return t.div(
        { className: "mensa-pay-table-wrapper" },
        t.table(
            { className: "mensa-pay-table mensa-pay-logs" },
            t.tbody(
                null,
                entries.map((l) =>
                    t.tr(
                        null,
                        t.td({ className: "min-width txt-nowrap" }, t.a({ href: "#/logs?logId=" + encodeURIComponent(l.id) }, mensa.formatDate(l.created))),
                        t.td(
                            null,
                            l.url ? t.code({ className: "txt-sm" }, `${l.method} ${l.url}`) : t.span(null, l.message),
                            l.group ? t.small({ className: "txt-hint m-l-5" }, LOG_GROUPS[l.group] || "") : null,
                            l.error ? t.div({ className: "txt-danger txt-sm" }, l.error) : null,
                            l.detail ? t.div({ className: "txt-hint txt-sm" }, l.detail) : null,
                        ),
                        t.td(
                            { className: "min-width" },
                            l.url
                                ? t.span({ className: `label sm ${l.status >= 400 ? "danger" : "success"}` }, String(l.status))
                                : t.span({ className: `label sm ${l.level >= 8 ? "danger" : l.level >= 4 ? "warning" : ""}` }, l.level >= 8 ? "errore" : l.level >= 4 ? "avviso" : "info"),
                        ),
                    )
                ),
            ),
        ),
    );
}

// -------------------------------------------------------------------
// pratica

function card(title, icon, ...children) {
    return t.section(
        { className: "mensa-pay-card m-b-base" },
        t.h6({ className: "mensa-pay-card-title" }, t.i({ className: icon, ariaHidden: true }), title),
        ...children,
    );
}

function caseView(c) {
    const all = [
        ...(c.payment?.anomalies || []),
        ...(c.orders || []).flatMap((o) => o.anomalies || []),
        ...(c.ticket?.anomalies || []),
    ];
    const order = { danger: 0, warning: 1, info: 2 };
    all.sort((a, b) => order[a.severity] - order[b.severity]);

    return t.div(
        { className: "mensa-pay-case" },
        all.length
            ? anomalyAlerts(all)
            : t.div({ className: "alert success m-b-sm" }, t.p(null, "Nessuna anomalia riconoscibile dai dati.")),
        t.div(
            { className: "mensa-pay-case-grid" },
            userCard(c),
            c.payment ? paymentCard(c.payment) : null,
            c.ticket ? ticketCard(c.ticket) : null,
        ),
        (c.orders || []).map((o) => orderCard(o)),
        c.kind == "payment" && c.payment?.type == "donazione"
            ? t.p({ className: "txt-hint txt-sm m-b-base" }, "Nessun ordine boutique punta a questo pagamento: per il backend è una donazione (non salva altro per distinguerle).")
            : null,
        c.webhooks ? webhooksCard(c) : null,
        c.user_id ? userLogsCard(c.user_logs) : null,
        c.user_id ? historyCard(c) : null,
    );
}

function userCard(c) {
    const u = c.user;
    if (!c.user_id) {
        return card(
            "Socio",
            "ri-user-line",
            t.div({ className: "alert danger" }, t.p(null, "Nessun socio collegato.")),
            c.ticket
                ? t.p(
                    { className: "txt-hint txt-sm m-t-sm" },
                    "Per farlo comparire in app va impostato user_id nel record del biglietto con l'id del socio (cercalo con l'email dei dati del cliente).",
                )
                : null,
        );
    }
    if (!u?.exists) {
        return card(
            "Socio",
            "ri-user-line",
            t.div({ className: "alert danger" }, t.p(null, "L'id ", t.code(null, c.user_id), " non corrisponde a nessun utente dell'app.")),
            t.p(null, t.a({ href: "#/utenti/" + encodeURIComponent(c.user_id) }, "Prova la scheda socio"), " (potrebbe essere nell'anagrafica senza account)."),
        );
    }
    return card(
        "Socio",
        "ri-user-line",
        kvTable([
            ["Nome", t.a({ href: "#/utenti/" + encodeURIComponent(u.id), title: "Scheda socio" }, u.name || u.id)],
            ["Email", u.email || "—"],
            ["Id", t.span(null, copyable(u.id), " ", recordLink("users", u.id))],
            ["Iscrizione", t.span(
                null,
                u.is_membership_active ? t.span({ className: "label sm success" }, "attiva") : t.span({ className: "label sm" }, "non attiva"),
                u.expire_membership ? " scade " + mensa.formatDay(u.expire_membership) : "",
            )],
            ["Customer Stripe", copyable(u.stripe_customer_id)],
            u.payment_methods?.length
                ? ["Metodi salvati", t.div(
                    null,
                    u.payment_methods.map((m) =>
                        t.div(
                            { className: "mensa-pay-method" },
                            t.i({ className: "ri-bank-card-line", ariaHidden: true }),
                            m.brand || m.last4 ? `${m.brand || "carta"} ···· ${m.last4 || "?"}` : "dettagli non salvati",
                            m.exp ? t.span({ className: "txt-hint" }, " scad. " + m.exp) : null,
                            " ",
                            m.payment_method_id ? t.code({ className: "txt-sm" }, m.payment_method_id) : null,
                        )
                    ),
                )]
                : null,
        ]),
    );
}

function paymentCard(p) {
    return card(
        p.type == "boutique" ? "Pagamento boutique" : "Donazione",
        "ri-bank-card-line",
        kvTable([
            ["Importo", t.strong(null, money(p.amount))],
            ["Stato", statusLabel(PAYMENT_STATUSES, p.status)],
            ["Creato", mensa.formatDate(p.created)],
            ["Aggiornato", t.span(null, mensa.formatDate(p.updated), t.small({ className: "txt-hint" }, " (lo stato cambia solo col webhook Stripe)"))],
            ["Id Stripe", copyable(p.stripe_code)],
            ["Id pagamento", t.span(null, copyable(p.id), " ", recordLink("payments", p.id))],
            p.description ? ["Descrizione", p.description] : null,
            p.link ? ["Link", p.link] : null,
        ]),
    );
}

function orderCard(o) {
    const d = o.delivery;
    return card(
        "Ordine boutique",
        "ri-shopping-bag-3-line",
        t.div(
            { className: "mensa-pay-case-grid" },
            kvTable([
                ["Stato interno", statusLabel(ORDER_STATUSES, o.status)],
                ["Stato Printful", t.span({ className: "txt-hint" }, "non salvato: il backend non registra l'ordine Printful e ignora i suoi webhook sugli ordini. Lo stato interno si aggiorna a mano.")],
                ["Totale", money(o.total)],
                ["Creato", mensa.formatDate(o.created)],
                ["Aggiornato", mensa.formatDate(o.updated)],
                ["Id ordine", t.span(null, copyable(o.id), " ", recordLink("boutique_orders", o.id))],
                o.payment
                    ? ["Pagamento", o.payment.exists
                        ? t.span(null, statusLabel(PAYMENT_STATUSES, o.payment.status), " ", money(o.payment.amount), " ", t.a({ href: caseHref(o.payment.id) }, "apri"))
                        : t.span({ className: "label sm danger" }, "non esiste (" + o.payment.id + ")")]
                    : ["Pagamento", t.span({ className: "label sm danger" }, "nessuno")],
            ]),
            t.div(
                null,
                t.div({ className: "mensa-pay-subtitle" }, "Indirizzo di spedizione"),
                d
                    ? kvTable(Object.entries(d).map(([k, v]) => [k, plainValue(v)]))
                    : o.delivery_text
                    ? t.pre({ className: "mensa-pay-pre" }, o.delivery_text)
                    : t.p({ className: "txt-hint" }, "Non presente (nessun codice lo scrive: c'è solo se inserito a mano)."),
            ),
        ),
        t.div({ className: "mensa-pay-subtitle m-t-sm" }, "Articoli"),
        t.div(
            { className: "mensa-pay-table-wrapper" },
            t.table(
                { className: "mensa-pay-table" },
                t.thead(null, t.tr(null, t.th(null, "Prodotto"), t.th(null, "Id Printful (uid)"), t.th({ className: "txt-right" }, "Prezzo attuale"), t.th(null, ""))),
                t.tbody(
                    null,
                    !o.products.length ? emptyRow(4, "Nessun articolo.") : o.products.map((p) =>
                        t.tr(
                            null,
                            t.td(null, p.exists ? p.name || p.id : t.span({ className: "txt-danger" }, p.id + " (non più in catalogo)")),
                            t.td(null, p.uid ? copyable(p.uid) : t.span({ className: "txt-hint" }, "—")),
                            t.td({ className: "txt-right" }, p.exists ? money(p.amount) : "—"),
                            t.td({ className: "min-width" }, p.exists ? recordLink("boutique", p.id) : null),
                        )
                    ),
                ),
            ),
        ),
    );
}

function ticketCard(tk) {
    const cd = tk.customer_data;
    return card(
        "Biglietto (app esterna)",
        "ri-coupon-3-line",
        kvTable([
            ["Nome", tk.name || "—"],
            ["Descrizione", tk.description || "—"],
            ["Ricevuto", mensa.formatDate(tk.created)],
            ["Inizio", mensa.formatDate(tk.start_date) || "—"],
            ["Fine", mensa.formatDate(tk.end_date) || "—"],
            ["Visibile in app fino a", mensa.formatDate(tk.deadline) || "—"],
            ["Riferimento", tk.internal_ref_id ? t.code(null, tk.internal_ref_id) : "—"],
            ["Link", tk.link ? copyable(tk.link) : "—"],
            ["Id biglietto", t.span(null, copyable(tk.id), " ", recordLink("tickets", tk.id))],
        ]),
        t.div({ className: "mensa-pay-subtitle m-t-sm" }, "Dati del cliente (dall'app esterna)"),
        cd
            ? kvTable(Object.entries(cd).map(([k, v]) => [k, plainValue(v)]))
            : tk.customer_text
            ? t.pre({ className: "mensa-pay-pre" }, tk.customer_text)
            : t.p({ className: "txt-hint" }, "Nessuno."),
    );
}

function webhooksCard(c) {
    const w = c.webhooks;
    const isTicket = c.kind == "ticket";
    return card(
        "Webhook e log",
        "ri-pulse-line",
        t.p(
            { className: "txt-hint txt-sm" },
            isTicket
                ? "I biglietti arrivano dall'app esterna (store-user-ticket), non da webhook: qui le richieste nei log attorno all'arrivo."
                : "Il DB non collega gli eventi ai pagamenti: qui ci sono quelli registrati tra la creazione e l'ultimo aggiornamento (−2/+5 minuti). Un evento registrato non vuol dire elaborato: viene segnato prima di elaborarlo.",
            " Finestra: ",
            mensa.formatDate(w.from),
            " – ",
            mensa.formatDate(w.to),
            ".",
        ),
        isTicket ? null : t.div({ className: "mensa-pay-subtitle" }, "Eventi registrati (processed_webhook_events)"),
        isTicket ? null : !w.events.length
            ? t.p({ className: "txt-hint" }, "Nessun evento nella finestra.")
            : t.div(
                { className: "mensa-pay-table-wrapper" },
                t.table(
                    { className: "mensa-pay-table" },
                    t.tbody(
                        null,
                        w.events.map((ev) =>
                            t.tr(
                                null,
                                t.td({ className: "min-width txt-nowrap" }, mensa.formatDate(ev.created)),
                                t.td({ className: "min-width" }, t.span({ className: "label sm" }, ev.provider)),
                                t.td(null, copyable(ev.event_id)),
                            )
                        ),
                    ),
                ),
            ),
        t.div({ className: "mensa-pay-subtitle m-t-sm" }, "Richieste nei log"),
        w.logs_error ? t.div({ className: "alert warning" }, t.p(null, w.logs_error)) : logsTable(w.logs),
    );
}

function userLogsCard(ul) {
    return card(
        "Richieste del socio",
        "ri-smartphone-line",
        !ul?.enabled
            ? t.p({ className: "txt-hint" }, "PocketBase non salva nei log l'id di chi fa la richiesta (Impostazioni › Logs › \"log auth id\"): i tentativi di pagamento del socio non si vedono.")
            : t.div(
                null,
                t.p({ className: "txt-hint txt-sm" }, "Ultime richieste del socio a /api/payment e all'app esterna (esito incluso)."),
                logsTable(ul.entries),
            ),
    );
}

function historyCard(c) {
    const h = c.history || {};
    const current = new Set([c.payment?.id, c.ticket?.id, ...(c.orders || []).map((o) => o.id)].filter(Boolean));
    const line = (id, date, label, extra, anomalies) =>
        t.tr(
            { className: current.has(id) ? "mensa-pay-current" : "" },
            t.td({ className: "min-width txt-nowrap" }, current.has(id) ? mensa.formatDate(date) : t.a({ href: caseHref(id) }, mensa.formatDate(date))),
            t.td(null, label),
            t.td(null, extra),
            t.td({ className: "min-width" }, anomalyBadge(anomalies)),
        );
    const rows = [
        ...(h.payments || []).map((p) => ({ date: p.created, row: line(p.id, p.created, (p.type == "boutique" ? "Pagamento boutique " : "Donazione ") + money(p.amount), statusLabel(PAYMENT_STATUSES, p.status), p.anomalies) })),
        ...(h.orders || []).map((o) => ({ date: o.created, row: line(o.id, o.created, "Ordine " + money(o.total), statusLabel(ORDER_STATUSES, o.status), o.anomalies) })),
        ...(h.tickets || []).map((tk) => ({ date: tk.created, row: line(tk.id, tk.created, "Biglietto: " + (tk.name || tk.id), t.span({ className: "txt-hint" }, tk.description), tk.anomalies) })),
    ].sort((a, b) => (a.date < b.date ? 1 : -1));
    return card(
        "Storico del socio",
        "ri-history-line",
        t.p({ className: "txt-hint txt-sm" }, "Ultimi 10 pagamenti, ordini e biglietti."),
        t.div(
            { className: "mensa-pay-table-wrapper" },
            t.table({ className: "mensa-pay-table" }, t.tbody(null, rows.length ? rows.map((r) => r.row) : emptyRow(4, "Niente."))),
        ),
    );
}
