/* Recap — motore del lettore della pagina "Recap" della dashboard.

   Portato dal prototipo approvato (recap2026/prototype/src/recap.js): aspetto,
   testi, ritmo, passaggi e trama sono quelli, non vanno ridisegnati qui.
   Una sola timeline posizionabile: seekTo(t) disegna esattamente il
   fotogramma del tempo t; il lettore in tempo reale (player.js) la fa
   avanzare. Nessun Math.random non seminato.

   Tutto si disegna su un solo <canvas> 1080x1920 (RecapEngine.canvas): il
   video del recap si registra nel browser di chi lo chiede, e un browser
   sa registrare solo un canvas. Le slide sono le stesse del lettore HTML che
   le precedeva (stessi testi, posizioni, tempi): ogni elemento e` un nodo
   con la sua scatola (per l'origine delle trasformazioni, come il
   transform-origin del CSS), la sua animazione e il suo disegno. Quello
   che non cambia (testi, tasselli, timbri, mappa, loghi) si disegna una
   volta in init() su canvas di appoggio; seekTo() compone.

   Differenze dal prototipo:
   - Il lettore non decide e non ricalcola: riceve il JSON del contratto
     (tools/recap/types.go). Le slide e il loro ordine sono recap.slides, i
     numeri sono i campi del contratto. adapt() traduce il contratto nei dati
     che le slide del prototipo gia` usavano (al posto di derive()).
   - Una slide con dati mancanti in modo inatteso non ferma il lettore: si
     salta e si segnala a chi lo ospita (skipped).
   - I timbri mostrano l'immagine vera; il timbro disegnato resta come ripiego.
   - Tutti e cinque i profili; griglia dei timbri che regge da 1 a 40 e oltre;
     sagoma del gruppo locale con le regioni accorpate; testi lunghi ristretti.
   - Niente render video, niente musica.

   Agganci per la pagina del wrap nell'app (tools/wrap/template/index.html),
   tutti facoltativi: senza window.RECAP_OPTIONS il motore fa esattamente
   quello che fa nella dashboard e nel video. RECAP_OPTIONS si legge a ogni
   init() e a ogni seekTo(), quindi basta impostarlo prima di init():
   - assets: { 'data/italy.json': url, 'img/logo_mensa_italia.svg': url,
     'img/member2026_positivo.webp': url }, gli indirizzi veri dei file che
     qui si chiamano con il percorso relativo (nel wrap ogni file ha un URL
     suo e non c'e` un <base> comune);
   - progress: false, niente barra di avanzamento sul canvas (la disegna la
     pagina in HTML, cosi` non finisce nelle immagini condivise);
   - buttons: false, niente pulsanti disegnati sulle slide finali ("Condividi
     la card", "Apri l'evento"): nell'app i pulsanti veri sono della pagina. */
(() => {
  'use strict';
  const W = 1080, H = 1920;
  const C = {
    brand: '#184295', bg: '#2949A5', deep: '#10307A', white: '#FFFFFF',
    accent: '#70D1F2', lav: '#93A3D1', paper: '#F4F1EA',
  };
  // Toni di fondo: blu del brand book, blu del marchio, blu scuro derivato.
  const TONE = { t1: C.bg, t2: C.brand, t3: '#11337E', paper: C.paper };
  const SAFE_TOP = 200, SAFE_BOTTOM = H - 260;
  let YEAR = 2026; // dal contratto, a ogni load()
  const X0 = 90, XW = 900;
  /** Opzioni della pagina che ospita il motore (vedi sopra); {} se non ce ne sono. */
  const OPT = () => window.RECAP_OPTIONS || {};
  /** L'indirizzo di un file statico: quello dato dalla pagina, o il percorso relativo. */
  const asset = (name) => (OPT().assets && OPT().assets[name]) || name;

  /* ---------- matematica ---------- */
  const clamp = (v, a = 0, b = 1) => Math.min(b, Math.max(a, v));
  const lerp = (a, b, t) => a + (b - a) * t;
  const prog = (t, a, b) => clamp((t - a) / (b - a));
  const E = {
    linear: (t) => t,
    outCubic: (t) => 1 - Math.pow(1 - t, 3),
    outQuart: (t) => 1 - Math.pow(1 - t, 4),
    outQuint: (t) => 1 - Math.pow(1 - t, 5),
    inCubic: (t) => t * t * t,
    inOutCubic: (t) => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2),
    inOutSine: (t) => -(Math.cos(Math.PI * t) - 1) / 2,
    outExpo: (t) => (t >= 1 ? 1 : 1 - Math.pow(2, -10 * t)),
  };
  /** Molla smorzata (come .spring(response:dampingFraction:) di SwiftUI): 0→1 con rimbalzo. */
  function spring(t, response = 0.32, damping = 0.55) {
    if (t <= 0) return 0;
    const w = (2 * Math.PI) / response, z = damping;
    if (z < 1) {
      const wd = w * Math.sqrt(1 - z * z);
      return 1 - Math.exp(-z * w * t) * (Math.cos(wd * t) + ((z * w) / wd) * Math.sin(wd * t));
    }
    return 1 - Math.exp(-w * t) * (1 + w * t);
  }
  const hex = (h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16));
  const mix = (a, b, t) => { const x = hex(a), y = hex(b); return `rgb(${x.map((v, i) => Math.round(lerp(v, y[i], t))).join(',')})`; };

  /* ---------- testi italiani ---------- */
  const MESI = ['gennaio', 'febbraio', 'marzo', 'aprile', 'maggio', 'giugno', 'luglio', 'agosto', 'settembre', 'ottobre', 'novembre', 'dicembre'];
  const MESI_INIZIALI = ['G', 'F', 'M', 'A', 'M', 'G', 'L', 'A', 'S', 'O', 'N', 'D'];
  const MESI_BREVI = ['GEN', 'FEB', 'MAR', 'APR', 'MAG', 'GIU', 'LUG', 'AGO', 'SET', 'OTT', 'NOV', 'DIC'];
  const GIORNI = ['domenica', 'lunedì', 'martedì', 'mercoledì', 'giovedì', 'venerdì', 'sabato'];
  const ymd = (s) => s.slice(0, 10).split('-').map(Number);
  const dataLunga = (s) => { const [, m, d] = ymd(s); return `${d} ${MESI[m - 1]}`; };
  const giorno = (s) => { const [y, m, d] = ymd(s); return GIORNI[new Date(Date.UTC(y, m - 1, d)).getUTCDay()]; };
  const pl = (n, uno, molti) => (n === 1 ? uno : molti);
  const ty = (s) => s.replace(/'/g, '’'); // apostrofo tipografico
  // "in Toscana", ma "nelle Marche" e "nel Lazio"
  const PREP = { Marche: 'nelle', Lazio: 'nel' };
  const inReg = (r, cap) => { const p = PREP[String(r).split('/')[0].trim()] || 'in'; return (cap ? p[0].toUpperCase() + p.slice(1) : p) + ' ' + esc(r); };
  const q = (s) => `«${esc(ty(String(s ?? '')))}»`;
  const esc = (s) => String(s ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;');
  // accorcia un testo lungo all'ultima parola intera (nomi di eventi nelle righe)
  function short(s, max) {
    s = String(s || '').trim();
    if (s.length <= max) return s;
    const cut = s.slice(0, max - 1), sp = cut.lastIndexOf(' ');
    return (sp > max * 0.6 ? cut.slice(0, sp) : cut).replace(/[\s·,.;:–-]+$/, '') + '…';
  }

  function km(a, b) {
    const R = 6371.0088, r = Math.PI / 180;
    const dp = (b.lat - a.lat) * r, dl = (b.lon - a.lon) * r;
    const h = Math.sin(dp / 2) ** 2 + Math.cos(a.lat * r) * Math.cos(b.lat * r) * Math.sin(dl / 2) ** 2;
    return 2 * R * Math.asin(Math.sqrt(h));
  }

  /* ---------- regioni: nomi del contratto -> sagome di data/italy.json ---------- */
  // Il contratto usa i nomi del geojson del backend ("Trentino-Alto Adige/Südtirol",
  // "Valle d'Aosta/Vallée d'Aoste"); italy.json quelli corti. Si accettano anche le
  // grafie delle sedi ("Emilia Romagna", "Friuli Venezia Giulia", ...).
  const REGION_ALIAS = {
    'emilia romagna': 'Emilia-Romagna', 'friuli venezia giulia': 'Friuli-Venezia Giulia',
    'trentino alto adige': 'Trentino-Alto Adige', "val d'aosta": "Valle d'Aosta", 'valle d’aosta': "Valle d'Aosta",
  };
  // accorpamenti dei gruppi locali (tools/regionkey): la sagoma e` l'unione
  const REGION_GROUP = { Piemonte: ['Piemonte', "Valle d'Aosta"], Puglia: ['Puglia', 'Basilicata'] };
  let GEO = null;
  function regionName(name) {
    const base = String(name || '').split('/')[0].trim();
    if (!base || !GEO) return null;
    const hit = GEO.regions.find((r) => r.name.toLowerCase() === base.toLowerCase());
    if (hit) return hit.name;
    const alias = REGION_ALIAS[base.toLowerCase()];
    return alias || null;
  }

  /* ---------- dati: dal contratto ai dati che le slide del prototipo usano ---------- */
  // Nomi senza genere: l'app non sa se parla a un socio o a una socia (SPEC §3.5, §4).
  // Numeri e righe vengono da recap.profile (Value, Total, Regions): niente ricalcoli.
  const PROFILI = {
    giramondo: { nome: 'Giramondo', icon: 'bussola', sigla: (p) => `${p.value} ${pl(p.value, 'REGIONE', 'REGIONI')}`, riga: (p) => `${p.value} ${pl(p.value, 'regione', 'regioni')} in un anno.`, elenco: (p) => p.regions },
    di_casa_ai_nazionali: { nome: 'Di casa ai nazionali', icon: 'stella', sigla: (p) => `${p.value} ${pl(p.value, 'NAZIONALE', 'NAZIONALI')}`, riga: (p) => `${p.value} ${pl(p.value, 'timbro', 'timbri')} a eventi nazionali.`, elenco: (p, d) => [...new Set(d.stamps.filter((s) => s.national && s.city).map((s) => s.city))] },
    presenza_fissa: { nome: 'Ritmo costante', icon: 'calendario', sigla: (p) => `${p.value} ${pl(p.value, 'MESE', 'MESI')} SU 12`, riga: (p) => `${p.value} ${pl(p.value, 'mese', 'mesi')} su 12 con almeno un timbro.`, elenco: (p, d) => (d.months ? d.months.map((c, i) => (c ? MESI[i] : null)).filter(Boolean) : []) },
    colonna_del_gruppo: { nome: 'Colonna del gruppo', icon: 'colonne', sigla: (p, d) => (d.member.region || 'IL TUO GRUPPO').toUpperCase(), riga: (p) => `${p.value} ${pl(p.value, 'timbro', 'timbri')} su ${p.total} nella tua regione.`, elenco: () => [] },
    nuova_leva: { nome: 'Nuova leva', icon: 'germoglio', sigla: (p, d) => `RECAP ${d.year}`, riga: () => 'Il primo anno di timbri.', elenco: () => [] },
  };
  const INK_SCOPE = { black: 'locale', red: 'nazionale', gold: 'internazionale', blue: 'riconoscimento' };
  const num = (v) => (typeof v === 'number' && isFinite(v) ? v : 0);
  const pt = (p) => (p && typeof p.lat === 'number' && typeof p.lon === 'number' && (p.lat || p.lon) ? { lat: p.lat, lon: p.lon } : null);

  /** adapt traduce il JSON del contratto (recap.Recap) nei dati delle slide.
      images: path dell'immagine (Stamp.Image) -> URL gia` scaricato (blob). */
  function adapt(r, images = {}) {
    const year = r.year || 2026;
    const m = r.member || {};
    const stamps = (r.stamps || []).map((s, i) => {
      const at = String(s.redeemed_at || '');
      const p = pt(s.position);
      return {
        id: s.id || String(i), label: s.label || 'Timbro', event: s.label || 'Timbro', date: at.slice(0, 10) || `${year}-01-01`,
        city: s.city || '', region: regionName(s.region), lat: p ? p.lat : null, lon: p ? p.lon : null,
        scope: INK_SCOPE[s.ink] || (s.is_national ? 'nazionale' : 'locale'), national: !!s.is_national,
        image: s.image ? images[s.image] || null : null, imagePath: s.image || '', redemptions: num(s.redemptions),
      };
    });
    const d = {
      year, slides: r.slides || [], member: { id: m.id || '', region: m.region || '', home: pt(m.home), hidden: !!m.hidden_from_leaderboard },
      name: m.name || '', stamps, n: stamps.length, assoc: null,
    };
    if (r.map) {
      const raw = r.map.regions || [];
      d.mapRegions = raw.map(regionName).filter(Boolean);
      d.mapUnknown = raw.filter((x) => !regionName(x));
      d.regionCount = raw.length;
      d.withPos = stamps.filter((s) => s.lat != null);
      const f = r.map.farthest;
      d.far = f && pt(f.position) ? { event: f.label || f.city || '', city: f.city || '', lat: f.position.lat, lon: f.position.lon, km10: num(f.km) } : null;
    }
    if (r.month) {
      const c = Array.isArray(r.month.counts) ? r.month.counts.map(num) : [];
      d.months = c.length === 12 ? c : null;
      d.best = num(r.month.best) - 1;
      d.activeMonths = num(r.month.active_months);
      const night = num(r.month.night_stamps), dawn = num(r.month.morning_stamps);
      d.curiosity = night >= 2 ? `${night} timbri inseriti dopo mezzanotte` : dawn >= 2 ? `${dawn} timbri inseriti all’alba` : null;
    }
    if (r.profile) {
      const def = PROFILI[r.profile.key];
      if (def) {
        const p = { key: r.profile.key, value: num(r.profile.value), total: num(r.profile.total), regions: (r.profile.regions || []).map((x) => regionName(x) || String(x).split('/')[0]) };
        d.profile = { key: p.key, nome: def.nome, icon: def.icon, sigla: () => def.sigla(p, d), riga: () => def.riga(p, d), elenco: () => def.elenco(p, d) };
      } else d.profileUnknown = r.profile.key;
    }
    if (r.company) d.company = { members: num(r.company.members), busiest: r.company.busiest_label ? { event: r.company.busiest_label, redemptions: num(r.company.busiest_people) } : null };
    if (r.organizer) {
      const top = (r.organizer.top || []).map((e) => ({ event: e.label || '', people: num(e.people) }));
      d.org = { events: num(r.organizer.events), people: num(r.organizer.people), top, best: top[0] || null };
    }
    if (r.local_group) {
      const lg = r.local_group;
      d.local = {
        region: lg.region || '', shape: REGION_GROUP[regionName(lg.region)] || [regionName(lg.region)].filter(Boolean),
        events: num(lg.events), attended: num(lg.attended), tier: num(lg.top_percent),
        cities: (lg.cities || []).map((c) => { const p = pt(c.position); return { city: c.city || '', lat: p ? p.lat : null, lon: p ? p.lon : null, events: num(c.events), mine: num(c.attended) }; }),
      };
    }
    if (r.association) {
      const a = r.association;
      d.assoc = { events: num(a.events), stamps: num(a.stamps), attendances: num(a.attendances), regions: num(a.regions), topRegion: a.top_region || '' };
    }
    if (r.next_event && r.next_event.when_start) {
      const w = String(r.next_event.when_start);
      d.next = { event: r.next_event.label || '', city: r.next_event.city || '', date: w.slice(0, 10), time: w.slice(11, 16) };
    }
    return d;
  }

  /* ============================================================
     DISEGNO: canvas, testi, nodi
     ============================================================ */
  const DEG = Math.PI / 180, TAU = Math.PI * 2;
  function mkCanvas(w, h) {
    const c = document.createElement('canvas');
    c.width = Math.max(1, Math.ceil(w));
    c.height = Math.max(1, Math.ceil(h));
    return c;
  }
  // Il canvas del recap: backing store fisso 1080x1920, qualunque sia la
  // finestra o il devicePixelRatio. Lo si mette nel palco (#stage) al posto
  // dei vecchi nodi HTML/SVG, che restano nascosti se la pagina li ha ancora.
  const canvas = mkCanvas(W, H);
  canvas.id = 'recap-canvas';
  Object.assign(canvas.style, { position: 'absolute', left: '0', top: '0', width: W + 'px', height: H + 'px', display: 'block' });
  {
    const stage = document.getElementById('stage');
    if (stage) {
      for (const id of ['bg', 'ht', 'slides', 'chrome']) { const el = document.getElementById(id); if (el && el.parentNode === stage) el.style.display = 'none'; }
      stage.appendChild(canvas);
    }
  }
  const CTX = canvas.getContext('2d');

  /* ---------- testi ---------- */
  const FAM = { m: 'GothamMedium', b: 'GothamBlack' };
  const fontOf = (f, s) => s + 'px ' + FAM[f];
  const mctx = mkCanvas(4, 4).getContext('2d');
  const cwCache = new Map(), twCache = new Map();
  function charW(ch, f, s) {
    const k = f + s + ch;
    let w = cwCache.get(k);
    if (w === undefined) { mctx.font = fontOf(f, s); w = mctx.measureText(ch).width; cwCache.set(k, w); }
    return w;
  }
  /** Larghezza come la misura il browser per un testo HTML: con la
      spaziatura, ogni carattere (anche l'ultimo) porta la sua. Gotham non ha
      crenatura (solo GPOS cpsp, spento), quindi la somma e` esatta. */
  function textW(t, f, s, ls) {
    const k = f + s + '|' + ls + '|' + t;
    let w = twCache.get(k);
    if (w !== undefined) return w;
    if (!ls) { mctx.font = fontOf(f, s); w = mctx.measureText(t).width; }
    else { w = 0; for (const ch of t) w += charW(ch, f, s) + ls; }
    twCache.set(k, w);
    return w;
  }
  // ctx.letterSpacing non c'e` su tutti i Safari: senza, si disegna un
  // carattere alla volta sommando le stesse larghezze di textW. Senza
  // crenatura i due percorsi mettono i glifi negli stessi punti (verificato
  // al pixel in Chromium forzando il ripiego con window.RECAP_LS_FALLBACK).
  let lsNative = true;
  function drawStr(ctx, t, x, y, f, s, ls) {
    ctx.font = fontOf(f, s);
    if (!ls) { ctx.fillText(t, x, y); return; }
    if (lsNative) { ctx.letterSpacing = ls + 'px'; ctx.fillText(t, x, y); ctx.letterSpacing = '0px'; return; }
    for (const ch of t) { ctx.fillText(ch, x, y); x += charW(ch, f, s) + ls; }
  }
  /** Altezza della riga e posizione della linea di base, come le calcola
      Chromium (il riferimento approvato): ascendente e discendente di Gotham
      (0,73 e 0,16 em) arrotondati al pixel, e se il discendente e` stato
      arrotondato per difetto gli si da` un pixel tolto all'ascendente
      (correzione di Chromium su Linux contro i glifi tagliati); il tutto
      centrato nella riga. lh null = line-height normal. Ricavato misurando
      il lettore HTML corpo per corpo: coincide al pixel. */
  function lineM(s, lh) {
    const fa = 0.73 * s, fd = 0.16 * s;
    let A = Math.round(fa), D = Math.round(fd);
    // sopra i 256 px Skia ricava le metriche da un corpo piu` piccolo e le
    // riscala: un discendente intero (300 px: 48) esce di un soffio piu`
    // grande, e scatta la stessa correzione
    if (D < fd || (s > 256 && D === fd)) { A -= 1; D += 1; }
    if (lh == null) { const G = Math.round(0.067 * s); return { L: A + D + G, base: G / 2 + A }; }
    const L = lh * s;
    return { L, base: (L - A - D) / 2 + A };
  }

  // Il lettore HTML riceveva i testi come HTML (con esc() sui dati): qui
  // si legge lo stesso piccolo HTML (span con classi b/m/acc/lav, br, entita`).
  const ENT = { '&amp;': '&', '&lt;': '<', '&gt;': '>', '&nbsp;': ' ', '&quot;': '"' };
  const dec = (s) => String(s).replace(/&(amp|lt|gt|nbsp|quot);/g, (m) => ENT[m]);
  function rich(html, f, c, lav, acc) {
    const runs = [], stack = [];
    let cf = f, cc = c;
    const re = /<(\/?)(span|br)\b([^>]*)>|([^<]+)/g;
    let m;
    while ((m = re.exec(String(html)))) {
      if (m[4] != null) runs.push({ t: dec(m[4]), f: cf, c: cc });
      else if (m[2] === 'br') runs.push({ br: true });
      else if (m[1]) { const p = stack.pop(); if (p) { cf = p[0]; cc = p[1]; } }
      else {
        stack.push([cf, cc]);
        const cls = ((m[3].match(/class="([^"]*)"/) || [])[1] || '').split(/\s+/);
        if (cls.includes('b')) cf = 'b';
        if (cls.includes('m')) cf = 'm';
        if (cls.includes('acc')) cc = acc;
        if (cls.includes('lav')) cc = lav;
      }
    }
    return runs;
  }

  /** Posa un testo come il div .t del lettore HTML.
      o: x, y (alto della scatola), s (corpo), f ('m'|'b'), c, ls (em), w
      (larghezza della scatola), a (allineamento), lh (undefined 1,12; null
      normal), wrap (va a capo, text-wrap: balance), pretty, num (cifre). */
  function layout(html, o) {
    const num = !!o.num, f = num ? 'b' : o.f || 'm', s = o.s;
    const ls = (num ? -0.02 : o.ls || 0) * s;
    const lh = num ? 0.86 : o.lh === undefined ? 1.12 : o.lh;
    const runs = rich(html, f, o.c || C.white, o.lav || C.lav, o.acc || C.accent);
    const lm = lineM(s, lh);
    // parole: pezzi di stile fra due spazi (o un a capo forzato)
    const words = [];
    let cur = null;
    const push = () => { if (cur) words.push(cur); cur = null; };
    for (const r of runs) {
      if (r.br) { push(); words.push({ br: true }); continue; }
      const parts = o.wrap ? r.t.split(/( )/) : [r.t];
      for (const p of parts) {
        if (!p) continue;
        if (p === ' ' && o.wrap) { if (!cur) cur = { segs: [], w: 0 }; cur.sp = textW(' ', r.f, s, ls); cur.spSeg = { t: ' ', f: r.f, c: r.c }; push(); continue; }
        // a capo possibile anche dopo un trattino fra lettere (Friuli-Venezia)
        const sub = o.wrap ? p.split(/(?<=[A-Za-zÀ-ÿ]-)(?=[A-Za-zÀ-ÿ])/) : [p];
        sub.forEach((q, i) => {
          if (i > 0) { cur.sp = 0; push(); }
          if (!cur) cur = { segs: [], w: 0 };
          const w = textW(q, r.f, s, ls);
          cur.segs.push({ t: q, f: r.f, c: r.c, w });
          cur.w += w;
        });
      }
    }
    push();
    const greedy = (maxW) => {
      const lines = [];
      let line = [], lw = 0;
      for (const wd of words) {
        if (wd.br) { lines.push(line); line = []; lw = 0; continue; }
        if (!line.length) { line.push(wd); lw = wd.w; continue; }
        const prev = line[line.length - 1];
        if (o.wrap && lw + (prev.sp || 0) + wd.w > maxW + 0.01) { lines.push(line); line = [wd]; lw = wd.w; }
        else { line.push(wd); lw += (prev.sp || 0) + wd.w; }
      }
      lines.push(line);
      return lines;
    };
    let lines = greedy(o.w || 1e9);
    if (o.wrap && lines.length > 1) {
      if (o.pretty) {
        // text-wrap: pretty: niente parola sola nell'ultima riga
        const n = lines.length;
        let w = o.w;
        while (lines[lines.length - 1].length < 2 && w > o.w * 0.6) { w -= 4; const l2 = greedy(w); if (l2.length !== n) break; lines = l2; }
      } else {
        // text-wrap: balance: la larghezza piu` stretta con lo stesso numero di righe
        const n = lines.length;
        let lo = 0, hi = o.w;
        while (hi - lo > 0.5) { const mid = (lo + hi) / 2; if (greedy(mid).length <= n) hi = mid; else lo = mid; }
        lines = greedy(hi);
      }
    }
    // righe come sequenze di pezzi da disegnare (gli spazi in fondo non contano)
    const out = lines.map((line) => {
      const pieces = [];
      let w = 0;
      line.forEach((wd, i) => {
        for (const sg of wd.segs) { pieces.push(sg); w += sg.w; }
        if (i < line.length - 1 && wd.sp) { pieces.push({ ...wd.spSeg, w: wd.sp }); w += wd.sp; }
      });
      return { pieces, w };
    });
    const tw = Math.max(0, ...out.map((l) => l.w));
    const boxW = o.w != null ? o.w : tw;
    for (const l of out) l.dx = o.a === 'center' ? (boxW - l.w) / 2 : o.a === 'right' ? boxW - l.w : 0;
    return { x: o.x ?? X0, y: o.y, s, ls, f, num, L: lm.L, base: lm.base, lines: out, w: tw, boxW, h: out.length * lm.L };
  }
  function drawLayout(ctx, lay, dx = 0, dy = 0) {
    ctx.textBaseline = 'alphabetic';
    ctx.textAlign = 'left';
    for (let i = 0; i < lay.lines.length; i++) {
      const l = lay.lines[i];
      let x = lay.x + l.dx + dx;
      // Chromium posa la linea di base al pixel intero: la scatola agganciata
      // al pixel, poi la base troncata (misurato contro il lettore HTML)
      const y = Math.floor(Math.round(lay.y + i * lay.L) + lay.base + 1e-6) + dy;
      for (const p of l.pieces) {
        if (p.t.trim()) { ctx.fillStyle = p.c; drawStr(ctx, p.t, x, y, p.f, lay.s, lay.ls); }
        x += p.w;
      }
    }
  }
  /** Canvas di appoggio per un disegno fermo nel rettangolo [x0,y0,x1,y1]
      del palco: allineato al pixel, cosi` ridisegnarlo e` una copia esatta. */
  function bitmap(x0, y0, x1, y1, draw) {
    const bx = Math.floor(x0), by = Math.floor(y0);
    const cv = mkCanvas(Math.ceil(x1) - bx, Math.ceil(y1) - by);
    const c = cv.getContext('2d');
    c.translate(-bx, -by);
    draw(c);
    return trim({ cv, x: bx, y: by });
  }
  /** Taglia i bordi del tutto trasparenti (i margini sono larghi per
      sicurezza): a ogni fotogramma si compongono solo i pixel che servono.
      Esatto: si tolgono solo righe e colonne con alfa zero. */
  function trim(b) {
    const { cv } = b, w = cv.width, h = cv.height;
    if (w * h > 2.5e6) return b; // i grandi (card, griglia ferma) sono gia` quasi pieni
    const a = cv.getContext('2d').getImageData(0, 0, w, h).data;
    let x0 = w, y0 = h, x1 = -1, y1 = -1;
    for (let y = 0; y < h; y++) {
      const row = y * w * 4;
      for (let x = 0; x < w; x++) if (a[row + x * 4 + 3]) { if (x < x0) x0 = x; if (x > x1) x1 = x; if (y < y0) y0 = y; y1 = y; }
    }
    if (x1 < 0) return { cv: mkCanvas(1, 1), x: b.x, y: b.y };
    if (x0 === 0 && y0 === 0 && x1 === w - 1 && y1 === h - 1) return b;
    const out = mkCanvas(x1 - x0 + 1, y1 - y0 + 1);
    out.getContext('2d').drawImage(cv, -x0, -y0);
    return { cv: out, x: b.x + x0, y: b.y + y0 };
  }
  const blit = (ctx, b) => ctx.drawImage(b.cv, b.x, b.y);
  function textBounds(lay) {
    const mn = Math.min(0, ...lay.lines.map((l) => l.dx)), mx = Math.max(lay.boxW, ...lay.lines.map((l) => l.dx + l.w));
    return [lay.x + mn - 0.3 * lay.s - 4, lay.y - 0.6 * lay.s - 4, lay.x + mx + 0.3 * lay.s + 4, lay.y + lay.h + 0.45 * lay.s + 4];
  }
  /** Come fit() del lettore HTML: corpo giu` di 2 alla volta finche' la riga
      sta in maxW; al corpo minimo, se e` testo semplice, si taglia coi puntini. */
  function fit(html, o, maxW, minS = 20) {
    o = { ...o };
    let lay = layout(html, o);
    while (lay.w > maxW && o.s > minS) { o.s -= 2; lay = layout(html, o); }
    if (lay.w > maxW && !/<(span|br)\b/.test(html)) {
      let t = dec(html);
      while (t.length > 4 && lay.w > maxW) { t = t.slice(0, -2); html = esc(t.replace(/[\s·,.;:–-]+$/, '') + '…'); lay = layout(html, o); }
    }
    return { html, o, lay };
  }

  /* ---------- forme ---------- */
  function rrect(ctx, x, y, w, h, r) {
    const [a, b, c, d] = Array.isArray(r) ? r : [r, r, r, r];
    ctx.moveTo(x + a, y);
    ctx.lineTo(x + w - b, y);
    ctx.arc(x + w - b, y + b, b, -Math.PI / 2, 0);
    ctx.lineTo(x + w, y + h - c);
    ctx.arc(x + w - c, y + h - c, c, 0, Math.PI / 2);
    ctx.lineTo(x + d, y + h);
    ctx.arc(x + d, y + h - d, d, Math.PI / 2, Math.PI);
    ctx.lineTo(x, y + a);
    ctx.arc(x + a, y + a, a, Math.PI, Math.PI * 1.5);
    ctx.closePath();
  }
  /** Ricampiona un'immagine grande in piccolo, come fa il browser con un
      <img> rimpicciolito. Dove c'e` imageSmoothingQuality 'high' (Chrome,
      Safari) un passo solo, che e` il piu` vicino al riferimento; altrimenti
      (Firefox) si dimezza a passi, perche' una sola riduzione forte sgrana. */
  const HQ = 'imageSmoothingQuality' in CTX;
  function resample(src, w, h) {
    let cur = src, cw = src.naturalWidth || src.width, ch = src.naturalHeight || src.height;
    while (!HQ && cw / 2 >= w && ch / 2 >= h) {
      const nw = Math.round(cw / 2), nh = Math.round(ch / 2), c = mkCanvas(nw, nh), x = c.getContext('2d');
      x.imageSmoothingQuality = 'high';
      x.drawImage(cur, 0, 0, nw, nh);
      cur = c; cw = nw; ch = nh;
    }
    const c = mkCanvas(w, h), x = c.getContext('2d');
    x.imageSmoothingQuality = 'high';
    x.drawImage(cur, 0, 0, c.width, c.height);
    return c;
  }

  /* ---------- nodi ---------- */
  // Un nodo e` un elemento del palco: scatola (x, y, w, h: l'origine delle
  // trasformazioni ne e` il centro, come transform-origin 50% 50%), rot (la
  // proprieta` rotate del CSS, che si applica prima della trasformazione),
  // paint(ctx, lt) che disegna in coordinate del palco. I campi _op, _ty,
  // _s, ... li scrive l'animazione a ogni fotogramma. group: con opacita`
  // minore di 1 il nodo si compone a parte e poi si sfuma (come l'opacita`
  // di un elemento HTML, che vale per il gruppo e non per ogni pezzo).
  function N(o) {
    return Object.assign({ x: 0, y: 0, w: 0, h: 0, ox: null, oy: null, rot: 0, anim: null, group: false, pad: 0, pre: null, paint: null, _op: 1, _tx: 0, _ty: 0, _s: 1, _sx: 1, _sy: 1, _ty2: 0, _r: 0, _md: 0 }, o);
  }
  function resetN(n) { n._op = 1; n._tx = 0; n._ty = 0; n._s = 1; n._sx = 1; n._sy = 1; n._ty2 = 0; n._r = 0; }

  // canvas di appoggio a tutto palco per i gruppi sfumati, uno per livello
  const layers = [];
  let depth = 0, layerClip = null;
  function layerPaint(ctx, n, op, lt) {
    if (!layers[depth]) { const cv = mkCanvas(W, H); layers[depth] = { cv, c: cv.getContext('2d') }; }
    const { cv, c } = layers[depth];
    const m = ctx.getTransform();
    // la scatola del nodo (piu` il margine di ombre e sporgenze) sul canvas
    const x0 = n.x - n.pad, y0 = n.y - n.pad, x1 = n.x + n.w + n.pad, y1 = n.y + n.h + n.pad;
    let ax = 1e9, ay = 1e9, bx = -1e9, by = -1e9;
    for (let i = 0; i < 4; i++) {
      const px = i & 1 ? x1 : x0, py = i & 2 ? y1 : y0;
      const X = m.a * px + m.c * py + m.e, Y = m.b * px + m.d * py + m.f;
      if (X < ax) ax = X; if (X > bx) bx = X; if (Y < ay) ay = Y; if (Y > by) by = Y;
    }
    ax = Math.max(0, Math.floor(ax)); ay = Math.max(0, Math.floor(ay)); bx = Math.min(W, Math.ceil(bx)); by = Math.min(H, Math.ceil(by));
    // la slide che esce dietro la tenda si vede solo sotto il taglio: il
    // gruppo si compone solo li` (tre passate a tutto schermo costano)
    if (depth === 0 && layerClip) { ay = Math.max(ay, Math.floor(layerClip[1])); by = Math.min(by, Math.ceil(layerClip[3])); }
    if (bx <= ax || by <= ay) return;
    c.save();
    c.setTransform(1, 0, 0, 1, 0, 0);
    c.clearRect(ax, ay, bx - ax, by - ay);
    c.beginPath(); c.rect(ax, ay, bx - ax, by - ay); c.clip();
    c.setTransform(m.a, m.b, m.c, m.d, m.e, m.f);
    depth++;
    n.paint(c, lt);
    depth--;
    c.restore();
    ctx.save();
    ctx.setTransform(1, 0, 0, 1, 0, 0);
    ctx.globalAlpha *= op;
    ctx.drawImage(cv, ax, ay, bx - ax, by - ay, ax, ay, bx - ax, by - ay);
    ctx.restore();
  }
  function paintN(ctx, n, lt) {
    if (n.pre) n.pre(lt);
    const op = n._op;
    if (op <= 0.001) return; // visibility: hidden
    ctx.save();
    if (n.rot || n._tx || n._ty || n._s !== 1 || n._sx !== 1 || n._sy !== 1 || n._ty2 || n._r) {
      const ox = n.ox ?? n.x + n.w / 2, oy = n.oy ?? n.y + n.h / 2;
      ctx.translate(ox, oy);
      if (n.rot) ctx.rotate(n.rot * DEG);
      if (n._tx || n._ty) ctx.translate(n._tx, n._ty);
      ctx.scale(n._s * n._sx, n._s * n._sy);
      if (n._ty2) ctx.translate(0, n._ty2);
      if (n._r) ctx.rotate(n._r * DEG);
      ctx.translate(-ox, -oy);
    }
    if (op < 1 && (typeof n.group === 'function' ? n.group() : n.group)) layerPaint(ctx, n, op, lt);
    else { ctx.globalAlpha *= op; n.paint(ctx, lt); }
    ctx.restore();
  }
  const paintAll = (ctx, list, lt) => { for (let i = 0; i < list.length; i++) paintN(ctx, list[i], lt); };

  /* ---------- animazioni per slide: entrata, regime, uscita ---------- */
  class Anim {
    constructor() { this.items = []; this.custom = []; }
    /** type: rise | fade | mask | pop | drop | scaleIn | none. at = inizio entrata (s, tempo locale) */
    add(n, o = {}) { n.anim = { type: 'rise', dur: 0.75, dy: 46, ...o }; this.items.push(n); return n; }
    on(fn) { this.custom.push(fn); }
    update(lt) {
      for (const n of this.items) {
        const it = n.anim;
        resetN(n);
        let ty = 0, op = 1, s = 1;
        const e = (it.ease || E.outCubic)(prog(lt, it.at, it.at + it.dur));
        switch (it.type) {
          case 'rise': ty = (1 - e) * it.dy; op = e; break;
          case 'fade': op = e; break;
          case 'mask': n._md = (1 - e) * 1.12 * n.innerH; op = e > 0 ? 1 : 0; break;
          case 'pop': { const p = lt - it.at; s = lerp(it.from ?? 0.7, 1, spring(p, it.resp ?? 0.42, it.damp ?? 0.62)); op = clamp(p / 0.14); break; }
          case 'drop': { const p = lt - it.at; ty = lerp(-(it.dy), 0, spring(p, 0.5, 0.58)); op = clamp(p / 0.16); break; }
          case 'scaleIn': { s = lerp(it.from ?? 0.94, 1, e); op = it.fadeDur ? E.outCubic(prog(lt, it.at, it.at + it.fadeDur)) : e; break; }
          case 'none': break;
        }
        if (it.thump != null) { const p = lt - it.thump; if (p > 0 && p < 0.5) s *= 1 - 0.035 * Math.sin(Math.PI * clamp(p / 0.32)) * (p < 0.32 ? 1 : 0); }
        // arrotondati come li scriveva il lettore HTML nello stile: a regime
        // la trasformazione torna esattamente l'identita` (testo al pixel)
        n._ty = +ty.toFixed(2); n._s = +s.toFixed(4); n._op = +op.toFixed(3);
        if (it.sx) n._sx = it.sx(lt);
        if (it.ty2) n._ty2 = it.ty2(lt);
      }
      for (const fn of this.custom) fn(lt, 0);
    }
  }

  /* ---------- elementi ---------- */
  /** Testo fermo (disegnato una volta su un canvas di appoggio). */
  function TX(P, html, o) {
    const lay = layout(html, o);
    const bm = bitmap(...textBounds(lay), (c) => drawLayout(c, lay));
    const n = N({ x: lay.x, y: lay.y, w: lay.boxW, h: lay.h, lay, paint: (ctx) => blit(ctx, bm) });
    P.push(n);
    return n;
  }
  /** Testo che cambia (contatori): si posa e si disegna a ogni fotogramma;
      text() da` l'HTML corrente, la posa si ricalcola solo se cambia. */
  function DT(P, text, o) {
    const n = N({ paint: (ctx) => drawLayout(ctx, n.lay) });
    let last = null;
    n.relayout = () => { const h = text(); if (h !== last) { last = h; n.lay = layout(h, o); n.x = n.lay.x; n.y = n.lay.y; n.w = n.lay.boxW; n.h = n.lay.h; } };
    n.relayout();
    n.pre = n.relayout;
    if (P) P.push(n);
    return n;
  }
  /** Riga con maschera: il testo sale da sotto il suo bordo (div .mask del
      lettore HTML: padding 0,12em sopra e 0,16em sotto, overflow hidden).
      o.fit = [maxW, minS] rimpicciolisce solo il testo, non la maschera. */
  function MX(P, html, o, dyn) {
    const s0 = o.s;
    let io = { ...o, x: o.x ?? X0, w: o.w ?? XW };
    if (o.fit) { const r = fit(html, io, o.fit[0], o.fit[1]); html = r.html; io = r.o; }
    const n = N({ x: io.x, y: o.y - 0.12 * s0, w: io.w });
    const setLay = (lay) => { n.lay = lay; n.innerH = lay.h; n.h = 0.12 * s0 + lay.h + 0.16 * s0; };
    let bm = null;
    if (dyn) {
      let last = null;
      n.pre = () => { const h = dyn(); if (h !== last) { last = h; setLay(layout(h, io)); } };
      n.pre();
    } else { setLay(layout(html, io)); bm = bitmap(...textBounds(n.lay), (c) => drawLayout(c, n.lay)); }
    n.paint = (ctx) => {
      ctx.save();
      ctx.beginPath(); ctx.rect(n.x, n.y, n.w, n.h); ctx.clip();
      ctx.translate(0, n._md);
      if (bm) blit(ctx, bm); else drawLayout(ctx, n.lay);
      ctx.restore();
    };
    P.push(n);
    return n;
  }
  /** Riga flessibile allineata sulla linea di base (div .row): numero e
      parola. last: allinea l'ultima linea di base (align-items: last baseline). */
  function placeRow(items, x, y, gap, last) {
    let A = 0, B = 0;
    // Chromium allinea su linee di base intere (troncate): misurato sul lettore HTML
    for (const it of items) { const b = Math.floor((last ? it.lines.length - 1 : 0) * it.L + it.base); it._b = b; A = Math.max(A, b); B = Math.max(B, it.h - b); }
    let cx = x;
    items.forEach((it, i) => { it.x = cx; it.y = y + A - it._b; cx += it.boxW + (i < items.length - 1 ? gap : 0); });
    return { w: cx - x, h: A + B };
  }
  /** Numero che conta e la sua parola, in riga (gap 26 come il margine del lettore HTML). */
  function numRow(P, x, y, ns, labS, numText, labText, gap = 26) {
    const n = N({ x, y });
    let key = null, ln = null, ll = null;
    n.pre = () => {
      const a = numText(), b = labText();
      if (a + '|' + b === key) return;
      key = a + '|' + b;
      ln = layout(a, { s: n.ns, num: true });
      ll = layout(b, { s: n.ls, f: 'b' });
      const r = placeRow([ln, ll], x, y, gap);
      n.w = r.w; n.h = r.h;
    };
    n.ns = ns; n.ls = labS;
    n.measure = () => { key = null; n.pre(); return n.w; };
    n.paint = (ctx) => { drawLayout(ctx, ln); drawLayout(ctx, ll); };
    P.push(n);
    return n;
  }
  /** Occhiello: trattino azzurro, "RECAP 2026 | SEZIONE" spaziato. */
  function eyebrow(P, section, y = 252, col = {}) {
    const lay = layout(`RECAP ${YEAR} <span class="lav">|&nbsp;${section}</span>`, { x: X0, y, s: 26, f: 'm', ls: 0.3, lh: null, c: col.main || C.white, lav: col.soft || C.lav });
    const b = textBounds(lay);
    const bm = bitmap(b[0], y - 30, b[2], b[3], (c) => { c.fillStyle = col.dash || C.accent; c.fillRect(X0, y - 26, 44, 5); drawLayout(c, lay); });
    const n = N({ x: X0, y, w: lay.w, h: lay.h, paint: (ctx) => blit(ctx, bm) });
    P.push(n);
    return n;
  }
  /** Pillola col puntino (div .pill): altezza 78, bordo azzurro. */
  function pill(P, x, y, text) {
    const lay = layout(text, { s: 32, f: 'm', lh: null });
    const h = 78, w = 3 + 28 + 14 + 18 + lay.w + 34 + 3;
    lay.x = x + 3 + 28 + 14 + 18; lay.y = y + 3 + (h - 6 - lay.L) / 2;
    const bm = bitmap(x - 2, y - 2, x + w + 2, y + h + 2, (c) => {
      c.strokeStyle = C.accent; c.lineWidth = 3;
      c.beginPath(); rrect(c, x + 1.5, y + 1.5, w - 3, h - 3, (h - 3) / 2); c.stroke();
      c.fillStyle = C.accent; c.beginPath(); c.arc(x + 3 + 28 + 7, y + h / 2, 7, 0, TAU); c.fill();
      drawLayout(c, lay);
    });
    const n = N({ x, y, w, h, paint: (ctx) => blit(ctx, bm) });
    P.push(n);
    return n;
  }
  /** Pulsante (div .btn): testo GothamBlack centrato, bordo o fondo. */
  function button(c, x, y, w, h, text, o) {
    const bw = o.border ? 3 : 0;
    if (o.bg) { c.fillStyle = o.bg; c.beginPath(); rrect(c, x, y, w, h, h / 2); c.fill(); }
    if (o.border) { c.strokeStyle = o.border; c.lineWidth = 3; c.beginPath(); rrect(c, x + 1.5, y + 1.5, w - 3, h - 3, (h - 3) / 2); c.stroke(); }
    if (text) {
      const lay = layout(text, { s: o.fs, f: 'b', lh: null, c: o.color });
      lay.x = x + bw + (w - 2 * bw - lay.w) / 2; lay.y = y + bw + (h - 2 * bw - lay.L) / 2;
      drawLayout(c, lay);
    }
  }
  function btnNode(P, x, y, w, h, text, o) {
    const bm = bitmap(x - 2, y - 2, x + w + 2, y + h + 2, (c) => button(c, x, y, w, h, text, o));
    const n = N({ x, y, w, h, paint: (ctx) => blit(ctx, bm) });
    P.push(n);
    return n;
  }

  /* ---------- timbri ---------- */
  /** Il gesto del timbro: da grande a 1 con molla e rimbalzo, piccola rotazione che si assesta. */
  function stampTransform(n, lt, at, rot) {
    const p = lt - at;
    resetN(n);
    n._fixed = false;
    if (p <= 0) { n._op = 0; n._s = 1.9; n._r = rot + 14; return; }
    const k = spring(p, 0.34, 0.58);
    n._op = clamp(p / 0.07); n._s = +lerp(1.9, 1, k).toFixed(4); n._r = +lerp(rot + 14, rot, k).toFixed(2);
    // assestato: si usa il timbro gia` ruotato (una copia invece di una rotazione)
    if (n.fixed && n._s === 1 && n._r === rot && n._op === 1) { n._r = 0; n._fixed = true; }
  }
  /** Il timbro disegnato (ripiego senza immagine): scritta in tondo col nome, la data al centro. */
  function stampOpts(s) {
    const [, m, d] = ymd(s.date);
    const bottom = `${s.city || 'Mensa Italia'} · ${MESI_BREVI[m - 1] || ''} ${String(s.date).slice(0, 4)}`;
    return { ink: s.scope, top: s.label, bottom, icon: s.national ? 'stella' : null, sub: `${String(d).padStart(2, '0')}.${String(m).padStart(2, '0')}`, seed: Stamps.hash(s.event + s.id) };
  }
  /** Disegnatore di un timbro in un quadrato di lato size: l'immagine vera
      (in moltiplica: il bianco del fondo prende il colore della carta) o il
      timbro disegnato. Due copie: al lato giusto, e al doppio per quando il
      gesto lo ingrandisce fino a 1,9 volte. */
  function stampArt(opts, img, size) {
    let one, two, fw = size, fh = size;
    if (img) {
      const iw = img.naturalWidth, ih = img.naturalHeight, k = Math.min(size / iw, size / ih);
      fw = iw * k; fh = ih * k;
      one = resample(img, fw, fh); two = resample(img, Math.min(iw, fw * 2), Math.min(ih, fh * 2));
    } else {
      one = Stamps.canvas(opts, Math.round(size)); two = Stamps.canvas(opts, Math.round(size * 2));
    }
    return (ctx, x, y, big) => {
      const src = big ? two : one;
      if (img) ctx.globalCompositeOperation = 'multiply';
      ctx.drawImage(src, 0, 0, src.width, src.height, x + (size - fw) / 2, y + (size - fh) / 2, fw, fh);
      if (img) ctx.globalCompositeOperation = 'source-over';
    };
  }
  /** Nodo timbro (quadrato x,y,size) col gesto: il chiamante ne anima _s/_r/_op.
      rot: la rotazione a cui si assesta, per tenerne pronta la copia ruotata. */
  function stampNodeOf(art, x, y, size, rot) {
    const n = N({ x, y, w: size, h: size });
    if (rot != null) {
      const cx = x + size / 2, cy = y + size / 2, R = size * 0.72;
      n.fixed = bitmap(cx - R, cy - R, cx + R, cy + R, (c) => { c.translate(cx, cy); c.rotate(rot * DEG); c.translate(-cx, -cy); art(c, x, y, false); });
    }
    n.paint = (ctx) => { if (n._fixed) blit(ctx, n.fixed); else art(ctx, x, y, n._s > 1.03); };
    return n;
  }
  const tileCache = new Map();
  /** Tassello di carta con la sua ombra (div .tile). */
  function tileArt(size) {
    let b = tileCache.get(size);
    if (b) return b;
    b = bitmap(-80, -80, size + 80, size + 100, (c) => {
      c.shadowColor = 'rgba(5,18,60,0.35)'; c.shadowBlur = 34; c.shadowOffsetY = 14;
      c.fillStyle = C.paper; c.beginPath(); rrect(c, 0, 0, size, size, size * 0.22); c.fill();
    });
    tileCache.set(size, b);
    return b;
  }

  /* ---------- risorse: file statici dell'estensione (la pagina ha il <base> giusto) ---------- */
  async function loadJSON(name) { const r = await fetch(name); if (!r.ok) throw new Error(name + ': ' + r.status); return r.json(); }
  /** Immagine caricata e decodificata, o null. crossOrigin anonymous: un
      indirizzo di un'altra origine senza CORS non si carica (resta il
      timbro disegnato) invece di sporcare il canvas e rompere la registrazione. */
  function loadImage(url) {
    return new Promise((res) => {
      const im = new Image();
      if (!/^(blob|data):/.test(url)) im.crossOrigin = 'anonymous';
      im.onload = () => { (im.decode ? im.decode() : Promise.resolve()).catch(() => 0).then(() => res(im.naturalWidth ? im : null)); };
      im.onerror = () => res(null);
      im.src = url;
    });
  }

  /* ---------- loghi ---------- */
  // Logo Mensa Italia (vettoriale dal brand book, pag. 1): i tracciati del
  // file SVG disegnati come Path2D, con i loro colori (niente <img> di un
  // SVG sul canvas: su Safari vecchi sporcava il canvas).
  // Il globo è il 30,5% della larghezza del logo: è l'area di rispetto su ogni lato.
  const LOGO_GLOBE = 46.69 / 153.33;
  let LOGO = null, MEMBER = null;
  function parseLogo(svgText) {
    const vb = (svgText.match(/viewBox="([^"]+)"/) || [])[1].trim().split(/[\s,]+/).map(Number);
    const paths = [];
    const re = /<path\b([^>]*)>/g;
    let m;
    while ((m = re.exec(svgText))) {
      const d = (m[1].match(/\bd="([^"]+)"/) || [])[1], fill = (m[1].match(/\bfill="([^"]+)"/) || [])[1] || '#000';
      if (d) paths.push({ p: new Path2D(d), fill });
    }
    return { vb, paths };
  }
  function logoItalia(P, x, y, w) {
    const k = w / LOGO.vb[2], h = w * 211.71 / 153.33;
    const bm = bitmap(x - 1, y - 1, x + w + 1, y + LOGO.vb[3] * k + 1, (c) => {
      c.translate(x, y); c.scale(k, k); c.translate(-LOGO.vb[0], -LOGO.vb[1]);
      for (const p of LOGO.paths) { c.fillStyle = p.fill; c.fill(p.p); }
    });
    const n = N({ x, y, w, h: LOGO.vb[3] * k, paint: (ctx) => blit(ctx, bm) });
    P.push(n);
    const m = w * LOGO_GLOBE;
    return { el: n, clear: [x - m, y - m, x + w + m, y + h + m], h };
  }

  /* ---------- globi (la trama del marchio fatta persone) ---------- */
  /** Un globo: anello e meridiano (ellisse) con equatore; vert: anche l'asse. */
  function globePath(c, rad, vert) {
    c.beginPath();
    c.ellipse(0, 0, rad * 0.48, rad, 0, 0, TAU);
    c.moveTo(-rad, 0); c.lineTo(rad, 0);
    if (vert) { c.moveTo(0, -rad); c.lineTo(0, rad); }
  }
  function globeDraw(c, x, y, rad, ringW, innerW, vert, stroke, fill) {
    c.save();
    c.translate(x, y);
    c.beginPath(); c.arc(0, 0, rad, 0, TAU);
    if (fill) { c.fillStyle = fill; c.fill(); }
    c.strokeStyle = stroke; c.lineWidth = ringW; c.stroke();
    globePath(c, rad, vert); c.lineWidth = innerW; c.stroke();
    c.restore();
  }
  /** Campo di globi animato: sprite pronti (normale e acceso) disegnati in
      scala durante l'entrata, un'unica immagine quando tutto e` fermo. */
  function globeField(list, o) {
    const half = Math.ceil(o.rad + o.ringW + 2);
    const sprite = (stroke, fill) => { const cv = mkCanvas(2 * half, 2 * half); globeDraw(cv.getContext('2d'), half, half, o.rad, o.ringW, o.innerW, o.vert, stroke, fill); return cv; };
    const sLav = sprite(C.lav, null), sHot = sprite(o.hotStroke, o.hotFill);
    let x0 = 1e9, y0 = 1e9, x1 = -1e9, y1 = -1e9;
    for (const g of list) { x0 = Math.min(x0, g.x); y0 = Math.min(y0, g.y); x1 = Math.max(x1, g.x); y1 = Math.max(y1, g.y); }
    const still = list.length ? bitmap(x0 - half, y0 - half, x1 + half, y1 + half, (c) => { for (const g of list) globeDraw(c, g.x, g.y, o.rad, o.ringW, o.innerW, o.vert, g.hot ? o.hotStroke : C.lav, g.hot ? o.hotFill : null); }) : null;
    return {
      paint(ctx, lt) {
        if (lt >= o.settle) { if (still) blit(ctx, still); return; }
        for (let i = 0; i < list.length; i++) {
          const g = list[i], p = lt - g.at;
          if (p <= 0) continue;
          const s = lerp(0.3, 1, spring(p, 0.36, 0.6)), d = half * s;
          const hp = g.hot ? o.hotOf(g, lt) : 0;
          if (hp < 1) ctx.drawImage(sLav, g.x - d, g.y - d, 2 * d, 2 * d);
          if (hp > 0) { const a = ctx.globalAlpha; ctx.globalAlpha = a * hp; ctx.drawImage(sHot, g.x - d, g.y - d, 2 * d, 2 * d); ctx.globalAlpha = a; }
        }
      },
    };
  }

  /* ============================================================
     SLIDE
     Ogni slide: key (chiave del contratto), id (paragrafo della specifica),
     check(d) (null, o cosa manca nei dati per disegnarla), dur, tone
     (fondo), field (trama), trans (come si entra), build.
     build(P, d, A, geo) mette i nodi in P nell'ordine in cui si
     sovrappongono (l'ordine del DOM del lettore HTML) e le animazioni in A.
     Quali slide e in che ordine lo dice recap.slides, non il lettore.
     ============================================================ */
  const SLIDES = [];
  const def = (o) => SLIDES.push(o);
  let IMG = {}; // URL dell'immagine di un timbro -> immagine decodificata (o null)

  // 3.1 Apertura — sempre
  def({
    key: 'apertura', id: '3.1', slug: 'apertura', check: () => null, dur: 4.5, tone: 't1', trans: 'open',
    field: { c1: [1080, 1920, 1250], c2: [0, 0, 700], dir: -0.5 },
    build(P, d, A) {
      const lw = 236, lx = (W - lw) / 2, ly = 286;
      const logo = logoItalia(P, lx, ly, lw);
      A.add(logo.el, { type: 'scaleIn', at: 0.05, dur: 0.9, from: 0.9, ease: E.outQuart });
      const mid = d.n > 0 ? ['Il tuo', 'in Mensa'] : ['Il', 'di Mensa Italia'];
      A.add(MX(P, mid[0], { x: 0, w: W, y: 770, s: 70, a: 'center' }), { type: 'mask', at: 0.3, dur: 0.7 });
      // le quattro cifre "atterrano" una dopo l'altra (riga flessibile centrata)
      const digits = [...String(YEAR)].map((ch) => layout(ch, { y: 858, s: 330, num: true }));
      let x = (W - digits.reduce((a, l) => a + l.boxW, 0)) / 2;
      digits.forEach((lay, i) => {
        lay.x = x; x += lay.boxW;
        const bm = bitmap(...textBounds(lay), (c) => drawLayout(c, lay));
        A.add(P[P.push(N({ x: lay.x, y: lay.y, w: lay.boxW, h: lay.h, lay, paint: (ctx) => blit(ctx, bm) })) - 1], { type: 'drop', at: 0.42 + i * 0.1, dy: 150 });
      });
      A.add(MX(P, mid[1], { x: 0, w: W, y: 1160, s: 70, a: 'center' }), { type: 'mask', at: 0.8, dur: 0.7 });
      const dash = N({ x: W / 2 - 30, y: 1318, w: 60, h: 5, paint: (ctx) => { ctx.fillStyle = C.accent; ctx.fillRect(W / 2 - 30, 1318, 60, 5); } });
      P.push(dash);
      A.add(dash, { type: 'fade', at: 1.05, dur: 0.5, sx: (lt) => E.outCubic(prog(lt, 1.05, 1.65)) });
      const nm = fit(esc(d.name).toUpperCase(), { x: 0, w: W, y: 1362, s: 40, f: 'm', a: 'center', ls: 0.22 }, W - 2 * X0, 24);
      A.add(TX(P, nm.html, nm.o), { type: 'rise', at: 1.15, dy: 30 });
      return { clear: [logo.clear] };
    },
  });

  /* Griglia dei timbri. Regola: fino a 2 timbri tasselli grandi in una riga;
     fino a 9 la griglia 3x3 del prototipo; poi colonne (fino a 6) e righe in
     piu`, con tasselli che si rimpiccioliscono per stare nel riquadro; oltre
     36 caselle, 35 timbri e l'ultima casella "+N". Il riquadro e` quello del
     prototipo (900 x 760 sotto il numero), la griglia vi sta centrata. */
  const GRID_MAX = 36, GRID_COLS = 6;
  function stampGrid(n, box) {
    const cells = Math.min(n, GRID_MAX), shown = n > GRID_MAX ? GRID_MAX - 1 : n;
    const cols = cells <= 2 ? Math.max(1, cells) : cells <= 9 ? 3 : Math.min(GRID_COLS, Math.ceil(Math.sqrt(cells)));
    const rows = Math.ceil(cells / cols), gk = 30 / 228;
    const tile = Math.min(cells === 1 ? 340 : cells === 2 ? 300 : 228, box.w / (cols + (cols - 1) * gk), box.h / (rows + (rows - 1) * gk));
    const gap = tile * gk;
    const gw = cols * tile + (cols - 1) * gap, gh = rows * tile + (rows - 1) * gap;
    const x0 = box.x + (box.w - gw) / 2, y0 = box.y + (box.h - gh) / 2;
    return { cells, shown, more: n - shown, cols, rows, tile, gap, pos: (i) => [x0 + (i % cols) * (tile + gap), y0 + Math.floor(i / cols) * (tile + gap)] };
  }

  // 3.2 I tuoi timbri — almeno 1 timbro
  def({
    key: 'timbri', id: '3.2', slug: 'timbri', check: (d) => (d.n >= 1 ? null : 'nessun timbro nei dati'), dur: 6.5, tone: 't2', trans: 'tende',
    field: { c1: [1080, 300, 900], c2: [0, 1920, 900], dir: 0.6 },
    build(P, d, A) {
      A.add(eyebrow(P, 'I TUOI TIMBRI'), { at: 0.2, dy: 20 });
      A.add(MX(P, 'Quest’anno hai raccolto', { y: 306, s: 50 }), { type: 'mask', at: 0.3 });
      const g = stampGrid(d.n, { x: X0, y: 690, w: XW, h: 760 });
      const tile = g.tile;
      const shown = d.stamps.slice(0, g.shown);
      // con tanti timbri il battito accelera: tutti battuti entro ~3 s, come i 9 del prototipo
      const step = shown.length > 1 ? Math.min(0.27, 2.2 / (shown.length - 1)) : 0;
      const times = shown.map((_, i) => 0.85 + i * step);
      const riseStep = Math.min(0.05, 1.2 / g.cells);
      // contatore legato ai timbri: sale a ogni timbro battuto (e compare col primo, mai "0 timbri")
      let v = 1;
      const row = numRow(P, X0, 378, 300, 100, () => String(v), () => pl(v, 'timbro.', 'timbri.'));
      // con tre cifre ("120 timbri.") la riga resta nello schermo
      v = d.n;
      while (row.measure() > XW && row.ns > 160) { row.ns -= 20; row.ls = Math.round(row.ns / 3); }
      v = 0; row.measure();
      A.add(row, { type: 'pop', at: times[0] + 0.04, from: 0.86, resp: 0.4, damp: 0.6 });
      // il nome segue il numero mentre conta: mai "1 timbri."
      A.on((lt) => { let c = 0; for (const t of times) if (lt >= t) c++; v = Math.max(1, Math.round(lerp(0, d.n, clamp(c / shown.length)))); });
      const tb = tileArt(tile);
      const tiles = [];
      shown.forEach((s, i) => {
        const [x, y] = g.pos(i);
        const rnd = Stamps.rng(Stamps.hash(s.event + s.id) + 7);
        const tileRot = (rnd() - 0.5) * 5;
        const sz = tile * 0.86, art = stampArt(stampOpts(s), s.image ? IMG[s.image] : null, sz);
        const rot = +((rnd() - 0.5) * 30).toFixed(2), tr = +tileRot.toFixed(2);
        const sw = stampNodeOf(art, x + tile * 0.07, y + tile * 0.07, sz, rot);
        // Il tassello si disegna da copie gia` ruotate: solo carta, o carta e
        // timbro assestato. Ruotare a ogni fotogramma 35 tasselli con la loro
        // ombra costava decine di ms.
        const cx = x + tile / 2, cy = y + tile / 2, R = tile * 0.72 + 90;
        const turn = (c) => { c.translate(cx, cy); c.rotate(tr * DEG); c.translate(-cx, -cy); };
        const flatTile = bitmap(cx - R, cy - R, cx + R, cy + R + 20, (c) => { turn(c); c.drawImage(tb.cv, x + tb.x, y + tb.y); });
        const flatAll = bitmap(cx - R, cy - R, cx + R, cy + R + 20, (c) => { turn(c); c.drawImage(tb.cv, x + tb.x, y + tb.y); c.translate(sw.x + sw.w / 2, sw.y + sw.h / 2); c.rotate(rot * DEG); c.translate(-(sw.x + sw.w / 2), -(sw.y + sw.h / 2)); art(c, sw.x, sw.y, false); });
        // il tassello si compone a parte solo quando sfuma con il timbro gia` sopra
        const t = N({ x, y, w: tile, h: tile, group: () => sw._op > 0.001, pad: tile * 0.5 + 60 });
        t.paint = (ctx, lt) => {
          if (sw._fixed) { blit(ctx, flatAll); return; }
          blit(ctx, flatTile);
          if (sw._op > 0.001) { ctx.save(); turn(ctx); paintN(ctx, sw, lt); ctx.restore(); }
        };
        tiles.push(t);
        A.add(t, { type: 'rise', at: 0.4 + i * riseStep, dy: 40, thump: times[i] + 0.05 });
        // rotate(tr) translateY(ty) scale(s) del CSS = spostamento lungo l'asse
        // ruotato, poi la copia gia` ruotata in scala (la scala uniforme
        // attorno al centro commuta con la rotazione)
        const sn = Math.sin(tr * DEG), cs = Math.cos(tr * DEG);
        A.on((lt) => { stampTransform(sw, lt, times[i], rot); const ty = t._ty; t._tx = -sn * ty; t._ty = cs * ty; });
      });
      const last = times[times.length - 1];
      // quando tutti i timbri sono battuti e assestati la griglia non cambia
      // piu`: da li` in poi e` una sola immagine, pronta da init()
      const settle = last + 1.6;
      const [gx0, gy0] = g.pos(0), gx1 = gx0 + g.cols * (tile + g.gap), gy1 = gy0 + g.rows * (tile + g.gap);
      let still = null;
      const grid = N({ paint: (ctx, lt) => { if (lt >= settle && still) blit(ctx, still); else paintAll(ctx, tiles, lt); } });
      P.push(grid);
      grid.freeze = () => { A.update(settle); still = bitmap(gx0 - 120, gy0 - 120, gx1 + 120, gy1 + 140, (c) => paintAll(c, tiles, settle)); };
      if (g.more > 0) {
        // l'ultima casella: quanti timbri non stanno nella griglia
        const [x, y] = g.pos(g.shown);
        const lay = layout('+' + g.more, { s: +(tile * 0.3).toFixed(0), f: 'b', ls: -0.02, lh: null, c: C.brand });
        lay.x = x + (tile - lay.w) / 2; lay.y = y + (tile - lay.L) / 2;
        const bm = bitmap(x - 80, y - 80, x + tile + 80, y + tile + 100, (c) => { c.drawImage(tb.cv, x + tb.x, y + tb.y); drawLayout(c, lay); });
        A.add(P[P.push(N({ x, y, w: tile, h: tile, paint: (ctx) => blit(ctx, bm) })) - 1], { type: 'pop', at: last + 0.25, from: 0.6 });
      }
      const f = d.stamps[0];
      A.add(TX(P, `Il primo il ${dataLunga(f.date)}, a ${q(short(f.event, 70))}.`, { y: 1494, s: 38, w: XW, wrap: true, lh: 1.3 }), { at: last + 0.3, dy: 30 });
      grid.freeze();
      const amp = 0.55 * Math.min(1, tile / 228);
      return { pulses: times.map((t, i) => { const [x, y] = g.pos(i); return { t: t + 0.05, x: x + tile / 2, y: y + tile / 2, amp }; }) };
    },
  });

  /** Quadratica come <path> SVG: lunghezza e punto a una data lunghezza (getPointAtLength). */
  function quadLUT(x0, y0, cx, cy, x1, y1) {
    const n = 400, pts = [[x0, y0, 0]];
    let len = 0;
    for (let i = 1; i <= n; i++) {
      const t = i / n, u = 1 - t;
      const x = u * u * x0 + 2 * u * t * cx + t * t * x1, y = u * u * y0 + 2 * u * t * cy + t * t * y1;
      const [px, py] = pts[i - 1];
      len += Math.hypot(x - px, y - py);
      pts.push([x, y, len]);
    }
    const at = (l, out) => {
      let lo = 0, hi = n;
      while (hi - lo > 1) { const m = (lo + hi) >> 1; if (pts[m][2] < l) lo = m; else hi = m; }
      const a = pts[lo], b = pts[hi], k = b[2] > a[2] ? clamp((l - a[2]) / (b[2] - a[2])) : 0;
      out[0] = lerp(a[0], b[0], k); out[1] = lerp(a[1], b[1], k);
      return out;
    };
    return { len, at };
  }
  const regBox = (r) => {
    if (r._box) return r._box;
    const nums = r.d.match(/-?\d+(\.\d+)?/g).map(Number);
    let x0 = 1e9, y0 = 1e9, x1 = -1e9, y1 = -1e9;
    for (let i = 0; i < nums.length; i += 2) { x0 = Math.min(x0, nums[i]); x1 = Math.max(x1, nums[i]); y0 = Math.min(y0, nums[i + 1]); y1 = Math.max(y1, nums[i + 1]); }
    return (r._box = [x0, y0, x1, y1]);
  };

  // 3.3 Dove sei stato — almeno 1 timbro con posizione
  def({
    key: 'mappa', id: '3.3', slug: 'mappa', check: (d) => (!d.mapRegions ? 'manca map' : !d.mapRegions.length ? 'nessuna regione riconoscibile in map.regions' : null), dur: 6.5, tone: 't3', trans: 'push',
    field: { c1: [0, 700, 800], c2: [1080, 1920, 600], dir: 2.2 },
    build(P, d, A, geo) {
      A.add(eyebrow(P, 'DOVE SEI STATO'), { at: 0.2, dy: 20 });
      const one = d.regionCount === 1;
      // mappa: l'<svg> era largo 720 e alto mh arrotondato, con la viewBox centrata
      const mw = 720, sc = mw / geo.width, mh = geo.height * sc, mx = 278, my = 548, myv = my + (Math.round(mh) - mh) / 2;
      const P2 = (lat, lon) => [(lon - geo.proj.minLon) * geo.proj.kx * geo.proj.scale, (geo.proj.maxLat - lat) * geo.proj.scale];
      const base = bitmap(mx - 6, my - 6, mx + mw + 6, my + mh + 6, (c) => {
        c.translate(mx, myv); c.scale(sc, sc);
        c.lineJoin = 'round'; c.lineWidth = 1.6;
        for (const r of geo.regions) { c.fillStyle = 'rgba(255,255,255,0.07)'; c.fill(r.path, 'evenodd'); c.strokeStyle = 'rgba(147,163,209,0.75)'; c.stroke(r.path); }
      });
      const lit = d.mapRegions.map((name) => {
        const r = geo.regions.find((x) => x.name === name);
        if (!r) return null;
        const [a, b, e, f] = regBox(r);
        return bitmap(mx + a * sc - 4, myv + b * sc - 4, mx + e * sc + 4, myv + f * sc + 4, (c) => {
          c.translate(mx, myv); c.scale(sc, sc);
          c.fillStyle = '#FFFFFF'; c.strokeStyle = '#FFFFFF'; c.lineWidth = 1.6; c.lineJoin = 'round';
          c.fill(r.path, 'evenodd'); c.stroke(r.path);
        });
      });
      const litAt = d.mapRegions.map((_, i) => 1.0 + i * 0.32);
      // casa, città, linea verso l'evento più lontano
      // senza punto casa niente etichetta CASA e niente linea
      const home = d.member.home ? P2(d.member.home.lat, d.member.home.lon) : null;
      const cities = [];
      d.withPos.forEach((s) => { if (!cities.find((c) => (c.city || c.id) === (s.city || s.id))) cities.push(s); });
      const dots = cities.map((s) => {
        const [x, y] = P2(s.lat, s.lon);
        const isHome = !!d.member.home && km(d.member.home, s) < 5;
        return { x: +x.toFixed(1), y: +y.toFixed(1), isHome, at: (litAt[d.mapRegions.indexOf(s.region)] ?? litAt[0]) + 0.1 };
      });
      let line = null;
      const extra = {};
      if (!one && d.far && home) {
        const [fx, fy] = P2(d.far.lat, d.far.lon);
        const cx = (home[0] + fx) / 2 + (fy - home[1]) * 0.28, cy = (home[1] + fy) / 2 - (fx - home[0]) * 0.28;
        line = { q: quadLUT(home[0], home[1], cx, cy, fx, fy), home, cx, cy, fx, fy, t0: litAt[litAt.length - 1] + 0.35, pt: [0, 0] };
      }
      // si compone a parte solo se sfuma con regioni o punti gia` accesi
      let litOn = false;
      A.on((lt) => { litOn = lt > litAt[0]; });
      const svg = N({ x: mx, y: my, w: mw, h: Math.round(mh), group: () => litOn, pad: 40 });
      svg.paint = (ctx, lt) => {
        blit(ctx, base);
        for (let i = 0; i < lit.length; i++) {
          if (!lit[i]) continue;
          const o = E.outCubic(prog(lt, litAt[i], litAt[i] + 0.35));
          if (o <= 0) continue;
          const a = ctx.globalAlpha; ctx.globalAlpha = a * +o.toFixed(3); blit(ctx, lit[i]); ctx.globalAlpha = a;
        }
        ctx.save();
        ctx.translate(mx, myv); ctx.scale(sc, sc);
        if (line) {
          const k = E.inOutCubic(prog(lt, line.t0, line.t0 + 1.0)), len = line.q.len;
          if (k > 0) {
            ctx.beginPath(); ctx.moveTo(line.home[0], line.home[1]); ctx.quadraticCurveTo(line.cx, line.cy, line.fx, line.fy);
            ctx.setLineDash([len, len]); ctx.lineDashOffset = +((1 - k) * len).toFixed(1);
            ctx.strokeStyle = C.accent; ctx.lineWidth = 5.5; ctx.lineCap = 'round'; ctx.stroke();
            ctx.setLineDash([]); ctx.lineDashOffset = 0; ctx.lineCap = 'butt';
          }
        }
        for (const o of dots) {
          const p = lt - o.at;
          if (p <= 0) continue;
          const s = +lerp(0.2, 1, spring(p, 0.4, 0.55)).toFixed(3);
          ctx.save(); ctx.translate(o.x, o.y); ctx.scale(s, s);
          ctx.beginPath(); ctx.arc(0, 0, o.isHome ? 13 : 10, 0, TAU); ctx.fillStyle = C.brand; ctx.fill();
          ctx.strokeStyle = o.isHome ? C.accent : C.brand; ctx.lineWidth = 4; ctx.stroke();
          ctx.beginPath(); ctx.arc(0, 0, 4.5, 0, TAU); ctx.fillStyle = o.isHome ? C.accent : '#FFFFFF'; ctx.fill();
          ctx.restore();
        }
        if (line) {
          // a regime una cometa percorre lenta la linea, da casa all'evento
          const c = lt - (line.t0 + 1.0);
          if (c > 0) {
            const u = (c % 2.6) / 2.6, pt = line.q.at(E.inOutSine(u) * line.q.len, line.pt), a = Math.sin(Math.PI * u) * 0.9;
            if (a > 0) { const g = ctx.globalAlpha; ctx.globalAlpha = g * +a.toFixed(3); ctx.beginPath(); ctx.arc(pt[0], pt[1], 7, 0, TAU); ctx.fillStyle = '#FFFFFF'; ctx.fill(); ctx.globalAlpha = g; }
          }
        }
        ctx.restore();
      };
      P.push(svg);
      A.add(svg, { type: 'rise', at: 0.35, dur: 0.9, dy: 40 });
      // numero che conta con le regioni che si accendono
      let v = 1;
      const row = numRow(P, X0, 318, 300, 100, () => String(v), () => pl(v, 'regione.', 'regioni.'));
      v = 0; row.measure();
      A.add(row, { type: 'pop', at: litAt[0], from: 0.86, resp: 0.4, damp: 0.6 });
      A.on((lt) => { let c = 0; for (const t of litAt) if (lt >= t) c++; v = Math.max(1, Math.round(d.regionCount * c / litAt.length)); });
      // etichetta CASA
      if (home) {
        const lay = layout('CASA', { s: 22, f: 'b', ls: 0.24, lh: null, c: C.accent });
        const x = mx + home[0] * sc - 150, y = my + home[1] * sc - 78, w = 20 + lay.w + 16, h = 10 + lay.L + 9;
        lay.x = x + 20; lay.y = y + 10;
        const bm = bitmap(x - 2, y - 2, x + w + 2, y + h + 2, (c) => { c.fillStyle = C.deep; c.beginPath(); rrect(c, x, y, w, h, 10); c.fill(); drawLayout(c, lay); });
        A.add(P[P.push(N({ x, y, w, h, paint: (ctx) => blit(ctx, bm) })) - 1], { type: 'fade', at: 1.2, dur: 0.5 });
      }
      if (line) {
        const mid = line.q.at(line.q.len * 0.5, [0, 0]);
        let o = { x: mx + mid[0] * sc + 18, y: my + mid[1] * sc - 52, s: 40, f: 'b', c: C.accent };
        // l'etichetta resta dentro lo schermo anche con la linea sul bordo
        const kw = layout(`${d.far.km10} km`, o).w;
        if (o.x + kw > W - 40) o = { ...o, x: W - 40 - kw };
        A.add(TX(P, `${d.far.km10} km`, o), { type: 'pop', at: line.t0 + 0.9, from: 0.6 });
        extra.sub = `Il più lontano da casa: ${q(short(d.far.event, 60))}, a ${d.far.km10} km.`;
        extra.subAt = line.t0 + 0.4;
      } else if (one) {
        extra.sub = `Hai giocato in casa: tutto ${inReg(d.mapRegions[0])}.`;
        extra.subAt = 1.6;
      }
      // piu` regioni ma senza il piu` lontano (niente casa): nessuna riga sotto
      if (extra.sub) A.add(TX(P, extra.sub, { y: 1530, s: 38, w: XW, wrap: true, lh: 1.3 }), { at: extra.subAt, dy: 30 });
      return {};
    },
  });

  // 3.4 Il tuo mese — almeno 3 timbri
  def({
    key: 'mese', id: '3.4', slug: 'mese', check: (d) => (!d.months ? 'manca month o month.counts non ha 12 mesi' : !(d.best >= 0 && d.best < 12) ? 'month.best fuori da 1-12' : Math.max(...d.months) <= 0 ? 'month.counts tutti a zero' : null), dur: 6.5, tone: 't2', trans: 'tende',
    field: { c1: [1080, 0, 900], c2: [0, 1920, 1000], dir: 1.0 },
    build(P, d, A) {
      A.add(eyebrow(P, 'IL TUO MESE'), { at: 0.2, dy: 20 });
      A.add(MX(P, 'Il tuo mese è stato', { y: 306, s: 56 }), { type: 'mask', at: 0.3 });
      A.add(MX(P, MESI[d.best] + '.', { y: 386, s: 190, f: 'b', w: 960, fit: [XW, 80] }), { type: 'mask', at: 0.5, dur: 0.8, ease: E.outQuart });
      const max = Math.max(...d.months), bw = 54, gap = (XW - 12 * bw) / 11, base = 1290, hMax = 470;
      // primo tempo: le barre crescono e il mese vincente si accende
      // secondo tempo (≈2,5 s): ogni mese riceve il suo numero, poi la riga dei mesi attivi
      const bestAt = 1.75, numsAt = 2.5;
      let k = 0;
      d.months.forEach((c, i) => {
        const x = X0 + i * (bw + gap);
        const h = c ? (c / max) * hMax : 10;
        const at = 0.8 + i * 0.07;
        const bar = N({ x, y: base - h, w: bw, h, ox: x + bw / 2, oy: base });
        bar.paint = (ctx, lt) => {
          ctx.fillStyle = i === d.best ? mix(C.lav, '#FFFFFF', E.outCubic(prog(lt, bestAt, bestAt + 0.4))) : c ? C.lav : 'rgba(147,163,209,0.3)';
          ctx.beginPath(); rrect(ctx, x, base - h, bw, h, [10, 10, 4, 4]); ctx.fill();
        };
        P.push(bar);
        A.add(bar, { type: 'none' });
        let valAt = 0;
        if (c) valAt = i === d.best ? bestAt + 0.1 : numsAt + (k++) * 0.09;
        // le iniziali dei mesi con almeno un timbro diventano bianche quando arriva il loro numero
        let col = C.lav;
        const lab = DT(P, () => MESI_INIZIALI[i], { x, y: base + 22, s: 28, w: bw, a: 'center', f: i === d.best ? 'b' : 'm' });
        lab.paint = (ctx) => { lab.lay.lines[0].pieces[0].c = col; drawLayout(ctx, lab.lay); };
        A.add(lab, { type: 'fade', at: 0.7 + i * 0.04, dur: 0.4 });
        A.on((lt) => { const p = lt - at; resetN(bar); bar._sy = p <= 0 ? 0 : +spring(p, 0.5, 0.68).toFixed(4); col = c ? mix(C.lav, '#FFFFFF', E.outCubic(prog(lt, valAt, valAt + 0.3))) : C.lav; });
        if (c) A.add(TX(P, String(c), { x, y: base - h - (i === d.best ? 62 : 48), w: bw, a: 'center', s: i === d.best ? 44 : 34, f: 'b', c: i === d.best ? '#fff' : C.lav }), { type: 'pop', at: valAt, from: 0.4 });
      });
      A.add(TX(P, `${d.activeMonths} ${pl(d.activeMonths, 'mese', 'mesi')} su 12 con almeno un timbro.`, { y: 1402, s: 44, w: XW, wrap: true }), { at: numsAt + k * 0.09 + 0.15, dy: 30 });
      if (d.curiosity) A.add(pill(P, X0, 1490, d.curiosity), { at: numsAt + k * 0.09 + 0.7, dy: 24 });
      return {};
    },
  });

  // 3.5 Che socio sei — almeno 3 timbri. L'unica slide a fondo chiaro: la pagina di carta.
  def({
    key: 'profilo', id: '3.5', slug: 'profilo', check: (d) => (d.profileUnknown ? `profilo sconosciuto «${d.profileUnknown}»` : !d.profile ? 'manca profile' : null), dur: 6.5, tone: 'paper', light: true, trans: 'cornice',
    field: { c1: [0, 1920, 760], c2: [1080, 120, 520], dir: 0.4 },
    build(P, d, A) {
      const blue = C.brand, soft = '#6B7DB8';
      A.add(eyebrow(P, 'CHE SOCIO SEI', 252, { main: blue, soft, dash: blue }), { at: 0.25, dy: 20 });
      A.add(MX(P, 'Il tuo profilo:', { y: 306, s: 60, c: blue }), { type: 'mask', at: 0.35 });
      A.add(MX(P, esc(d.profile.nome) + '.', { y: 382, s: 150, f: 'b', w: 960, c: blue, fit: [XW, 60] }), { type: 'mask', at: 0.5, dur: 0.8, ease: E.outQuart });
      // il timbro battuto grande direttamente sulla pagina (≈78% della larghezza)
      const R = 420, cx = 540, cy = 990;
      const art = stampArt({ ink: 'riconoscimento', top: d.profile.nome, bottom: `Mensa Italia · Recap ${YEAR}`, icon: d.profile.icon, sub: d.profile.sigla(d), seed: 2026 }, null, 2 * R);
      const sw = stampNodeOf(art, cx - R, cy - R, 2 * R, -8);
      P.push(sw);
      const at = 1.25;
      A.add(sw, { type: 'none' });
      A.on((lt) => stampTransform(sw, lt, at, -8));
      const sub = TX(P, esc(d.profile.riga(d)), { y: 1428, s: 52, w: XW, wrap: true, lh: 1.2, c: blue });
      A.add(sub, { at: 1.9, dy: 30 });
      // secondo tempo: il dettaglio che giustifica il profilo, una voce alla volta.
      // Le voci vanno sotto la riga (che puo` andare a capo); oltre 8 si
      // rimpiccioliscono, oltre 12 l'ultima diventa "+N".
      let items = d.profile.elenco(d).filter(Boolean);
      if (items.length > 12) items = [...items.slice(0, 11), `+${items.length - 11}`];
      if (items.length) {
        const top = 1428 + sub.h + 22;
        const small = items.length > 8;
        const [rg, cg] = small ? [10, 12] : [12, 14];
        const [pt, ph, pb] = small ? [9, 16, 7] : [11, 20, 9];
        const fs = small ? 23 : 27;
        // flex-wrap: le voci in righe larghe XW
        let x = X0, y = top;
        const step = Math.min(0.22, 1.8 / items.length);
        items.forEach((name, i) => {
          const lay = layout(esc(name).toUpperCase(), { s: fs, f: 'm', ls: 0.12, lh: null, c: blue });
          // bordo di 2,5 px: Chromium lo disegna (e lo misura) di 2 px interi
          const bw = 2, w = bw + ph + lay.w + ph + bw, h = bw + pt + lay.L + pb + bw;
          if (x > X0 && x + w > X0 + XW + 0.01) { x = X0; y += h + rg; }
          lay.x = x + bw + ph; lay.y = y + bw + pt;
          const cx0 = x, cy0 = y;
          // il bordo e` agganciato al pixel, come lo disegna Chromium
          const bm = bitmap(x - 2, y - 2, x + w + 2, y + h + 2, (c) => { const X0r = Math.round(cx0), Y0r = Math.round(cy0), wr = Math.round(cx0 + w) - X0r, hr = Math.round(cy0 + h) - Y0r; c.strokeStyle = blue; c.lineWidth = bw; c.beginPath(); rrect(c, X0r + bw / 2, Y0r + bw / 2, wr - bw, hr - bw, (hr - bw) / 2); c.stroke(); drawLayout(c, lay); });
          A.add(P[P.push(N({ x, y, w, h, paint: (ctx) => blit(ctx, bm) })) - 1], { type: 'pop', at: 2.6 + i * step, from: 0.6 });
          x += w + cg;
        });
      }
      return { pulses: [{ t: at + 0.05, x: cx, y: cy, amp: 1.1 }], clear: [[cx - R + 10, cy - R + 10, cx + R - 10, cy + R - 10]] };
    },
  });

  // 3.6 In compagnia — almeno 1 timbro
  def({
    key: 'compagnia', id: '3.6', slug: 'compagnia', check: (d) => (!d.company ? 'manca company' : null), dur: 6.5, tone: 't2', trans: 'tende',
    field: { c1: [0, 1920, 1100], c2: [1080, 0, 500], dir: -0.9 },
    build(P, d, A) {
      A.add(eyebrow(P, 'IN COMPAGNIA'), { at: 0.2, dy: 20 });
      const N0 = d.company.members;
      // Si parla di timbri, non di presenze: timbrare non e` obbligatorio, quindi
      // i timbri non dicono quanti soci c'erano davvero a un evento.
      A.add(MX(P, N0 === 1 ? 'Ai tuoi stessi eventi ha timbrato' : 'Ai tuoi stessi eventi hanno timbrato', { y: 306, s: 50 }), { type: 'mask', at: 0.3 });
      let v = 0;
      A.add(DT(P, () => String(v), { y: 380, s: 300, num: true }), { type: 'rise', at: 0.62, dy: 60 });
      A.add(MX(P, '', { y: 614, s: 84, f: 'b' }, () => pl(v, 'altro socio.', 'altri soci.')), { type: 'mask', at: 0.72 });
      // un globo per socio: la trama del marchio diventa le persone.
      // 18 colonne come nel prototipo finche` i globi stanno nei 640 px sotto
      // il numero (216 soci); oltre, piu` colonne e globi piu` piccoli.
      // Oltre 3000 si disegnano 3000 globi e il numero arriva comunque a N.
      const G = Math.min(N0, 3000), gy = 820, hBox = 640;
      let cols = 18;
      while (Math.ceil(G / cols) * (XW / cols) > hBox && cols < 90) cols++;
      const pitch = XW / cols, rad = 15.5 * pitch / 50, swk = pitch / 50;
      const K = d.company.busiest ? d.company.busiest.redemptions : 0;
      const rnd = Stamps.rng(212);
      const idx = [...Array(G).keys()];
      for (let i = G - 1; i > 0; i--) { const j = Math.floor(rnd() * (i + 1)); [idx[i], idx[j]] = [idx[j], idx[i]]; }
      const hot = new Set(idx.slice(0, Math.min(K, G)));
      const c0 = 0.65, c1 = 2.25;
      const inv = (y) => 1 - Math.cbrt(1 - y); // inversa di outCubic
      const hotAt = c1 + 0.4;
      const globes = [];
      let lastHot = 0;
      for (let i = 0; i < G; i++) {
        const x = +((i % cols) * pitch + pitch / 2).toFixed(1), y = +(Math.floor(i / cols) * pitch + pitch / 2).toFixed(1);
        const g = { x: X0 + x, y: gy + y, lx: x, ly: y, at: c0 + (c1 - c0) * inv((i + 1) / G), hot: hot.has(i) };
        if (g.hot) lastHot = Math.max(lastHot, (x + y) * 0.0009);
        globes.push(g);
      }
      const field = globeField(globes, {
        rad, ringW: 3.2 * swk, innerW: 1.6 * swk, vert: true, hotStroke: C.accent, hotFill: 'rgba(112,209,242,0.22)',
        hotOf: (g, lt) => clamp((lt - hotAt - (g.lx + g.ly) * 0.0009) / 0.3),
        settle: Math.max(c1 + 1.5, hotAt + lastHot + 0.31),
      });
      const fieldN = N({ x: X0, y: gy, w: XW, h: Math.ceil(G / cols) * pitch, paint: (ctx, lt) => field.paint(ctx, lt) });
      P.push(fieldN);
      A.add(fieldN, { type: 'none' });
      A.on((lt) => { let count = 0; for (const o of globes) if (lt - o.at >= 0) count++; v = G ? Math.min(N0, Math.round(N0 * count / G)) : N0; });
      if (d.company.busiest) A.add(TX(P, `Il più timbrato: ${q(short(d.company.busiest.event, 70))}, <span class="b acc">${K}</span> ${pl(K, 'timbro', 'timbri')}.`, { y: 1496, s: 38, w: XW, wrap: true, lh: 1.3 }), { at: hotAt + 0.1, dy: 30 });
      return {};
    },
  });

  // 3.7 Per chi organizza — almeno 1 evento organizzato
  def({
    key: 'organizza', id: '3.7', slug: 'organizza', check: (d) => (!d.org ? 'manca organizer' : d.org.events < 1 ? 'organizer.events è zero' : null), dur: 6.5, tone: 't3', trans: 'push',
    field: { c1: [1080, 1200, 900], c2: [0, 200, 500], dir: 2.6 },
    build(P, d, A) {
      A.add(eyebrow(P, 'PER CHI ORGANIZZA'), { at: 0.2, dy: 20 });
      const ne = d.org.events, people = d.org.people;
      A.add(MX(P, `Hai organizzato <span class="b">${ne} ${pl(ne, 'evento', 'eventi')}</span>`, { y: 306, s: 56 }), { type: 'mask', at: 0.3 });
      A.add(MX(P, pl(ne, 'che ha raccolto', 'che hanno raccolto'), { y: 380, s: 56 }), { type: 'mask', at: 0.4 });
      // il contatore parte da 1; la riga si misura col numero vero ("254 persone.")
      let v = people;
      const row = numRow(P, X0, 462, 320, 104, () => String(v), () => pl(v, 'timbro.', 'timbri.'));
      // "254 persone." non deve uscire dallo schermo: si stringe il numero
      while (row.measure() > XW && row.ns > 180) { row.ns -= 20; row.ls = Math.round(row.ns * 104 / 320); }
      A.add(row, { type: 'rise', at: 0.5, dy: 60 });
      // una persona = un globo (la trama del marchio), raggruppati per evento
      // (i piu` partecipati, al massimo 3): il contatore sale con i globi che
      // compaiono e arriva alle persone di tutti gli eventi. I gruppi stanno
      // tra 870 e 1430: 10 colonne come nel prototipo, poi piu` colonne e globi
      // piu` piccoli; se non basta, ogni evento mostra al massimo le righe che
      // gli spettano (il numero accanto al nome resta quello vero).
      const top = d.org.top.slice(0, 3);
      const yTop = 870, hBox = 560, head = 62, after = 40;
      let cols = 10;
      const need = (c) => top.reduce((a, e) => a + head + Math.ceil(e.people / c) * (XW / c) + after, 0) - after;
      while (need(cols) > hBox && cols < 36) cols++;
      const pitch = XW / cols, rad = 30 * pitch / 88, swk = pitch / 88;
      const maxRows = top.length ? Math.max(1, Math.floor((hBox - top.length * (head + after) + after) / top.length / pitch)) : 0;
      let y = yTop, idx = 0;
      const shownOf = (e) => (need(cols) > hBox ? Math.min(e.people, cols * maxRows) : e.people);
      const total = top.reduce((a, e) => a + shownOf(e), 0);
      const t0 = 0.75, t1 = 2.0, hotAt = 2.6;
      const globes = [];
      top.forEach((e, i) => {
        const isTop = i === 0;
        const nm = fit(`${q(short(e.event, 44))} <span class="b">· ${e.people}</span>`, { y, s: 38, c: C.lav }, XW, 28);
        A.add(TX(P, nm.html, nm.o), { at: 0.7 + i * 0.15, dy: 24 });
        const n = shownOf(e), rowsN = Math.ceil(n / cols);
        const list = [];
        for (let j = 0; j < n; j++) {
          const x = (j % cols) * pitch + pitch / 2, yy = Math.floor(j / cols) * pitch + pitch / 2;
          const g = { x: X0 + x, y: y + head + yy, at: t0 + (t1 - t0) * (1 - Math.cbrt(1 - (idx + 1) / total)), hot: isTop };
          list.push(g); globes.push(g);
          idx++;
        }
        const field = globeField(list, {
          rad, ringW: 4 * swk, innerW: 2 * swk, vert: false, hotStroke: '#FFFFFF', hotFill: 'rgba(255,255,255,0.16)',
          hotOf: (g, lt) => E.outCubic(prog(lt, hotAt, hotAt + 0.35)), settle: Math.max(t1 + 1.5, hotAt + 0.36),
        });
        const fn = N({ x: X0, y: y + head, w: XW, h: rowsN * pitch, paint: (ctx, lt) => field.paint(ctx, lt) });
        P.push(fn);
        A.add(fn, { type: 'none' });
        y += head + rowsN * pitch + after;
      });
      A.on((lt) => {
        let c = 0;
        for (const o of globes) if (lt - o.at >= 0) c++;
        v = globes.length ? Math.max(people > 0 ? 1 : 0, Math.round(people * c / globes.length)) : people;
      });
      // secondo tempo: l'evento più partecipato si accende e arriva la riga
      if (d.org.best) A.add(TX(P, `Il più timbrato: <span class="b">${q(short(d.org.best.event, 70))}</span>.`, { y: Math.max(y + 10, 1440), s: 46, w: XW, wrap: true, lh: 1.3 }), { at: hotAt + 0.2, dy: 30 });
      return {};
    },
  });

  // 3.8 Il tuo gruppo locale — sempre, se c'è una regione in anagrafica.
  // La sagoma della regione, un punto per evento raggruppato nella sua città.
  // Regioni accorpate (Piemonte con la Valle d'Aosta, Puglia con la
  // Basilicata): la sagoma e` l'unione, col solo contorno esterno.
  def({
    key: 'gruppo_locale', id: '3.8', slug: 'gruppo-locale', check: (d) => (!d.local ? 'manca local_group' : !d.local.shape.length ? `regione «${d.local.region}» senza sagoma sulla mappa` : null), dur: 6.5, tone: 't2', trans: 'tende',
    field: { c1: [1080, 1920, 1000], c2: [0, 500, 600], dir: -1.6 },
    build(P, d, A, geo) {
      const N0 = d.local.events, mine = d.n > 0;
      const cities = d.local.cities.filter((c) => c.lat != null && c.events > 0).map((c) => ({ ...c }));
      A.add(eyebrow(P, mine ? 'IL TUO GRUPPO LOCALE' : 'VICINO A TE'), { at: 0.2, dy: 20 });
      A.add(MX(P, inReg(d.local.region, true), { y: 306, s: 60, fit: [XW, 36] }), { type: 'mask', at: 0.3 });
      let v = N0 > 0 ? 1 : 0;
      A.add(DT(P, () => String(v), { y: 384, s: 300, num: true }), { type: 'rise', at: 0.68, dy: 60 });
      // senza citta` (eventi senza posizione) niente "in 0 citta`": la frase finisce qui
      const withCities = mine || d.local.cities.length > 0;
      A.add(MX(P, '', { y: 618, s: 84, f: 'b' }, () => `${pl(v, 'evento', 'eventi')} nel ${YEAR}${withCities && !mine ? ',' : '.'}`), { type: 'mask', at: 0.75 });
      const beat2 = 2.5;
      if (!mine && withCities) {
        const nc = d.local.cities.length;
        A.add(MX(P, `in <span class="acc">${nc}</span> ${pl(nc, 'città', 'città')}.`, { y: 716, s: 84, f: 'b' }), { type: 'mask', at: beat2 });
      }
      // sagoma della regione (o delle regioni accorpate): si adatta al riquadro libero
      const regs = d.local.shape.map((n) => geo.regions.find((r) => r.name === n)).filter(Boolean);
      let x0 = 1e9, y0 = 1e9, x1 = -1e9, y1 = -1e9;
      for (const reg of regs) { const b = regBox(reg); x0 = Math.min(x0, b[0]); y0 = Math.min(y0, b[1]); x1 = Math.max(x1, b[2]); y1 = Math.max(y1, b[3]); }
      const box = mine ? { x: 110, y: 742, w: 860, h: 630 } : { x: 150, y: 880, w: 780, h: 640 };
      const sc = Math.min(box.w / (x1 - x0), box.h / (y1 - y0));
      const ox = box.x + (box.w - (x1 - x0) * sc) / 2 - x0 * sc, oy = box.y + (box.h - (y1 - y0) * sc) / 2 - y0 * sc;
      // la sagoma usava la trasformazione arrotondata dell'SVG; i punti no
      const tox = +ox.toFixed(1), toy = +oy.toFixed(1), tsc = +sc.toFixed(4);
      const shapeIn = (c) => { c.translate(tox, toy); c.scale(tsc, tsc); c.lineJoin = 'round'; };
      const shape = bitmap(box.x - 60, box.y - 60, box.x + box.w + 60, box.y + box.h + 60, (c) => {
        if (regs.length === 1) {
          c.save(); shapeIn(c);
          c.fillStyle = 'rgba(255,255,255,0.08)'; c.fill(regs[0].path, 'evenodd');
          c.strokeStyle = C.lav; c.lineWidth = 3 / tsc; c.stroke(regs[0].path);
          c.restore();
        } else {
          // unione: il riempimento di tutte, e un tratto doppio da cui si
          // toglie l'interno dell'unione (resta solo la meta` esterna del bordo)
          c.save(); shapeIn(c);
          for (const r of regs) { c.fillStyle = 'rgba(255,255,255,0.08)'; c.fill(r.path, 'evenodd'); c.strokeStyle = 'rgba(255,255,255,0.08)'; c.lineWidth = 0.6 / tsc; c.stroke(r.path); }
          c.restore();
          const ol = mkCanvas(c.canvas.width, c.canvas.height), oc = ol.getContext('2d');
          oc.setTransform(c.getTransform());
          oc.save(); shapeIn(oc);
          oc.strokeStyle = C.lav; oc.lineWidth = 6 / tsc;
          for (const r of regs) oc.stroke(r.path);
          oc.globalCompositeOperation = 'destination-out';
          oc.fillStyle = '#000';
          for (const r of regs) oc.fill(r.path, 'evenodd');
          oc.restore();
          c.save(); c.setTransform(1, 0, 0, 1, 0, 0); c.drawImage(ol, 0, 0); c.restore();
        }
      });
      const Pp = (lat, lon) => [ox + (lon - geo.proj.minLon) * geo.proj.kx * geo.proj.scale * sc, oy + (geo.proj.maxLat - lat) * geo.proj.scale * sc];
      // punti: a girasole attorno alla città, quelli del socio al centro.
      // Con tanti eventi i punti si rimpiccioliscono.
      const dr = N0 > 120 ? 6 : N0 > 60 ? 7.5 : N0 > 20 ? 9.5 : 13, sp = dr * 1.42, t0 = 0.75, t1 = 1.95;
      const nDots = cities.reduce((a, c) => a + c.events, 0);
      const dots = [];
      let idx = 0;
      // gruppi vicini (Milano e Pavia) non si sovrappongono: li si scosta appena
      cities.forEach((c) => { [c._x, c._y] = Pp(c.lat, c.lon); c._r = sp * Math.sqrt(c.events) + dr; });
      for (let it = 0; it < 40; it++) for (const a of cities) for (const b of cities) {
        if (a === b) continue;
        const dx = b._x - a._x, dy = b._y - a._y, dd = Math.hypot(dx, dy) || 1, nd = a._r + b._r + 14;
        if (dd < nd) { const push = (nd - dd) / 2, wa = b._r / (a._r + b._r), wb = 1 - wa; a._x -= (dx / dd) * push * wa * 2; a._y -= (dy / dd) * push * wa * 2; b._x += (dx / dd) * push * wb * 2; b._y += (dy / dd) * push * wb * 2; }
      }
      cities.forEach((c) => {
        for (let k = 0; k < c.events; k++) {
          const r = sp * Math.sqrt(k + 0.4), a = k * 2.39996;
          dots.push({ cx: +(c._x + Math.cos(a) * r).toFixed(1), cy: +(c._y + Math.sin(a) * r).toFixed(1), at: t0 + (t1 - t0) * (idx / Math.max(1, nDots - 1)), mine: k < c.mine });
          idx++;
        }
        c._at = dots[dots.length - c.events].at;
      });
      const mineAt = beat2;
      let mk = 0;
      dots.forEach((o) => { if (o.mine) o.mineAt = mineAt + (mk++) * 0.12; });
      // si compone a parte solo se sfuma con i punti gia` sopra la sagoma
      let dotsOn = false;
      A.on((lt) => { dotsOn = lt > t0; });
      const svg = N({ x: box.x, y: box.y, w: box.w, h: box.h, group: () => dotsOn, pad: 80 });
      svg.paint = (ctx, lt) => {
        blit(ctx, shape);
        for (const o of dots) {
          const p = lt - o.at;
          let s = p <= 0 ? 0 : lerp(0.2, 1, spring(p, 0.36, 0.6));
          let fill = mine ? C.lav : '#FFFFFF';
          if (o.mine) {
            const mp = lt - o.mineAt;
            if (mp > 0) { s *= lerp(1.8, 1, spring(mp, 0.34, 0.5)); fill = C.accent; } else fill = C.lav;
          }
          const r = +(dr * s).toFixed(2);
          if (r <= 0) continue;
          ctx.fillStyle = fill; ctx.beginPath(); ctx.arc(o.cx, o.cy, r, 0, TAU); ctx.fill();
        }
      };
      P.push(svg);
      A.add(svg, { type: 'rise', at: 0.45, dur: 0.9, dy: 40 });
      // nomi delle città accanto ai punti. Il prototipo li metteva a mano; qui
      // si prova a destra, a sinistra, sopra, sotto, e si tiene il primo posto
      // dentro lo schermo che non copre altri punti o nomi. Al massimo 8 nomi,
      // dalle città più attive; chi non trova posto resta solo punti.
      const taken = [];
      const hits = (b) => taken.some((o) => b.x0 < o.x1 && b.x1 > o.x0 && b.y0 < o.y1 && b.y1 > o.y0)
        || cities.some((c) => { const nx = clamp(c._x, b.x0, b.x1), ny = clamp(c._y, b.y0, b.y1); return Math.hypot(nx - c._x, ny - c._y) < c._r + 4; });
      let labelled = 0;
      cities.forEach((c, i) => {
        if (labelled >= 8) return;
        const html = esc(c.city).toUpperCase(), o = { s: 28, ls: 0.14, f: 'm', x: 0, y: 0 };
        const m = layout(html, o), w = m.w, h = m.h;
        const cand = [
          [c._x + c._r + 16, c._y - h / 2], [c._x - c._r - 16 - w, c._y - h / 2],
          [c._x - w / 2, c._y - c._r - 10 - h], [c._x - w / 2, c._y + c._r + 10],
          // poi in diagonale, un poco piu` in la`
          [c._x + c._r + 10, c._y - c._r - h], [c._x - c._r - 10 - w, c._y - c._r - h],
          [c._x + c._r + 10, c._y + c._r], [c._x - c._r - 10 - w, c._y + c._r],
        ];
        const ok = cand.map(([x, y]) => ({ x0: x, y0: y, x1: x + w, y1: y + h })).find((b) => b.x0 >= 40 && b.x1 <= W - 40 && b.y0 >= box.y - 30 && b.y1 <= box.y + box.h + 20 && !hits(b));
        if (!ok) return;
        taken.push(ok);
        labelled++;
        A.add(TX(P, html, { ...o, x: ok.x0, y: ok.y0 }), { type: 'rise', dy: 16, at: mine ? c._at + 0.1 : beat2 + 0.15 + i * 0.18, dur: 0.5 });
      });
      A.on((lt) => {
        let count = 0;
        for (const o of dots) if (lt - o.at >= 0) count++;
        // il numero arriva agli eventi della regione anche se qualche evento non ha posizione
        v = dots.length ? Math.max(N0 > 0 ? 1 : 0, Math.min(N0, Math.round(N0 * count / dots.length))) : N0;
      });
      if (mine) {
        const yy = box.y + box.h + 40;
        A.add(TX(P, `Tu hai timbrato a <span class="acc">${d.local.attended}</span>.`, { y: yy, s: 64, f: 'b' }), { at: mineAt + 0.1, dy: 30 });
        // il gradino lo decide il calcolo (zero sotto i 3 timbri o per chi si e` nascosto)
        if (d.local.tier > 0) A.add(pill(P, X0, yy + 104, `Sei tra il ${d.local.tier}% dei soci con più timbri`), { at: mineAt + 0.9, dy: 24 });
      }
      return {};
    },
  });

  // 3.9 Il 2026 di Mensa Italia — sempre. Senza timbri arriva subito dopo l'apertura.
  def({
    key: 'mensa_italia', id: '3.9', slug: 'mensa-italia', check: (d) => (!d.assoc ? 'manca association' : null), dur: 6.5, tone: 't1', trans: (d) => (d.n > 0 ? 'cornice' : 'tende'),
    field: { c1: [1080, 1920, 1200], c2: [0, 1920, 500], dir: -0.3 },
    build(P, d, A) {
      const lw = 150, lx = X0, ly = 268;
      const logo = logoItalia(P, lx, ly, lw);
      A.add(logo.el, { type: 'scaleIn', at: 0.75, dur: 0.8, from: 0.92, ease: E.outQuart }); // dopo che il passaggio l'ha scoperto tutto
      A.add(eyebrow(P, `IL ${YEAR} DI MENSA ITALIA`, 598), { at: 0.35, dy: 20 });
      const a = d.assoc;
      const rows = [[a.events, 'eventi,'], [a.stamps, 'timbri<br>diversi,'], [a.attendances, 'timbri<br>raccolti,'], [a.regions, 'regioni.']];
      rows.forEach(([val, l], i) => {
        const y = 662 + i * 212;
        const at = 0.55 + i * 0.22;
        let cur = '0', ln = null, key = null;
        const lab = layout(l, { s: 52, lh: 1.08 });
        const r = N({ x: X0, y });
        // il numero che conta allarga la riga: la parola si sposta con lui
        r.pre = () => {
          if (cur === key) return;
          key = cur;
          ln = layout(cur, { s: 196, num: true });
          const g = placeRow([ln, lab], X0, y, 28, true);
          r.w = g.w; r.h = g.h;
        };
        r.paint = (ctx) => { drawLayout(ctx, ln); drawLayout(ctx, lab); };
        P.push(r);
        A.add(r, { at, dy: 50 });
        A.on((lt) => { cur = String(Math.max(1, Math.round(val * E.outExpo(prog(lt, at - 0.1, at + 1.3))))); });
      });
      // secondo tempo: la regione più attiva, col suo pin
      if (a.topRegion) {
        // una regione lunga ("Friuli-Venezia Giulia") manda a capo la riga, il pin resta sulla prima
        const lay = layout(`La regione più attiva: <span class="b">${esc(a.topRegion)}</span>.`, { x: X0 + 44, y: 1528, s: 48, w: XW - 44, wrap: true, pretty: true, lh: 1.2 });
        const bm = bitmap(X0 - 10, 1528 - 40, X0 + XW + 20, 1528 + lay.h + 40, (c) => {
          c.fillStyle = 'rgba(112,209,242,0.25)'; c.beginPath(); c.arc(X0 + 11, 1528 + 17 + 11, 19, 0, TAU); c.arc(X0 + 11, 1528 + 17 + 11, 11, 0, TAU, true); c.fill();
          c.fillStyle = C.accent; c.beginPath(); c.arc(X0 + 11, 1528 + 17 + 11, 11, 0, TAU); c.fill();
          drawLayout(c, lay);
        });
        A.add(P[P.push(N({ x: X0, y: 1528, w: XW, h: Math.max(lay.h, 39), paint: (ctx) => blit(ctx, bm) })) - 1], { at: 2.6, dy: 30 });
      }
      return { clear: [logo.clear] };
    },
  });

  // 3.10 Chiusura — card da condividere (con timbri) o invito (senza)
  def({
    key: 'card', id: '3.10', slug: 'card', check: (d) => (d.n >= 1 ? null : 'nessun timbro nei dati'), dur: 8, tone: 't3', trans: 'cornice', lead: 0,
    field: { c1: [0, 1920, 900], c2: [1080, 0, 700], dir: 0.8 },
    build(P, d, A) {
      const cx = 130, cy = 236, cw = 820, ch = 1250;
      const blue = C.brand;
      // logo Mensa Member 2026, versione positiva su bianco pieno
      const lw = 184, lh = lw * 2000 / 1174, ly = 64;
      let y = ly + lh + 66;
      const ey = layout(`IL MIO ${YEAR} IN MENSA`, { x: 0, w: cw, a: 'center', y, s: 24, ls: 0.3, c: '#6B7DB8' });
      const nm = fit(esc(d.name), { x: 0, w: cw, a: 'center', y: y + 40, s: 54, f: 'b', c: blue }, cw - 100, 30);
      const nml = nm.lay;
      y += 140;
      const ruleY = y;
      const stats = [
        ['TIMBRI', String(d.n)],
        [pl(d.regionCount, 'REGIONE', 'REGIONI'), d.regionCount ? String(d.regionCount) : '—'],
        ['PROFILO', d.profile ? d.profile.nome : '—'],
        ['IL MIO MESE', d.months && d.best >= 0 && d.best < 12 ? MESI[d.best] : '—'],
      ].filter((r) => r[1] !== '—');
      const rowsL = stats.map(([k, v], i) => {
        const ry = y + 28 + i * 86;
        const kk = layout(k, { x: 70, y: ry + 30, s: 22, ls: 0.26, c: '#6B7DB8' });
        // "Di casa ai nazionali" non deve coprire l'etichetta a sinistra
        const vv = fit(esc(ty(v)), { x: 70, y: ry + 14, s: 50, f: 'b', c: blue, w: cw - 140, a: 'right' }, cw - 140 - kk.w - 30, 30).lay;
        return { ry, kk, vv, line: i < stats.length - 1 };
      });
      y += 28 + stats.length * 86 + 24;
      // i timbri veri, in piccolo, e il timbro del profilo battuto sulla card
      const mini = 66, mg = 10, perRow = 5;
      // al massimo 10 caselle: oltre, 9 timbri e "+N"
      const ms = d.stamps.length > 10 ? d.stamps.slice(0, 9) : d.stamps;
      const minis = ms.map((s, i) => ({ x: 70 + (i % perRow) * (mini + mg), y: y + Math.floor(i / perRow) * (mini + mg), rot: ((Stamps.hash(s.event + s.id) % 21) - 10), art: stampArt(stampOpts(s), s.image ? IMG[s.image] : null, mini) }));
      const ps = 250, psx = cw - 70 - ps + 18, psy = y - 26;
      // con pochi dati (1-2 timbri: niente profilo ne' mese) la card si accorcia
      // e resta centrata nello spazio del prototipo, senza un bianco vuoto in fondo
      const need = Math.max(y + 2 * (mini + mg), d.profile ? psy + ps : 0) + 64;
      let top = cy, hh = ch;
      if (need < ch) { hh = need; top = cy + (ch - need) / 2; }
      const ox = cx, oy = top; // gli elementi della card sono posati relativi alla card
      const body = bitmap(cx - 160, top - 160, cx + cw + 160, top + hh + 200, (c) => {
        c.save();
        c.shadowColor = 'rgba(3,12,45,0.55)'; c.shadowBlur = 90; c.shadowOffsetY = 40;
        // Chromium aggancia al pixel i bordi delle scatole (fondi, filetti): idem
        const ty0 = Math.round(top);
        c.fillStyle = '#FFFFFF'; c.beginPath(); rrect(c, cx, ty0, cw, Math.round(top + hh) - ty0, 56); c.fill();
        c.restore();
        c.translate(ox, oy);
        const mb = resample(MEMBER, lw, lh);
        c.drawImage(mb, 0, 0, mb.width, mb.height, (cw - lw) / 2, Math.round(oy + ly) - oy, lw, lh);
        drawLayout(c, ey); drawLayout(c, nml);
        const sr = (x, yy, w, h) => { const Y0 = Math.round(oy + yy); c.fillRect(x, Y0 - oy, w, Math.round(oy + yy + h) - Y0); };
        c.fillStyle = C.accent; sr(70, ruleY, cw - 140, 4);
        for (const r of rowsL) {
          if (r.line) { c.fillStyle = '#E3E7F2'; sr(70, r.ry + 84, cw - 140, 2); }
          drawLayout(c, r.kk); drawLayout(c, r.vv);
        }
        for (const m of minis) { c.save(); c.translate(m.x + mini / 2, Math.round(oy + m.y) - oy + mini / 2); c.rotate(m.rot * DEG); c.translate(-mini / 2, -mini / 2); m.art(c, 0, 0, false); c.restore(); }
        if (d.stamps.length > 10) {
          const bx = 70 + 4 * (mini + mg), by = y + (mini + mg);
          c.strokeStyle = blue; c.lineWidth = 2; c.beginPath(); c.arc(bx + mini / 2, by + mini / 2, mini / 2 - 1, 0, TAU); c.stroke(); // 2,5 px -> 2 come in Chromium
          const pl2 = layout('+' + (d.stamps.length - 9), { s: 22, f: 'b', lh: null, c: blue });
          pl2.x = bx + (mini - pl2.w) / 2; pl2.y = by + (mini - pl2.L) / 2;
          drawLayout(c, pl2);
        }
      });
      const pst = d.profile ? stampNodeOf(stampArt({ ink: 'riconoscimento', top: d.profile.nome, bottom: `Mensa Italia · Recap ${YEAR}`, icon: d.profile.icon, sub: d.profile.sigla(d), seed: 2026 }, null, ps), ox + psx, Math.round(oy + psy), ps, -12) : null;
      const stampAt = 2.2;
      // la card sfuma da sola: solo con il timbro gia` sopra serve comporla a parte
      const card = N({ x: cx, y: top, w: cw, h: hh, group: () => !!pst && pst._op > 0.001, pad: 200, paint: (ctx, lt) => { blit(ctx, body); if (pst) paintN(ctx, pst, lt); } });
      P.push(card);
      A.add(card, { type: 'scaleIn', at: 0.15, dur: 0.95, fadeDur: 0.3, from: 0.9, ease: E.outQuart, thump: stampAt + 0.05, ty2: (lt) => +((1 - E.outQuart(prog(lt, 0.15, 1.1))) * 140).toFixed(1) });
      // la card entra già composta (logo, nome, dati, timbri): mai il logo da solo su fondo vuoto.
      // Secondo tempo: il timbro del profilo viene battuto sulla card.
      if (pst) A.on((lt) => stampTransform(pst, lt, stampAt, -12));
      if (OPT().buttons !== false) A.add(btnNode(P, 300, 1546, 480, 96, 'Condividi la card', { border: '#fff', color: '#fff', fs: 34 }), { at: 2.9, dy: 24 });
      return { pulses: d.profile ? [{ t: stampAt + 0.05, x: cx + psx + ps / 2, y: top + psy + ps / 2, amp: 0.9 }] : [], clear: [[cx - 40, top - 40, cx + cw + 40, top + hh + 40]] };
    },
  });

  // 3.10 Chiusura senza timbri — "Nel 2027 il primo timbro?"
  def({
    key: 'invito', id: '3.10', slug: 'invito', check: () => null, dur: 7.5, tone: 't3', trans: 'cornice',
    field: { c1: [1080, 300, 800], c2: [0, 1920, 700], dir: 0.3 },
    build(P, d, A) {
      A.add(eyebrow(P, 'E ORA'), { at: 0.2, dy: 20 });
      // il posto vuoto del primo timbro: due anelli tratteggiati, la scritta in tondo
      const R = 220, cxp = 540, cyp = 590, k = (2 * R) / 200;
      const inner = bitmap(cxp - R, cyp - R, cxp + R, cyp + R, (c) => {
        c.translate(cxp, cyp); c.scale(k, k);
        c.setLineDash([3, 4]); c.strokeStyle = C.lav; c.lineWidth = 1.6; c.beginPath(); c.arc(0, 0, 59, 0, TAU); c.stroke(); c.setLineDash([]);
        c.fillStyle = '#fff'; Stamps.arcLabel(c, 'IL TUO PRIMO TIMBRO', 67, true, 'GothamBlack', 13, 2.2, k);
        c.fillStyle = C.lav; Stamps.arcLabel(c, 'MENSA ITALIA', 79, false, 'GothamMedium', 11, 2.4, k);
        c.fillStyle = '#fff'; Stamps.centerLabel(c, String(YEAR + 1), 14, 'GothamBlack', 40, 0, k);
      });
      const slot = N({ x: cxp - R, y: cyp - R, w: 2 * R, h: 2 * R });
      slot.paint = (ctx, lt) => {
        ctx.save();
        ctx.translate(cxp, cyp); ctx.scale(k, k); ctx.rotate(+(lt * 6).toFixed(2) * DEG);
        ctx.setLineDash([7, 7.5]); ctx.strokeStyle = '#fff'; ctx.lineWidth = 3; ctx.beginPath(); ctx.arc(0, 0, 89, 0, TAU); ctx.stroke(); ctx.setLineDash([]);
        ctx.restore();
        blit(ctx, inner);
      };
      P.push(slot);
      A.add(slot, { type: 'pop', at: 0.35, from: 0.8, resp: 0.5, damp: 0.7 });
      A.add(MX(P, `Nel ${YEAR + 1}`, { y: 868, s: 80 }), { type: 'mask', at: 0.6 });
      A.add(MX(P, 'il primo timbro?', { y: 958, s: 120, f: 'b', w: 960, fit: [XW, 60] }), { type: 'mask', at: 0.75, dur: 0.8, ease: E.outQuart });
      if (d.next) {
        const x = X0, y = 1150;
        const [, m, dd] = ymd(d.next.date);
        const t1 = layout(giorno(d.next.date).slice(0, 3).toUpperCase(), { x: x + 34, y: y + 34 + 30, w: 200, a: 'center', s: 26, ls: 0.2, c: C.lav });
        const t2 = layout(String(dd), { x: x + 34, y: y + 34 + 68, w: 200, a: 'center', s: 104, num: true });
        const t3 = layout(MESI_BREVI[m - 1], { x: x + 34, y: y + 34 + 172, w: 200, a: 'center', s: 30, ls: 0.2 });
        const t4 = layout('Il prossimo vicino a te', { x: x + 270, y: y + 50, s: 30, c: C.brand });
        const t5 = fit(q(d.next.event), { x: x + 270, y: y + 98, s: 50, f: 'b', c: C.brand }, 600, 30).lay;
        // la citta` puo` mancare (evento senza posizione): allora solo l'ora
        const where = [esc(d.next.city), d.next.time ? `ore ${d.next.time}` : ''].filter(Boolean).join(', ');
        const t6 = fit(`${giorno(d.next.date)} ${dataLunga(d.next.date)}${where ? `,<br>${where}` : ''}`, { x: x + 270, y: y + 172, s: 34, c: C.brand, lh: 1.3 }, 600, 24).lay;
        const bm = bitmap(x - 2, y - 2, x + XW + 2, y + 302, (c) => {
          c.fillStyle = '#fff'; c.beginPath(); rrect(c, x, y, XW, 300, 44); c.fill();
          c.fillStyle = C.brand; c.beginPath(); rrect(c, x + 34, y + 34, 200, 232, 30); c.fill();
          for (const l of [t1, t2, t3, t4, t5, t6]) drawLayout(c, l);
        });
        A.add(P[P.push(N({ x, y, w: XW, h: 300, paint: (ctx) => blit(ctx, bm) })) - 1], { at: 1.4, dy: 50 });
      } else {
        // nessun evento in calendario nella sua regione: l'invito non resta
        // monco, rimanda all'elenco degli eventi dell'app
        A.add(TX(P, 'Nella tua regione non ci sono ancora eventi in calendario: nell’app trovi tutti gli altri, anche quelli nazionali.', { y: 1180, s: 42, w: XW, wrap: true, lh: 1.3, c: C.lav }), { at: 1.4, dy: 40 });
      }
      // senza pulsanti (wrap nell'app) niente pulsante e niente alone
      if (OPT().buttons === false) return { clear: [[cxp - R - 20, cyp - R - 20, cxp + R + 20, cyp + R + 20]] };
      A.add(btnNode(P, 300, 1500, 480, 104, d.next ? 'Apri l’evento' : 'Guarda gli eventi', { bg: '#fff', color: C.brand, fs: 36 }), { at: 1.9, dy: 24 });
      const hb = bitmap(296, 1496, 784, 1608, (c) => button(c, 300, 1500, 480, 104, '', { border: C.accent }));
      const halo = N({ x: 300, y: 1500, w: 480, h: 104, paint: (ctx) => blit(ctx, hb) });
      P.push(halo);
      A.add(halo, { type: 'none' });
      // a regime un alone lento invita al tocco
      A.on((lt, x) => { const u = lt < 2.8 ? -1 : ((lt - 2.8) % 1.8) / 1.8; resetN(halo); halo._op = u < 0 ? 0 : +((1 - u) * 0.9 * (1 - x)).toFixed(3); halo._sx = u < 0 ? 1 : +(1 + u * 0.16).toFixed(3); halo._sy = u < 0 ? 1 : +(1 + u * 0.5).toFixed(3); });
      return { clear: [[cxp - R - 20, cyp - R - 20, cxp + R + 20, cyp + R + 20]] };
    },
  });

  /* ============================================================
     PASSAGGI TRA SLIDE
     Tre gesti: "tende" (taglio diagonale della M che scende e svela la
     slide nuova), "cornice" (il quadrato stondato del logo che si apre dal
     centro), "push" (le due slide scorrono insieme verso l'alto).
     La slide nuova è ritagliata dentro la forma, la vecchia fuori:
     lo schermo è sempre pieno, nessun fotogramma vuoto.
     ============================================================ */
  const TAN = Math.tan((28 * Math.PI) / 180); // la pendenza dei tagli della M
  const TR = { tende: [0.1, 0.9], cornice: [0.15, 0.8], push: [0.15, 0.9], open: [0, 0.95] };
  const pushE = E.inOutSine; // curva morbida per lo scorrimento (1,05 s)
  const tendeC = (p) => { const a = 540 * TAN + 220; return -a + E.inOutCubic(p) * (H + 2 * a); };
  const tendeY = (c, sign, x) => c + sign * (x - 540) * TAN;
  // all'apertura la cornice parte già visibile al centro: il primo fotogramma non è vuoto
  const frameS = (p, kind) => (kind === 'open' ? 0.2 + 0.8 * E.outCubic(p) : E.inOutCubic(p)) * 3300;
  /** Il quadrato stondato (raggio 23% del lato) centrato in cx, cy. */
  function rrPath(ctx, cx, cy, S) {
    const r = S * 0.23, x = cx - S / 2, y = cy - S / 2;
    ctx.moveTo(x + r, y);
    ctx.lineTo(x + S - r, y); ctx.arc(x + S - r, y + r, r, -Math.PI / 2, 0);
    ctx.lineTo(x + S, y + S - r); ctx.arc(x + S - r, y + S - r, r, 0, Math.PI / 2);
    ctx.lineTo(x + r, y + S); ctx.arc(x + r, y + S - r, r, Math.PI / 2, Math.PI);
    ctx.lineTo(x, y + r); ctx.arc(x + r, y + r, r, Math.PI, Math.PI * 1.5);
    ctx.closePath();
  }
  function band(ctx, c0, c1, sign) {
    ctx.beginPath();
    ctx.moveTo(0, tendeY(c0, sign, 0)); ctx.lineTo(W, tendeY(c0, sign, W)); ctx.lineTo(W, tendeY(c1, sign, W)); ctx.lineTo(0, tendeY(c1, sign, 0));
    ctx.closePath();
  }
  /** Ritaglio della slide che entra (side='in') o che esce (side='out'). */
  function clipFor(ctx, kind, p, sign, side) {
    if (kind === 'tende') {
      const c = tendeC(p), yl = tendeY(c, sign, 0), yr = tendeY(c, sign, W);
      ctx.beginPath();
      if (side === 'in') { ctx.moveTo(0, -10); ctx.lineTo(W, -10); ctx.lineTo(W, yr); ctx.lineTo(0, yl); }
      else { ctx.moveTo(0, yl); ctx.lineTo(W, yr); ctx.lineTo(W, H + 10); ctx.lineTo(0, H + 10); }
      ctx.closePath();
      ctx.clip();
    } else if (kind === 'cornice' || kind === 'open') {
      const S = Math.max(0.01, frameS(p, kind));
      ctx.beginPath();
      if (side === 'out') ctx.rect(-10, -10, W + 20, H + 20);
      rrPath(ctx, 540, 960, S);
      ctx.clip('evenodd');
    }
  }
  function drawBg(ctx, from, to, kind, p, sign) {
    ctx.fillStyle = from;
    ctx.fillRect(0, 0, W, H);
    if (kind === 'tende') {
      const c = tendeC(p);
      ctx.fillStyle = to; band(ctx, -2000, c, sign); ctx.fill();
      ctx.fillStyle = C.deep;
      ctx.globalAlpha = 0.8; band(ctx, c - 100, c - 18, sign); ctx.fill();
      ctx.globalAlpha = 0.55; band(ctx, c - 178, c - 146, sign); ctx.fill();
      ctx.globalAlpha = 1;
      ctx.fillStyle = C.accent; band(ctx, c - 9, c + 1, sign); ctx.fill();
    } else if (kind === 'cornice' || kind === 'open') {
      const S = frameS(p, kind);
      ctx.fillStyle = to; ctx.beginPath(); rrPath(ctx, 540, 960, S); ctx.fill();
      if (S > 8) {
        ctx.strokeStyle = C.accent; ctx.lineWidth = 8; ctx.stroke();
        if (S > 80) { ctx.strokeStyle = 'rgba(255,255,255,0.5)'; ctx.lineWidth = 3; ctx.beginPath(); rrPath(ctx, 540, 960, S - 60); ctx.stroke(); }
      }
    } else if (kind === 'push') {
      const off = pushE(p) * H;
      ctx.fillStyle = to; ctx.fillRect(0, H - off, W, off + 2);
      ctx.fillStyle = C.accent; ctx.fillRect(0, H - off - 3, W, 6);
    }
  }

  /* ============================================================
     TRAMA A MEZZATINTA: piccoli globi di grandezza variabile
     ============================================================ */
  const GRID = 40, RMAX = 14.5;
  // onda del passaggio sulla trama (vedi seekTo): parametri senza chiusure
  const TW = { kind: 0, env: 0, c: 0, sign: 1, R: 0, yy: 0 };
  function transWave(x, y) {
    if (TW.kind === 1) { const dd = y - tendeY(TW.c, TW.sign, x) + 90; return 0.9 * TW.env * Math.exp(-(dd * dd) / (2 * 120 * 120)); }
    if (TW.kind === 2) { const dd = Math.max(Math.abs(x - 540), Math.abs(y - 960)) - TW.R + 50; return 0.85 * TW.env * Math.exp(-(dd * dd) / (2 * 100 * 100)); }
    if (TW.kind === 3) { const dd = y - TW.yy; return 0.7 * TW.env * Math.exp(-(dd * dd) / (2 * 170 * 170)); }
    return 0;
  }
  // zone senza trama: [x0, y0, x1, y1, peso] in fila, riusate a ogni fotogramma
  const CLR = new Float64Array(5 * 64);
  let nClr = 0;
  function drawHalftone(ctx, t, fA, fB, m, pulses, light) {
    const c1x = lerp(fA.c1[0], fB.c1[0], m), c1y = lerp(fA.c1[1], fB.c1[1], m), c1r = lerp(fA.c1[2], fB.c1[2], m);
    const c2x = lerp(fA.c2[0], fB.c2[0], m), c2y = lerp(fA.c2[1], fB.c2[1], m), c2r = lerp(fA.c2[2], fB.c2[2], m);
    const dir = lerp(fA.dir, fB.dir, m);
    const cd = Math.cos(dir), sd = Math.sin(dir);
    const gc = `rgba(${Math.round(lerp(255, 24, light))},${Math.round(lerp(255, 66, light))},${Math.round(lerp(255, 149, light))},${lerp(0.16, 0.13, light).toFixed(3)})`;
    ctx.strokeStyle = gc;
    ctx.fillStyle = gc;
    // i globi piccoli (dischi pieni) tutti in un tracciato solo
    ctx.beginPath();
    let small = 0;
    const big = HT_BIG;
    let nb = 0;
    // onde dei timbri battuti ancora in corsa
    let na = 0;
    for (let i = 0; i < pulses.length; i++) { const dt = t - pulses[i].t; if (dt >= 0 && dt <= 1.4) HT_ACT[na++] = i; }
    for (let gy = GRID / 2; gy < H; gy += GRID) {
      for (let gx = GRID / 2; gx < W; gx += GRID) {
        const d1 = Math.hypot(gx - c1x, gy - c1y) / c1r, d2 = Math.hypot(gx - c2x, gy - c2y) / c2r;
        const cloud = Math.max(Math.pow(clamp(1 - d1), 1.25), 0.8 * Math.pow(clamp(1 - d2), 1.25));
        if (cloud <= 0 && !na && !TW.kind) continue; // niente nuvola, niente onde: nessun globo
        const w1 = 0.5 + 0.5 * Math.sin((gx * cd + gy * sd) * 0.011 - t * 1.1);
        const w2 = 0.5 + 0.5 * Math.sin(gx * 0.0047 - gy * 0.0068 + t * 0.55);
        let s = cloud * (0.25 + 0.75 * (0.65 * w1 + 0.35 * w2));
        for (let a = 0; a < na; a++) {
          const p = pulses[HT_ACT[a]], dt = t - p.t;
          const rr = dt * 900, dd = Math.hypot(gx - p.x, gy - p.y) - rr;
          s += p.amp * Math.exp(-(dd * dd) / (2 * 70 * 70)) * (1 - dt / 1.4);
        }
        if (TW.kind) s += transWave(gx, gy);
        for (let i = 0; i < nClr; i++) {
          const o = i * 5, wt = CLR[o + 4];
          if (wt <= 0) continue;
          const dx = Math.max(CLR[o] - gx, 0, gx - CLR[o + 2]), dy = Math.max(CLR[o + 1] - gy, 0, gy - CLR[o + 3]);
          const k = clamp(Math.hypot(dx, dy) / 40);
          s *= 1 - wt * (1 - k);
        }
        const r = clamp(s, 0, 1.15) * RMAX;
        if (r < 1.1) continue;
        if (r < 4.2) { ctx.moveTo(gx + r, gy); ctx.arc(gx, gy, r, 0, TAU); small++; continue; }
        big[nb++] = gx; big[nb++] = gy; big[nb++] = r;
      }
    }
    if (small) ctx.fill();
    // i globi grandi: dai fogli di sprite se il colore e` uno dei due di
    // regime (fondo blu o carta), altrimenti (a meta` del passaggio alla
    // carta) disegnati uno per uno
    const atlas = light === 0 ? HT_ATLAS[0] : light === 1 ? HT_ATLAS[1] : null;
    for (let i = 0; i < nb; i += 3) {
      const gx = big[i], gy = big[i + 1], r = big[i + 2];
      if (atlas) {
        // solo il quadrato che il globo occupa: meno pixel da comporre
        const q = Math.round((r - HT_R0) * HT_Q), e = Math.ceil(r) + 2, sx = (q % HT_COLS) * HT_CELL + HT_CELL / 2 - e, sy = Math.floor(q / HT_COLS) * HT_CELL + HT_CELL / 2 - e;
        ctx.drawImage(atlas, sx, sy, 2 * e, 2 * e, gx - e, gy - e, 2 * e, 2 * e);
      } else htGlobe(ctx, gx, gy, r);
    }
  }
  /** Un globo della trama: anello e meridiano con equatore, il tratto dipende dal raggio. */
  function htGlobe(ctx, gx, gy, r) {
    const lw = Math.max(1.2, r * 0.2);
    ctx.lineWidth = lw;
    ctx.beginPath(); ctx.arc(gx, gy, r - lw / 2, 0, TAU); ctx.stroke();
    ctx.lineWidth = Math.max(0.9, lw * 0.55);
    ctx.beginPath();
    ctx.ellipse(gx, gy, (r - lw) * 0.46, r - lw, 0, 0, TAU);
    ctx.moveTo(gx - r + lw, gy); ctx.lineTo(gx + r - lw, gy);
    ctx.stroke();
  }
  const HT_BIG = new Float64Array(3 * 27 * 48), HT_ACT = new Int32Array(256);
  // Fogli di sprite dei globi grandi, uno per colore di regime: raggio da
  // 4,2 a 16,7 px a passi di 1/16 (l'errore resta sotto 1/32 di pixel). I
  // centri della griglia sono a pixel interi, quindi la copia e` esatta.
  // Disegnare un'immagine costa molto meno di due tratti curvi per globo.
  const HT_R0 = 4.2, HT_Q = 16, HT_CELL = 40, HT_N = Math.ceil((1.15 * RMAX - HT_R0) * HT_Q) + 1, HT_COLS = 16;
  const HT_ATLAS = ['rgba(255,255,255,0.160)', 'rgba(24,66,149,0.130)'].map((col) => {
    const cv = mkCanvas(HT_COLS * HT_CELL, Math.ceil(HT_N / HT_COLS) * HT_CELL), c = cv.getContext('2d');
    c.strokeStyle = col;
    for (let q = 0; q < HT_N; q++) htGlobe(c, (q % HT_COLS) * HT_CELL + HT_CELL / 2, Math.floor(q / HT_COLS) * HT_CELL + HT_CELL / 2, HT_R0 + q / HT_Q);
    return cv;
  });

  /* ============================================================
     TIMELINE
     ============================================================ */
  let state = null;
  let geoP = null, logoP = null, memberP = null;
  const BY_KEY = Object.fromEntries(SLIDES.map((s) => [s.key, s]));

  async function loadGeo() {
    const g = await loadJSON(asset('data/italy.json'));
    for (const r of g.regions) r.path = new Path2D(r.d);
    return g;
  }
  async function loadLogo() {
    const r = await fetch(asset('img/logo_mensa_italia.svg'));
    if (!r.ok) throw new Error('img/logo_mensa_italia.svg: ' + r.status);
    return parseLogo(await r.text());
  }
  async function loadMember() {
    const im = await loadImage(asset('img/member2026_positivo.webp'));
    if (!im) throw new Error('img/member2026_positivo.webp non si carica');
    return im;
  }

  /** Prepara il recap: costruisce le slide di recap.slides, nell'ordine dato.
      Una slide sconosciuta, con dati mancanti o che si rompe mentre si
      costruisce viene saltata: il resto del recap si vede comunque.
      Quando la promessa si risolve, caratteri, immagini, loghi e mappa sono
      pronti e decodificati: seekTo non aspetta piu` niente.
      Ritorna { slides, total, skipped } per la pagina che ospita il lettore. */
  async function init(recap, images) {
    lsNative = 'letterSpacing' in CTX && !window.RECAP_LS_FALLBACK;
    geoP = geoP || loadGeo();
    logoP = logoP || loadLogo();
    memberP = memberP || loadMember();
    // un errore di rete non resta in cache: al prossimo init si riprova
    [GEO, LOGO, MEMBER] = await Promise.all([geoP, logoP, memberP]).catch((e) => { geoP = logoP = memberP = null; throw e; });
    const geo = GEO;
    await document.fonts.load('100px GothamBlack');
    await document.fonts.load('100px GothamMedium');
    await document.fonts.ready;
    const d = adapt(recap || {}, images || {});
    YEAR = d.year;
    // le immagini dei timbri, tutte caricate e decodificate prima di disegnare
    IMG = {};
    const urls = [...new Set(d.stamps.map((s) => s.image).filter(Boolean))];
    const got = await Promise.all(urls.map(loadImage));
    urls.forEach((u, i) => { IMG[u] = got[i]; });
    twCache.clear();
    const skipped = [];
    const keys = Array.isArray(d.slides) ? d.slides : [];
    if (!keys.length) skipped.push({ key: '', reason: 'il recap non ha slide (slides vuoto)' });
    if (d.mapUnknown && d.mapUnknown.length) skipped.push({ key: 'mappa', partial: true, reason: `regioni non riconosciute sulla mappa: ${d.mapUnknown.join(', ')}` });
    let t = 0;
    const slides = [];
    keys.forEach((key) => {
      const s = BY_KEY[key];
      if (!s) { skipped.push({ key, reason: 'slide sconosciuta al lettore' }); return; }
      const why = s.check(d);
      if (why) { skipped.push({ key, reason: why }); return; }
      const i = slides.length;
      const nodes = [], A = new Anim();
      let extra;
      try {
        extra = s.build(nodes, d, A, geo) || {};
      } catch (err) {
        skipped.push({ key, reason: 'errore nel disegnarla: ' + (err && err.message ? err.message : String(err)) });
        return;
      }
      const trans = i === 0 ? 'open' : typeof s.trans === 'function' ? s.trans(d) : s.trans;
      // con cornice e push la slide nuova si vede presto: la si fa partire un poco prima
      const lead = s.lead ?? ({ tende: 0.3, cornice: 0.35, push: 0.4 }[trans] || 0);
      // la slide intera e` un gruppo: esce sfumando come un elemento solo
      const root = N({ x: 0, y: 0, w: W, h: H, ox: 540, oy: 960, group: needsGroup(nodes, A, s.dur + lead0(s, i, d)), paint: (ctx, lt) => paintAll(ctx, nodes, lt) });
      slides.push({ def: s, nodes, root, A, lead, light: !!s.light, start: t, dur: s.dur, tone: TONE[s.tone], field: s.field, trans, sign: i % 2 ? 1 : -1, pulses: extra.pulses || [], clear: extra.clear || [] });
      t += s.dur;
    });
    const pulses = [];
    slides.forEach((s) => s.pulses.forEach((p) => pulses.push({ ...p, t: s.start + p.t - s.lead })));
    state = slides.length ? { d, slides, total: t, pulses } : null;
    seekTo(0);
    return {
      total: t, skipped,
      // tone e light servono alla pagina del wrap (fondo attorno al canvas, colore dei comandi)
      slides: slides.map((s, i) => ({ index: i, key: s.def.key, id: s.def.id, start: s.start, dur: s.dur, tone: s.tone, light: s.light })),
    };
  }

  const lead0 = (s, i, d) => { const tr = i === 0 ? 'open' : typeof s.trans === 'function' ? s.trans(d) : s.trans; return s.lead ?? ({ tende: 0.3, cornice: 0.35, push: 0.4 }[tr] || 0); };
  /** La slide che esce sfuma come un gruppo (l'opacita` HTML vale per il
      tutto). Se i suoi elementi non si sovrappongono, e nessuno ha pezzi
      sovrapposti al suo interno, sfumare ognuno da` lo stesso risultato
      senza comporre la slide a parte (tre passate a tutto schermo). */
  function needsGroup(nodes, A, lt) {
    A.update(lt);
    const b = [];
    for (const n of nodes) {
      if (n.pre) n.pre(lt);
      if (n.group || !n.w || !n.h) return true;
      // dei testi conta la riga (glifi compresi), non il margine della maschera
      if (n.lay) { const l = n.lay; const px = l.num ? 0 : 0.05 * l.s; b.push([l.x - px, l.y + l.base - 0.76 * l.s, l.x + Math.max(l.boxW, l.w) + px, l.y + (l.lines.length - 1) * l.L + l.base + (l.num ? 0.02 : 0.2) * l.s]); }
      else b.push([n.x - 1, n.y - 1, n.x + n.w + 1, n.y + n.h + 1]);
    }
    for (let i = 0; i < b.length; i++) for (let j = i + 1; j < b.length; j++) {
      if (b[i][0] < b[j][2] && b[j][0] < b[i][2] && b[i][1] < b[j][3] && b[j][1] < b[i][3]) return true;
    }
    return false;
  }

  /** Avanzamento della transizione d'entrata della slide k al tempo t (-1 se fuori). */
  function transAt(slides, k, t) {
    const s = slides[k];
    const tr = TR[s.trans];
    if (t < s.start - tr[0] || t > s.start + tr[1]) return -1;
    return prog(t, s.start - tr[0], s.start + tr[1]);
  }

  /** Barra di avanzamento a segmenti (in alto, 36 px dai lati). */
  function drawProgress(ctx, slides, i, t, light) {
    const n = slides.length, gap = 10, w = (W - 72 - gap * (n - 1)) / n;
    const track = light > 0 ? `rgba(${Math.round(lerp(255, 24, light))},${Math.round(lerp(255, 66, light))},${Math.round(lerp(255, 149, light))},${lerp(0.28, 0.18, light).toFixed(3)})` : 'rgba(255,255,255,0.28)';
    const fill = mix('#FFFFFF', C.brand, light);
    for (let j = 0; j < n; j++) {
      const x = 36 + j * (w + gap);
      ctx.fillStyle = track;
      ctx.beginPath(); rrect(ctx, x, 62, w, 6, 3); ctx.fill();
      const s = slides[j];
      const f = j < i ? 1 : j > i ? 0 : clamp((t - s.start) / s.dur);
      if (f <= 0) continue;
      ctx.save();
      ctx.beginPath(); rrect(ctx, x, 62, w, 6, 3); ctx.clip();
      ctx.fillStyle = fill; ctx.fillRect(x, 62, w * +f.toFixed(4), 6);
      ctx.restore();
    }
  }

  /** Disegna sul canvas il fotogramma del tempo tAbs: sincrono e completo. */
  function seekTo(tAbs) {
    const ctx = CTX;
    ctx.setTransform(1, 0, 0, 1, 0, 0);
    ctx.globalAlpha = 1;
    ctx.globalCompositeOperation = 'source-over';
    if (!state) { ctx.fillStyle = C.bg; ctx.fillRect(0, 0, W, H); return; }
    const { slides, total } = state;
    const t = clamp(+tAbs || 0, 0, total - 1e-6);
    let i = slides.length - 1;
    for (let j = 0; j < slides.length; j++) { const s = slides[j]; if (t >= s.start && t < s.start + s.dur) { i = j; break; } }
    // transizione in corso: quella d'entrata della corrente o della successiva
    let k = -1, p = 1;
    for (let j = i; j <= i + 1 && j < slides.length; j++) { const q = transAt(slides, j, t); if (q >= 0 && q < 1) { k = j; p = q; break; } }
    const cur = slides[i];
    let from = cur.tone, to = cur.tone, kind = 'none', sign = 1, fieldA = cur.field, fieldB = cur.field, m = 1;
    if (k >= 0) {
      const nx = slides[k], pv = slides[k - 1];
      kind = nx.trans; sign = nx.sign; to = nx.tone; from = pv ? pv.tone : C.deep;
      fieldA = pv ? pv.field : nx.field; fieldB = nx.field; m = pv ? E.inOutSine(p) : 1;
    }
    drawBg(ctx, from, to, kind, p, sign);
    // zone senza trama (area di rispetto dei loghi), pesate sulla presenza della slide
    nClr = 0;
    let light = 0;
    for (let j = 0; j < slides.length; j++) {
      const s = slides[j];
      let w = j === i ? 1 : 0;
      if (k >= 0 && j === k) w = s.trans === 'open' ? 1 : p;
      if (k >= 0 && j === k - 1) w = 1 - p;
      if (!w) continue;
      for (const c of s.clear) { if (nClr >= 64) break; const o = nClr * 5; CLR[o] = c[0]; CLR[o + 1] = c[1]; CLR[o + 2] = c[2]; CLR[o + 3] = c[3]; CLR[o + 4] = w; nClr++; }
      if (s.light) light = Math.max(light, w);
    }
    // la trama reagisce al passaggio: un'onda lungo la tenda, la cornice o la giuntura
    TW.kind = 0;
    if (k >= 0 && p > 0 && p < 1) {
      TW.env = Math.sin(Math.PI * p); TW.sign = sign;
      if (kind === 'tende') { TW.kind = 1; TW.c = tendeC(p); }
      else if (kind === 'cornice' || kind === 'open') { TW.kind = 2; TW.R = frameS(p, kind) / 2; }
      else { TW.kind = 3; TW.yy = H - pushE(p) * H; }
    }
    drawHalftone(ctx, t, fieldA, fieldB, m, state.pulses, light);
    // slide: la corrente, più quella che esce o entra durante il passaggio
    for (let j = 0; j < slides.length; j++) {
      const s = slides[j];
      const isIn = k >= 0 && j === k, isOut = k >= 0 && j === k - 1;
      if (j !== i && !isIn && !isOut) continue;
      const lt = t - s.start;
      const r = s.root;
      resetN(r);
      let rootY = 0, clip = null;
      if (isIn) { clip = 'in'; if (kind === 'push') rootY = +((1 - pushE(p)) * H).toFixed(1); }
      if (isOut) {
        const x = E.inOutSine(p);
        if (kind === 'tende') {
          clip = 'out'; r._ty = +(x * 70).toFixed(1); r._op = +(1 - 0.45 * x).toFixed(3);
          const c = tendeC(p);
          layerClip = [0, Math.max(0, Math.min(tendeY(c, sign, 0), tendeY(c, sign, W)) - 2), W, H];
        }
        else if (kind === 'cornice') { clip = 'out'; r._s = +(1 - 0.07 * x).toFixed(4); r._op = +(1 - 0.5 * x).toFixed(3); }
        else if (kind === 'push') rootY = +(-pushE(p) * H).toFixed(1);
      }
      s.A.update(lt + s.lead);
      ctx.save();
      if (rootY) ctx.translate(0, rootY);
      if (clip && kind !== 'push') clipFor(ctx, kind, p, sign, clip);
      paintN(ctx, r, lt + s.lead);
      layerClip = null;
      ctx.restore();
    }
    // barra di avanzamento a segmenti; sul fondo chiaro (pagina di carta) passa al blu del marchio
    if (OPT().progress !== false) drawProgress(ctx, slides, i, t, light);
  }

  // per player.js e per chi registra il video
  window.RecapEngine = { init, seekTo, total: () => (state ? state.total : 0), canvas };
})();
