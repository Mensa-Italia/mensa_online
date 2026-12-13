// Estensione "mensa" della dashboard di PocketBase.
//
// PocketBase concatena questo file in /_/extensions.js dentro una
// `async function` e lo carica come modulo prima di avviare il router: qui si
// possono registrare route e voci di menu, ma non dopo.
//
// API sperimentali e non documentate (PocketBase >= 0.37): t.* (shablon),
// store(), watch(), app.routes.*, app.store.*, app.components.*, app.pb.

const EXT_BASE = "/_/extensions/mensa";

document.head.appendChild(t.link({ rel: "stylesheet", href: app.pb.buildURL(EXT_BASE + "/style.css") }));

// voce "Timbri" nel menu in alto, prima di Settings
{
    const link = { href: "#/timbri", icon: "ri-qr-code-line", label: "Timbri" };
    const idx = app.store.headerLinks.findIndex((l) => l.href == "#/settings");
    if (idx >= 0) {
        app.store.headerLinks.splice(idx, 0, link);
    } else {
        app.store.headerLinks.push(link);
    }
}

app.routes.superuserOnly("#/timbri", (route) => pageStamps(route));
app.routes.superuserOnly("#/timbri/{id}", (route) => pageStamps(route));

// -------------------------------------------------------------------

function errMessage(err, fallback) {
    return err?.response?.message || err?.message || fallback;
}

const INKS = [
    { value: "black", label: "Nero", help: "Evento locale" },
    { value: "red", label: "Rosso", help: "Evento nazionale" },
    { value: "gold", label: "Oro", help: "Internazionale o all'estero" },
    { value: "blue", label: "Blu", help: "Riconoscimenti speciali" },
];

function defaultInk(event) {
    return event?.is_national ? "red" : "black";
}

// Dalla ricerca della sidebar: un id di timbro, anche dentro a un link di
// riscatto o di anteprima incollato (…/links/stamp/<id>:::<codice>).
function extractStampId(q) {
    const m = q.match(/links\/stamp\/([a-z0-9]{15})/i) || q.match(/^([a-z0-9]{15})(?::::|$)/i);
    return m ? m[1] : "";
}

function formatDate(str) {
    if (!str) {
        return "";
    }
    const d = new Date(String(str).replace(" ", "T"));
    if (isNaN(d)) {
        return str;
    }
    return d.toLocaleString("it-IT", { dateStyle: "medium", timeStyle: "short" });
}

function pageStamps(route) {
    const stampId = route?.params?.id || "";
    const uid = "mensa_stamps_" + app.utils.randomString();
    const watchers = [];
    let searchTimeout;
    let recentSearchTimeout;

    app.store.title = "Timbri";

    const data = store({
        // form
        mode: "event", // event | free
        eventSearch: "",
        events: [],
        isLoadingEvents: false,
        selectedEvent: null,
        duplicates: [],
        description: "",
        prompt: "",
        ink: "black",
        isGenerating: false,
        errorMsg: "",

        // risultato (nuovo o esistente)
        result: null,
        isLoadingResult: false,
        regenInk: "black",
        isRegenerating: false,

        // collegamento all'evento del timbro aperto
        linkOpen: false,
        linkSearch: "",
        linkEvents: [],
        isLoadingLinkEvents: false,
        isLinking: false,
        isSavingDetails: false,

        // sidebar
        recent: [],
        recentSearch: "",
        isLoadingRecent: false,

        get canGenerate() {
            if (data.isGenerating) {
                return false;
            }
            return data.mode == "event" ? !!data.selectedEvent : !!data.description.trim();
        },
    });

    async function loadRecent() {
        data.isLoadingRecent = true;
        const q = data.recentSearch.trim();
        let filter = "";
        if (q) {
            const id = extractStampId(q);
            filter = id
                ? app.pb.filter("id = {:id}", { id })
                : app.pb.filter("description ~ {:q} || event.name ~ {:q} || id = {:q}", { q });
        }
        try {
            const list = await app.pb.collection("stamp").getList(1, 50, {
                filter,
                sort: "-created",
                fields: "id,description,created",
                requestKey: uid + "recent",
            });
            data.recent = list.items;
            data.isLoadingRecent = false;
        } catch (err) {
            if (!err?.isAbort) {
                data.isLoadingRecent = false;
                app.toasts.error?.(errMessage(err, "Impossibile caricare i timbri recenti."));
            }
        }
    }

    async function loadEvents() {
        data.isLoadingEvents = true;
        const q = data.eventSearch.trim();
        try {
            const list = await app.pb.collection("events").getList(1, 20, {
                filter: q ? app.pb.filter("name ~ {:q}", { q }) : "",
                sort: "-when_start",
                fields: "id,name,when_start,is_national,is_spot",
                requestKey: uid + "events",
            });
            data.events = list.items;
            data.isLoadingEvents = false;
        } catch (err) {
            if (!err?.isAbort) {
                data.isLoadingEvents = false;
                data.errorMsg = errMessage(err, "Impossibile caricare gli eventi.");
            }
        }
    }

    async function selectEvent(event) {
        data.selectedEvent = event;
        data.duplicates = [];
        data.ink = defaultInk(event);
        if (!event) {
            return;
        }
        // se l'evento ha gia` un timbro, quasi sicuramente non ne serve un altro
        try {
            const list = await app.pb.collection("stamp").getList(1, 5, {
                filter: app.pb.filter("event = {:id}", { id: event.id }),
                sort: "-created",
                fields: "id,description,created",
                requestKey: uid + "duplicates",
            });
            if (data.selectedEvent?.id == event.id) {
                data.duplicates = list.items;
            }
        } catch (_) {
            // solo un avviso: se fallisce si va avanti senza
        }
    }

    async function generate() {
        if (!data.canGenerate) {
            return;
        }

        data.isGenerating = true;
        data.errorMsg = "";
        data.result = null;

        const body = data.mode == "event"
            ? { event_id: data.selectedEvent.id, ink: data.ink }
            : { description: data.description.trim(), prompt: data.prompt.trim(), ink: data.ink };

        try {
            const res = await app.pb.send("/api/admin/stamps", {
                method: "POST",
                body,
                requestKey: null, // la generazione e` lenta: niente auto-cancel
            });
            data.result = res;
            data.regenInk = res.ink || data.ink;
            data.isGenerating = false;
            if (!data.recentSearch.trim()) {
                data.recent = [{ id: res.id, description: res.description, created: res.created }, ...data.recent];
            }
            app.toasts.success?.("Timbro creato.");
        } catch (err) {
            data.isGenerating = false;
            data.errorMsg = errMessage(err, "Creazione del timbro non riuscita.");
        }
    }

    function regenerateWithConfirm() {
        const res = data.result;
        if (!res || data.isRegenerating) {
            return;
        }
        app.modals.confirm(
            t.div(
                { className: "txt-center" },
                t.h6(null, "Rigenerare l'immagine di questo timbro?"),
                t.p(
                    { className: "txt-hint" },
                    "L'immagine attuale viene sostituita e non si recupera. Codice, link e QR restano gli stessi.",
                ),
            ),
            () => regenerate(res.id),
            null,
            { yesButton: "Rigenera", noButton: "Annulla" },
        );
    }

    async function regenerate(id) {
        data.isRegenerating = true;
        data.errorMsg = "";
        try {
            const res = await app.pb.send("/api/admin/stamps/" + encodeURIComponent(id) + "/regenerate", {
                method: "POST",
                body: { ink: data.regenInk },
                requestKey: null,
            });
            data.result = res;
            data.regenInk = res.ink || data.regenInk;
            data.isRegenerating = false;
            app.toasts.success?.(
                res.event ? `Immagine rigenerata dall'evento "${res.event.name}".` : "Immagine rigenerata dalla descrizione.",
            );
        } catch (err) {
            data.isRegenerating = false;
            data.errorMsg = errMessage(err, "Rigenerazione non riuscita.");
        }
    }

    async function loadLinkEvents() {
        data.isLoadingLinkEvents = true;
        const q = data.linkSearch.trim();
        try {
            const list = await app.pb.collection("events").getList(1, 20, {
                filter: q ? app.pb.filter("name ~ {:q}", { q }) : "",
                sort: "-when_start",
                fields: "id,name,when_start,is_national,is_spot",
                requestKey: uid + "linkEvents",
            });
            data.linkEvents = list.items;
            data.isLoadingLinkEvents = false;
        } catch (err) {
            if (!err?.isAbort) {
                data.isLoadingLinkEvents = false;
                data.errorMsg = errMessage(err, "Impossibile caricare gli eventi.");
            }
        }
    }

    // event: l'evento da collegare, null per renderlo un timbro libero
    async function setStampEvent(event) {
        const res = data.result;
        if (!res || data.isLinking) {
            return;
        }
        data.isLinking = true;
        data.errorMsg = "";
        try {
            // un timbro d'evento ha come nome quello dell'evento; scollegandolo
            // il nome resta, e da li` si puo` modificare
            const body = event ? { event: event.id, description: event.name } : { event: "" };
            await app.pb.collection("stamp").update(res.id, body, { requestKey: null });
            data.result = await app.pb.send("/api/admin/stamps/" + encodeURIComponent(res.id), { requestKey: null });
            data.linkOpen = false;
            data.isLinking = false;
            app.toasts.success?.(event ? `Collegato a "${event.name}".` : "Ora è un timbro libero.");
        } catch (err) {
            data.isLinking = false;
            data.errorMsg = errMessage(err, "Collegamento non riuscito.");
        }
    }

    async function saveDetails(description, prompt) {
        const res = data.result;
        if (!res || data.isSavingDetails) {
            return;
        }
        description = description.trim();
        if (!description) {
            data.errorMsg = "Il nome del timbro non può essere vuoto.";
            return;
        }
        data.isSavingDetails = true;
        data.errorMsg = "";
        try {
            await app.pb.collection("stamp").update(res.id, { description, prompt: prompt.trim() }, { requestKey: null });
            data.result = await app.pb.send("/api/admin/stamps/" + encodeURIComponent(res.id), { requestKey: null });
            app.store.title = data.result.description;
            data.recent = data.recent.map((s) => s.id == res.id ? { ...s, description } : s);
            data.isSavingDetails = false;
            app.toasts.success?.("Salvato. L'immagine non cambia finché non la rigeneri.");
        } catch (err) {
            data.isSavingDetails = false;
            data.errorMsg = errMessage(err, "Salvataggio non riuscito.");
        }
    }

    async function loadStamp(id) {
        data.isLoadingResult = true;
        data.errorMsg = "";
        try {
            data.result = await app.pb.send("/api/admin/stamps/" + encodeURIComponent(id), {
                requestKey: uid + "stamp",
            });
            app.store.title = data.result.description || "Timbro";
            data.regenInk = data.result.ink || "black";
            data.isLoadingResult = false;
        } catch (err) {
            if (!err?.isAbort) {
                data.isLoadingResult = false;
                data.errorMsg = errMessage(err, "Timbro non trovato.");
            }
        }
    }

    loadRecent();
    if (stampId) {
        loadStamp(stampId);
    } else {
        loadEvents();
    }

    return t.div(
        {
            pbEvent: "pageMensaStamps",
            className: "page page-mensa-stamps",
            onunmount: () => {
                clearTimeout(searchTimeout);
                clearTimeout(recentSearchTimeout);
                app.pb.cancelRequest(uid + "recent");
                app.pb.cancelRequest(uid + "events");
                app.pb.cancelRequest(uid + "duplicates");
                app.pb.cancelRequest(uid + "stamp");
                app.pb.cancelRequest(uid + "linkEvents");
                watchers.forEach((w) => w?.unwatch());
            },
        },
        recentSidebar(data, stampId, () => {
            clearTimeout(recentSearchTimeout);
            recentSearchTimeout = setTimeout(loadRecent, 300);
        }),
        t.div(
            { className: "page-content full-height" },
            t.header(
                { className: "page-header" },
                t.nav(
                    { className: "breadcrumbs" },
                    t.a({ className: "breadcrumb-item", href: "#/timbri" }, "Timbri"),
                    t.div(
                        { className: "breadcrumb-item" },
                        () => stampId ? (data.result?.description || stampId) : "Nuovo timbro",
                    ),
                ),
                t.div(
                    { className: "page-header-primary-btns" },
                    () => {
                        if (stampId) {
                            return t.a(
                                { className: "btn expanded-lg", href: "#/timbri" },
                                t.i({ className: "ri-add-line", ariaHidden: true }),
                                t.span({ className: "txt" }, "Nuovo timbro"),
                            );
                        }
                    },
                ),
            ),
            t.div(
                { className: "wrapper m-b-base" },
                () => {
                    if (stampId) {
                        return null;
                    }
                    return createForm(data, {
                        onsearch: () => {
                            clearTimeout(searchTimeout);
                            searchTimeout = setTimeout(loadEvents, 300);
                        },
                        onselect: selectEvent,
                        ongenerate: generate,
                    });
                },
                t.div(
                    {
                        hidden: () => !data.errorMsg,
                        className: "alert danger m-t-sm m-b-sm",
                    },
                    t.p(null, () => data.errorMsg),
                ),
                () => {
                    if (data.isLoadingResult) {
                        return t.div({ className: "block txt-center m-t-base" }, t.span({ className: "loader lg" }));
                    }
                    if (data.result) {
                        return stampResult(data.result, data, {
                            onregenerate: regenerateWithConfirm,
                            onlinkopen: () => {
                                data.linkOpen = true;
                                data.linkSearch = "";
                                loadLinkEvents();
                            },
                            onlinksearch: () => {
                                clearTimeout(searchTimeout);
                                searchTimeout = setTimeout(loadLinkEvents, 300);
                            },
                            onlink: setStampEvent,
                            onsavedetails: saveDetails,
                        });
                    }
                },
            ),
        ),
    );
}

function recentSidebar(data, activeId, onsearch) {
    return app.components.pageSidebar(
        { className: "mensa-stamps-sidebar", widthHistoryKey: "mensaStampsSidebarWidth" },
        t.div(
            { className: "sidebar-search" },
            t.div(
                { className: "fields" },
                t.div(
                    { className: "field" },
                    t.input({
                        className: "p-r-5",
                        type: "text",
                        placeholder: "Cerca per nome, id o link…",
                        value: () => data.recentSearch,
                        oninput: (e) => {
                            data.recentSearch = e.target.value;
                            onsearch();
                        },
                    }),
                ),
                t.div(
                    { className: "field addon p-l-0 p-r-5 gap-0" },
                    t.button(
                        {
                            hidden: () => !data.recentSearch.length,
                            type: "button",
                            className: "btn sm circle transparent secondary",
                            ariaDescription: app.attrs.tooltip("Pulisci", "left"),
                            onclick: () => {
                                data.recentSearch = "";
                                onsearch();
                            },
                        },
                        t.i({ className: "ri-close-line", ariaHidden: true }),
                    ),
                ),
            ),
        ),
        () => {
            if (data.isLoadingRecent && !data.recent.length) {
                return t.div({ className: "sidebar-content txt-center" }, t.span({ className: "loader sm" }));
            }
        },
        t.nav(
            { className: "sidebar-content scrollable" },
            t.details(
                { className: "nav-group", open: true },
                t.summary(
                    { tabIndex: -1, onfocusout: () => false, onclick: () => false, onkeyup: () => false },
                    () => data.recentSearch.trim() ? "Risultati" : "Timbri recenti",
                ),
                () => {
                    if (!data.isLoadingRecent && !data.recent.length) {
                        return t.span(
                            { className: "txt-hint p-5" },
                            data.recentSearch.trim() ? "Nessun timbro trovato." : "Nessun timbro.",
                        );
                    }
                    return data.recent.map((s) => {
                        return t.a(
                            {
                                href: "#/timbri/" + s.id,
                                className: `nav-item ${s.id == activeId ? "active" : ""}`,
                                title: s.description,
                            },
                            t.span(
                                { className: "mensa-stamp-item" },
                                t.span({ className: "txt txt-ellipsis" }, s.description || s.id),
                                t.small({ className: "txt-hint" }, formatDate(s.created)),
                            ),
                        );
                    });
                },
            ),
        ),
    );
}

function inkPicker(getInk, setInk, label = "Colore del timbro") {
    return t.div(
        { className: "mensa-ink-picker" },
        t.div({ className: "mensa-ink-label" }, label),
        t.div(
            { className: "mensa-ink-options", role: "radiogroup" },
            INKS.map((opt) => {
                return t.button(
                    {
                        type: "button",
                        role: "radio",
                        ariaChecked: () => getInk() == opt.value ? "true" : "false",
                        className: () => `mensa-ink-option ${getInk() == opt.value ? "active" : ""}`,
                        onclick: () => setInk(opt.value),
                    },
                    t.span({ className: `mensa-ink-dot ink-${opt.value}`, ariaHidden: true }),
                    t.span(
                        { className: "mensa-ink-txt" },
                        t.strong(null, opt.label),
                        t.small({ className: "txt-hint" }, opt.help),
                    ),
                );
            }),
        ),
    );
}

function createForm(data, handlers) {
    return t.form(
        {
            className: "mensa-stamps-form",
            inert: () => data.isGenerating,
            onsubmit: (e) => {
                e.preventDefault();
                handlers.ongenerate();
            },
        },
        t.div(
            { className: "tabs-header m-b-sm" },
            t.button(
                {
                    type: "button",
                    className: () => `tab-item ${data.mode == "event" ? "active" : ""}`,
                    onclick: () => {
                        data.mode = "event";
                        data.ink = defaultInk(data.selectedEvent);
                    },
                },
                t.i({ className: "ri-calendar-event-line", ariaHidden: true }),
                t.span({ className: "txt" }, "Da evento"),
            ),
            t.button(
                {
                    type: "button",
                    className: () => `tab-item ${data.mode == "free" ? "active" : ""}`,
                    onclick: () => {
                        data.mode = "free";
                        data.ink = "black";
                    },
                },
                t.i({ className: "ri-edit-line", ariaHidden: true }),
                t.span({ className: "txt" }, "Descrizione libera"),
            ),
        ),
        () => data.mode == "event" ? eventFields(data, handlers) : freeFields(data),
        t.div(
            { className: "flex m-t-sm" },
            t.p(
                { className: "txt-hint txt-sm m-r-auto" },
                "L'immagine viene generata con Gemini: di solito servono dai 20 ai 60 secondi. Non viene inviata nessuna mail.",
            ),
            t.button(
                {
                    type: "submit",
                    className: () => `btn expanded ${data.isGenerating ? "loading" : ""}`,
                    disabled: () => !data.canGenerate,
                },
                t.i({ className: "ri-magic-line", ariaHidden: true }),
                t.span({ className: "txt" }, () => data.isGenerating ? "Generazione in corso…" : "Genera timbro"),
            ),
        ),
    );
}

function eventFields(data, handlers) {
    return t.div(
        { className: "mensa-event-fields" },
        () => {
            const ev = data.selectedEvent;
            if (!ev) {
                return null;
            }
            return t.div(
                { className: "mensa-selected-event m-b-sm" },
                t.i({ className: "ri-calendar-check-line", ariaHidden: true }),
                t.div(
                    { className: "flex-fill" },
                    t.strong(null, ev.name),
                    t.div({ className: "txt-hint txt-sm" }, formatDate(ev.when_start)),
                ),
                ev.is_national ? t.span({ className: "label danger" }, "Nazionale") : null,
                t.button(
                    {
                        type: "button",
                        className: "btn sm transparent secondary",
                        onclick: () => handlers.onselect(null),
                    },
                    "Cambia",
                ),
            );
        },
        () => data.selectedEvent ? inkPicker(() => data.ink, (v) => (data.ink = v)) : null,
        () => {
            if (!data.duplicates.length) {
                return null;
            }
            return t.div(
                { className: "alert warning m-b-sm" },
                t.p(null, "Questo evento ha già un timbro:"),
                t.ul(
                    null,
                    data.duplicates.map((s) => {
                        return t.li(
                            null,
                            t.a({ href: "#/timbri/" + s.id }, s.description),
                            " ",
                            t.span({ className: "txt-hint" }, "(" + formatDate(s.created) + ")"),
                        );
                    }),
                ),
                t.p(null, "Generarne un altro crea un secondo timbro, con un codice diverso, collegato allo stesso evento."),
            );
        },
        t.div(
            { hidden: () => !!data.selectedEvent },
            t.div(
                { className: "field" },
                t.label({ htmlFor: "mensa-event-search" }, "Cerca evento"),
                t.input({
                    id: "mensa-event-search",
                    type: "search",
                    autocomplete: "off",
                    placeholder: "Nome dell'evento…",
                    value: () => data.eventSearch,
                    oninput: (e) => {
                        data.eventSearch = e.target.value;
                        handlers.onsearch();
                    },
                }),
            ),
            t.div(
                { className: "mensa-events-list" },
                () => eventsList(data.events, data.isLoadingEvents, handlers.onselect),
            ),
        ),
    );
}

function freeFields(data) {
    return t.div(
        { className: "mensa-free-fields" },
        t.div(
            { className: "field" },
            t.label({ htmlFor: "mensa-stamp-description" }, "Nome del timbro (si vede in app)"),
            t.input({
                id: "mensa-stamp-description",
                type: "text",
                required: true,
                placeholder: "Es. Ingresso nel consiglio 2027",
                value: () => data.description,
                oninput: (e) => (data.description = e.target.value),
            }),
        ),
        t.div(
            { className: "field m-t-sm" },
            t.label({ htmlFor: "mensa-stamp-prompt" }, "Prompt per l'immagine (facoltativo, solo admin)"),
            t.textarea({
                id: "mensa-stamp-prompt",
                rows: 4,
                placeholder: "Vuoto = si usa il nome del timbro. Es. timbro con un tavolo ovale e un martelletto, scritta in alto…",
                value: () => data.prompt,
                oninput: (e) => (data.prompt = e.target.value),
            }),
        ),
        inkPicker(() => data.ink, (v) => (data.ink = v)),
    );
}

function eventsList(events, isLoading, onpick) {
    if (isLoading && !events.length) {
        return t.div({ className: "block txt-center p-10" }, t.span({ className: "loader sm" }));
    }
    if (!events.length) {
        return t.div({ className: "txt-hint p-10" }, "Nessun evento trovato.");
    }
    return events.map((ev) => {
        return t.button(
            {
                type: "button",
                className: "mensa-event-item",
                onclick: () => onpick(ev),
            },
            t.span({ className: "txt txt-ellipsis flex-fill" }, ev.name || ev.id),
            ev.is_national ? t.span({ className: "label sm danger" }, "Nazionale") : null,
            ev.is_spot ? t.span({ className: "label sm" }, "Spot") : null,
            t.small({ className: "txt-hint" }, formatDate(ev.when_start)),
        );
    });
}

function eventLink(res, data, handlers) {
    return t.div(
        { className: "mensa-event-link m-b-sm", inert: () => data.isLinking },
        t.div(
            { className: "mensa-selected-event" },
            t.i({ className: res.event ? "ri-calendar-check-line" : "ri-price-tag-3-line", ariaHidden: true }),
            res.event
                ? t.div(
                    { className: "flex-fill" },
                    t.strong(null, res.event.name),
                    t.div({ className: "txt-hint txt-sm" }, "Evento collegato · " + formatDate(res.event.when_start)),
                )
                : t.div(
                    { className: "flex-fill" },
                    t.strong(null, "Timbro libero"),
                    t.div({ className: "txt-hint txt-sm" }, "Non è collegato a nessun evento."),
                ),
            res.event?.is_national ? t.span({ className: "label danger" }, "Nazionale") : null,
            t.button(
                {
                    type: "button",
                    className: "btn sm transparent secondary",
                    hidden: () => data.linkOpen,
                    onclick: handlers.onlinkopen,
                },
                res.event ? "Cambia evento" : "Collega a un evento",
            ),
            res.event
                ? t.button(
                    {
                        type: "button",
                        className: "btn sm transparent secondary",
                        hidden: () => data.linkOpen,
                        onclick: () => handlers.onlink(null),
                    },
                    "Scollega",
                )
                : null,
        ),
        () => {
            if (!data.linkOpen) {
                return null;
            }
            return t.div(
                { className: "mensa-link-picker m-t-sm" },
                t.div(
                    { className: "flex m-b-5" },
                    t.input({
                        type: "search",
                        className: "flex-fill",
                        autocomplete: "off",
                        placeholder: "Cerca l'evento da collegare…",
                        value: () => data.linkSearch,
                        oninput: (e) => {
                            data.linkSearch = e.target.value;
                            handlers.onlinksearch();
                        },
                    }),
                    t.button(
                        {
                            type: "button",
                            className: "btn sm transparent secondary",
                            onclick: () => (data.linkOpen = false),
                        },
                        "Annulla",
                    ),
                ),
                t.div(
                    { className: "mensa-events-list" },
                    () => eventsList(data.linkEvents, data.isLoadingLinkEvents, (ev) => handlers.onlink(ev)),
                ),
            );
        },
    );
}

function stampDetails(res, data, handlers) {
    if (res.event) {
        const changed = !!res.prompt && res.prompt != res.next_prompt;
        return t.div(
            { className: "mensa-details m-b-sm" },
            t.div(
                { className: "field" },
                t.label(null, "Nome del timbro (dall'evento)"),
                t.input({ type: "text", readOnly: true, value: res.description }),
            ),
            t.div(
                { className: "field m-t-5" },
                t.label(null, "Prompt per l'immagine (dall'evento, solo admin)"),
                t.textarea({ rows: 4, readOnly: true, value: res.next_prompt }),
            ),
            changed
                ? t.div(
                    { className: "alert warning m-t-5" },
                    t.p(null, "L'evento è cambiato dall'ultima generazione: rigenera l'immagine per aggiornare il timbro (anche il nome)."),
                )
                : null,
        );
    }

    const form = store({ description: res.description || "", prompt: res.prompt || "" });
    return t.form(
        {
            className: "mensa-details m-b-sm",
            inert: () => data.isSavingDetails,
            onsubmit: (e) => {
                e.preventDefault();
                handlers.onsavedetails(form.description, form.prompt);
            },
        },
        t.div(
            { className: "field" },
            t.label({ htmlFor: "mensa-edit-description" }, "Nome del timbro (si vede in app)"),
            t.input({
                id: "mensa-edit-description",
                type: "text",
                required: true,
                value: () => form.description,
                oninput: (e) => (form.description = e.target.value),
            }),
        ),
        t.div(
            { className: "field m-t-5" },
            t.label({ htmlFor: "mensa-edit-prompt" }, "Prompt per l'immagine (solo admin)"),
            t.textarea({
                id: "mensa-edit-prompt",
                rows: 4,
                placeholder: "Vuoto = si usa il nome del timbro",
                value: () => form.prompt,
                oninput: (e) => (form.prompt = e.target.value),
            }),
        ),
        t.div(
            { className: "flex m-t-5" },
            t.p({ className: "txt-hint txt-sm m-r-auto" }, "Salvare non rigenera l'immagine: usa \"Rigenera immagine\" qui sotto."),
            t.button(
                {
                    type: "submit",
                    className: () => `btn sm outline ${data.isSavingDetails ? "loading" : ""}`,
                    disabled: () =>
                        data.isSavingDetails
                        || (form.description == (res.description || "") && form.prompt == (res.prompt || "")),
                },
                t.span({ className: "txt" }, "Salva"),
            ),
        ),
    );
}

function stampResult(res, data, handlers) {
    const links = [
        {
            label: "Link di riscatto",
            help: "È il contenuto del QR: chi lo apre dall'app riceve il timbro.",
            value: res.redeem_url,
        },
        {
            label: "Link immagine QR",
            help: "Restituisce il QR come immagine, da incorporare o stampare.",
            value: res.qr_url,
        },
        {
            label: "Link anteprima",
            help: "Senza codice: anteprima social, non fa riscattare nulla.",
            value: res.preview_url,
        },
    ];

    return t.div(
        { className: "mensa-stamp-result m-t-base" },
        t.h5({ className: "m-b-sm" }, res.description),
        eventLink(res, data, handlers),
        stampDetails(res, data, handlers),
        t.div(
            { className: "mensa-stamp-images" },
            t.figure(
                null,
                res.image
                    ? t.img({ src: res.image, alt: "Timbro" })
                    : t.div({ className: "txt-hint" }, "Immagine non disponibile"),
                t.figcaption(
                    null,
                    "Timbro",
                    res.image ? t.a({ href: res.image, download: "timbro-" + res.id + ".png", className: "m-l-auto" }, "Scarica") : null,
                ),
            ),
            t.figure(
                null,
                res.qr_image
                    ? t.img({ src: res.qr_image, alt: "QR code" })
                    : t.div({ className: "txt-hint" }, res.redeem_url ? "QR non generato" : "Nessun codice segreto"),
                t.figcaption(
                    null,
                    "QR code",
                    res.qr_image ? t.a({ href: res.qr_image, download: "timbro-" + res.id + "-qr.jpg", className: "m-l-auto" }, "Scarica") : null,
                ),
            ),
        ),
        () => {
            if (!res.redeem_url) {
                return t.div(
                    { className: "alert warning m-t-sm" },
                    t.p(null, "Questo timbro non ha un codice segreto in stamp_secret: non si può riscattare."),
                );
            }
        },
        t.div(
            {
                className: "mensa-regen m-t-sm",
                inert: () => data.isRegenerating,
            },
            inkPicker(() => data.regenInk, (v) => (data.regenInk = v), "Colore per la rigenerazione"),
            t.div(
                { className: "flex" },
                t.p(
                    { className: "txt-hint txt-sm m-r-auto" },
                    () => (res.event
                        ? "Il prompt viene riletto dall'evento collegato al momento della rigenerazione."
                        : "Timbro libero: si usa il prompt salvato qui sopra (o il nome, se è vuoto).")
                        + (res.ink_detected ? " Il colore proposto è stimato dall'immagine attuale." : ""),
                ),
                t.button(
                    {
                        type: "button",
                        className: () => `btn outline expanded ${data.isRegenerating ? "loading" : ""}`,
                        disabled: () => data.isRegenerating,
                        onclick: handlers.onregenerate,
                    },
                    t.i({ className: "ri-refresh-line", ariaHidden: true }),
                    t.span({ className: "txt" }, () => data.isRegenerating ? "Rigenerazione…" : "Rigenera immagine"),
                ),
            ),
        ),
        t.div(
            { className: "mensa-stamp-links m-t-base" },
            links.filter((l) => !!l.value).map((l) => {
                return t.div(
                    { className: "mensa-link" },
                    t.div(
                        { className: "field" },
                        t.label(null, l.label),
                        t.div(
                            { className: "mensa-link-row" },
                            t.input({ type: "text", readOnly: true, value: l.value, onfocus: (e) => e.target.select() }),
                            app.components.copyButton(l.value),
                            t.a(
                                {
                                    href: l.value,
                                    target: "_blank",
                                    rel: "noopener noreferrer",
                                    className: "btn sm transparent secondary",
                                    title: "Apri",
                                },
                                t.i({ className: "ri-external-link-line", ariaHidden: true }),
                            ),
                        ),
                    ),
                    t.div({ className: "field-help" }, l.help),
                );
            }),
        ),
        t.p(
            { className: "txt-hint txt-sm m-t-sm" },
            "ID timbro: ",
            t.code(null, res.id),
            " — ",
            t.a({ href: "#/collections?collection=stamp&record=" + res.id }, "apri il record"),
        ),
    );
}
