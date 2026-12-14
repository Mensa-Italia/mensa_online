// Pagina "Recap": il super amministratore sceglie un socio e vede il suo
// recap di fine anno animato, cosi` come lo vedrebbe il socio, con accanto la
// scheda "Dati" che spiega quali slide gli spettano e perche`.
//
// Il recap viene da /api/admin/recap/{id} (main/adminui/recap.go), che passa
// il JSON del contratto (tools/recap/types.go) cosi` com'e`; i soci di prova
// da /api/admin/recap-fixtures/{nome}. La ricerca dei soci e` quella della
// pagina Utenti (/api/admin/users).
//
// Il lettore e` il prototipo approvato (recap2026/prototype), portato nei file
// player.css, stamps.js, recap.js, player.js di questa cartella; export.js
// (con vendor/mp4-muxer.js) fa il video nel browser, quando si puo`. Gira in un
// iframe con srcdoc: i suoi stili non toccano la dashboard e viceversa. Non
// si puo` usare src: PocketBase serve /_/ con "frame-ancestors 'none'", che
// vale per i documenti scaricati ma non per uno srcdoc. Lo srcdoc eredita
// l'origine e la CSP della dashboard: script, caratteri e dati vengono dai
// file statici dell'estensione ('self'), le immagini dei timbri arrivano come
// blob. Pagina e lettore si parlano con postMessage (vedi player.js).

mensa.loadCss("recap");
mensa.addHeaderLink({ href: "#/recap", icon: "ri-film-line", label: "Recap", order: 25 });

app.routes.superuserOnly("#/recap", (route) => recapPage(route));
app.routes.superuserOnly("#/recap/{id}", (route) => recapPage(route));

// -------------------------------------------------------------------

// L'anno del recap: fisso, come la costante lato Go.
const RECAP_YEAR = 2026;

const RECAP_NS = "mensa-recap";

// Soci di prova (recap.Fixture): nella route come "prova-<nome>", che non si
// confonde con un numero di tessera (solo [a-z0-9_]).
const RECAP_FIXTURES = [
    { name: "completo", label: "Socio di prova: recap completo", short: "Recap completo", icon: "ri-flask-line" },
    { name: "senza_timbri", label: "Socio di prova: senza timbri", short: "Senza timbri", icon: "ri-flask-line" },
];
const RECAP_FIXTURE_PREFIX = "prova-";

// Tutte le slide possibili, nell'ordine in cui possono comparire (le chiavi
// del contratto). title e` il nome in parole per la scheda Dati.
const RECAP_SLIDES = [
    { key: "apertura", title: "Apertura" },
    { key: "timbri", title: "I tuoi timbri" },
    { key: "mappa", title: "Dove sei stato" },
    { key: "mese", title: "Il tuo mese" },
    { key: "profilo", title: "Che socio sei" },
    { key: "compagnia", title: "In compagnia" },
    { key: "organizza", title: "Per chi organizza" },
    { key: "gruppo_locale", title: "Il tuo gruppo locale" },
    { key: "mensa_italia", title: `Il ${RECAP_YEAR} di Mensa Italia` },
    { key: "card", title: "Card finale" },
    { key: "invito", title: "Invito (chiusura senza timbri)" },
];

const RECAP_PROFILES = {
    giramondo: "Giramondo",
    di_casa_ai_nazionali: "Di casa ai nazionali",
    presenza_fissa: "Ritmo costante",
    colonna_del_gruppo: "Colonna del gruppo",
    nuova_leva: "Nuova leva",
};

const RECAP_MONTHS = ["gennaio", "febbraio", "marzo", "aprile", "maggio", "giugno", "luglio", "agosto", "settembre", "ottobre", "novembre", "dicembre"];

// Ricerca della sidebar: si tiene tra una route e l'altra, come in Utenti.
const recapLastSearch = { q: "", items: [], done: false };

// -------------------------------------------------------------------
// Testi della scheda Dati

function recapPl(n, one, many) {
    return n === 1 ? one : many;
}

function recapRegion(name) {
    return String(name || "").split("/")[0].trim();
}

function recapStampCount(r) {
    return (r.stamps || []).length;
}

// Perche` una slide e` spenta, in parole, guardando i dati del contratto. Il
// calcolo ha gia` deciso (recap.slides): qui si spiega soltanto.
function recapOffReason(key, r) {
    const n = recapStampCount(r);
    const year = r.year || RECAP_YEAR;
    switch (key) {
        case "timbri":
            return `nessun timbro nel ${year}`;
        case "mappa":
            return n ? "nessun timbro legato a un evento con posizione" : "servono timbri legati a un evento con posizione: non ne ha";
        case "mese":
        case "profilo":
            return n < 3 ? `servono almeno 3 timbri (ne ha ${n})` : "spenta dal calcolo";
        case "compagnia":
            return "serve almeno un timbro";
        case "organizza":
            return `nessun evento organizzato nel ${year}`;
        case "gruppo_locale":
            return "nessuna regione in anagrafica";
        case "card":
            return "solo per chi ha almeno un timbro: al suo posto c'è l'invito";
        case "invito":
            return "solo per chi non ha timbri: al suo posto c'è la card";
    }
    return "spenta dal calcolo, ma dovrebbe esserci sempre";
}

// Una riga di dettaglio per una slide accesa: i numeri che mostra.
function recapOnDetail(key, r) {
    const n = recapStampCount(r);
    switch (key) {
        case "apertura":
            return n ? `"Il tuo ${r.year} in Mensa"` : `"Il ${r.year} di Mensa Italia"`;
        case "timbri": {
            const withImg = (r.stamps || []).filter((s) => s.image).length;
            return `${n} ${recapPl(n, "timbro", "timbri")}, ${withImg} con immagine`;
        }
        case "mappa": {
            const regs = r.map?.regions || [];
            if (regs.length == 1) {
                return `una regione: "Hai giocato in casa"`;
            }
            const f = r.map?.farthest;
            return `${regs.length} regioni` + (f ? `, il più lontano a ${f.km} km` : ", senza il più lontano (manca il punto casa)");
        }
        case "mese":
            return r.month ? `${RECAP_MONTHS[r.month.best - 1] || "?"}, ${r.month.active_months} mesi su 12` : "";
        case "profilo":
            return r.profile ? RECAP_PROFILES[r.profile.key] || r.profile.key : "";
        case "compagnia":
            return r.company ? `${r.company.members} soci agli stessi eventi` : "";
        case "organizza":
            return r.organizer ? `${r.organizer.events} eventi, ${r.organizer.people} timbri` : "";
        case "gruppo_locale":
            if (!r.local_group) {
                return "";
            }
            return (n ? "" : `"Vicino a te", `) + `${recapRegion(r.local_group.region)}, ${r.local_group.events} eventi`
                + (r.local_group.top_percent ? `, tra il ${r.local_group.top_percent}%` : "");
        case "mensa_italia":
            return "uguale per tutti";
        case "card":
            return "con i timbri, le regioni, il profilo e il mese";
        case "invito":
            return r.next_event ? "con il prossimo evento nella sua regione" : "senza eventi in calendario nella sua regione: rimanda agli eventi dell'app";
    }
    return "";
}

// Le slide nell'elenco della scheda: accese (con posizione nel recap) o
// spente (col motivo), e quelle che il lettore ha dovuto saltare.
function recapSlideRows(r, loaded) {
    const order = r.slides || [];
    const skipped = loaded?.skipped || [];
    const played = loaded?.slides || [];
    const rows = RECAP_SLIDES.map((s) => {
        const pos = order.indexOf(s.key);
        const skip = skipped.find((x) => x.key == s.key && !x.partial);
        const partial = skipped.find((x) => x.key == s.key && x.partial);
        let title = s.title;
        if (s.key == "gruppo_locale" && !recapStampCount(r)) {
            title = "Vicino a te (gruppo locale)";
        }
        return {
            key: s.key,
            title,
            on: pos >= 0,
            pos,
            playIndex: played.findIndex((p) => p.key == s.key),
            detail: pos >= 0 ? recapOnDetail(s.key, r) : recapOffReason(s.key, r),
            skipped: skip?.reason || "",
            warning: partial?.reason || "",
        };
    });
    // slide del contratto che la pagina non conosce
    for (const k of order) {
        if (!RECAP_SLIDES.find((s) => s.key == k)) {
            rows.push({ key: k, title: k, on: true, pos: order.indexOf(k), playIndex: -1, detail: "", skipped: "slide sconosciuta al lettore", warning: "" });
        }
    }
    return rows;
}

// -------------------------------------------------------------------

function recapPage(route) {
    const routeId = route?.params?.id || "";
    const fixture = routeId.startsWith(RECAP_FIXTURE_PREFIX) ? routeId.slice(RECAP_FIXTURE_PREFIX.length) : "";
    const memberId = fixture ? "" : routeId;
    const uid = "mensa_recap_" + app.utils.randomString();

    app.store.title = "Recap";

    const data = store({
        q: recapLastSearch.q,
        results: recapLastSearch.items,
        searched: recapLastSearch.done,
        isSearching: false,

        recap: null,
        isLoading: false,
        // errore: "" | "not_found" | "not_implemented" | "invalid" | "other"
        errorKind: "",
        errorMsg: "",

        isImagesLoading: false,
        imagesFailed: 0,

        // video da scaricare (vedi recapVideoBox)
        videoMusic: true,
        video: recapVideoIdle(),

        // dal lettore
        loaded: null,
        playerError: "",
        playerState: { index: -1, paused: false, ended: false },
    });

    // ---- ricerca

    async function search() {
        const q = data.q.trim();
        data.isSearching = true;
        try {
            const res = await mensa.api("/users?q=" + encodeURIComponent(q), { requestKey: uid + "search" });
            data.results = res.items || [];
            data.searched = !!q;
            data.isSearching = false;
            Object.assign(recapLastSearch, { q: data.q, items: data.results, done: data.searched });
        } catch (err) {
            if (!err?.isAbort) {
                data.isSearching = false;
                app.toasts.error?.(mensa.errMessage(err, "Ricerca non riuscita."));
            }
        }
    }
    const searchLater = mensa.debounce(search, 300);

    // ---- lettore (iframe)

    const iframe = document.createElement("iframe");
    iframe.className = "mensa-recap-frame";
    iframe.title = "Lettore del recap";
    let playerReady = false;
    let blobs = [];
    let images = {};
    let loadSeq = 0;

    function revokeBlobs() {
        blobs.forEach((u) => URL.revokeObjectURL(u));
        blobs = [];
        images = {};
    }

    function postToPlayer(msg) {
        iframe.contentWindow?.postMessage({ ns: RECAP_NS, ...msg }, window.origin);
    }

    function sendRecap() {
        if (!playerReady || !data.recap || data.isImagesLoading) {
            return;
        }
        data.loaded = null;
        data.playerError = "";
        // copia semplice: il proxy dello store non passa per postMessage
        const msg = { type: "load", recap: JSON.parse(JSON.stringify(data.recap)), images: { ...images } };
        // il lettore misura i testi mentre costruisce le slide: deve essere
        // gia` visibile, quindi si aspetta che il riquadro sia disegnato
        requestAnimationFrame(() => requestAnimationFrame(() => postToPlayer(msg)));
    }

    function command(cmd, index) {
        postToPlayer({ type: "cmd", cmd, index });
    }

    function onMessage(e) {
        if (e.source !== iframe.contentWindow || e.data?.ns !== RECAP_NS) {
            return;
        }
        const m = e.data;
        if (m.type == "ready") {
            playerReady = true;
            sendRecap();
        } else if (m.type == "loaded") {
            data.loaded = { slides: m.slides || [], skipped: m.skipped || [], total: m.total || 0 };
        } else if (m.type == "error") {
            data.playerError = m.message || "Errore del lettore.";
        } else if (m.type == "state") {
            data.playerState = { index: m.index, paused: m.paused, ended: m.ended };
        } else if (m.type == "export-progress" || m.type == "export-done" || m.type == "export-error") {
            localMessage(m);
        }
    }
    window.addEventListener("message", onMessage);

    // frecce e spazio anche fuori dal lettore, ma non mentre si scrive
    function onKey(e) {
        if (!data.recap || e.ctrlKey || e.metaKey || e.altKey || data.video.status == "local") {
            return;
        }
        const tag = e.target?.tagName;
        if (tag == "INPUT" || tag == "TEXTAREA" || tag == "SELECT" || tag == "BUTTON" || e.target?.isContentEditable) {
            return;
        }
        if (e.key == "ArrowRight") {
            command("next");
        } else if (e.key == "ArrowLeft") {
            command("prev");
        } else if (e.key == " ") {
            command("toggle");
        } else {
            return;
        }
        e.preventDefault();
    }
    window.addEventListener("keydown", onKey);

    iframe.srcdoc = recapPlayerDoc();

    // ---- recap

    // Le immagini dei timbri: /api/files con S3 risponde con un redirect al
    // bucket, che la CSP della dashboard blocca. Si scaricano da
    // /api/admin/recap-image (stesso dominio, token del superuser) e si
    // passano al lettore come blob. Quelle che non arrivano restano disegnate.
    async function loadImages(recap, seq) {
        const paths = [...new Set((recap.stamps || []).map((s) => s.image).filter(Boolean))];
        if (!paths.length) {
            return;
        }
        data.isImagesLoading = true;
        let failed = 0;
        const queue = [...paths];
        const worker = async () => {
            while (queue.length) {
                const p = queue.shift();
                try {
                    const res = await fetch(app.pb.buildURL("/api/admin/recap-image?path=" + encodeURIComponent(p)), {
                        headers: { Authorization: app.pb.authStore.token },
                    });
                    if (!res.ok) {
                        throw new Error(String(res.status));
                    }
                    const url = URL.createObjectURL(await res.blob());
                    if (seq !== loadSeq) {
                        URL.revokeObjectURL(url);
                        return;
                    }
                    blobs.push(url);
                    images[p] = url;
                } catch {
                    failed++;
                }
            }
        };
        await Promise.all(Array.from({ length: Math.min(6, paths.length) }, worker));
        if (seq === loadSeq) {
            data.imagesFailed = failed;
            data.isImagesLoading = false;
        }
    }

    async function load() {
        const seq = ++loadSeq;
        revokeBlobs();
        data.recap = null;
        data.loaded = null;
        data.errorKind = "";
        data.errorMsg = "";
        data.imagesFailed = 0;
        data.isImagesLoading = false;
        if (!routeId) {
            return;
        }
        data.isLoading = true;
        try {
            const path = fixture
                ? "/recap-fixtures/" + encodeURIComponent(fixture)
                : "/recap/" + encodeURIComponent(memberId) + "?year=" + RECAP_YEAR;
            const recap = await mensa.api(path, { requestKey: uid + "recap" });
            if (seq !== loadSeq) {
                return;
            }
            app.store.title = "Recap · " + (recap?.member?.name || routeId);
            await loadImages(recap, seq);
            if (seq !== loadSeq) {
                return;
            }
            data.recap = recap;
            data.isLoading = false;
            sendRecap();
        } catch (err) {
            if (err?.isAbort || seq !== loadSeq) {
                return;
            }
            data.isLoading = false;
            const status = err?.status;
            data.errorKind = status == 404 ? "not_found" : status == 501 ? "not_implemented" : status == 400 ? "invalid" : "other";
            data.errorMsg = mensa.errMessage(err, "Caricamento del recap non riuscito.");
        }
    }

    // ---- video
    //
    // Il video lo fa, quando puo`, il browser stesso (export.js, dentro
    // l'iframe del lettore): e` molto piu` veloce del server e non gli toglie
    // CPU. Se il lettore non sa disegnare su canvas, o il browser non ha i
    // codificatori, export.js risponde con fallback e il video lo fa il
    // server come prima (main/adminui/recap_video.go), uno alla volta: la
    // POST mette in coda e restituisce il lavoro, poi se ne chiede lo stato
    // ogni secondo finche' e` pronto, e lo si scarica con il token del
    // superuser (come le immagini dei timbri: un link semplice non lo porta).

    const videoBase = fixture
        ? "/recap-fixtures/" + encodeURIComponent(fixture) + "/video"
        : "/recap/" + encodeURIComponent(memberId) + "/video";
    let videoTimer = null;
    let videoSeq = 0;
    // il video fatto nel browser: fuori dallo store, perche` il proxy dello
    // store romperebbe Blob e File (navigator.share li rifiuta)
    let localBlob = null;
    let localWatchdog = null;

    function videoStopPolling() {
        clearTimeout(videoTimer);
        videoTimer = null;
    }

    function videoApply(v) {
        data.video = {
            ...data.video,
            job: v.id,
            status: v.status,
            position: v.position || 0,
            done: v.done || 0,
            total: v.total || 0,
            percent: v.percent || 0,
            error: v.error || "",
            unavailable: !!v.unavailable,
            fileName: v.file_name || "",
            size: v.size || 0,
        };
    }

    function videoFail(err, fallback) {
        data.video = {
            ...recapVideoIdle(),
            note: data.video.note,
            status: "failed",
            unavailable: err?.status == 503,
            error: mensa.errMessage(err, fallback),
        };
    }

    // "Scarica video": nel browser se c'e` export.js nel lettore, altrimenti
    // (o se export.js dice che non si puo`) sul server.
    function videoStart() {
        if (!routeId || recapVideoBusy(data.video)) {
            return;
        }
        localBlob = null;
        const exp = iframe.contentWindow?.RecapExport;
        if (playerReady && data.loaded && exp) {
            localStart(exp);
        } else {
            serverStart("");
        }
    }

    // ---- video nel browser

    function localStart(exp) {
        const seq = ++videoSeq;
        videoStopPolling();
        // dentro il clic: l'AudioContext del lettore va aperto ora, finche'
        // il gesto dell'utente vale (Safari)
        try {
            exp.prime(data.videoMusic);
        } catch {
            // la strada in tempo reale lo dira`, se serve
        }
        data.video = { ...recapVideoIdle(), status: "local", phase: "prepare", music: data.videoMusic };
        postToPlayer({
            type: "export",
            music: data.videoMusic,
            musicUrl: app.pb.buildURL("/api/admin/recap-music"),
            auth: app.pb.authStore.token,
        });
        // un lettore che non risponde (export.js non caricato): si passa al
        // server
        clearTimeout(localWatchdog);
        localWatchdog = setTimeout(() => {
            if (seq === videoSeq && data.video.status == "local" && !data.video.mode) {
                serverStart("Il lettore non risponde: il video lo genera il server, ci vorrà di più.");
            }
        }, 5000);
    }

    function localMessage(m) {
        if (data.video.status != "local") {
            return;
        }
        clearTimeout(localWatchdog);
        const now = performance.now();
        if (m.type == "export-progress") {
            const v = { ...data.video, mode: m.mode || data.video.mode, reason: m.reason || data.video.reason, phase: m.phase, paused: !!m.paused };
            v.done = m.done || 0;
            v.total = m.total || 0;
            v.percent = v.total ? Math.floor((v.done / v.total) * 100) : 0;
            // stima del tempo rimasto: dai fotogrammi fatti da quando sono
            // cominciati, solo quando e` attendibile (almeno il 5% e 3 s);
            // in tempo reale e` la durata che manca, subito
            if (m.phase == "frames" || m.phase == "realtime") {
                if (!v.t0 || v.t0Phase != m.phase || m.paused) {
                    v.t0 = now;
                    v.t0Done = v.done;
                    v.t0Phase = m.phase;
                }
                const elapsed = (now - v.t0) / 1000;
                const did = v.done - v.t0Done;
                if (m.phase == "realtime") {
                    v.eta = (v.total - v.done) / 30;
                } else if (did > 0 && v.done >= v.total * 0.05 && elapsed >= 3) {
                    v.eta = (elapsed / did) * (v.total - v.done);
                } else {
                    v.eta = -1;
                }
            } else {
                v.eta = -1;
            }
            data.video = v;
        } else if (m.type == "export-done") {
            localBlob = m.blob;
            const ext = m.ext || "mp4";
            const fileName = `recap-${RECAP_YEAR}-${fixture ? RECAP_FIXTURE_PREFIX + fixture : memberId}.${ext}`;
            let canShare = false;
            try {
                canShare = !!navigator.canShare?.({ files: [new File([m.blob], fileName, { type: m.mime })] });
            } catch {
                canShare = false;
            }
            data.video = {
                ...recapVideoIdle(),
                status: "local-ready",
                mode: m.mode,
                reason: m.reason || "",
                fileName,
                mime: m.mime,
                size: m.blob?.size || 0,
                seconds: m.seconds || 0,
                elapsed: m.elapsed || 0,
                canShare,
            };
        } else if (m.type == "export-error") {
            if (m.cancelled) {
                data.video = { ...recapVideoIdle(), status: "cancelled" };
            } else if (m.fallback) {
                serverStart(m.noEngine
                    ? "Il video lo genera il server: ci vorrà di più."
                    : "Questo browser non riesce a generare il video: lo faccio fare al server, ci vorrà di più.",
                    m.message);
            } else {
                data.video = { ...recapVideoIdle(), status: "failed", error: "Video non riuscito: " + (m.message || "errore sconosciuto") };
            }
        }
    }

    // Scarica e Condividi partono dal tocco dell'utente: il browser lo vuole
    function localFile() {
        return localBlob ? new File([localBlob], data.video.fileName, { type: data.video.mime || localBlob.type }) : null;
    }

    function localDownload() {
        if (!localBlob) {
            return;
        }
        const url = URL.createObjectURL(localBlob);
        const a = document.createElement("a");
        a.href = url;
        a.download = data.video.fileName;
        document.body.appendChild(a);
        a.click();
        a.remove();
        setTimeout(() => URL.revokeObjectURL(url), 60000);
        data.video = { ...data.video, downloaded: true };
    }

    async function localShare() {
        const file = localFile();
        if (!file) {
            return;
        }
        try {
            await navigator.share({ files: [file], title: `Recap ${RECAP_YEAR}` });
        } catch (err) {
            if (err?.name != "AbortError") {
                app.toasts.error?.("Condivisione non riuscita: " + (err?.message || err));
            }
        }
    }

    // ---- video sul server

    async function serverStart(note, detail) {
        if (!routeId) {
            return;
        }
        const seq = ++videoSeq;
        videoStopPolling();
        clearTimeout(localWatchdog);
        data.video = { ...recapVideoIdle(), status: "starting", note: note || "", noteDetail: detail || "" };
        try {
            const q = "?music=" + (data.videoMusic ? "1" : "0") + (fixture ? "" : "&year=" + RECAP_YEAR);
            const v = await mensa.api(videoBase + q, { method: "POST" });
            if (seq !== videoSeq) {
                return;
            }
            videoApply(v);
            videoPoll(seq);
        } catch (err) {
            if (seq === videoSeq) {
                videoFail(err, "Il video non è partito.");
            }
        }
    }

    function videoPoll(seq) {
        videoStopPolling();
        if (data.video.status == "ready") {
            videoDownload(seq);
            return;
        }
        if (data.video.status != "queued" && data.video.status != "running") {
            return;
        }
        videoTimer = setTimeout(async () => {
            try {
                const v = await mensa.api(videoBase + "/" + data.video.job);
                if (seq !== videoSeq) {
                    return;
                }
                videoApply(v);
            } catch (err) {
                if (seq === videoSeq) {
                    videoFail(err, "Stato del video non disponibile.");
                }
                return;
            }
            videoPoll(seq);
        }, 1000);
    }

    async function videoDownload(seq) {
        const job = data.video.job;
        data.video = { ...data.video, downloading: true };
        try {
            const res = await fetch(app.pb.buildURL("/api/admin" + videoBase + "/" + job + "/file"), {
                headers: { Authorization: app.pb.authStore.token },
            });
            if (!res.ok) {
                throw { status: res.status, message: res.status == 404 ? "Il video non c'è più: rigeneralo." : "Download non riuscito (" + res.status + ")." };
            }
            const url = URL.createObjectURL(await res.blob());
            if (seq !== videoSeq) {
                URL.revokeObjectURL(url);
                return;
            }
            const a = document.createElement("a");
            a.href = url;
            a.download = data.video.fileName || "recap.mp4";
            document.body.appendChild(a);
            a.click();
            a.remove();
            // il browser ha gia` preso il file: il blob si puo` lasciare
            setTimeout(() => URL.revokeObjectURL(url), 60000);
            data.video = { ...data.video, downloading: false, downloaded: true };
        } catch (err) {
            if (seq === videoSeq) {
                data.video = { ...data.video, downloading: false, error: err?.message || "Download non riuscito." };
            }
        }
    }

    async function videoCancel() {
        if (data.video.status == "local") {
            postToPlayer({ type: "export-cancel" });
            return;
        }
        const job = data.video.job;
        if (!job) {
            return;
        }
        try {
            videoApply(await mensa.api(videoBase + "/" + job, { method: "DELETE" }));
        } catch (err) {
            app.toasts.error?.(mensa.errMessage(err, "Annullamento non riuscito."));
        }
    }

    if (!recapLastSearch.items.length && !recapLastSearch.done) {
        search();
    }
    load();

    // ---- pagina

    return t.div(
        {
            pbEvent: "pageMensaRecap",
            className: "page page-mensa-recap",
            onunmount: () => {
                loadSeq++;
                searchLater.cancel();
                app.pb.cancelRequest(uid + "search");
                app.pb.cancelRequest(uid + "recap");
                window.removeEventListener("message", onMessage);
                window.removeEventListener("keydown", onKey);
                revokeBlobs();
                // uscendo dalla pagina il video non lo scarica piu` nessuno:
                // lo si annulla, cosi` il server non lavora per niente
                videoSeq++;
                videoStopPolling();
                clearTimeout(localWatchdog);
                localBlob = null;
                if (data.video.status == "local") {
                    postToPlayer({ type: "export-cancel" });
                }
                if (recapVideoBusy(data.video) && data.video.job) {
                    mensa.api(videoBase + "/" + data.video.job, { method: "DELETE" }).catch(() => {});
                }
            },
        },
        recapSidebar(data, routeId, {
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
                    window.location.hash = "#/recap/" + (exact || data.results[0]).id;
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
                    t.a({ className: "breadcrumb-item", href: "#/recap" }, "Recap"),
                    routeId
                        ? t.div({ className: "breadcrumb-item" }, () => data.recap?.member?.name || routeId)
                        : null,
                ),
                t.div(
                    { className: "page-header-primary-btns" },
                    t.span({ className: "label", title: "Il recap è quello dell'anno solare, in ora di Roma" }, "Anno " + RECAP_YEAR),
                    memberId
                        ? t.a(
                            { className: "btn sm outline", href: "#/utenti/" + encodeURIComponent(memberId) },
                            t.i({ className: "ri-user-search-line", ariaHidden: true }),
                            t.span({ className: "txt" }, "Scheda socio"),
                        )
                        : null,
                    routeId
                        ? t.button(
                            {
                                type: "button",
                                className: "btn sm outline",
                                // mentre il video si fa nel browser il lettore
                                // non si ricarica: export.js lo sta usando
                                disabled: () => data.isLoading || data.video.status == "local",
                                onclick: () => load(),
                            },
                            t.i({ className: "ri-refresh-line", ariaHidden: true }),
                            t.span({ className: "txt" }, "Ricarica"),
                        )
                        : null,
                ),
            ),
            t.div(
                { className: "wrapper mensa-recap-wrapper" },
                () => {
                    if (!routeId) {
                        return recapWelcome();
                    }
                    if (data.isLoading) {
                        return t.div(
                            { className: "block txt-center m-t-base" },
                            t.span({ className: "loader lg" }),
                            t.p({ className: "txt-hint m-t-sm" }, () => data.isImagesLoading ? "Scarico le immagini dei timbri…" : "Carico il recap…"),
                        );
                    }
                    if (data.errorKind) {
                        return recapError(data, memberId);
                    }
                    return null;
                },
                t.div(
                    { className: "mensa-recap-layout", hidden: () => !data.recap },
                    t.div(
                        { className: "mensa-recap-stage-col" },
                        t.div(
                            { className: () => "mensa-recap-frame-box" + (data.video.status == "local" ? " mensa-recap-exporting" : "") },
                            iframe,
                            // durante l'esportazione il lettore non si tocca:
                            // lo pilota export.js
                            t.div({ className: "mensa-recap-export-veil", hidden: () => data.video.status != "local" }),
                        ),
                        recapControls(data, command),
                        recapVideoBox(data, uid, { start: videoStart, cancel: videoCancel, download: localDownload, share: localShare }),
                    ),
                    t.div({ className: "mensa-recap-data-col" }, () => data.recap ? recapDataCard(data, command, fixture) : null),
                ),
            ),
        ),
    );
}

// Il documento del lettore, per lo srcdoc dell'iframe. Il <base> punta ai
// file statici dell'estensione: tutto il resto e` relativo.
function recapPlayerDoc() {
    const base = app.pb.buildURL("/_/extensions/mensa-recap/");
    return `<!doctype html>
<html lang="it">
<head>
<meta charset="utf-8">
<base href="${base}">
<link rel="stylesheet" href="player.css">
</head>
<body>
<div id="stage">
  <svg id="bg" viewBox="0 0 1080 1920" width="1080" height="1920"></svg>
  <canvas id="ht" width="1080" height="1920"></canvas>
  <div id="slides"></div>
  <div id="chrome"><div id="progress"></div></div>
</div>
<script src="stamps.js"></script>
<script src="recap.js"></script>
<script src="player.js"></script>
<script src="vendor/mp4-muxer.js"></script>
<script src="export.js"></script>
</body>
</html>`;
}

function recapSidebar(data, activeId, handlers) {
    return app.components.pageSidebar(
        { className: "mensa-recap-sidebar", widthHistoryKey: "mensaRecapSidebarWidth" },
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
                        placeholder: "Nome o numero di tessera…",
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
        t.nav(
            { className: "sidebar-content scrollable" },
            t.details(
                { className: "nav-group", open: true },
                t.summary(
                    { tabIndex: -1, onfocusout: () => false, onclick: () => false, onkeyup: () => false },
                    "Soci di prova",
                ),
                RECAP_FIXTURES.map((f) => t.a(
                    {
                        href: "#/recap/" + RECAP_FIXTURE_PREFIX + f.name,
                        className: `nav-item ${activeId == RECAP_FIXTURE_PREFIX + f.name ? "active" : ""}`,
                        title: f.label,
                    },
                    t.i({ className: f.icon, ariaHidden: true }),
                    t.span({ className: "txt txt-ellipsis" }, f.short),
                )),
            ),
            t.details(
                { className: "nav-group", open: true },
                t.summary(
                    { tabIndex: -1, onfocusout: () => false, onclick: () => false, onkeyup: () => false },
                    () => data.searched ? "Risultati" : "Ultimi iscritti all'app",
                ),
                () => {
                    if (data.isSearching && !data.results.length) {
                        return t.div({ className: "txt-center p-5" }, t.span({ className: "loader sm" }));
                    }
                    if (!data.results.length) {
                        return t.span(
                            { className: "txt-hint p-5" },
                            data.searched ? "Nessun socio trovato." : "Nessun utente.",
                        );
                    }
                    return data.results.map((r) => t.a(
                        {
                            href: "#/recap/" + r.id,
                            className: `nav-item ${r.id == activeId ? "active" : ""}`,
                            title: r.name,
                        },
                        t.span(
                            { className: "mensa-recap-item" },
                            t.span(
                                { className: "mensa-recap-item-name" },
                                t.span({ className: "txt txt-ellipsis" }, r.name || r.id),
                                !r.has_app ? t.span({ className: "label sm" }, "no app") : null,
                                !r.active ? t.span({ className: "label sm danger" }, "non attivo") : null,
                            ),
                            t.small({ className: "txt-hint txt-ellipsis" }, [r.id, r.area].filter(Boolean).join(" · ")),
                        ),
                    ));
                },
            ),
        ),
    );
}

function recapWelcome() {
    return t.div(
        { className: "mensa-recap-welcome m-t-base" },
        t.i({ className: "ri-film-line", ariaHidden: true }),
        t.h5(null, `Il recap ${RECAP_YEAR} di un socio`),
        t.p(
            { className: "txt-hint" },
            "Scegli un socio dalla barra a sinistra (nome e cognome in qualunque ordine, o numero di tessera): "
            + "vedrai il suo recap animato come lo vedrebbe lui nell'app, e accanto la scheda Dati con le slide "
            + "che gli spettano, quelle spente e il perché.",
        ),
        t.p(
            { className: "txt-hint" },
            "Per provare senza un socio vero ci sono i due soci di prova: uno con il recap completo, uno senza timbri.",
        ),
        t.div(
            { className: "mensa-recap-welcome-btns" },
            RECAP_FIXTURES.map((f) => t.a(
                { className: "btn sm outline", href: "#/recap/" + RECAP_FIXTURE_PREFIX + f.name },
                t.i({ className: f.icon, ariaHidden: true }),
                t.span({ className: "txt" }, f.label),
            )),
        ),
    );
}

function recapError(data, memberId) {
    const fixtureLinks = t.div(
        { className: "mensa-recap-welcome-btns" },
        RECAP_FIXTURES.map((f) => t.a(
            { className: "btn sm outline", href: "#/recap/" + RECAP_FIXTURE_PREFIX + f.name },
            t.i({ className: f.icon, ariaHidden: true }),
            t.span({ className: "txt" }, f.label),
        )),
    );
    if (data.errorKind == "not_implemented") {
        return t.div(
            { className: "mensa-recap-welcome m-t-base" },
            t.i({ className: "ri-time-line", ariaHidden: true }),
            t.h5(null, "Calcolo non ancora disponibile"),
            t.p(
                { className: "txt-hint" },
                "Il calcolo del recap dei soci veri non è ancora stato implementato sul server. "
                + "Nel frattempo si può vedere il recap dei soci di prova.",
            ),
            fixtureLinks,
        );
    }
    if (data.errorKind == "not_found") {
        return t.div(
            { className: "mensa-recap-welcome m-t-base" },
            t.i({ className: "ri-user-unfollow-line", ariaHidden: true }),
            t.h5(null, "Socio non trovato"),
            t.p({ className: "txt-hint" }, memberId
                ? `Nessun socio con numero ${memberId} per il recap. Il recap è per chi ha un account nell'app.`
                : "Questo socio di prova non esiste."),
        );
    }
    return t.div(
        { className: "alert danger m-t-base" },
        t.p(null, data.errorMsg || "Caricamento del recap non riuscito."),
    );
}

// Comandi sotto il lettore. Sul lettore: clic a destra avanti, nel terzo
// sinistro indietro, tenere premuto per la pausa.
function recapControls(data, command) {
    const btn = (icon, label, onclick, extra = {}) => t.button(
        {
            type: "button",
            className: "btn sm circle transparent secondary",
            ariaLabel: label,
            ariaDescription: app.attrs.tooltip(label, "top"),
            disabled: () => data.video.status == "local",
            onclick,
            ...extra,
        },
        t.i({ className: icon, ariaHidden: true }),
    );
    return t.div(
        { className: "mensa-recap-controls" },
        btn("ri-restart-line", "Ricomincia", () => command("restart")),
        btn("ri-skip-back-line", "Indietro (freccia sinistra)", () => command("prev")),
        t.button(
            {
                type: "button",
                className: "btn sm outline mensa-recap-play",
                disabled: () => data.video.status == "local",
                onclick: () => command("toggle"),
            },
            t.i({ className: () => data.playerState.ended ? "ri-replay-line" : data.playerState.paused ? "ri-play-line" : "ri-pause-line", ariaHidden: true }),
            t.span({ className: "txt" }, () => data.playerState.ended ? "Rivedi" : data.playerState.paused ? "Riprendi" : "Pausa"),
        ),
        btn("ri-skip-forward-line", "Avanti (freccia destra)", () => command("next")),
        t.span(
            { className: "mensa-recap-now txt-hint" },
            () => {
                const l = data.loaded;
                const i = data.playerState.index;
                if (!l || i < 0 || !l.slides[i]) {
                    return "";
                }
                const s = RECAP_SLIDES.find((x) => x.key == l.slides[i].key);
                return `${i + 1}/${l.slides.length} · ${s?.title || l.slides[i].key}`;
            },
        ),
    );
}

// -------------------------------------------------------------------
// Video da scaricare

function recapVideoIdle() {
    return {
        job: "", status: "", position: 0, done: 0, total: 0, percent: 0,
        error: "", unavailable: false, fileName: "", size: 0, downloading: false, downloaded: false,
        // nel browser (status "local" e "local-ready")
        mode: "", reason: "", phase: "", paused: false, eta: -1, seconds: 0, elapsed: 0, mime: "", canShare: false,
        // perche` il video lo fa il server invece del browser
        note: "", noteDetail: "",
    };
}

// Un video e` in lavorazione: niente secondo clic.
function recapVideoBusy(v) {
    return v.status == "starting" || v.status == "queued" || v.status == "running" || v.status == "local" || v.downloading;
}

function recapVideoMB(bytes) {
    return (bytes / 1024 / 1024).toLocaleString("it-IT", { maximumFractionDigits: 1 }) + " MB";
}

// Durata in parole corte: "45 s", "1 min 5 s".
function recapVideoSecs(s) {
    s = Math.max(0, Math.round(s));
    if (s < 60) {
        return s + " s";
    }
    return Math.floor(s / 60) + " min" + (s % 60 ? " " + (s % 60) + " s" : "");
}

// Stato dell'esportazione nel browser.
function recapVideoLocalStatus(x, handlers) {
    let line;
    if (x.phase == "prepare" || !x.mode) {
        line = "Preparo il video su questo dispositivo…";
    } else if (x.phase == "audio") {
        line = "Preparo la musica…";
    } else if (x.phase == "finish") {
        line = "Chiudo il file…";
    } else if (x.paused) {
        line = `In pausa al ${x.percent}%: riprende quando torni su questa pagina`;
    } else {
        line = `Genero il video su questo dispositivo: ${x.percent}%`;
    }
    const realtime = x.mode == "realtime";
    return t.div(
        { className: "mensa-recap-video-status" },
        t.div(
            { className: "mensa-recap-video-line" },
            t.span({ className: "txt-hint" }, line),
            t.button(
                { type: "button", className: "btn xs transparent secondary", onclick: () => handlers.cancel() },
                t.span({ className: "txt" }, "Annulla"),
            ),
        ),
        t.div(
            { className: "mensa-recap-video-bar", role: "progressbar", ariaValueMin: 0, ariaValueMax: 100, ariaValueNow: x.percent },
            t.i({ style: `width: ${x.percent}%` }),
        ),
        x.eta >= 0 && !x.paused && x.phase != "finish"
            ? t.div({ className: "mensa-recap-video-sub txt-hint" }, `Circa ${recapVideoSecs(x.eta)} alla fine`)
            : null,
        t.div(
            { className: "mensa-recap-video-keep" },
            t.i({ className: "ri-smartphone-line", ariaHidden: true }),
            t.span(null, realtime
                ? "Tieni aperta la pagina e lo schermo acceso: il video si registra in tempo reale e se cambi app si interrompe."
                : "Tieni aperta la pagina e lo schermo acceso."),
        ),
    );
}

// Video fatto nel browser: pronto, da scaricare o condividere.
function recapVideoLocalReady(x, handlers) {
    return t.div(
        { className: "mensa-recap-video-status mensa-recap-video-ready" },
        t.div(
            { className: "mensa-recap-video-ready-title" },
            t.i({ className: "ri-checkbox-circle-line txt-success", ariaHidden: true }),
            t.strong(null, "Video pronto"),
            t.span({ className: "txt-hint" }, `${recapVideoMB(x.size)} · ${recapVideoSecs(x.seconds)}`),
        ),
        t.div(
            { className: "mensa-recap-video-ready-btns" },
            t.button(
                { type: "button", className: "btn sm expanded", onclick: () => handlers.download() },
                t.i({ className: "ri-download-line", ariaHidden: true }),
                t.span({ className: "txt" }, "Scarica"),
            ),
            x.canShare
                ? t.button(
                    { type: "button", className: "btn sm outline expanded", onclick: () => handlers.share() },
                    t.i({ className: "ri-share-line", ariaHidden: true }),
                    t.span({ className: "txt" }, "Condividi"),
                )
                : null,
        ),
        t.div(
            { className: "mensa-recap-video-sub txt-hint" },
            (x.downloaded ? `Scaricato: ${x.fileName}. ` : x.fileName + " · ")
            + (x.mode == "realtime" ? "registrato in tempo reale" : "fatto su questo dispositivo")
            + (x.elapsed ? ` in ${recapVideoSecs(x.elapsed)}` : ""),
        ),
    );
}

// Pulsante "Scarica video" con la spunta della musica, e sotto lo stato del
// lavoro: in coda, avanzamento, errore, scaricato.
function recapVideoBox(data, uid, handlers) {
    const v = () => data.video;
    return t.div(
        { className: "mensa-recap-video" },
        t.div(
            { className: "mensa-recap-video-row" },
            t.button(
                {
                    type: "button",
                    className: "btn sm outline",
                    disabled: () => recapVideoBusy(v()),
                    onclick: () => handlers.start(),
                },
                t.i({ className: "ri-download-line", ariaHidden: true }),
                t.span({ className: "txt" }, "Scarica video"),
            ),
            t.div(
                { className: "field" },
                t.input({
                    id: uid + "videoMusic",
                    type: "checkbox",
                    checked: () => data.videoMusic,
                    disabled: () => recapVideoBusy(v()),
                    onchange: (e) => (data.videoMusic = e.target.checked),
                }),
                t.label({ htmlFor: uid + "videoMusic" }, "con musica"),
            ),
        ),
        () => {
            const x = v();
            if (!x.note) {
                return null;
            }
            return t.div(
                { className: "mensa-recap-video-note" },
                t.i({ className: "ri-server-line", ariaHidden: true }),
                t.span(
                    null,
                    x.note,
                    x.noteDetail ? t.small({ className: "txt-hint" }, " (" + x.noteDetail.replace(/\.$/, "") + ")") : null,
                ),
            );
        },
        () => {
            const x = v();
            if (!x.status) {
                return null;
            }
            if (x.status == "local") {
                return recapVideoLocalStatus(x, handlers);
            }
            if (x.status == "local-ready") {
                return recapVideoLocalReady(x, handlers);
            }
            if (x.status == "starting") {
                return t.div({ className: "mensa-recap-video-status txt-hint" }, t.span({ className: "loader sm" }), " Preparo il video…");
            }
            if (x.status == "queued" || x.status == "running") {
                const queued = x.status == "queued";
                return t.div(
                    { className: "mensa-recap-video-status" },
                    t.div(
                        { className: "mensa-recap-video-line" },
                        t.span(
                            { className: "txt-hint" },
                            queued
                                ? (x.position > 1 ? `In coda: ${x.position - 1} video prima di questo…` : "In coda: si parte appena finisce il video in corso…")
                                : x.total ? `Genero il video: ${x.percent}% (${x.done}/${x.total} fotogrammi)` : "Avvio il render…",
                        ),
                        t.button(
                            { type: "button", className: "btn xs transparent secondary", onclick: () => handlers.cancel() },
                            t.span({ className: "txt" }, "Annulla"),
                        ),
                    ),
                    t.div(
                        { className: "mensa-recap-video-bar", role: "progressbar", ariaValueMin: 0, ariaValueMax: 100, ariaValueNow: queued ? 0 : x.percent },
                        t.i({ style: `width: ${queued ? 0 : x.percent}%` }),
                    ),
                );
            }
            if (x.status == "ready") {
                if (x.downloading) {
                    return t.div({ className: "mensa-recap-video-status txt-hint" }, t.span({ className: "loader sm" }), " Scarico il video…");
                }
                if (x.error) {
                    return t.div({ className: "alert danger mensa-recap-video-status" }, t.p(null, x.error));
                }
                return t.div(
                    { className: "mensa-recap-video-status txt-hint" },
                    t.i({ className: "ri-checkbox-circle-line txt-success", ariaHidden: true }),
                    ` Scaricato: ${x.fileName} (${recapVideoMB(x.size)})`,
                );
            }
            if (x.status == "cancelled") {
                return t.div({ className: "mensa-recap-video-status txt-hint" }, "Video annullato.");
            }
            // failed
            if (x.unavailable) {
                return t.div(
                    { className: "alert warning mensa-recap-video-status" },
                    t.p(null, t.strong(null, "Su questo server non si possono generare video.")),
                    t.p({ className: "txt-sm" }, "Mancano Chromium o ffmpeg. Il lettore e la scheda Dati funzionano lo stesso."),
                );
            }
            return t.div({ className: "alert danger mensa-recap-video-status" }, t.p(null, x.error || "Generazione del video non riuscita."));
        },
    );
}

// -------------------------------------------------------------------
// Scheda Dati

function recapYesNo(v, yesCls = "success", noCls = "") {
    return v
        ? t.span({ className: `label sm ${yesCls}` }, "Sì")
        : t.span({ className: `label sm ${noCls}` }, "No");
}

function recapDash(v) {
    return v === null || v === undefined || v === "" ? t.span({ className: "txt-hint" }, "—") : v;
}

function recapKv(rows) {
    return t.table(
        { className: "mensa-recap-kv" },
        t.tbody(
            null,
            rows.filter(Boolean).map(([k, v]) => t.tr(null, t.th(null, k), t.td(null, recapDash(v)))),
        ),
    );
}

function recapSection(title, ...children) {
    return t.div(
        { className: "mensa-recap-section" },
        t.div({ className: "mensa-recap-subtitle" }, title),
        ...children,
    );
}

function recapDataCard(data, command, fixture) {
    const r = data.recap;
    const m = r.member || {};
    const n = recapStampCount(r);
    const withImg = (r.stamps || []).filter((s) => s.image).length;
    const rows = recapSlideRows(r, data.loaded);
    const onCount = rows.filter((x) => x.on && !x.skipped).length;
    const skipCount = rows.filter((x) => x.skipped).length;

    return t.section(
        { className: "mensa-recap-card" },
        t.header(
            { className: "mensa-recap-card-header" },
            t.i({ className: "ri-database-2-line", ariaHidden: true }),
            t.h6(null, "Dati"),
            fixture ? t.span({ className: "label sm warning" }, "socio di prova") : null,
            t.span({ className: "label sm" }, "Recap " + (r.year || RECAP_YEAR)),
        ),
        t.div(
            { className: "mensa-recap-card-body" },
            recapSection(
                "Socio",
                recapKv([
                    ["Nome", m.name || ""],
                    ["Numero", m.id || ""],
                    ["Regione", m.region ? m.region : t.span({ className: "txt-hint" }, "nessuna in anagrafica")],
                    ["Punto casa", m.home ? "sì (capoluogo di provincia)" : t.span({ className: "txt-hint" }, "no: niente linea sulla mappa")],
                    ["Iscrizione attiva", recapYesNo(m.membership_active, "success", "danger")],
                    ["Nascosto dalla classifica", recapYesNo(m.hidden_from_leaderboard, "warning")],
                    ["Timbri nel " + (r.year || RECAP_YEAR), n ? `${n} (${withImg} con immagine, ${n - withImg} ${recapPl(n - withImg, "disegnato", "disegnati")})` : "0"],
                    data.imagesFailed
                        ? ["Immagini", t.span({ className: "txt-warning" }, `${data.imagesFailed} non ${recapPl(data.imagesFailed, "caricata", "caricate")}: il timbro è disegnato`)]
                        : null,
                ]),
            ),
            recapSection(
                `Slide: ${onCount} ${recapPl(onCount, "accesa", "accese")} su ${RECAP_SLIDES.length} possibili`
                + (skipCount ? `, ${skipCount} ${recapPl(skipCount, "saltata", "saltate")} dal lettore` : ""),
                data.playerError ? t.div({ className: "alert danger m-b-5" }, t.p(null, "Il lettore non è partito: " + data.playerError)) : null,
                t.ol(
                    { className: "mensa-recap-slides" },
                    rows.map((x) => recapSlideItem(x, data, command)),
                ),
                t.p(
                    { className: "txt-hint txt-sm m-t-5" },
                    "Quali slide e in che ordine lo decide il calcolo sul server; qui si spiega soltanto. Clic su una slide accesa per andarci.",
                ),
            ),
            recapSection("Numeri principali", recapNumbers(r)),
        ),
    );
}

function recapSlideItem(x, data, command) {
    const current = () => x.playIndex >= 0 && data.playerState.index == x.playIndex;
    const state = x.skipped ? "skipped" : x.on ? "on" : "off";
    return t.li(
        {
            className: () => `mensa-recap-slide ${state} ${current() ? "current" : ""} ${x.playIndex >= 0 ? "clickable" : ""}`,
            onclick: x.playIndex >= 0 ? () => command("goto", x.playIndex) : null,
            title: x.playIndex >= 0 ? "Vai a questa slide" : "",
        },
        t.span(
            { className: "mensa-recap-slide-head" },
            t.span({ className: "mensa-recap-slide-pos" }, x.on ? String(x.pos + 1) : "–"),
            t.span({ className: "mensa-recap-slide-title" }, x.title),
            x.skipped
                ? t.span({ className: "label sm danger" }, "saltata")
                : x.on
                    ? t.span({ className: "label sm success" }, "accesa")
                    : t.span({ className: "label sm" }, "spenta"),
        ),
        t.span(
            { className: "mensa-recap-slide-why" },
            x.skipped ? "Il lettore l'ha saltata: " + x.skipped : x.on ? x.detail : x.detail.charAt(0).toUpperCase() + x.detail.slice(1),
        ),
        x.warning ? t.span({ className: "mensa-recap-slide-why txt-warning" }, x.warning) : null,
    );
}

function recapNumbers(r) {
    const n = recapStampCount(r);
    const rows = [];
    const add = (group, k, v) => rows.push([group, k, v]);
    const quote = (s) => (s ? `«${s}»` : "");

    if (n) {
        const first = r.stamps[0];
        add("Timbri", "Timbri", String(n));
        add("Timbri", "Il primo", `${first.redeemed_at?.slice(0, 10) || "?"}, ${quote(first.label)}`);
    }
    if (r.map) {
        add("Mappa", "Regioni", `${r.map.regions.length}: ${r.map.regions.map(recapRegion).join(", ")}`);
        const f = r.map.farthest;
        add("Mappa", "Il più lontano", f ? `${quote(f.label)}, ${f.city}, ${f.km} km` : "");
    }
    if (r.month) {
        add("Mese", "Mese migliore", RECAP_MONTHS[r.month.best - 1] || String(r.month.best));
        add("Mese", "Mesi con un timbro", `${r.month.active_months} su 12`);
        add("Mese", "Per mese", (r.month.counts || []).join(" · "));
        add("Mese", "Dopo mezzanotte / all'alba", `${r.month.night_stamps} / ${r.month.morning_stamps}`);
    }
    if (r.profile) {
        const p = r.profile;
        add("Profilo", "Profilo", RECAP_PROFILES[p.key] || p.key);
        add("Profilo", "Valore", p.total ? `${p.value} su ${p.total}` : String(p.value));
    }
    if (r.company) {
        add("Compagnia", "Soci agli stessi eventi", String(r.company.members));
        add("Compagnia", "Il più timbrato", r.company.busiest_label ? `${quote(r.company.busiest_label)}, ${r.company.busiest_people} timbri` : "");
    }
    if (r.organizer) {
        add("Organizza", "Eventi / timbri raccolti", `${r.organizer.events} / ${r.organizer.people}`);
        add("Organizza", "I più timbrati", (r.organizer.top || []).map((e) => `${quote(e.label)} ${e.people}`).join(", "));
    }
    if (r.local_group) {
        const lg = r.local_group;
        add("Gruppo locale", "Regione", recapRegion(lg.region));
        add("Gruppo locale", "Eventi / con il suo timbro", `${lg.events} / ${lg.attended}`);
        add("Gruppo locale", "Città", `${(lg.cities || []).length}: ${(lg.cities || []).map((c) => `${c.city} ${c.events}`).join(", ")}`);
        add("Gruppo locale", "Tra chi ha più timbri", lg.top_percent ? `${lg.top_percent}%` : (r.member?.hidden_from_leaderboard ? "no (nascosto dalla classifica)" : "no"));
    }
    if (r.association) {
        const a = r.association;
        add("Mensa Italia", "Eventi · timbri diversi · timbri raccolti · regioni", `${a.events} · ${a.stamps} · ${a.attendances} · ${a.regions}`);
        add("Mensa Italia", "Regione più attiva", a.top_region || "");
    }
    if (r.next_event) {
        add("Chiusura", "Prossimo evento", `${quote(r.next_event.label)}, ${r.next_event.city}, ${String(r.next_event.when_start).replace("T", " ")}`);
    }

    let lastGroup = "";
    return t.table(
        { className: "mensa-recap-numbers" },
        t.tbody(
            null,
            rows.map(([g, k, v]) => {
                const head = g != lastGroup ? g : "";
                lastGroup = g;
                return t.tr(
                    { className: head ? "group-start" : "" },
                    t.th({ className: "group" }, head),
                    t.th(null, k),
                    t.td(null, recapDash(v)),
                );
            }),
        ),
    );
}
