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

// Voci di menu delle pagine Mensa: tutte prima di Settings, in ordine di
// `order` (piu` basso = piu` a sinistra).
//
//   mensa.addHeaderLink({ href: "#/utenti", icon: "ri-user-line", label: "Utenti", order: 20 })
mensa.addHeaderLink = function({ href, icon, label, order = 100 }) {
    const link = { href, icon, label, _mensaOrder: order };
    const links = app.store.headerLinks;

    // dopo l'ultima voce Mensa con order <= di questa, altrimenti prima della
    // prima voce Mensa, altrimenti prima di Settings
    let idx = -1;
    for (let i = 0; i < links.length; i++) {
        if (links[i]._mensaOrder !== undefined && links[i]._mensaOrder <= order) {
            idx = i + 1;
        }
    }
    if (idx < 0) {
        idx = links.findIndex((l) => l._mensaOrder !== undefined);
    }
    if (idx < 0) {
        idx = links.findIndex((l) => l.href == "#/settings");
    }
    if (idx < 0) {
        links.push(link);
    } else {
        links.splice(idx, 0, link);
    }
};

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
