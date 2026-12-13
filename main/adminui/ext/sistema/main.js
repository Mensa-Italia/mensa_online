// Pagina "Sistema": cruscotto in sola lettura per capire al volo se
// qualcosa si e` fermato. I dati vengono da GET /api/admin/system
// (main/adminui/system.go), ricavati da DB, log di PocketBase e
// configurazione locale: nessuna chiamata ai servizi esterni. Helper
// condivisi in window.mensa (ext/common/main.js).

mensa.loadCss("sistema");
mensa.addHeaderLink({ href: "#/sistema", icon: "ri-pulse-line", label: "Sistema", order: 95 });

app.routes.superuserOnly("#/sistema", (route) => pageSystem(route));

// -------------------------------------------------------------------

const SYS_STATUS = {
    error: { label: "Errore", icon: "ri-close-circle-fill", cls: "danger" },
    warn: { label: "Attenzione", icon: "ri-error-warning-fill", cls: "warning" },
    ok: { label: "OK", icon: "ri-checkbox-circle-fill", cls: "success" },
    unknown: { label: "Non tracciato", icon: "ri-question-line", cls: "" },
    off: { label: "Spento", icon: "ri-pause-circle-line", cls: "" },
    info: { label: "Info", icon: "ri-information-line", cls: "info" },
};
const SYS_ORDER = ["error", "warn", "ok", "unknown", "off", "info"];
const SYS_ONLY_PROBLEMS_KEY = "mensaSystemOnlyProblems";
const SYS_REFRESH_MS = 60 * 1000;

function sysParse(str) {
    if (!str) {
        return null;
    }
    const d = new Date(String(str).replace(" ", "T"));
    return isNaN(d) ? null : d;
}

// "3 h fa", "tra 20 min"
function sysRelative(str) {
    const d = sysParse(str);
    if (!d) {
        return "";
    }
    const diff = d.getTime() - Date.now();
    const abs = Math.abs(diff);
    let txt;
    if (abs < 60 * 1000) {
        return diff < 0 ? "adesso" : "fra meno di un minuto";
    } else if (abs < 3600 * 1000) {
        txt = Math.round(abs / 60000) + " min";
    } else if (abs < 48 * 3600 * 1000) {
        txt = Math.round(abs / 3600000) + " h";
    } else {
        txt = Math.round(abs / 86400000) + " g";
    }
    return diff < 0 ? txt + " fa" : "fra " + txt;
}

function sysUptime(sec) {
    if (sec < 3600) {
        return Math.round(sec / 60) + " min";
    }
    if (sec < 48 * 3600) {
        return Math.round(sec / 3600) + " h";
    }
    return Math.round(sec / 86400) + " g";
}

function sysLogsHref(filter, logId) {
    const params = new URLSearchParams();
    if (filter) {
        params.set("filter", filter);
    }
    if (logId) {
        params.set("logId", logId);
    }
    const q = params.toString();
    return "#/logs" + (q ? "?" + q : "");
}

function sysStatusLabel(status, extraClass = "") {
    const s = SYS_STATUS[status] || SYS_STATUS.unknown;
    return t.span(
        { className: `label ${s.cls} ${extraClass}` },
        t.i({ className: s.icon, ariaHidden: true }),
        t.span({ className: "txt" }, s.label),
    );
}

function pageSystem(route) {
    const uid = "mensa_system_" + app.utils.randomString();
    let refreshTimer;

    app.store.title = "Sistema";

    const data = store({
        res: null,
        isLoading: false,
        errorMsg: "",
        loadedAt: null,
        onlyProblems: window.localStorage.getItem(SYS_ONLY_PROBLEMS_KEY) == "1",
    });

    async function load() {
        data.isLoading = true;
        try {
            data.res = await mensa.api("/system", { requestKey: uid });
            data.errorMsg = "";
            data.loadedAt = new Date();
            data.isLoading = false;
        } catch (err) {
            if (!err?.isAbort) {
                data.isLoading = false;
                data.errorMsg = mensa.errMessage(err, "Impossibile leggere lo stato del sistema.");
            }
        }
    }

    load();
    refreshTimer = setInterval(() => {
        if (!document.hidden) {
            load();
        }
    }, SYS_REFRESH_MS);

    return t.div(
        {
            pbEvent: "pageMensaSystem",
            className: "page page-mensa-system",
            onunmount: () => {
                clearInterval(refreshTimer);
                app.pb.cancelRequest(uid);
            },
        },
        t.div(
            { className: "page-content full-height" },
            t.header(
                { className: "page-header" },
                t.nav(
                    { className: "breadcrumbs" },
                    t.div({ className: "breadcrumb-item" }, "Sistema"),
                ),
                app.components.refreshButton({
                    className: "btn sm transparent secondary circle",
                    tooltip: "Aggiorna",
                    onclick: load,
                }),
                t.div(
                    { className: "page-header-primary-btns txt-hint txt-sm" },
                    () => data.loadedAt
                        ? "Aggiornato alle " + data.loadedAt.toLocaleTimeString("it-IT", { timeStyle: "short" }) + " · ogni minuto"
                        : "",
                ),
            ),
            t.div(
                { className: "wrapper m-b-base" },
                t.div(
                    { hidden: () => !data.errorMsg, className: "alert danger m-b-sm" },
                    t.p(null, () => data.errorMsg),
                ),
                () => {
                    if (!data.res) {
                        return data.isLoading
                            ? t.div({ className: "block txt-center m-t-base" }, t.span({ className: "loader lg" }))
                            : null;
                    }
                    return systemBody(data);
                },
            ),
        ),
    );
}

function systemBody(data) {
    const res = data.res;
    return t.div(
        { className: "mensa-sys" },
        summaryBar(data),
        logsWarning(res),
        problemsAlert(res),
        () => {
            const only = data.onlyProblems;
            return res.groups.map((g) => {
                const comps = only ? g.components.filter((c) => c.status == "error" || c.status == "warn") : g.components;
                if (!comps.length) {
                    return null;
                }
                return t.section(
                    { className: "mensa-sys-group" },
                    t.h5({ className: "mensa-sys-group-title" }, g.title, groupBadges(g.components)),
                    t.div({ className: "mensa-sys-grid" }, comps.map((c) => componentCard(c))),
                );
            });
        },
        () => {
            if (!data.onlyProblems) {
                return null;
            }
            const n = (res.summary.error || 0) + (res.summary.warn || 0);
            return n ? null : t.div({ className: "alert success m-b-base" }, t.p(null, "Nessun errore e nessun avviso."));
        },
        errorsSection(res),
        countsSection(res),
        servicesSection(res),
        buildSection(res),
    );
}

function summaryBar(data) {
    const s = data.res.summary || {};
    return t.div(
        { className: "mensa-sys-summary m-b-base" },
        t.div(
            { className: "mensa-sys-summary-chips" },
            SYS_ORDER.filter((k) => s[k]).map((k) => {
                const st = SYS_STATUS[k];
                return t.span(
                    { className: `mensa-sys-chip status-${k}` },
                    t.i({ className: st.icon, ariaHidden: true }),
                    t.strong(null, String(s[k])),
                    t.span(null, st.label.toLowerCase()),
                );
            }),
        ),
        t.div(
            { className: "field m-l-auto" },
            t.input({
                type: "checkbox",
                id: "mensa-sys-only-problems",
                className: "switch",
                checked: () => data.onlyProblems,
                onchange: (e) => {
                    data.onlyProblems = e.target.checked;
                    window.localStorage.setItem(SYS_ONLY_PROBLEMS_KEY, e.target.checked ? "1" : "0");
                },
            }),
            t.label({ htmlFor: "mensa-sys-only-problems" }, "Solo errori e avvisi"),
        ),
    );
}

function logsWarning(res) {
    const l = res.logs;
    if (l.info_tracked && l.max_days >= 3) {
        return null;
    }
    return t.div(
        { className: "alert warning m-b-base" },
        t.p(
            null,
            !l.info_tracked
                ? "Il livello minimo dei log scarta i messaggi info: gli esiti positivi dei job non si vedono e molte schede restano grigie. "
                : `I log tengono solo ${l.max_days} giorni: per i job giornalieri non si vedono due cicli. `,
            t.a({ href: "#/logs" }, "Impostazioni dei log"),
        ),
    );
}

function problemsAlert(res) {
    if (!res.problems?.length) {
        return null;
    }
    return t.details(
        { className: "alert warning m-b-base mensa-sys-problems" },
        t.summary(null, `${res.problems.length} letture non riuscite: alcuni valori mancano`),
        t.ul(null, res.problems.map((p) => t.li(null, p))),
    );
}

function groupBadges(comps) {
    const counts = {};
    comps.forEach((c) => (counts[c.status] = (counts[c.status] || 0) + 1));
    return t.span(
        { className: "mensa-sys-group-badges" },
        ["error", "warn"].filter((k) => counts[k]).map((k) => {
            return t.span({ className: `label sm ${SYS_STATUS[k].cls}` }, `${counts[k]} ${SYS_STATUS[k].label.toLowerCase()}`);
        }),
    );
}

function timeRow(label, entry, opts = {}) {
    if (!entry) {
        return null;
    }
    return t.div(
        { className: `mensa-sys-row ${opts.className || ""}` },
        t.span({ className: "mensa-sys-row-label" }, label),
        t.span(
            { className: "mensa-sys-row-value" },
            t.span({ title: mensa.formatDate(entry.time) }, sysRelative(entry.time)),
            opts.withMessage
                ? t.span(
                    { className: "mensa-sys-log-msg" },
                    " · ",
                    t.a(
                        { href: sysLogsHref(opts.filter, entry.id), title: "Apri nei log" },
                        entry.message,
                    ),
                    entry.error ? t.code({ className: "mensa-sys-log-err" }, entry.error) : null,
                )
                : null,
        ),
    );
}

function componentCard(c) {
    const st = SYS_STATUS[c.status] || SYS_STATUS.unknown;
    return t.article(
        { className: `mensa-sys-card status-${c.status}` },
        t.header(
            { className: "mensa-sys-card-head" },
            t.i({ className: `${st.icon} mensa-sys-icon`, ariaHidden: true }),
            t.strong({ className: "mensa-sys-card-title" }, c.title),
            sysStatusLabel(c.status, "sm"),
        ),
        c.reason ? t.p({ className: "mensa-sys-reason" }, c.reason) : null,
        t.div(
            { className: "mensa-sys-rows" },
            timeRow("Ultimo esito positivo", c.last_ok),
            timeRow("Ultimo errore", c.last_error, { withMessage: true, filter: c.logs_filter, className: "is-error" }),
            timeRow("Ultimo avvertimento", c.last_warn, { withMessage: true, filter: c.logs_filter, className: "is-warn" }),
            timeRow("Ultimo avvio", c.last_start),
            c.next_run
                ? t.div(
                    { className: "mensa-sys-row" },
                    t.span({ className: "mensa-sys-row-label" }, "Prossima esecuzione"),
                    t.span({ className: "mensa-sys-row-value", title: mensa.formatDate(c.next_run) }, sysRelative(c.next_run)),
                )
                : null,
            c.schedule
                ? t.div(
                    { className: "mensa-sys-row" },
                    t.span({ className: "mensa-sys-row-label" }, "Pianificazione"),
                    t.span(
                        { className: "mensa-sys-row-value" },
                        t.code(null, c.schedule),
                        c.manual ? " solo manuale" : " (UTC)",
                    ),
                )
                : null,
            (c.facts || []).map((f) => {
                return t.div(
                    { className: `mensa-sys-row ${f.status ? "fact-" + f.status : ""}` },
                    t.span({ className: "mensa-sys-row-label" }, f.label),
                    t.span(
                        { className: "mensa-sys-row-value" },
                        f.href ? t.a({ href: f.href }, f.value) : f.value,
                    ),
                );
            }),
        ),
        t.footer(
            { className: "mensa-sys-card-foot" },
            t.details(
                { className: "mensa-sys-about" },
                t.summary(null, "Che cosa fa"),
                t.p({ className: "txt-hint txt-sm" }, c.about),
            ),
            t.div(
                { className: "mensa-sys-links" },
                c.logs_filter
                    ? t.a({ href: sysLogsHref(c.logs_filter), className: "btn xs transparent secondary" },
                        t.i({ className: "ri-file-list-3-line", ariaHidden: true }), t.span({ className: "txt" }, "Log"))
                    : null,
                c.cron_id && !c.cron_id.startsWith("__pb")
                    ? t.a({ href: "#/settings/crons", className: "btn xs transparent secondary", title: "Esecuzione manuale: " + c.cron_id },
                        t.i({ className: "ri-time-line", ariaHidden: true }), t.span({ className: "txt" }, "Crons"))
                    : null,
            ),
        ),
    );
}

function errorsSection(res) {
    return t.section(
        { className: "mensa-sys-group" },
        t.h5({ className: "mensa-sys-group-title" }, "Errori nelle ultime 24 ore"),
        t.p(
            { className: "txt-hint txt-sm m-b-sm" },
            "Errori applicativi raggruppati per messaggio, esclusi i log delle richieste HTTP. Richieste finite con un 5xx: ",
            t.a({ href: sysLogsHref("data.status >= 500") }, String(res.request_errors_24h || 0)),
            ".",
        ),
        !res.errors_24h?.length
            ? t.div({ className: "txt-hint" }, "Nessun errore.")
            : t.div(
                { className: "table-wrapper" },
                t.table(
                    { className: "mensa-sys-table" },
                    t.thead(null, t.tr(null, t.th(null, "Messaggio"), t.th({ className: "min-width" }, "Volte"), t.th({ className: "min-width" }, "Ultimo"))),
                    t.tbody(
                        null,
                        res.errors_24h.map((e) => {
                            return t.tr(
                                null,
                                t.td(null, t.a({ href: sysLogsHref(`level >= 8 && message = "${e.message.replace(/"/g, '\\"')}"`, e.last_id) }, e.message)),
                                t.td({ className: "min-width txt-right" }, String(e.count)),
                                t.td({ className: "min-width txt-nowrap", title: mensa.formatDate(e.last) }, sysRelative(e.last)),
                            );
                        }),
                    ),
                ),
            ),
    );
}

function countsSection(res) {
    return t.section(
        { className: "mensa-sys-group" },
        t.h5({ className: "mensa-sys-group-title" }, "Conteggi"),
        t.div(
            { className: "mensa-sys-counts" },
            res.counts.map((c) => {
                const value = c.value < 0 ? "n/d" : c.value.toLocaleString("it-IT");
                const body = [
                    t.div({ className: "mensa-sys-count-value" }, value, c.of ? t.small({ className: "txt-hint" }, " / " + c.of.toLocaleString("it-IT")) : null),
                    t.div({ className: "mensa-sys-count-label" }, c.label),
                    c.hint ? t.div({ className: "txt-hint txt-sm" }, c.hint) : null,
                ];
                return c.href
                    ? t.a({ className: "mensa-sys-count", href: c.href }, ...body)
                    : t.div({ className: "mensa-sys-count" }, ...body);
            }),
        ),
    );
}

function servicesSection(res) {
    return t.section(
        { className: "mensa-sys-group" },
        t.h5({ className: "mensa-sys-group-title" }, "Servizi e configurazione"),
        t.p({ className: "txt-hint txt-sm m-b-sm" }, "Solo se sono configurati: i valori delle variabili non escono mai dal server. Nessun servizio viene contattato."),
        t.div(
            { className: "table-wrapper" },
            t.table(
                { className: "mensa-sys-table" },
                t.thead(null, t.tr(null, t.th(null, "Servizio"), t.th({ className: "min-width" }, "Configurato"), t.th(null, "Dettagli"))),
                t.tbody(
                    null,
                    res.services.map((s) => {
                        return t.tr(
                            null,
                            t.td(null, t.strong(null, s.name), s.required ? t.small({ className: "txt-hint" }, " · obbligatorio") : null),
                            t.td({ className: "min-width txt-nowrap" }, sysStatusLabel(s.status == "ok" ? "ok" : s.status, "sm"), " ", s.configured ? "sì" : "no"),
                            t.td({ className: "txt-hint" }, s.detail || ""),
                        );
                    }),
                ),
            ),
        ),
    );
}

function buildSection(res) {
    const b = res.build;
    const rows = [
        ["PocketBase", b.pocketbase || "non rilevata"],
        ["Go", b.go],
        ["Commit", b.commit ? b.commit.slice(0, 12) + (b.dirty ? " (con modifiche non committate)" : "") : "non disponibile (build senza informazioni VCS)"],
        ["Data del commit", b.commit_time ? mensa.formatDate(b.commit_time) : "—"],
        ["Avvio del processo", mensa.formatDate(b.started) + " · attivo da " + sysUptime(b.uptime_seconds)],
        ["Sistema", b.os + (b.hostname ? " · " + b.hostname : "") + (b.dev ? " · modalità dev" : "")],
        ["Log conservati", `${res.logs.max_days} giorni` + (res.logs.oldest ? ", il più vecchio " + sysRelative(res.logs.oldest) : "")],
    ];
    return t.section(
        { className: "mensa-sys-group" },
        t.h5({ className: "mensa-sys-group-title" }, "Build e processo"),
        t.div(
            { className: "mensa-sys-build" },
            rows.map(([k, v]) => t.div({ className: "mensa-sys-row" }, t.span({ className: "mensa-sys-row-label" }, k), t.span({ className: "mensa-sys-row-value" }, v))),
        ),
    );
}
