// Helper condivisi dalle pagine Mensa della dashboard (window.mensa).
//
// PocketBase concatena i main.js delle estensioni in /_/extensions.js, ognuno
// dentro una `async function`, e lo carica come modulo prima di avviare il
// router. Questo file e` sempre il primo (vedi adminui.go): le altre pagine
// possono usare window.mensa subito.
//
// API di PocketBase usate (sperimentali, non documentate, >= 0.37): t.*
// (shablon), store(), watch(), app.routes.*, app.store.*, app.components.*,
// app.pb (SDK JS gia` autenticato come superuser), app.toasts, app.modals.

window.mensa = window.mensa || {};

document.head.appendChild(t.link({
    rel: "stylesheet",
    href: app.pb.buildURL("/_/extensions/mensa-common/style.css"),
}));

// Menu "Mensa": un'unica voce nell'header della dashboard con una tendina
// che elenca le pagine Mensa, in ordine di `order` (piu` basso = piu` in
// alto). Le pagine lo usano cosi`:
//
//   mensa.addHeaderLink({ href: "#/utenti", icon: "ri-user-line", label: "Utenti", order: 20 })
//
// La voce viene aggiunta accanto alla navigazione principale quando l'header
// viene montato (evento "mount:appHeader" della dashboard), quindi anche dopo
// un logout/login.
const mensaMenu = store({
    items: [],
    hash: window.location.hash,
});
window.addEventListener("hashchange", () => (mensaMenu.hash = window.location.hash));

mensa.addHeaderLink = function({ href, icon, label, order = 100 }) {
    mensaMenu.items = [...mensaMenu.items, { href, icon, label, order }].sort((a, b) => a.order - b.order);
};

function isMenuItemActive(href) {
    const h = mensaMenu.hash;
    return h == href || h.startsWith(href + "/") || h.startsWith(href + "?");
}

function activeMenuItem() {
    return mensaMenu.items.find((i) => isMenuItemActive(i.href));
}

function mensaMenuElements() {
    const dropdownId = "mensa-menu-dropdown";
    return [
        t.button(
            {
                type: "button",
                className: () => `header-link mensa-menu-btn ${activeMenuItem() ? "active" : ""}`,
                "html-popovertarget": dropdownId,
            },
            t.i({ className: () => activeMenuItem()?.icon || "ri-apps-2-line", ariaHidden: true }),
            t.span({ className: "txt" }, () => activeMenuItem()?.label || "Mensa"),
            t.i({ className: "ri-arrow-drop-down-line", ariaHidden: true }),
        ),
        t.div(
            {
                id: dropdownId,
                className: "dropdown left nowrap mensa-menu-dropdown",
                popover: "auto",
            },
            () => mensaMenu.items.map((item) => {
                return t.a(
                    {
                        href: item.href,
                        className: () => `dropdown-item ${isMenuItemActive(item.href) ? "active" : ""}`,
                        onclick: (e) => e.target.closest(".dropdown")?.hidePopover(),
                    },
                    t.i({ className: item.icon, ariaHidden: true }),
                    t.span({ className: "txt" }, item.label),
                );
            }),
        ),
    ];
}

document.addEventListener("mount:appHeader", (e) => {
    const header = e.detail;
    if (!header || header.querySelector(".mensa-menu-btn")) {
        return;
    }
    const nav = header.querySelector(".app-main-nav");
    if (nav) {
        nav.after(...mensaMenuElements());
    } else {
        header.append(...mensaMenuElements());
    }
});

// Carica un file CSS di un'estensione: mensa.loadCss("utenti") carica
// /_/extensions/mensa-utenti/style.css.
mensa.loadCss = function(extDir, file = "style.css") {
    document.head.appendChild(t.link({
        rel: "stylesheet",
        href: app.pb.buildURL(`/_/extensions/mensa-${extDir}/${file}`),
    }));
};

// Chiamata alle route custom sotto /api/admin (solo superuser):
// mensa.api("/users/abc") -> GET, mensa.api("/x", { method: "POST", body }).
// Senza requestKey esplicita l'auto-cancel dell'SDK e` disattivato.
mensa.api = function(path, options = {}) {
    return app.pb.send("/api/admin" + path, { requestKey: null, ...options });
};

mensa.errMessage = function(err, fallback) {
    return err?.response?.message || err?.message || fallback;
};

function parseDate(str) {
    if (!str) {
        return null;
    }
    const d = new Date(String(str).replace(" ", "T"));
    return isNaN(d) ? null : d;
}

// "13 dic 2026, 11:29"
mensa.formatDate = function(str) {
    const d = parseDate(str);
    return d ? d.toLocaleString("it-IT", { dateStyle: "medium", timeStyle: "short" }) : (str || "");
};

// "13 dic 2026"
mensa.formatDay = function(str) {
    const d = parseDate(str);
    return d ? d.toLocaleDateString("it-IT", { dateStyle: "medium" }) : (str || "");
};

mensa.debounce = function(fn, ms = 300) {
    let id;
    const wrapped = (...args) => {
        clearTimeout(id);
        id = setTimeout(() => fn(...args), ms);
    };
    wrapped.cancel = () => clearTimeout(id);
    return wrapped;
};
