// Pagina "Utenti": cerca un socio e mostra in una scheda tutto quello che
// sappiamo di lui (app, registro soci di Area32, ruoli, attivita`, soldi,
// notifiche, app esterne). Sola lettura: per modificare si apre il record
// nella dashboard. Dati da /api/admin/users (main/adminui/users.go), helper
// condivisi in window.mensa (ext/common/main.js).

mensa.loadCss("utenti");
mensa.addHeaderLink({ href: "#/utenti", icon: "ri-user-search-line", label: "Utenti", order: 20 });

app.routes.superuserOnly("#/utenti", (route) => usersPage(route));
app.routes.superuserOnly("#/utenti/{id}", (route) => usersPage(route));

// -------------------------------------------------------------------

// Ogni route ricrea la pagina: la ricerca della sidebar si tiene qui, cosi`
// aprendo un risultato la lista resta.
const usersLastSearch = { q: "", items: [], done: false };

const USERS_KINDS = {
    joined: "Ingresso",
    left: "Uscita",
    moved_in: "Arrivato da un'altra regione",
    moved_out: "Trasferito in un'altra regione",
};

const USERS_ACCESS_LEVELS = {
    free: { label: "free", cls: "success" },
    watched: { label: "watched", cls: "warning" },
    blocked: { label: "blocked", cls: "danger" },
};

const USERS_PAYMENT_STATUS = {
    succeeded: "success",
    processing: "info",
    canceled: "danger",
};

const USERS_EXPORT_STATUS = {
    pending: "warning",
    approved: "info",
    consumed: "success",
    denied: "danger",
    expired: "",
};

const USERS_BOARDS = { members: "Soci", regions: "Regioni", secretaries: "Segretari" };

// Le sezioni della scheda, per i bottoni di navigazione in alto.
const USERS_NAV = [
    { id: "mensa-u-access", label: "Iscrizione" },
    { id: "mensa-u-registry", label: "Registro soci" },
    { id: "mensa-u-roles", label: "Sede e ruoli" },
    { id: "mensa-u-devices", label: "Dispositivi" },
    { id: "mensa-u-stamps", label: "Timbri" },
    { id: "mensa-u-events", label: "Eventi" },
    { id: "mensa-u-medals", label: "Medaglie" },
    { id: "mensa-u-money", label: "Pagamenti" },
    { id: "mensa-u-notifications", label: "Notifiche" },
    { id: "mensa-u-external", label: "App esterne" },
    { id: "mensa-u-owned", label: "Gestisce" },
];

function usersRecordHref(collection, id) {
    return `#/collections?collection=${encodeURIComponent(collection)}&record=${encodeURIComponent(id)}`;
}

function usersCollectionHref(sec) {
    return `#/collections?collection=${encodeURIComponent(sec.collection)}&filter=${encodeURIComponent(sec.filter)}`;
}

function usersMoney(cents) {
    if (cents === null || cents === undefined || cents === "") {
        return "";
    }
    return (Number(cents) / 100).toLocaleString("it-IT", { style: "currency", currency: "EUR" });
}

function usersYesNo(v, yesCls = "success", noCls = "") {
    return v
        ? t.span({ className: `label sm ${yesCls}` }, "Sì")
        : t.span({ className: `label sm ${noCls}` }, "No");
}

function usersEmpty(v) {
    return v === null || v === undefined || v === "" || (Array.isArray(v) && !v.length);
}

function usersDash(v) {
    return usersEmpty(v) ? t.span({ className: "txt-hint" }, "—") : v;
}

function usersInitials(name) {
    return (name || "?").split(/\s+/).filter(Boolean).slice(0, 2).map((w) => w[0].toUpperCase()).join("");
}

// -------------------------------------------------------------------

function usersPage(route) {
    const userId = route?.params?.id || "";
    const uid = "mensa_users_" + app.utils.randomString();

    app.store.title = "Utenti";

    const data = store({
        q: usersLastSearch.q,
        results: usersLastSearch.items,
        searched: usersLastSearch.done,
        isSearching: false,

        overview: null,
        isLoading: false,
        errorMsg: "",
    });

    async function search() {
        const q = data.q.trim();
        data.isSearching = true;
        try {
            const res = await mensa.api("/users?q=" + encodeURIComponent(q), { requestKey: uid + "search" });
            data.results = res.items || [];
            data.searched = !!q;
            data.isSearching = false;
            Object.assign(usersLastSearch, { q: data.q, items: data.results, done: data.searched });
        } catch (err) {
            if (!err?.isAbort) {
                data.isSearching = false;
                app.toasts.error?.(mensa.errMessage(err, "Ricerca non riuscita."));
            }
        }
    }
    const searchLater = mensa.debounce(search, 300);

    async function load(id) {
        data.isLoading = true;
        data.errorMsg = "";
        try {
            data.overview = await mensa.api("/users/" + encodeURIComponent(id), { requestKey: uid + "user" });
            app.store.title = data.overview.name || "Utente " + id;
            data.isLoading = false;
        } catch (err) {
            if (!err?.isAbort) {
                data.isLoading = false;
                data.errorMsg = mensa.errMessage(err, "Utente non trovato.");
            }
        }
    }

    if (!usersLastSearch.items.length && !usersLastSearch.done) {
        search();
    }
    if (userId) {
        load(userId);
    }

    return t.div(
        {
            pbEvent: "pageMensaUsers",
            className: "page page-mensa-users",
            onunmount: () => {
                searchLater.cancel();
                app.pb.cancelRequest(uid + "search");
                app.pb.cancelRequest(uid + "user");
            },
        },
        usersSidebar(data, userId, {
            oninput: (v) => {
                data.q = v;
                searchLater();
            },
            onenter: () => {
                searchLater.cancel();
                const q = data.q.trim().toLowerCase();
                // una tessera esatta, o un solo risultato: si apre subito
                const exact = data.results.find((r) => r.id == q);
                if (exact || data.results.length == 1) {
                    window.location.hash = "#/utenti/" + (exact || data.results[0]).id;
                    return;
                }
                search();
            },
        }),
        t.div(
            { className: "page-content full-height" },
            t.header(
                { className: "page-header" },
                t.nav(
                    { className: "breadcrumbs" },
                    t.a({ className: "breadcrumb-item", href: "#/utenti" }, "Utenti"),
                    () => userId
                        ? t.div({ className: "breadcrumb-item" }, () => data.overview?.name || userId)
                        : null,
                ),
                t.div(
                    { className: "page-header-primary-btns" },
                    () => {
                        if (!userId || !data.overview) {
                            return null;
                        }
                        return t.button(
                            {
                                type: "button",
                                className: "btn sm outline",
                                disabled: () => data.isLoading,
                                onclick: () => load(userId),
                            },
                            t.i({ className: "ri-refresh-line", ariaHidden: true }),
                            t.span({ className: "txt" }, "Ricarica"),
                        );
                    },
                ),
            ),
            t.div(
                { className: "wrapper m-b-base" },
                t.div(
                    { hidden: () => !data.errorMsg, className: "alert danger m-b-sm" },
                    t.p(null, () => data.errorMsg),
                ),
                () => {
                    if (!userId) {
                        return usersWelcome();
                    }
                    if (data.isLoading && !data.overview) {
                        return t.div({ className: "block txt-center m-t-base" }, t.span({ className: "loader lg" }));
                    }
                    if (data.overview) {
                        return usersOverview(data.overview);
                    }
                },
            ),
        ),
    );
}

function usersSidebar(data, activeId, handlers) {
    return app.components.pageSidebar(
        { className: "mensa-users-sidebar", widthHistoryKey: "mensaUsersSidebarWidth" },
        t.div(
            { className: "sidebar-search" },
            t.div(
                { className: "fields" },
                t.div(
                    { className: "field" },
                    t.input({
                        className: "p-r-5",
                        type: "text",
                        autocomplete: "off",
                        placeholder: "Nome, email, tessera…",
                        value: () => data.q,
                        oninput: (e) => handlers.oninput(e.target.value),
                        onkeydown: (e) => {
                            if (e.key == "Enter") {
                                e.preventDefault();
                                handlers.onenter();
                            }
                        },
                    }),
                ),
                t.div(
                    { className: "field addon p-l-0 p-r-5 gap-0" },
                    t.button(
                        {
                            hidden: () => !data.q.length,
                            type: "button",
                            className: "btn sm circle transparent secondary",
                            ariaDescription: app.attrs.tooltip("Pulisci", "left"),
                            onclick: () => handlers.oninput(""),
                        },
                        t.i({ className: "ri-close-line", ariaHidden: true }),
                    ),
                ),
            ),
        ),
        () => {
            if (data.isSearching && !data.results.length) {
                return t.div({ className: "sidebar-content txt-center" }, t.span({ className: "loader sm" }));
            }
        },
        t.nav(
            { className: "sidebar-content scrollable" },
            t.details(
                { className: "nav-group", open: true },
                t.summary(
                    { tabIndex: -1, onfocusout: () => false, onclick: () => false, onkeyup: () => false },
                    () => data.searched ? "Risultati" : "Ultimi iscritti all'app",
                ),
                () => {
                    if (!data.isSearching && !data.results.length) {
                        return t.span(
                            { className: "txt-hint p-5" },
                            data.searched ? "Nessun socio trovato." : "Nessun utente.",
                        );
                    }
                    return data.results.map((r) => {
                        return t.a(
                            {
                                href: "#/utenti/" + r.id,
                                className: `nav-item ${r.id == activeId ? "active" : ""}`,
                                title: r.name,
                            },
                            t.span(
                                { className: "mensa-user-item" },
                                t.span(
                                    { className: "mensa-user-item-name" },
                                    t.span({ className: "txt txt-ellipsis" }, r.name || r.id),
                                    !r.has_app ? t.span({ className: "label sm" }, "no app") : null,
                                    !r.active ? t.span({ className: "label sm danger" }, "non attivo") : null,
                                ),
                                t.small({ className: "txt-hint txt-ellipsis" }, [r.id, r.email].filter(Boolean).join(" · ")),
                            ),
                        );
                    });
                },
            ),
        ),
    );
}

function usersWelcome() {
    return t.div(
        { className: "mensa-users-welcome m-t-base" },
        t.i({ className: "ri-user-search-line", ariaHidden: true }),
        t.h5(null, "Cerca un socio"),
        t.p(
            { className: "txt-hint" },
            "Dalla barra a sinistra: nome e cognome in qualunque ordine, email, username dell'app o numero di tessera. "
            + "Invio apre subito il risultato se è uno solo.",
        ),
        t.p(
            { className: "txt-hint" },
            "La scheda raccoglie quello che sappiamo del socio: iscrizione e accesso all'app, registro soci di Area32, "
            + "sede e ruoli, dispositivi, timbri, eventi, medaglie e classifica, pagamenti, notifiche e app esterne. "
            + "Trova anche i soci che sono solo nel registro e non hanno mai aperto l'app.",
        ),
    );
}

// -------------------------------------------------------------------
// Scheda

function usersOverview(o) {
    const s = o.sections || {};
    return t.div(
        { className: "mensa-user" },
        usersHeader(o),
        o.alerts?.length
            ? t.div(
                { className: "mensa-user-alerts m-b-sm" },
                o.alerts.map((a) => t.div({ className: `alert ${a.level} m-b-5` }, t.p(null, a.text))),
            )
            : null,
        t.nav(
            { className: "mensa-user-nav m-b-sm" },
            USERS_NAV.map((n) => t.button(
                {
                    type: "button",
                    className: "btn sm transparent secondary",
                    onclick: () => document.getElementById(n.id)?.scrollIntoView({ behavior: "smooth", block: "start" }),
                },
                n.label,
            )),
        ),
        usersAccessCard(o),
        usersRegistryCard(o),
        usersRolesCard(o, s),
        usersDevicesCard(o, s),
        usersStampsCard(s),
        usersEventsCard(s),
        usersMedalsCard(o, s),
        usersMoneyCard(o, s),
        usersNotificationsCard(o, s),
        usersExternalCard(s),
        usersOwnedCard(s),
        t.p(
            { className: "txt-hint txt-sm m-t-sm" },
            "Sola lettura: per cambiare qualcosa apri il record dalla riga (icona a destra) o la collection filtrata.",
        ),
    );
}

function usersHeader(o) {
    const u = o.user;
    const r = o.registry;
    const email = u?.email || r?.original_mail || "";
    const active = u ? u.is_membership_active : r?.is_active;
    const level = u ? USERS_ACCESS_LEVELS[u.effective_access_level] : null;

    return t.div(
        { className: "mensa-user-header m-b-sm" },
        o.avatar
            ? t.img({ className: "mensa-user-avatar", src: o.avatar, alt: "" })
            : t.div({ className: "mensa-user-avatar placeholder", ariaHidden: true }, usersInitials(o.name)),
        t.div(
            { className: "mensa-user-title" },
            t.h4(null, o.name || o.id),
            t.div(
                { className: "mensa-user-meta" },
                t.span(null, "Tessera ", t.strong(null, o.id)),
                app.components.copyButton(o.id),
                email ? t.span({ className: "m-l-5" }, email) : null,
                email ? app.components.copyButton(email) : null,
            ),
            t.div(
                { className: "mensa-user-badges" },
                u ? t.span({ className: "label sm info" }, "App") : t.span({ className: "label sm" }, "Non registrato in app"),
                r ? null : t.span({ className: "label sm warning" }, "Non nel registro soci"),
                active
                    ? t.span({ className: "label sm success" }, "Iscrizione attiva")
                    : t.span({ className: "label sm danger" }, "Iscrizione non attiva"),
                level ? t.span({ className: `label sm ${level.cls}` }, "Accesso: " + level.label) : null,
                (u?.powers || []).map((p) => t.span({ className: "label sm" }, p)),
                o.local_office ? t.span({ className: "label sm" }, o.local_office.name) : null,
            ),
        ),
        t.div(
            { className: "mensa-user-actions" },
            u
                ? t.a({ className: "btn sm outline", href: usersRecordHref("users", o.id) },
                    t.i({ className: "ri-user-line", ariaHidden: true }), t.span({ className: "txt" }, "Record utente"))
                : null,
            r
                ? t.a({ className: "btn sm outline", href: usersRecordHref("members_registry", o.id) },
                    t.i({ className: "ri-book-2-line", ariaHidden: true }), t.span({ className: "txt" }, "Registro soci"))
                : null,
            r?.full_profile_link
                ? t.a({ className: "btn sm transparent secondary", href: r.full_profile_link, target: "_blank", rel: "noopener noreferrer" },
                    t.i({ className: "ri-external-link-line", ariaHidden: true }), t.span({ className: "txt" }, "Area32"))
                : null,
        ),
    );
}

// card: una sezione della scheda. count e`, se dato, il numero in testata.
function usersCard(id, icon, title, count, ...children) {
    return t.section(
        { className: "mensa-card m-b-sm", id },
        t.header(
            { className: "mensa-card-header" },
            t.i({ className: icon, ariaHidden: true }),
            t.h6(null, title),
            count !== undefined && count !== null ? t.span({ className: "label sm" }, String(count)) : null,
        ),
        t.div({ className: "mensa-card-body" }, ...children),
    );
}

function usersSubtitle(text, sec) {
    return t.div(
        { className: "mensa-subtitle" },
        t.span(null, text),
        sec && !sec.error ? t.span({ className: "txt-hint" }, String(sec.total)) : null,
    );
}

// kv: tabella chiave/valore. Le righe con valore undefined si saltano.
function usersKv(rows) {
    return t.table(
        { className: "mensa-kv" },
        t.tbody(
            null,
            rows.filter((r) => r && r[1] !== undefined).map(([k, v]) => t.tr(null, t.th(null, k), t.td(null, usersDash(v)))),
        ),
    );
}

// list: le righe di una sezione come tabella. columns: [{ label, value(it) }].
// Ogni riga ha in fondo il link al record nella dashboard.
function usersList(sec, columns, emptyText = "Niente.") {
    if (!sec) {
        return null;
    }
    if (sec.error) {
        return t.div({ className: "alert warning" }, t.p(null, sec.error));
    }
    if (!sec.total) {
        return t.p({ className: "txt-hint mensa-empty" }, emptyText);
    }
    return t.div(
        { className: "mensa-list" },
        t.div(
            { className: "mensa-table-wrap" },
            t.table(
                null,
                t.thead(
                    null,
                    t.tr(null, columns.map((c) => t.th(null, c.label)), t.th({ className: "col-link" })),
                ),
                t.tbody(
                    null,
                    sec.items.map((it) => t.tr(
                        null,
                        columns.map((c) => t.td(null, usersDash(c.value(it)))),
                        t.td(
                            { className: "col-link" },
                            t.a(
                                {
                                    href: usersRecordHref(sec.collection, it.id),
                                    className: "btn sm circle transparent secondary",
                                    ariaDescription: app.attrs.tooltip("Apri il record", "left"),
                                },
                                t.i({ className: "ri-arrow-right-line", ariaHidden: true }),
                            ),
                        ),
                    )),
                ),
            ),
        ),
        t.div(
            { className: "mensa-list-footer txt-hint txt-sm" },
            sec.total > sec.items.length ? `Mostrati ${sec.items.length} di ${sec.total}. ` : "",
            t.a(
                {
                    href: usersCollectionHref(sec),
                    // La pagina Collections azzera il filtro dell'URL se la
                    // collection attiva nello store e` un'altra: la si
                    // imposta prima di navigare.
                    onclick: () => {
                        app.store.activeCollection = sec.collection;
                    },
                },
                `Apri in ${sec.collection}`,
            ),
        ),
    );
}

function usersAccessCard(o) {
    const u = o.user;
    if (!u) {
        return usersCard("mensa-u-access", "ri-shield-user-line", "Iscrizione e accesso all'app", null,
            t.p({ className: "txt-hint" }, "Non ha un utente nell'app: nessun login fatto finora."));
    }
    const z = o.sections.zitadel;
    const level = USERS_ACCESS_LEVELS[u.access_level || "free"] || USERS_ACCESS_LEVELS.free;
    const eff = USERS_ACCESS_LEVELS[u.effective_access_level] || USERS_ACCESS_LEVELS.free;
    return usersCard(
        "mensa-u-access",
        "ri-shield-user-line",
        "Iscrizione e accesso all'app",
        null,
        usersKv([
            ["Nome", u.name],
            ["Username", u.username],
            ["Email", u.email ? t.span(null, u.email, " ", u.verified ? null : t.span({ className: "label sm warning" }, "non verificata")) : ""],
            ["Iscrizione attiva", usersYesNo(u.is_membership_active, "success", "danger")],
            ["Scadenza tessera", mensa.formatDay(u.expire_membership)],
            [
                "Livello d'accesso",
                t.span(
                    null,
                    t.span({ className: `label sm ${level.cls}` }, u.access_level || "free (vuoto)"),
                    u.effective_access_level != (u.access_level || "free")
                        ? t.span(null, " effettivo ", t.span({ className: `label sm ${eff.cls}` }, eff.label), u.deactivated ? " (disattivato su Area32)" : "")
                        : null,
                ),
            ],
            ["Password Area32 rifiutata", u.area32_password_rejected_at ? t.span({ className: "txt-danger" }, mensa.formatDate(u.area32_password_rejected_at)) : "No"],
            ["Poteri", (u.powers || []).length ? t.span({ className: "mensa-chips" }, u.powers.map((p) => t.span({ className: "label sm" }, p))) : ""],
            ["Addon attivi", (u.addons || []).length ? t.span({ className: "mensa-chips" }, u.addons.map((a) => t.a({ className: "label sm", href: usersRecordHref("addons", a.id) }, a.name || a.id))) : ""],
            ["Login Zitadel", z && !z.error ? (z.total ? `Sì, ${z.items[0].email || ""} dal ${mensa.formatDay(z.items[0].created)}` : "Mai") : undefined],
            ["Chiavi App Attest", String(o.app_attest_keys)],
            ["Metodi di pagamento salvati", String(o.payment_methods)],
            ["Utente creato", mensa.formatDate(u.created)],
            ["Ultima modifica", mensa.formatDate(u.updated)],
        ]),
    );
}

function usersRegistryCard(o) {
    const r = o.registry;
    if (!r) {
        return usersCard("mensa-u-registry", "ri-book-2-line", "Registro soci (Area32)", null,
            t.p({ className: "txt-hint" }, "Non presente in members_registry."));
    }
    return usersCard(
        "mensa-u-registry",
        "ri-book-2-line",
        "Registro soci (Area32)",
        null,
        usersKv([
            ["Nome", r.name],
            ["Attivo nel registro", usersYesNo(r.is_active, "success", "danger")],
            ["Città", r.city],
            ["Provincia", r.state],
            ["Regione", r.area ? `${r.area}${o.region_key && o.region_key != r.area ? " (" + o.region_key + ")" : ""}` : ""],
            ["Data di nascita", mensa.formatDay(r.birthdate)],
            ["Email originale", r.original_mail],
            ["Alias", r.alias_mail],
            ["Primo sync", mensa.formatDate(r.created)],
            ["Ultimo cambiamento", mensa.formatDate(r.updated)],
        ]),
        o.registry_data?.length
            ? t.details(
                { className: "mensa-details m-t-sm" },
                t.summary(null, `Scheda completa di Area32 (${o.registry_data.length} campi)`),
                usersKv(o.registry_data.map(([k, v]) => [k.replace(/:\s*$/, ""), v.replace(/^mailto:/, "")])),
            )
            : null,
    );
}

function usersRolesCard(o, s) {
    return usersCard(
        "mensa-u-roles",
        "ri-community-line",
        "Sede e ruoli",
        null,
        usersKv([
            [
                "Sede (dalla regione del registro)",
                o.local_office
                    ? t.a({ href: usersRecordHref("local_offices", o.local_office.id) }, o.local_office.name)
                    : (o.region_key ? `Nessuna sede per "${o.region_key}"` : ""),
            ],
        ]),
        usersSubtitle("Amministratore di sede", s.admin_of),
        usersList(s.admin_of, [
            { label: "Sede", value: (it) => it.local_office_name || it.local_office },
            { label: "Segretario", value: (it) => usersYesNo(it.is_the_officer) },
            { label: "Dal", value: (it) => mensa.formatDay(it.created) },
        ], "Non è amministratore di nessuna sede."),
        usersSubtitle("Organigramma", s.org_chart),
        usersList(s.org_chart, [
            { label: "Gruppo", value: (it) => it.group_title || it.group },
            { label: "Ruolo", value: (it) => it.role },
            { label: "Attivo", value: (it) => usersYesNo(!it.inactive) },
            { label: "Master", value: (it) => it.is_master ? usersYesNo(true, "info") : "" },
        ], "Non è nell'organigramma."),
        usersSubtitle("Assistente ai test", s.test_assistant),
        usersList(s.test_assistant, [
            { label: "Sede", value: (it) => it.local_office_name || it.local_office },
            { label: "Dal", value: (it) => mensa.formatDay(it.created) },
        ], "Non è assistente ai test."),
        usersSubtitle("Sessioni di test come assistente", s.test_dates),
        usersList(s.test_dates, [
            { label: "Data", value: (it) => mensa.formatDate(it.date) },
            { label: "Luogo", value: (it) => it.location },
            { label: "Sede", value: (it) => it.local_office_name },
        ], "Nessuna sessione."),
        usersSubtitle("Movimenti nel registro", s.registry_changes),
        usersList(s.registry_changes, [
            { label: "Movimento", value: (it) => USERS_KINDS[it.kind] || it.kind },
            { label: "Giorno", value: (it) => mensa.formatDay(it.day) },
            { label: "Regione", value: (it) => it.region_key },
            { label: "Sede", value: (it) => it.local_office_name },
        ], "Nessun movimento registrato."),
    );
}

function usersDevicesCard(o, s) {
    return usersCard(
        "mensa-u-devices",
        "ri-smartphone-line",
        "Dispositivi e preferenze",
        null,
        usersSubtitle("Dispositivi", s.devices),
        usersList(s.devices, [
            { label: "Nome", value: (it) => it.device_name },
            { label: "Lingua", value: (it) => it.language },
            { label: "Push", value: (it) => usersYesNo(it.push) },
            { label: "Registrato", value: (it) => mensa.formatDate(it.created) },
            { label: "Ultimo aggiornamento", value: (it) => mensa.formatDate(it.updated) },
        ], "Nessun dispositivo registrato."),
        usersSubtitle("Calendario collegato", s.calendar),
        usersList(s.calendar, [
            { label: "Regione", value: (it) => it.state },
            { label: "Creato", value: (it) => mensa.formatDate(it.created) },
        ], "Nessun calendario."),
        usersSubtitle("Preferenze dell'app (users_metadata)", s.metadata),
        usersList(s.metadata, [
            { label: "Chiave", value: (it) => t.code(null, it.key) },
            { label: "Valore", value: (it) => t.span({ className: "mensa-mono" }, it.value) },
            { label: "Aggiornata", value: (it) => mensa.formatDate(it.updated) },
        ], "Nessuna preferenza salvata."),
    );
}

function usersStampsCard(s) {
    return usersCard(
        "mensa-u-stamps",
        "ri-qr-code-line",
        "Timbri raccolti",
        s.stamps?.total,
        usersList(s.stamps, [
            { label: "Timbro", value: (it) => t.a({ href: "#/timbri/" + it.stamp }, it.description || it.stamp) },
            {
                label: "Evento",
                value: (it) => it.event
                    ? t.a({ href: usersRecordHref("events", it.event) }, it.event_name || it.event)
                    : "",
            },
            { label: "Raccolto il", value: (it) => mensa.formatDate(it.created) },
        ], "Nessun timbro."),
    );
}

function usersEventsCard(s) {
    return usersCard(
        "mensa-u-events",
        "ri-calendar-event-line",
        "Eventi",
        null,
        usersSubtitle("Organizzati", s.events),
        usersList(s.events, [
            { label: "Nome", value: (it) => it.name },
            { label: "Inizio", value: (it) => mensa.formatDate(it.when_start) },
            { label: "Sede", value: (it) => it.local_office_name },
            {
                label: "",
                value: (it) => t.span(
                    { className: "mensa-chips" },
                    it.is_national ? t.span({ className: "label sm danger" }, "Nazionale") : null,
                    it.is_spot ? t.span({ className: "label sm" }, "Spot") : null,
                    it.is_public ? t.span({ className: "label sm info" }, "Pubblico") : null,
                ),
            },
        ], "Nessun evento organizzato."),
        usersSubtitle("Iscrizioni", s.registrations),
        usersList(s.registrations, [
            {
                label: "Evento",
                value: (it) => it.event ? t.a({ href: usersRecordHref("events", it.event) }, it.event_name || it.event) : "",
            },
            { label: "Programma", value: (it) => it.schedule_title },
            { label: "Posti", value: (it) => it.qt ? String(it.qt) : "" },
            { label: "Pagato", value: (it) => usersYesNo(it.paid) },
            { label: "Iscritto il", value: (it) => mensa.formatDate(it.created) },
        ], "Nessuna iscrizione."),
    );
}

const USERS_TIER_CLS = { bronze: "tier-bronze", silver: "tier-silver", gold: "tier-gold", platinum: "tier-platinum" };

function usersMedalsCard(o, s) {
    const lb = o.leaderboard || {};
    const m = lb.members;
    const sec = lb.secretaries;
    const stats = o.medal_stats;
    return usersCard(
        "mensa-u-medals",
        "ri-medal-line",
        "Medaglie e classifica",
        null,
        usersKv([
            [
                "Classifica soci",
                m
                    ? `${m.position}° con ${m.score} punti (timbri ${m.stamps_points}, medaglie ${m.medal_points}, eventi ${m.events_points})`
                    : (lb.hidden ? "Nascosto per sua scelta" : "Non in classifica"),
            ],
            ["Nascosto dalla classifica", usersYesNo(lb.hidden, "warning")],
            sec ? ["Classifica segretari", `${sec.position}° con ${sec.score} punti (${sec.region})`] : null,
        ]),
        usersSubtitle(`Medaglie, stagione ${o.season}`),
        o.medals?.length
            ? t.div(
                { className: "mensa-medals" },
                o.medals.map((md) => t.span(
                    { className: `mensa-medal ${USERS_TIER_CLS[md.tier] || ""}`, title: `${md.family} · aggiornata ${mensa.formatDate(md.updated)}` },
                    t.i({ className: "ri-medal-fill", ariaHidden: true }),
                    t.span(null, md.title),
                    t.small(null, md.tier_label),
                )),
            )
            : t.p({ className: "txt-hint mensa-empty" }, "Nessuna medaglia (o il cron non l'ha ancora vista)."),
        t.p({ className: "txt-hint txt-sm" }, "Il metallo è l'ultimo visto dal ricalcolo delle medaglie (ogni quarto d'ora)."),
        usersSubtitle("Medaglie delle stagioni passate", s.medals_history),
        usersList(s.medals_history, [
            { label: "Stagione", value: (it) => it.season_label || String(it.season) },
            { label: "Medaglia", value: (it) => it.title || it.medal },
            { label: "Metallo", value: (it) => t.span({ className: `mensa-tier ${USERS_TIER_CLS[it.tier] || ""}` }, it.tier_label || it.tier) },
        ], "Nessuna stagione chiusa."),
        usersSubtitle("Classifiche delle stagioni passate", s.leaderboard_seasons),
        usersList(s.leaderboard_seasons, [
            { label: "Stagione", value: (it) => it.season_label || String(it.season) },
            { label: "Classifica", value: (it) => USERS_BOARDS[it.board] || it.board },
            { label: "Posizione", value: (it) => `${it.position}°` },
            { label: "Punti", value: (it) => String(it.score) },
        ], "Nessuna stagione chiusa."),
        stats
            ? t.details(
                { className: "mensa-details m-t-sm" },
                t.summary(null, "Contatori del medagliere (view_medals)"),
                usersKv(Object.keys(stats).filter((k) => k != "id").sort().map((k) => [
                    k,
                    typeof stats[k] == "boolean" ? usersYesNo(stats[k]) : String(stats[k] ?? ""),
                ])),
            )
            : null,
    );
}

function usersMoneyCard(o, s) {
    return usersCard(
        "mensa-u-money",
        "ri-bank-card-line",
        "Pagamenti, boutique e biglietti",
        null,
        usersSubtitle("Pagamenti", s.payments),
        usersList(s.payments, [
            { label: "Descrizione", value: (it) => it.description },
            { label: "Importo", value: (it) => usersMoney(it.amount) },
            { label: "Stato", value: (it) => t.span({ className: `label sm ${USERS_PAYMENT_STATUS[it.status] || ""}` }, it.status || "—") },
            {
                label: "Stripe",
                value: (it) => it.stripe_code
                    ? t.span({ className: "mensa-inline" }, t.code(null, it.stripe_code), app.components.copyButton(it.stripe_code))
                    : "",
            },
            { label: "Data", value: (it) => mensa.formatDate(it.created) },
        ], "Nessun pagamento."),
        usersSubtitle("Ordini boutique", s.boutique),
        usersList(s.boutique, [
            { label: "Prodotti", value: (it) => (it.products || []).map((p) => p.name || p.id).join(", ") },
            { label: "Totale", value: (it) => usersMoney(it.total) },
            { label: "Stato", value: (it) => it.status },
            { label: "Spedizione", value: (it) => it.delivery_data ? t.span({ className: "mensa-mono" }, it.delivery_data) : "" },
            { label: "Data", value: (it) => mensa.formatDate(it.created) },
        ], "Nessun ordine."),
        usersSubtitle("Biglietti", s.tickets),
        usersList(s.tickets, [
            { label: "Nome", value: (it) => it.name },
            { label: "Descrizione", value: (it) => it.description },
            { label: "Inizio", value: (it) => mensa.formatDate(it.start_date) },
            { label: "Scadenza", value: (it) => mensa.formatDate(it.deadline) },
            { label: "Rif.", value: (it) => it.internal_ref_id },
        ], "Nessun biglietto."),
    );
}

function usersNotificationsCard(o, s) {
    const sec = s.notifications;
    return usersCard(
        "mensa-u-notifications",
        "ri-notification-3-line",
        "Notifiche ricevute",
        sec?.total,
        sec?.total ? t.p({ className: "txt-hint txt-sm m-b-5" }, `${o.unseen_notifications} non lette.`) : null,
        usersList(sec, [
            { label: "Titolo", value: (it) => it.title || (it.tr ? t.code(null, it.tr) : "") },
            { label: "Testo", value: (it) => it.description },
            { label: "Vista", value: (it) => it.seen ? mensa.formatDate(it.seen) : t.span({ className: "label sm warning" }, "no") },
            { label: "Inviata", value: (it) => mensa.formatDate(it.created) },
        ], "Nessuna notifica."),
    );
}

function usersExternalCard(s) {
    return usersCard(
        "mensa-u-external",
        "ri-plug-line",
        "App esterne",
        null,
        usersSubtitle("Permessi concessi", s.ex_permissions),
        usersList(s.ex_permissions, [
            { label: "App", value: (it) => it.ex_app_name || it.ex_app },
            { label: "Permessi", value: (it) => t.span({ className: "mensa-chips" }, (it.permissions || []).map((p) => t.span({ className: "label sm" }, p))) },
            { label: "Dal", value: (it) => mensa.formatDate(it.created) },
        ], "Nessun permesso concesso."),
        usersSubtitle("Richieste di export", s.ex_exports),
        usersList(s.ex_exports, [
            { label: "App", value: (it) => it.ex_app_name || it.ex_app },
            { label: "Dati", value: (it) => it.scope },
            { label: "Stato", value: (it) => t.span({ className: `label sm ${USERS_EXPORT_STATUS[it.status] || ""}` }, it.status) },
            { label: "Creata", value: (it) => mensa.formatDate(it.created) },
            { label: "Scade", value: (it) => mensa.formatDate(it.expires_at) },
            { label: "Decisa", value: (it) => mensa.formatDate(it.decided_at) },
        ], "Nessuna richiesta."),
    );
}

function usersOwnedCard(s) {
    return usersCard(
        "mensa-u-owned",
        "ri-briefcase-line",
        "Cose che gestisce",
        null,
        usersSubtitle("Convenzioni", s.deals),
        usersList(s.deals, [
            { label: "Nome", value: (it) => it.name },
            { label: "Settore", value: (it) => it.commercial_sector },
            { label: "Attiva", value: (it) => usersYesNo(it.is_active) },
            { label: "Scade", value: (it) => mensa.formatDay(it.ending) },
        ], "Nessuna convenzione."),
        usersSubtitle("Addon di cui è proprietario", s.addons_owned),
        usersList(s.addons_owned, [
            { label: "Nome", value: (it) => it.name },
            { label: "Versione", value: (it) => it.version },
            { label: "Pronto", value: (it) => usersYesNo(it.is_ready) },
        ], "Nessun addon."),
        usersSubtitle("Documenti caricati", s.documents),
        usersList(s.documents, [
            { label: "Nome", value: (it) => it.name },
            { label: "Categoria", value: (it) => it.category },
            { label: "Pubblicato", value: (it) => mensa.formatDay(it.published) },
            { label: "Nascosto", value: (it) => it.hidden ? usersYesNo(true, "warning") : "" },
        ], "Nessun documento."),
    );
}
