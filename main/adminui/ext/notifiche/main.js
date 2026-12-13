// Pagina "Notifiche": storico delle notifiche salvate (user_notifications,
// raggruppate per invio) e invio manuale a un socio, a una regione o a tutti.
// Le route Go stanno in notifications.go e notifications_history.go; helper
// condivisi in window.mensa (ext/common/main.js).

mensa.loadCss("notifiche");
mensa.addHeaderLink({ href: "#/notifiche", icon: "ri-notification-3-line", label: "Notifiche", order: 50 });

app.routes.superuserOnly("#/notifiche", () => pageNotifications("history"));
app.routes.superuserOnly("#/notifiche/invia", () => pageNotifications("send"));

// -------------------------------------------------------------------

// data.type delle notifiche, come lo usano backend e app
const TYPE_LABELS = {
    admin_message: "Manuale",
    event: "Evento",
    deal: "Convenzione",
    single_document: "Documento",
    multiple_documents: "Documenti",
    ticket_purchase: "Biglietto",
    payment_update_status: "Pagamento",
    quid: "Quid",
    quid_article: "Articolo Quid",
    quid_pdf: "Quid PDF",
    local_office: "Sede locale",
    developer_message: "Messaggio sviluppatori",
    birthday: "Compleanno",
    account_confirmation: "Conferma account",
    data_export_confirmation: "Esportazione dati",
    leaderboard: "Classifica",
    medals: "Medaglie",
    podcast_episode: "Podcast",
};

function typeLabel(type) {
    if (!type) {
        return "Senza tipo";
    }
    return TYPE_LABELS[type] || type;
}

const TARGETS = [
    { value: "user", icon: "ri-user-line", label: "Un socio" },
    { value: "region", icon: "ri-map-pin-line", label: "Regione" },
    { value: "interest", icon: "ri-calendar-event-line", label: "Chi segue gli eventi di una regione" },
    { value: "all", icon: "ri-group-line", label: "Tutti" },
];

// collegamenti che l'app sa aprire toccando la notifica
const LINKS = [
    { value: "", label: "Nessuno (apre il dettaglio della notifica)" },
    { value: "event", label: "Evento", collection: "events", sort: "-when_start" },
    { value: "deal", label: "Convenzione", collection: "deals", sort: "-created" },
    { value: "local_office", label: "Sede locale", collection: "local_offices", sort: "name" },
];

const MAX_TITLE = 120;
const MAX_BODY = 600;
const CONFIRM_ALL = "TUTTI";

function ymd(d) {
    const p = (n) => String(n).padStart(2, "0");
    return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

function plural(n, one, many) {
    return `${n.toLocaleString("it-IT")} ${n == 1 ? one : many}`;
}

function percent(part, total) {
    return total ? Math.round((part / total) * 100) + "%" : "–";
}

function userHref(id) {
    return "#/collections?collection=users&record=" + encodeURIComponent(id);
}

function pageNotifications(mode) {
    const watchers = [];
    app.store.title = mode == "send" ? "Invia notifica" : "Notifiche";

    const page = t.div(
        {
            pbEvent: "pageMensaNotifications",
            className: "page page-mensa-notifications",
            onunmount: () => watchers.forEach((fn) => fn()),
        },
        t.div(
            { className: "page-content full-height" },
            t.header(
                { className: "page-header" },
                t.nav(
                    { className: "breadcrumbs" },
                    t.a({ className: "breadcrumb-item", href: "#/notifiche" }, "Notifiche"),
                    t.div({ className: "breadcrumb-item" }, mode == "send" ? "Invio manuale" : "Storico"),
                ),
            ),
            t.div(
                { className: "wrapper m-b-base" },
                t.div(
                    { className: "tabs-header m-b-sm" },
                    t.a(
                        { className: `tab-item ${mode == "history" ? "active" : ""}`, href: "#/notifiche" },
                        t.i({ className: "ri-history-line", ariaHidden: true }),
                        t.span({ className: "txt" }, "Storico"),
                    ),
                    t.a(
                        { className: `tab-item ${mode == "send" ? "active" : ""}`, href: "#/notifiche/invia" },
                        t.i({ className: "ri-send-plane-line", ariaHidden: true }),
                        t.span({ className: "txt" }, "Invia"),
                    ),
                ),
                mode == "send" ? sendView(watchers) : historyView(watchers),
            ),
        ),
    );
    return page;
}

// -------------------------------------------------------------------
// Ricerca soci, usata dal filtro dello storico e dall'invio a un socio.

function userPicker({ id, placeholder, onpick }) {
    const st = store({ search: "", results: [], loading: false, open: false });
    let seq = 0;

    const search = mensa.debounce(async () => {
        const q = st.search.trim();
        const my = ++seq;
        if (!q) {
            st.results = [];
            st.loading = false;
            return;
        }
        st.loading = true;
        try {
            const res = await mensa.api("/notifications/users?q=" + encodeURIComponent(q));
            if (my == seq) {
                st.results = res.items || [];
                st.open = true;
            }
        } catch (err) {
            if (my == seq) {
                app.toasts.error?.(mensa.errMessage(err, "Ricerca dei soci non riuscita."));
            }
        } finally {
            if (my == seq) {
                st.loading = false;
            }
        }
    }, 250);

    return t.div(
        { className: "mensa-user-picker", onunmount: () => search.cancel() },
        t.div(
            { className: "field" },
            t.input({
                id,
                type: "search",
                autocomplete: "off",
                placeholder,
                value: () => st.search,
                oninput: (e) => {
                    st.search = e.target.value;
                    search();
                },
                onfocus: () => (st.open = true),
                onkeydown: (e) => {
                    if (e.key == "Escape") {
                        st.open = false;
                    }
                },
            }),
        ),
        t.div(
            {
                className: "mensa-user-results",
                hidden: () => !st.open || !st.search.trim(),
            },
            () => {
                if (st.loading && !st.results.length) {
                    return t.div({ className: "p-10 txt-center" }, t.span({ className: "loader sm" }));
                }
                if (!st.results.length) {
                    return t.div({ className: "p-10 txt-hint" }, "Nessun socio trovato.");
                }
                return st.results.map((u) => {
                    return t.button(
                        {
                            type: "button",
                            className: "mensa-user-item",
                            onclick: () => {
                                st.open = false;
                                st.search = "";
                                st.results = [];
                                onpick(u);
                            },
                        },
                        t.span(
                            { className: "mensa-user-txt" },
                            t.strong({ className: "txt-ellipsis" }, u.name || u.id),
                            t.small({ className: "txt-hint txt-ellipsis" }, [u.email, "id " + u.id].filter(Boolean).join(" · ")),
                        ),
                        t.span(
                            { className: `label sm ${u.devices ? "success" : ""}` },
                            u.devices ? plural(u.devices, "dispositivo", "dispositivi") : "nessun dispositivo",
                        ),
                    );
                });
            },
        ),
    );
}

// -------------------------------------------------------------------
// Storico

function historyView(watchers) {
    const today = new Date();
    const from = new Date(today);
    from.setDate(from.getDate() - 29);

    const h = store({
        from: ymd(from),
        to: ymd(today),
        type: "",
        manual: false,
        q: "",
        user: null, // { id, name }
        items: [],
        page: 1,
        totalItems: 0,
        notifications: 0,
        seen: 0,
        types: [],
        isLoading: false,
        errorMsg: "",
        openKey: "",
        detail: null,
        detailLoading: false,
        get canLoadMore() {
            return h.items.length < h.totalItems;
        },
    });
    let seq = 0;

    function params(extra = {}) {
        const p = new URLSearchParams();
        if (h.from) {
            p.set("from", h.from);
        }
        if (h.to) {
            p.set("to", h.to);
        }
        if (h.type) {
            p.set("type", h.type);
        }
        if (h.manual) {
            p.set("manual", "1");
        }
        if (h.q.trim()) {
            p.set("q", h.q.trim());
        }
        if (h.user) {
            p.set("user", h.user.id);
        }
        for (const k in extra) {
            p.set(k, extra[k]);
        }
        return p.toString();
    }

    async function load(reset = true) {
        const my = ++seq;
        const page = reset ? 1 : h.page + 1;
        h.isLoading = true;
        h.errorMsg = "";
        if (reset) {
            h.openKey = "";
            h.detail = null;
        }
        try {
            const res = await mensa.api("/notifications/history?" + params({ page }));
            if (my != seq) {
                return;
            }
            h.items = reset ? res.items : h.items.concat(res.items);
            h.page = res.page;
            h.totalItems = res.total_items;
            h.notifications = res.notifications;
            h.seen = res.seen;
            h.types = res.types;
        } catch (err) {
            if (my == seq) {
                h.errorMsg = mensa.errMessage(err, "Impossibile caricare lo storico.");
            }
        } finally {
            if (my == seq) {
                h.isLoading = false;
            }
        }
    }

    async function toggleDetail(item) {
        if (h.openKey == item.key) {
            h.openKey = "";
            h.detail = null;
            return;
        }
        h.openKey = item.key;
        h.detail = null;
        h.detailLoading = true;
        try {
            const res = await mensa.api("/notifications/history/group?" + params({ key: item.key }));
            if (h.openKey == item.key) {
                h.detail = res;
            }
        } catch (err) {
            if (h.openKey == item.key) {
                h.openKey = "";
                app.toasts.error?.(mensa.errMessage(err, "Impossibile caricare il dettaglio."));
            }
        } finally {
            h.detailLoading = false;
        }
    }

    const reloadDebounced = mensa.debounce(() => load(true), 300);
    watchers.push(() => reloadDebounced.cancel());

    load(true);

    return t.div(
        { className: "mensa-notif-history" },
        t.div(
            { className: "mensa-notif-filters" },
            t.div(
                { className: "field" },
                t.label({ htmlFor: "mensa-notif-from" }, "Dal"),
                t.input({
                    id: "mensa-notif-from",
                    type: "date",
                    value: () => h.from,
                    onchange: (e) => {
                        h.from = e.target.value;
                        load(true);
                    },
                }),
            ),
            t.div(
                { className: "field" },
                t.label({ htmlFor: "mensa-notif-to" }, "Al"),
                t.input({
                    id: "mensa-notif-to",
                    type: "date",
                    value: () => h.to,
                    onchange: (e) => {
                        h.to = e.target.value;
                        load(true);
                    },
                }),
            ),
            t.div(
                { className: "field" },
                t.label({ htmlFor: "mensa-notif-type" }, "Tipo"),
                t.select(
                    {
                        id: "mensa-notif-type",
                        onchange: (e) => {
                            h.type = e.target.value;
                            load(true);
                        },
                    },
                    () => {
                        const opts = [t.option({ value: "", selected: h.type == "" }, "Tutti i tipi")];
                        const types = h.types.slice();
                        if (h.type && !types.some((x) => x.type == h.type)) {
                            types.push({ type: h.type, count: 0 });
                        }
                        for (const x of types) {
                            opts.push(t.option(
                                { value: x.type, selected: h.type == x.type },
                                `${typeLabel(x.type)} (${x.count.toLocaleString("it-IT")})`,
                            ));
                        }
                        return opts;
                    },
                ),
            ),
            t.div(
                { className: "field mensa-notif-q" },
                t.label({ htmlFor: "mensa-notif-q" }, "Testo"),
                t.input({
                    id: "mensa-notif-q",
                    type: "search",
                    placeholder: "Titolo, testo o chiave…",
                    value: () => h.q,
                    oninput: (e) => {
                        h.q = e.target.value;
                        reloadDebounced();
                    },
                }),
            ),
            t.div(
                { className: "field mensa-notif-user-filter" },
                t.label({ htmlFor: "mensa-notif-user" }, "Destinatario"),
                () => {
                    if (h.user) {
                        return t.div(
                            { className: "mensa-chip" },
                            t.i({ className: "ri-user-line", ariaHidden: true }),
                            t.span({ className: "txt-ellipsis" }, h.user.name || h.user.id),
                            t.button(
                                {
                                    type: "button",
                                    className: "btn xs circle transparent secondary",
                                    title: "Togli il filtro",
                                    onclick: () => {
                                        h.user = null;
                                        load(true);
                                    },
                                },
                                t.i({ className: "ri-close-line", ariaHidden: true }),
                            ),
                        );
                    }
                    return userPicker({
                        id: "mensa-notif-user",
                        placeholder: "Nome, mail o id…",
                        onpick: (u) => {
                            h.user = u;
                            load(true);
                        },
                    });
                },
            ),
            t.div(
                { className: "field mensa-notif-manual" },
                t.input({
                    id: "mensa-notif-manual",
                    type: "checkbox",
                    checked: () => h.manual,
                    onchange: (e) => {
                        h.manual = e.target.checked;
                        load(true);
                    },
                }),
                t.label({ htmlFor: "mensa-notif-manual" }, "Solo invii manuali"),
            ),
        ),
        t.div(
            { className: "mensa-notif-stats" },
            stat(() => h.totalItems, "invii"),
            stat(() => h.notifications, "notifiche (una per destinatario)"),
            stat(() => percent(h.seen, h.notifications), "lette"),
            t.span({ className: "loader sm", hidden: () => !h.isLoading }),
        ),
        t.div(
            { hidden: () => !h.errorMsg, className: "alert danger m-b-sm" },
            t.p(null, () => h.errorMsg),
        ),
        t.table(
            { className: "mensa-notif-table" },
            t.thead(
                null,
                t.tr(
                    null,
                    t.th({ className: "col-date" }, "Inviata"),
                    t.th(null, "Notifica"),
                    t.th({ className: "col-type" }, "Tipo"),
                    t.th({ className: "col-num" }, "Destinatari"),
                    t.th({ className: "col-num" }, "Lette"),
                ),
            ),
            t.tbody(
                null,
                () => {
                    if (!h.items.length) {
                        return t.tr(
                            null,
                            t.td(
                                { colSpan: 5, className: "txt-center txt-hint" },
                                h.isLoading ? t.span({ className: "loader sm" }) : "Nessuna notifica nel periodo scelto.",
                            ),
                        );
                    }
                    const rows = [];
                    for (const item of h.items) {
                        rows.push(historyRow(item, h, toggleDetail));
                        if (h.openKey == item.key) {
                            rows.push(t.tr(
                                { className: "mensa-notif-detail-row" },
                                t.td({ colSpan: 5 }, () => groupDetail(h)),
                            ));
                        }
                    }
                    return rows;
                },
            ),
        ),
        t.div(
            { className: "txt-center m-t-sm", hidden: () => !h.canLoadMore },
            t.button(
                {
                    type: "button",
                    className: () => `btn secondary ${h.isLoading ? "loading" : ""}`,
                    disabled: () => h.isLoading,
                    onclick: () => load(false),
                },
                t.span({ className: "txt" }, "Carica altri"),
            ),
        ),
    );
}

function stat(value, label) {
    return t.div(
        { className: "mensa-notif-stat" },
        t.strong(null, () => {
            const v = value();
            return typeof v == "number" ? v.toLocaleString("it-IT") : v;
        }),
        t.span({ className: "txt-hint" }, label),
    );
}

function historyRow(item, h, ontoggle) {
    return t.tr(
        {
            className: () => `mensa-notif-row ${h.openKey == item.key ? "active" : ""}`,
            tabIndex: 0,
            onclick: () => ontoggle(item),
            onkeydown: (e) => {
                if (e.key == "Enter" || e.key == " ") {
                    e.preventDefault();
                    ontoggle(item);
                }
            },
        },
        t.td(
            { className: "col-date" },
            t.span(null, mensa.formatDate(item.last)),
            item.count > 1 && mensa.formatDay(item.first) != mensa.formatDay(item.last)
                ? t.small({ className: "block txt-hint" }, "dal " + mensa.formatDate(item.first))
                : null,
        ),
        t.td(
            { className: "col-text" },
            t.div({ className: "mensa-notif-title" }, item.title || t.em({ className: "txt-hint" }, "(senza titolo)")),
            t.div({ className: "mensa-notif-desc txt-hint" }, item.description),
            item.tr ? t.code({ className: "mensa-notif-tr" }, item.tr) : null,
        ),
        t.td(
            { className: "col-type" },
            t.span({ className: `label ${item.manual ? "info" : ""}` }, typeLabel(item.type)),
            item.manual && item.type != "admin_message" ? t.small({ className: "block txt-hint" }, "manuale") : null,
        ),
        t.td(
            { className: "col-num" },
            item.count == 1 && item.user
                ? t.a(
                    { href: userHref(item.user), onclick: (e) => e.stopPropagation() },
                    item.user_name || item.user,
                )
                : item.count.toLocaleString("it-IT"),
        ),
        t.td(
            { className: "col-num" },
            t.span(null, percent(item.seen, item.count)),
            item.count > 1 ? t.small({ className: "block txt-hint" }, `${item.seen.toLocaleString("it-IT")} di ${item.count.toLocaleString("it-IT")}`) : null,
        ),
    );
}

function groupDetail(h) {
    if (h.detailLoading || !h.detail) {
        return t.div({ className: "txt-center p-10" }, t.span({ className: "loader sm" }));
    }
    const d = h.detail;
    const data = d.data && Object.keys(d.data).length ? JSON.stringify(d.data, null, 2) : "";
    return t.div(
        { className: "mensa-notif-detail" },
        t.div(
            { className: "mensa-notif-detail-meta" },
            t.div(
                null,
                t.div({ className: "mensa-notif-label" }, "Dati inviati all'app"),
                data ? t.pre({ className: "mensa-notif-pre" }, data) : t.p({ className: "txt-hint" }, "Nessun dato."),
                d.tr_named_params
                    ? t.div(
                        { className: "m-t-5" },
                        t.div({ className: "mensa-notif-label" }, "Parametri della traduzione"),
                        t.pre({ className: "mensa-notif-pre" }, d.tr_named_params),
                    )
                    : null,
            ),
        ),
        t.div({ className: "mensa-notif-label m-t-sm" }, `Destinatari (${d.count.toLocaleString("it-IT")}, lette ${percent(d.seen, d.count)})`),
        t.div(
            { className: "mensa-notif-recipients" },
            d.recipients.map((r) => {
                return t.div(
                    { className: "mensa-notif-recipient" },
                    r.user
                        ? t.a({ href: userHref(r.user), className: "txt-ellipsis" }, r.user_name || r.user)
                        : t.span({ className: "txt-hint" }, "(utente cancellato)"),
                    t.small({ className: "txt-hint" }, mensa.formatDate(r.created)),
                    r.seen
                        ? t.span({ className: "label sm success", title: "Letta il " + mensa.formatDate(r.seen) }, "letta")
                        : t.span({ className: "label sm" }, "non letta"),
                );
            }),
        ),
        d.truncated
            ? t.p({ className: "txt-hint txt-sm m-t-5" }, `Sono elencati i ${d.recipients.length} più recenti.`)
            : null,
    );
}

// -------------------------------------------------------------------
// Invio manuale

function sendView(watchers) {
    const s = store({
        kind: "user",
        user: null, // notifUser della preview
        region: "",
        interest: "",
        title: "",
        body: "",
        linkKind: "",
        linkId: "",
        linkName: "",
        linkSearch: "",
        linkResults: [],
        linkLoading: false,
        regions: null,
        regionsError: "",
        preview: null,
        previewLoading: false,
        previewError: "",
        isSending: false,
        errorMsg: "",
        sent: null,

        get target() {
            switch (s.kind) {
                case "user":
                    return s.user ? { kind: "user", user: s.user.id } : null;
                case "region":
                    return s.region ? { kind: "region", region: s.region } : null;
                case "interest":
                    return s.interest ? { kind: "interest", region: s.interest } : null;
                case "all":
                    return { kind: "all" };
            }
            return null;
        },
        get link() {
            return s.linkKind && s.linkId ? { kind: s.linkKind, id: s.linkId } : { kind: "", id: "" };
        },
        get canSend() {
            return !s.isSending
                && !s.previewLoading
                && !!s.target
                && !!s.preview?.audience?.people
                && !s.previewError
                && !!s.title.trim()
                && !!s.body.trim()
                && s.title.trim().length <= MAX_TITLE
                && s.body.trim().length <= MAX_BODY
                && (!s.linkKind || !!s.linkId);
        },
    });
    let previewSeq = 0;
    let linkSeq = 0;

    async function loadRegions() {
        try {
            s.regions = await mensa.api("/notifications/regions");
        } catch (err) {
            s.regionsError = mensa.errMessage(err, "Impossibile caricare le regioni.");
        }
    }

    async function refreshPreview() {
        const my = ++previewSeq;
        const target = s.target;
        s.previewError = "";
        if (!target) {
            s.preview = null;
            s.previewLoading = false;
            return;
        }
        s.previewLoading = true;
        try {
            const res = await mensa.api("/notifications/preview", {
                method: "POST",
                body: { target, link: s.link },
            });
            if (my == previewSeq) {
                s.preview = res;
            }
        } catch (err) {
            if (my == previewSeq) {
                s.preview = null;
                s.previewError = mensa.errMessage(err, "Impossibile calcolare i destinatari.");
            }
        } finally {
            if (my == previewSeq) {
                s.previewLoading = false;
            }
        }
    }
    const previewDebounced = mensa.debounce(refreshPreview, 200);

    const searchLinks = mensa.debounce(async () => {
        const opt = LINKS.find((l) => l.value == s.linkKind);
        if (!opt?.collection) {
            return;
        }
        const my = ++linkSeq;
        s.linkLoading = true;
        const q = s.linkSearch.trim();
        const filters = [];
        if (q) {
            filters.push(app.pb.filter("name ~ {:q} || id = {:q}", { q }));
        }
        if (opt.value == "local_office") {
            filters.push("slug != ''");
        }
        try {
            const list = await app.pb.collection(opt.collection).getList(1, 10, {
                filter: filters.map((f) => "(" + f + ")").join(" && "),
                sort: opt.sort,
                fields: "id,name,slug,when_start",
                requestKey: null,
            });
            if (my == linkSeq) {
                s.linkResults = list.items;
            }
        } catch (err) {
            if (my == linkSeq) {
                app.toasts.error?.(mensa.errMessage(err, "Ricerca non riuscita."));
            }
        } finally {
            if (my == linkSeq) {
                s.linkLoading = false;
            }
        }
    }, 250);

    watchers.push(() => {
        previewDebounced.cancel();
        searchLinks.cancel();
    });

    function setKind(kind) {
        s.kind = kind;
        s.sent = null;
        previewDebounced();
    }

    function resetForm() {
        s.title = "";
        s.body = "";
        s.linkKind = "";
        s.linkId = "";
        s.linkName = "";
        s.linkResults = [];
        s.linkSearch = "";
    }

    async function doSend(confirmWord) {
        s.isSending = true;
        s.errorMsg = "";
        try {
            const res = await mensa.api("/notifications/send", {
                method: "POST",
                body: {
                    target: s.target,
                    link: s.link,
                    title: s.title.trim(),
                    body: s.body.trim(),
                    confirm: confirmWord || "",
                },
            });
            s.sent = res;
            resetForm();
            app.toasts.success?.(res.async
                ? `Invio a ${plural(res.audience.people, "persona", "persone")} avviato.`
                : "Notifica inviata.");
            return true;
        } catch (err) {
            s.errorMsg = mensa.errMessage(err, "Invio non riuscito.");
            return false;
        } finally {
            s.isSending = false;
        }
    }

    function confirmSend() {
        if (!s.canSend) {
            return;
        }
        const a = s.preview.audience;
        const isAll = s.kind == "all";
        const c = store({ step: 1, typed: "", error: "" });
        const summary = {
            target: targetSummary(s, a),
            title: s.title.trim(),
            body: s.body.trim(),
            link: s.preview.link_label || "",
        };

        app.modals.confirm(
            t.div(
                { className: "mensa-notif-confirm" },
                () => {
                    if (c.step == 1) {
                        return t.div(
                            null,
                            t.h6({ className: "m-b-sm" }, "Inviare questa notifica?"),
                            t.dl(
                                { className: "mensa-notif-summary" },
                                t.dt(null, "Destinatari"),
                                t.dd(null, summary.target),
                                t.dt(null, "Arriva a"),
                                t.dd(null, audienceText(a)),
                                t.dt(null, "Titolo"),
                                t.dd(null, summary.title),
                                t.dt(null, "Testo"),
                                t.dd({ className: "mensa-notif-pre-wrap" }, summary.body),
                                summary.link ? t.dt(null, "Apre") : null,
                                summary.link ? t.dd(null, summary.link) : null,
                            ),
                            t.p({ className: "txt-hint txt-sm m-t-sm" }, "Una volta partita non si può ritirare."),
                        );
                    }
                    return t.div(
                        null,
                        t.h6({ className: "m-b-sm txt-danger" }, "Seconda conferma: invio a tutti"),
                        t.p(
                            null,
                            `La notifica arriva a ${plural(a.people, "persona", "persone")} (${plural(a.devices, "dispositivo", "dispositivi")}), `
                                + "comprese quelle che hanno spento le notifiche generali.",
                        ),
                        t.div(
                            { className: "field m-t-sm" },
                            t.label({ htmlFor: "mensa-notif-confirm-all" }, `Per confermare scrivi ${CONFIRM_ALL}`),
                            t.input({
                                id: "mensa-notif-confirm-all",
                                type: "text",
                                autocomplete: "off",
                                value: () => c.typed,
                                oninput: (e) => {
                                    c.typed = e.target.value;
                                    c.error = "";
                                },
                            }),
                        ),
                        t.p({ className: "txt-danger txt-sm m-t-5", hidden: () => !c.error }, () => c.error),
                    );
                },
            ),
            async () => {
                if (isAll && c.step == 1) {
                    c.step = 2;
                    setTimeout(() => document.getElementById("mensa-notif-confirm-all")?.focus(), 50);
                    return false;
                }
                if (isAll && c.typed.trim() != CONFIRM_ALL) {
                    c.error = `Scrivi ${CONFIRM_ALL} in maiuscolo.`;
                    return false;
                }
                await doSend(isAll ? CONFIRM_ALL : "");
            },
            null,
            {
                className: "",
                // un elemento e non una funzione: confirm.js chiama le
                // funzioni con un argomento che li` non esiste
                yesButton: t.span({ className: "txt" }, () => (isAll && c.step == 1 ? "Continua" : "Invia")),
                noButton: "Annulla",
            },
        );
    }

    loadRegions();

    return t.form(
        {
            className: "mensa-notif-send",
            inert: () => s.isSending,
            onsubmit: (e) => {
                e.preventDefault();
                confirmSend();
            },
        },
        () => {
            if (!s.sent) {
                return null;
            }
            const a = s.sent.audience;
            return t.div(
                { className: "alert success m-b-sm" },
                t.p(
                    null,
                    s.sent.async
                        ? `Invio avviato a ${plural(a.people, "persona", "persone")}: continua in background, lo storico si riempie man mano. `
                        : `Notifica inviata a ${a.label}. `,
                    t.a({ href: "#/notifiche" }, "Vai allo storico"),
                ),
            );
        },
        t.h6({ className: "mensa-notif-section" }, "1. Destinatari"),
        t.div(
            { className: "mensa-notif-targets", role: "radiogroup" },
            TARGETS.map((opt) => {
                return t.button(
                    {
                        type: "button",
                        role: "radio",
                        ariaChecked: () => (s.kind == opt.value ? "true" : "false"),
                        className: () => `mensa-notif-target ${s.kind == opt.value ? "active" : ""} ${opt.value == "all" ? "danger" : ""}`,
                        onclick: () => setKind(opt.value),
                    },
                    t.i({ className: opt.icon, ariaHidden: true }),
                    t.span(null, opt.label),
                );
            }),
        ),
        () => targetFields(s, previewDebounced),
        t.h6({ className: "mensa-notif-section" }, "2. Messaggio"),
        t.div(
            { className: "field" },
            t.label({ htmlFor: "mensa-notif-title" }, "Titolo"),
            t.input({
                id: "mensa-notif-title",
                type: "text",
                maxLength: MAX_TITLE,
                required: true,
                placeholder: "Es. Assemblea dei soci",
                value: () => s.title,
                oninput: (e) => (s.title = e.target.value),
            }),
        ),
        t.div({ className: "field-help mensa-counter" }, () => `${s.title.length}/${MAX_TITLE}`),
        t.div(
            { className: "field m-t-sm" },
            t.label({ htmlFor: "mensa-notif-body" }, "Testo"),
            t.textarea({
                id: "mensa-notif-body",
                rows: 4,
                maxLength: MAX_BODY,
                required: true,
                placeholder: "Il testo della notifica. Sul telefono se ne vedono le prime righe, nell'app tutto.",
                value: () => s.body,
                oninput: (e) => (s.body = e.target.value),
            }),
        ),
        t.div({ className: "field-help mensa-counter" }, () => `${s.body.length}/${MAX_BODY}`),
        t.div(
            { className: "field m-t-sm" },
            t.label({ htmlFor: "mensa-notif-link" }, "Toccandola apre (facoltativo)"),
            t.select(
                {
                    id: "mensa-notif-link",
                    onchange: (e) => {
                        s.linkKind = e.target.value;
                        s.linkId = "";
                        s.linkName = "";
                        s.linkSearch = "";
                        s.linkResults = [];
                        previewDebounced();
                        if (s.linkKind) {
                            searchLinks();
                        }
                    },
                },
                LINKS.map((l) => t.option({ value: l.value, selected: () => s.linkKind == l.value }, l.label)),
            ),
        ),
        () => linkFields(s, searchLinks, previewDebounced),
        t.h6({ className: "mensa-notif-section" }, "3. Anteprima"),
        notificationMock(s),
        () => audienceBox(s),
        t.div(
            { hidden: () => !s.errorMsg, className: "alert danger m-t-sm" },
            t.p(null, () => s.errorMsg),
        ),
        t.div(
            { className: "flex m-t-sm" },
            t.p(
                { className: "txt-hint txt-sm m-r-auto" },
                "Prima dell'invio viene chiesta una conferma con il riepilogo.",
            ),
            t.button(
                {
                    type: "submit",
                    className: () => `btn expanded ${s.kind == "all" ? "danger" : ""} ${s.isSending ? "loading" : ""}`,
                    disabled: () => !s.canSend,
                },
                t.i({ className: "ri-send-plane-line", ariaHidden: true }),
                t.span({ className: "txt" }, () => (s.kind == "all" ? "Invia a tutti…" : "Invia…")),
            ),
        ),
    );
}

function regionOptionLabel(r) {
    const offices = r.offices?.length ? ` (${r.offices.join(", ")})` : "";
    return `${r.key}${offices} · ${plural(r.people, "persona", "persone")}`;
}

function targetFields(s, onchange) {
    switch (s.kind) {
        case "user":
            if (s.user) {
                return userCard(s.user, () => {
                    s.user = null;
                    onchange();
                });
            }
            return t.div(
                { className: "m-t-sm" },
                userPicker({
                    id: "mensa-notif-send-user",
                    placeholder: "Cerca il socio per nome, mail o id…",
                    onpick: (u) => {
                        // i dettagli (dispositivi) arrivano con l'anteprima
                        s.user = { id: u.id, name: u.name, email: u.email, devices: null };
                        onchange();
                    },
                }),
            );

        case "region":
        case "interest": {
            const list = s.kind == "region" ? s.regions?.region : s.regions?.interest;
            const field = s.kind;
            return t.div(
                { className: "m-t-sm" },
                t.div(
                    { className: "field" },
                    t.label({ htmlFor: "mensa-notif-region" }, "Regione"),
                    t.select(
                        {
                            id: "mensa-notif-region",
                            disabled: !list,
                            onchange: (e) => {
                                s[field] = e.target.value;
                                onchange();
                            },
                        },
                        t.option({ value: "", selected: () => !s[field] }, list ? "- Scegli -" : "Caricamento…"),
                        (list || []).map((r) => t.option(
                            { value: r.key, selected: () => s[field] == r.key, disabled: !r.people },
                            regionOptionLabel(r),
                        )),
                    ),
                ),
                t.p(
                    { className: "field-help" },
                    s.kind == "region"
                        ? "Soci attivi del registro con residenza nella regione (come le medaglie di regione: Valle d'Aosta va con il Piemonte, Basilicata con la Puglia). Solo chi usa l'app."
                        : "Chi ha scelto nell'app di ricevere le notifiche degli eventi di questa regione: gli stessi destinatari di un nuovo evento locale.",
                ),
                s.regionsError ? t.div({ className: "alert danger m-t-5" }, t.p(null, s.regionsError)) : null,
            );
        }

        case "all":
            return t.div(
                { className: "alert warning m-t-sm" },
                t.p(
                    null,
                    "La notifica arriva a tutti gli utenti dell'app, anche a chi ha spento le notifiche generali (come il messaggio degli sviluppatori). ",
                    "Viene chiesta una seconda conferma.",
                ),
            );
    }
    return null;
}

function userCard(user, onclear) {
    return t.div(
        { className: "mensa-notif-selected m-t-sm" },
        t.i({ className: "ri-user-line", ariaHidden: true }),
        t.div(
            { className: "flex-fill" },
            t.strong(null, user.name || user.id),
            t.div({ className: "txt-hint txt-sm" }, [user.email, "id " + user.id].filter(Boolean).join(" · ")),
        ),
        t.a({ href: userHref(user.id), className: "btn sm transparent secondary", target: "_blank" }, "Apri"),
        t.button({ type: "button", className: "btn sm transparent secondary", onclick: onclear }, "Cambia"),
    );
}

function linkFields(s, onsearch, onchange) {
    if (!s.linkKind) {
        return null;
    }
    if (s.linkId) {
        return t.div(
            { className: "mensa-notif-selected m-t-5" },
            t.i({ className: "ri-link", ariaHidden: true }),
            t.div(
                { className: "flex-fill" },
                t.strong(null, s.linkName || s.linkId),
                t.div({ className: "txt-hint txt-sm" }, (s.linkKind == "local_office" ? "slug " : "id ") + s.linkId),
            ),
            t.button(
                {
                    type: "button",
                    className: "btn sm transparent secondary",
                    onclick: () => {
                        s.linkId = "";
                        s.linkName = "";
                        onchange();
                        onsearch();
                    },
                },
                "Cambia",
            ),
        );
    }
    return t.div(
        { className: "m-t-5" },
        t.div(
            { className: "field" },
            t.input({
                type: "search",
                autocomplete: "off",
                placeholder: "Cerca per nome…",
                value: () => s.linkSearch,
                oninput: (e) => {
                    s.linkSearch = e.target.value;
                    onsearch();
                },
            }),
        ),
        t.div(
            { className: "mensa-notif-list" },
            () => {
                if (s.linkLoading && !s.linkResults.length) {
                    return t.div({ className: "block txt-center p-10" }, t.span({ className: "loader sm" }));
                }
                if (!s.linkResults.length) {
                    return t.div({ className: "txt-hint p-10" }, "Nessun risultato.");
                }
                return s.linkResults.map((r) => {
                    return t.button(
                        {
                            type: "button",
                            className: "mensa-notif-item",
                            onclick: () => {
                                s.linkId = s.linkKind == "local_office" ? r.slug : r.id;
                                s.linkName = r.name;
                                onchange();
                            },
                        },
                        t.span({ className: "txt txt-ellipsis flex-fill" }, r.name || r.id),
                        r.when_start ? t.small({ className: "txt-hint" }, mensa.formatDate(r.when_start)) : null,
                    );
                });
            },
        ),
    );
}

function notificationMock(s) {
    return t.div(
        { className: "mensa-notif-mock" },
        t.div({ className: "mensa-notif-mock-icon" }, t.i({ className: "ri-notification-3-fill", ariaHidden: true })),
        t.div(
            { className: "mensa-notif-mock-txt" },
            t.div(
                { className: "mensa-notif-mock-head" },
                t.strong(null, "Mensa Italia"),
                t.small({ className: "txt-hint" }, "adesso"),
            ),
            t.div({ className: "mensa-notif-mock-title" }, () => s.title.trim() || "Titolo della notifica"),
            t.div({ className: "mensa-notif-mock-body" }, () => s.body.trim() || "Testo della notifica"),
        ),
    );
}

function audienceText(a) {
    const parts = [plural(a.people, "persona", "persone")];
    parts.push(`${plural(a.devices, "dispositivo", "dispositivi")} riceveranno la push`);
    const noDevice = a.people - a.with_device;
    if (noDevice > 0) {
        parts.push(`${plural(noDevice, "persona", "persone")} senza dispositivo la vedrà solo nell'app`);
    }
    return parts.join(" · ");
}

function targetSummary(s, a) {
    switch (s.kind) {
        case "user":
            return "Il socio " + a.label;
        case "region":
            return "Soci residenti in " + a.label;
        case "interest":
            return "Chi segue gli eventi di " + a.label;
        case "all":
            return "Tutti gli utenti dell'app";
    }
    return a.label;
}

function audienceBox(s) {
    if (!s.target) {
        return t.div({ className: "mensa-notif-audience txt-hint" }, "Scegli i destinatari per vedere a quante persone arriva.");
    }
    if (s.previewError) {
        return t.div({ className: "alert danger m-t-sm" }, t.p(null, s.previewError));
    }
    const a = s.preview?.audience;
    if (!a) {
        return t.div({ className: "mensa-notif-audience txt-center" }, t.span({ className: "loader sm" }));
    }
    const notes = [];
    if (a.notify_off) {
        notes.push(a.notify_off_excluded
            ? `${plural(a.notify_off, "persona ha", "persone hanno")} spento le notifiche generali: esclus${a.notify_off == 1 ? "a" : "e"}.`
            : s.kind == "user"
                ? "Questo socio ha spento le notifiche generali: la riceve lo stesso."
                : `${plural(a.notify_off, "persona ha", "persone hanno")} spento le notifiche generali, ma la ricev${a.notify_off == 1 ? "e" : "ono"} lo stesso.`);
    }
    if (a.not_in_app) {
        notes.push(`${plural(a.not_in_app, "socio", "soci")} della regione non usa${a.not_in_app == 1 ? "" : "no"} l'app: esclus${a.not_in_app == 1 ? "o" : "i"}.`);
    }
    if (a.people && !a.devices) {
        notes.push("Nessun dispositivo registrato: nessuna push, solo la notifica nell'app.");
    }

    return t.div(
        { className: () => `mensa-notif-audience ${s.previewLoading ? "loading" : ""}` },
        t.div(
            { className: "mensa-notif-audience-nums" },
            stat(() => a.people, a.people == 1 ? "persona" : "persone"),
            stat(() => a.devices, a.devices == 1 ? "dispositivo" : "dispositivi"),
            stat(() => a.people - a.with_device, "solo nell'app"),
        ),
        s.preview.link_label ? t.p({ className: "txt-sm m-t-5" }, "Toccandola apre: " + s.preview.link_label) : null,
        notes.length ? t.ul({ className: "mensa-notif-notes txt-sm" }, notes.map((n) => t.li(null, n))) : null,
        a.user ? userDevices(a.user) : null,
        !a.people ? t.div({ className: "alert warning m-t-5" }, t.p(null, "Nessun destinatario: non si può inviare.")) : null,
    );
}

function userDevices(u) {
    return t.div(
        { className: "m-t-sm" },
        t.div({ className: "mensa-notif-label" }, "Dispositivi del socio"),
        u.devices.length
            ? t.table(
                { className: "mensa-notif-devices" },
                t.thead(null, t.tr(null, t.th(null, "Dispositivo"), t.th(null, "Lingua"), t.th(null, "Registrato"), t.th(null, "Ultimo aggiornamento"))),
                t.tbody(
                    null,
                    u.devices.map((d) => t.tr(
                        null,
                        t.td(null, d.name || "—"),
                        t.td(null, d.language || "—"),
                        t.td(null, mensa.formatDate(d.created)),
                        t.td(null, mensa.formatDate(d.updated)),
                    )),
                ),
            )
            : t.p({ className: "txt-hint txt-sm" }, "Nessun dispositivo registrato."),
    );
}
